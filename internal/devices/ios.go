package devices

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"howett.net/plist"
)

// IOS reaches iPhones through Apple's own device service, usbmuxd: the
// Apple Devices app or iTunes installs it on Windows (Apple Mobile Device
// Service, on 127.0.0.1:27015), and every Mac has it. Spark speaks the
// service's protocol itself, as the open source tools that reach iPhones do:
// through usbmuxd to the phone's lockdown service, which, with the pairing
// this computer made when the member tapped Trust on the phone, starts the
// phone's media file service (AFC).
//
// AFC shows the phone's media folder, where its pictures are kept in DCIM
// folders (100APPLE, 101APPLE…), the camera's and the screenshots together:
// screenshots are the PNG files, and screen recordings the MP4 ones (the
// camera's are HEIC, JPG and MOV), and only those are listed. Nothing is
// removed from here: the phone's gallery would not know, and a picture of the
// screen needs the phone's developer mode, so both are the phone's to do.
//
// Spark never pairs a phone itself: an iPhone that never trusted this
// computer is shown as "unauthorized" until the member plugs it in, opens the
// Apple Devices app (or iTunes, or a Mac's Finder) and taps Trust.
type IOS struct {
	// Dial reaches usbmuxd; when nil, it is where Apple's service listens.
	Dial func(ctx context.Context) (net.Conn, error)
	// PairDir is where Apple keeps pairings on Windows, read when usbmuxd
	// does not give one; empty for the usual place.
	PairDir string
}

var (
	appleFolder = regexp.MustCompile(`^\d{3}APPLE$`)
	appleFile   = regexp.MustCompile(`(?i)^/DCIM/\d{3}APPLE/[A-Za-z0-9_.\- ]{1,128}\.(png|mp4)$`)
	muxTag      atomic.Uint32
)

// lockdownPort is the phone's lockdown service.
const lockdownPort = 62078

func (d *IOS) dial(ctx context.Context) (net.Conn, error) {
	if d.Dial != nil {
		return d.Dial(ctx)
	}
	var dialer net.Dialer
	var c net.Conn
	var err error
	if runtime.GOOS == "windows" {
		c, err = dialer.DialContext(ctx, "tcp", "127.0.0.1:27015")
	} else {
		c, err = dialer.DialContext(ctx, "unix", "/var/run/usbmuxd")
	}
	if err != nil {
		return nil, ErrNoApple
	}
	return c, nil
}

// ---- usbmuxd ----

// muxSend writes one of usbmuxd's messages: a header (length, version 1,
// type 8 for a property list, tag), then the property list.
func muxSend(c net.Conn, msg map[string]any) error {
	msg["ClientVersionString"] = "spark"
	msg["ProgName"] = "spark"
	msg["kLibUSBMuxVersion"] = 3
	body, err := plist.Marshal(msg, plist.XMLFormat)
	if err != nil {
		return err
	}
	head := make([]byte, 16)
	binary.LittleEndian.PutUint32(head[0:], uint32(16+len(body)))
	binary.LittleEndian.PutUint32(head[4:], 1)
	binary.LittleEndian.PutUint32(head[8:], 8)
	binary.LittleEndian.PutUint32(head[12:], muxTag.Add(1))
	_, err = c.Write(append(head, body...))
	return err
}

// muxReceive reads one of usbmuxd's answers.
func muxReceive(c net.Conn) (map[string]any, error) {
	head := make([]byte, 16)
	if _, err := io.ReadFull(c, head); err != nil {
		return nil, err
	}
	size := binary.LittleEndian.Uint32(head)
	if size < 16 || size > 4<<20 {
		return nil, errors.New("Apple's device service answered something Spark cannot read")
	}
	body := make([]byte, size-16)
	if _, err := io.ReadFull(c, body); err != nil {
		return nil, err
	}
	var msg map[string]any
	if _, err := plist.Unmarshal(body, &msg); err != nil {
		return nil, err
	}
	return msg, nil
}

// muxCall sends a message on a connection of its own and reads the answer.
func (d *IOS) muxCall(ctx context.Context, msg map[string]any) (map[string]any, error) {
	c, err := d.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	if err := muxSend(c, msg); err != nil {
		return nil, err
	}
	return muxReceive(c)
}

// iphone is a phone usbmuxd sees.
type iphone struct {
	id   uint64 // usbmuxd's number for it
	udid string
}

// devicesSeen lists the phones plugged in by USB (one paired over Wi-Fi is
// seen twice, and is reached by the cable).
func (d *IOS) devicesSeen(ctx context.Context) ([]iphone, error) {
	answer, err := d.muxCall(ctx, map[string]any{"MessageType": "ListDevices"})
	if err != nil {
		if errors.Is(err, ErrNoApple) {
			return nil, err
		}
		return nil, fmt.Errorf("Apple's device service: %w", err)
	}
	list, _ := answer["DeviceList"].([]any)
	var out []iphone
	seen := map[string]bool{}
	for _, item := range list {
		entry, _ := item.(map[string]any)
		props, _ := entry["Properties"].(map[string]any)
		if props == nil {
			continue
		}
		udid, _ := props["SerialNumber"].(string)
		kind, _ := props["ConnectionType"].(string)
		id := number(props["DeviceID"])
		if !ValidSerial(udid) || kind != "USB" || seen[udid] {
			continue
		}
		seen[udid] = true
		out = append(out, iphone{id: id, udid: udid})
	}
	return out, nil
}

// number is a property list's integer, however it was read.
func number(v any) uint64 {
	switch n := v.(type) {
	case uint64:
		return n
	case int64:
		return uint64(n)
	case int:
		return uint64(n)
	case uint32:
		return uint64(n)
	case float64:
		return uint64(n)
	}
	return 0
}

// connect opens a connection to one of the phone's services: usbmuxd hands
// it over once it says yes.
func (d *IOS) connect(ctx context.Context, p iphone, port uint16) (net.Conn, error) {
	c, err := d.dial(ctx)
	if err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	// The port goes in network order, read as a little-endian number.
	swapped := port>>8 | port<<8
	if err := muxSend(c, map[string]any{"MessageType": "Connect", "DeviceID": p.id, "PortNumber": swapped}); err != nil {
		c.Close()
		return nil, err
	}
	answer, err := muxReceive(c)
	if err != nil {
		c.Close()
		return nil, err
	}
	if n := number(answer["Number"]); n != 0 {
		c.Close()
		if n == 2 {
			return nil, ErrNoPhone
		}
		return nil, fmt.Errorf("the iPhone refused the connection (%d): unlock it and try again", n)
	}
	_ = c.SetDeadline(time.Time{})
	return c, nil
}

// pairing is what this computer keeps of a phone that trusts it.
type pairing struct {
	HostID          string `plist:"HostID"`
	SystemBUID      string `plist:"SystemBUID"`
	HostCertificate []byte `plist:"HostCertificate"`
	HostPrivateKey  []byte `plist:"HostPrivateKey"`
}

// errNotTrusted is the answer for a phone that does not trust this computer.
var errNotTrusted = errors.New("the iPhone does not trust this computer yet: unlock it, open the Apple Devices app (or iTunes, or the Finder on a Mac) and tap Trust on the phone")

// errLocked is the answer of a phone that is locked.
var errLocked = errors.New("the iPhone is locked: unlock it and try again")

// pairingOf is the phone's pairing: from usbmuxd, or from Apple's folder on Windows.
func (d *IOS) pairingOf(ctx context.Context, udid string) (pairing, error) {
	var data []byte
	if answer, err := d.muxCall(ctx, map[string]any{"MessageType": "ReadPairRecord", "PairRecordID": udid}); err == nil {
		data, _ = answer["PairRecordData"].([]byte)
	}
	if len(data) == 0 {
		dir := d.PairDir
		if dir == "" && runtime.GOOS == "windows" {
			if pd := os.Getenv("ProgramData"); pd != "" {
				dir = filepath.Join(pd, "Apple", "Lockdown")
			}
		}
		if dir != "" {
			data, _ = os.ReadFile(filepath.Join(dir, udid+".plist"))
		}
	}
	var p pairing
	if len(data) == 0 {
		return p, errNotTrusted
	}
	if _, err := plist.Unmarshal(data, &p); err != nil || p.HostID == "" || len(p.HostCertificate) == 0 || len(p.HostPrivateKey) == 0 {
		return p, errNotTrusted
	}
	return p, nil
}

// ---- lockdown ----

// lockdown is a session with the phone's lockdown service: property lists,
// each after its length (four bytes, big-endian).
type lockdown struct {
	c net.Conn
}

func (l *lockdown) call(req map[string]any) (map[string]any, error) {
	req["Label"] = "spark"
	body, err := plist.Marshal(req, plist.XMLFormat)
	if err != nil {
		return nil, err
	}
	head := make([]byte, 4)
	binary.BigEndian.PutUint32(head, uint32(len(body)))
	if _, err := l.c.Write(append(head, body...)); err != nil {
		return nil, err
	}
	if _, err := io.ReadFull(l.c, head); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(head)
	if size > 4<<20 {
		return nil, errors.New("the iPhone answered something Spark cannot read")
	}
	body = make([]byte, size)
	if _, err := io.ReadFull(l.c, body); err != nil {
		return nil, err
	}
	var answer map[string]any
	if _, err := plist.Unmarshal(body, &answer); err != nil {
		return nil, err
	}
	if e, _ := answer["Error"].(string); e != "" {
		return nil, lockdownProblem(e)
	}
	return answer, nil
}

// lockdownProblem is the phone's refusal in the member's words.
func lockdownProblem(e string) error {
	switch e {
	case "PasswordProtected", "DeviceLocked":
		return errLocked
	case "InvalidHostID", "SessionInactive", "InvalidPairRecord", "PairingDialogResponsePending", "UserDeniedPairing":
		return errNotTrusted
	}
	return fmt.Errorf("the iPhone said %s", e)
}

// session opens a lockdown session with the phone and keeps it in TLS, as
// the pairing's certificate allows.
func (d *IOS) session(ctx context.Context, p iphone) (*lockdown, func(), error) {
	pair, err := d.pairingOf(ctx, p.udid)
	if err != nil {
		return nil, nil, err
	}
	c, err := d.connect(ctx, p, lockdownPort)
	if err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	done := func() { stop(); c.Close() }
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	l := &lockdown{c: c}
	if _, err := l.call(map[string]any{"Request": "QueryType"}); err != nil {
		done()
		return nil, nil, err
	}
	answer, err := l.call(map[string]any{"Request": "StartSession", "HostID": pair.HostID, "SystemBUID": pair.SystemBUID})
	if err != nil {
		done()
		return nil, nil, err
	}
	if on, _ := answer["EnableSessionSSL"].(bool); on {
		cert, err := tls.X509KeyPair(pair.HostCertificate, pair.HostPrivateKey)
		if err != nil {
			done()
			return nil, nil, errNotTrusted
		}
		secure := tls.Client(c, &tls.Config{
			Certificates: []tls.Certificate{cert},
			// The phone's certificate is the pairing's own, not one any
			// authority signs; the connection is the cable to the phone.
			InsecureSkipVerify: true, //nolint:gosec
			MinVersion:         tls.VersionTLS10,
		})
		if err := secure.HandshakeContext(ctx); err != nil {
			done()
			return nil, nil, errNotTrusted
		}
		l.c = secure
		done = func() { stop(); secure.Close() }
	}
	return l, done, nil
}

// value is one of the phone's values, or "".
func (l *lockdown) value(key string) string {
	answer, err := l.call(map[string]any{"Request": "GetValue", "Key": key})
	if err != nil {
		return ""
	}
	v, _ := answer["Value"].(string)
	return v
}

// startService starts one of the phone's services and says its port.
func (l *lockdown) startService(name string) (uint16, bool, error) {
	answer, err := l.call(map[string]any{"Request": "StartService", "Service": name})
	if err != nil {
		return 0, false, err
	}
	port := number(answer["Port"])
	if port == 0 || port > 65535 {
		return 0, false, errors.New("the iPhone did not start its file service: unlock it and try again")
	}
	ssl, _ := answer["EnableServiceSSL"].(bool)
	return uint16(port), ssl, nil
}

// ---- the bridge ----

// Phones lists the iPhones plugged in.
func (d *IOS) Phones(ctx context.Context) ([]Phone, error) {
	seen, err := d.devicesSeen(ctx)
	if err != nil {
		return nil, err
	}
	phones := []Phone{}
	for _, p := range seen {
		phone := Phone{Serial: p.udid, Model: "iPhone", State: "device", Platform: IPhone}
		l, done, err := d.session(ctx, p)
		if err != nil {
			switch {
			case errors.Is(err, errNotTrusted):
				phone.State = "unauthorized"
			case errors.Is(err, errLocked):
				phone.State = "locked"
			default:
				phone.State = "offline" // the cable, a timeout or another refusal: plugging it in again helps
			}
		} else {
			if name := l.value("DeviceName"); name != "" {
				phone.Model = name
			} else if kind := l.value("ProductType"); kind != "" {
				phone.Model = kind
			}
			done()
		}
		phones = append(phones, phone)
	}
	return phones, nil
}

// find is the phone with a serial (its UDID), plugged in now.
func (d *IOS) find(ctx context.Context, udid string) (iphone, error) {
	if !ValidSerial(udid) {
		return iphone{}, ErrNoPhone
	}
	seen, err := d.devicesSeen(ctx)
	if err != nil {
		return iphone{}, err
	}
	for _, p := range seen {
		if p.udid == udid {
			return p, nil
		}
	}
	return iphone{}, ErrNoPhone
}

// files opens the phone's media file service.
func (d *IOS) files(ctx context.Context, udid string) (*afc, func(), error) {
	p, err := d.find(ctx, udid)
	if err != nil {
		return nil, nil, err
	}
	l, done, err := d.session(ctx, p)
	if err != nil {
		return nil, nil, err
	}
	port, ssl, err := l.startService("com.apple.afc")
	done()
	if err != nil {
		return nil, nil, err
	}
	c, err := d.connect(ctx, p, port)
	if err != nil {
		return nil, nil, err
	}
	if ssl {
		pair, err := d.pairingOf(ctx, udid)
		if err != nil {
			c.Close()
			return nil, nil, err
		}
		cert, err := tls.X509KeyPair(pair.HostCertificate, pair.HostPrivateKey)
		if err != nil {
			c.Close()
			return nil, nil, errNotTrusted
		}
		secure := tls.Client(c, &tls.Config{Certificates: []tls.Certificate{cert}, InsecureSkipVerify: true, MinVersion: tls.VersionTLS10}) //nolint:gosec
		if err := secure.HandshakeContext(ctx); err != nil {
			c.Close()
			return nil, nil, errNotTrusted
		}
		c = secure
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	return &afc{c: c}, func() { stop(); c.Close() }, nil
}

// Media lists the phone's screenshots (PNG) and screen recordings (MP4), the newest first.
func (d *IOS) Media(ctx context.Context, serial string) ([]Media, error) {
	a, done, err := d.files(ctx, serial)
	if err != nil {
		return nil, err
	}
	defer done()
	folders, err := a.readDir("/DCIM")
	if errors.Is(err, ErrNotMedia) {
		return []Media{}, nil // a phone with no pictures has no DCIM
	}
	if err != nil {
		return nil, err
	}
	list := []Media{}
	for _, folder := range folders {
		if !appleFolder.MatchString(folder) {
			continue
		}
		names, err := a.readDir("/DCIM/" + folder)
		if errors.Is(err, ErrNotMedia) {
			continue // gone since /DCIM was listed
		}
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			file := "/DCIM/" + folder + "/" + name
			if !appleFile.MatchString(file) {
				continue
			}
			info, err := a.fileInfo(file)
			if errors.Is(err, ErrNotMedia) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if info.dir {
				continue
			}
			list = append(list, Media{Path: file, Name: name, Size: info.size, Modified: info.modified, Kind: KindOf(name)})
		}
	}
	newestFirst(list)
	return list, nil
}

// Copy writes the bytes of a screenshot or recording.
func (d *IOS) Copy(ctx context.Context, serial, file string, to io.Writer) error {
	if !appleFile.MatchString(file) || path.Clean(file) != file {
		return ErrNotMedia
	}
	a, done, err := d.files(ctx, serial)
	if err != nil {
		return err
	}
	defer done()
	return a.copyFile(file, to)
}

// Remove is the phone's to do: its gallery would not know of a file gone from here.
func (d *IOS) Remove(context.Context, string, []string) error { return ErrCannotRemove }

// Screenshot needs the phone's developer mode: the member takes one on the phone.
func (d *IOS) Screenshot(context.Context, string, io.Writer) error { return ErrCannotShoot }

// ---- AFC, the media file service ----

// afc speaks the phone's file service: a packet is a 40-byte header ("CFA6LPAA",
// the packet's length, the header's with its data, a number, the operation, all
// little-endian), the operation's data, then any payload.
type afc struct {
	c   net.Conn
	num uint64
}

const (
	afcMagic       = "CFA6LPAA"
	afcStatus      = 1
	afcData        = 2
	afcReadDir     = 3
	afcFileInfo    = 10
	afcFileOpen    = 13
	afcFileOpenRes = 14
	afcFileRead    = 15
	afcFileClose   = 20
	afcReadChunk   = 1 << 20
	afcMaxPacket   = 8 << 20
)

// do sends an operation and reads the answer: its operation and its data.
func (a *afc) do(op uint64, data []byte) (uint64, []byte, error) {
	a.num++
	head := make([]byte, 40, 40+len(data))
	copy(head, afcMagic)
	binary.LittleEndian.PutUint64(head[8:], uint64(40+len(data)))
	binary.LittleEndian.PutUint64(head[16:], uint64(40+len(data)))
	binary.LittleEndian.PutUint64(head[24:], a.num)
	binary.LittleEndian.PutUint64(head[32:], op)
	_ = a.c.SetDeadline(time.Now().Add(time.Minute))
	if _, err := a.c.Write(append(head, data...)); err != nil {
		return 0, nil, err
	}
	answer := make([]byte, 40)
	if _, err := io.ReadFull(a.c, answer); err != nil {
		return 0, nil, err
	}
	if string(answer[:8]) != afcMagic {
		return 0, nil, errors.New("the iPhone's file service answered something Spark cannot read")
	}
	size := binary.LittleEndian.Uint64(answer[8:])
	if size < 40 || size > afcMaxPacket {
		return 0, nil, errors.New("the iPhone's file service answered something Spark cannot read")
	}
	body := make([]byte, size-40)
	if _, err := io.ReadFull(a.c, body); err != nil {
		return 0, nil, err
	}
	got := binary.LittleEndian.Uint64(answer[32:])
	if got == afcStatus && len(body) >= 8 {
		if code := binary.LittleEndian.Uint64(body); code != 0 {
			return got, nil, afcProblem(code)
		}
	}
	return got, body, nil
}

// afcProblem is a status of the file service's in words.
func afcProblem(code uint64) error {
	switch code {
	case 8:
		return ErrNotMedia // no such file
	case 10:
		return errors.New("the iPhone did not allow reading that file")
	}
	return fmt.Errorf("the iPhone's file service failed (%d)", code)
}

// cString is s ending with a NUL, as the file service takes a path.
func cString(s string) []byte { return append([]byte(s), 0) }

// readDir lists a folder's names, "." and ".." left out.
func (a *afc) readDir(dir string) ([]string, error) {
	op, body, err := a.do(afcReadDir, cString(dir))
	if err != nil {
		return nil, err
	}
	if op != afcData {
		return nil, errors.New("the iPhone did not list the folder")
	}
	var names []string
	for _, n := range strings.Split(string(body), "\x00") {
		if n != "" && n != "." && n != ".." {
			names = append(names, n)
		}
	}
	return names, nil
}

type afcInfo struct {
	dir      bool
	size     int64
	modified time.Time
}

// fileInfo is what the file service says of a file: key, value, key, value…
func (a *afc) fileInfo(file string) (afcInfo, error) {
	op, body, err := a.do(afcFileInfo, cString(file))
	if err != nil {
		return afcInfo{}, err
	}
	if op != afcData {
		return afcInfo{}, ErrNotMedia
	}
	parts := strings.Split(string(body), "\x00")
	var info afcInfo
	for i := 0; i+1 < len(parts); i += 2 {
		switch parts[i] {
		case "st_size":
			fmt.Sscan(parts[i+1], &info.size)
		case "st_mtime":
			var ns int64
			if _, err := fmt.Sscan(parts[i+1], &ns); err == nil {
				info.modified = time.Unix(0, ns).UTC().Truncate(time.Second)
			}
		case "st_ifmt":
			info.dir = parts[i+1] == "S_IFDIR"
		}
	}
	return info, nil
}

// copyFile writes a file's bytes, read a piece at a time.
func (a *afc) copyFile(file string, to io.Writer) error {
	open := make([]byte, 8)
	binary.LittleEndian.PutUint64(open, 1) // read only
	op, body, err := a.do(afcFileOpen, append(open, cString(file)...))
	if err != nil {
		return err
	}
	if op != afcFileOpenRes || len(body) < 8 {
		return errors.New("the iPhone did not open the file")
	}
	handle := body[:8]
	defer func() { _, _, _ = a.do(afcFileClose, handle) }()
	read := make([]byte, 16)
	copy(read, handle)
	binary.LittleEndian.PutUint64(read[8:], afcReadChunk)
	for {
		op, body, err := a.do(afcFileRead, read)
		if err != nil {
			return err
		}
		if op != afcData || len(body) == 0 {
			return nil
		}
		if _, err := to.Write(body); err != nil {
			return err
		}
	}
}
