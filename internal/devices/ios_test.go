package devices

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"howett.net/plist"
)

// fakeApple stands in for Apple's device service and an iPhone behind it,
// "00008030-AAAA", whose media folder holds files.
type fakeApple struct {
	t       *testing.T
	pairing []byte // the pairing record usbmuxd gives, binary; nil for a phone that never trusted
	host    tls.Certificate
	phone   tls.Certificate
	files   map[string][]byte
	opened  []string
}

const fakeUDID = "00008030-AAAA"

func selfSigned(t *testing.T, name string) (tls.Certificate, []byte, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return cert, certPEM, keyPEM
}

func newFakeApple(t *testing.T, trusted bool) *fakeApple {
	f := &fakeApple{t: t, files: map[string][]byte{
		"/DCIM/100APPLE/IMG_0001.PNG":  bytes.Repeat([]byte("s"), 3000000), // three reads of a megabyte
		"/DCIM/100APPLE/IMG_0002.HEIC": []byte("camera"),
		"/DCIM/100APPLE/IMG_0003.MP4":  []byte("recording"),
		"/DCIM/100APPLE/IMG_0004.MOV":  []byte("camera video"),
		"/DCIM/101APPLE/IMG_0100.png":  []byte("later"),
	}}
	var certPEM, keyPEM []byte
	f.host, certPEM, keyPEM = selfSigned(t, "host")
	f.phone, _, _ = selfSigned(t, "phone")
	if trusted {
		record, err := plist.Marshal(map[string]any{"HostID": "HOST-1", "SystemBUID": "BUID-1", "HostCertificate": certPEM, "HostPrivateKey": keyPEM}, plist.BinaryFormat)
		if err != nil {
			t.Fatal(err)
		}
		f.pairing = record
	}
	return f
}

func (f *fakeApple) dial(context.Context) (net.Conn, error) {
	client, server := net.Pipe()
	go f.serveMux(server)
	return client, nil
}

func (f *fakeApple) muxAnswer(c net.Conn, msg map[string]any) {
	body, _ := plist.Marshal(msg, plist.XMLFormat)
	head := make([]byte, 16)
	binary.LittleEndian.PutUint32(head, uint32(16+len(body)))
	binary.LittleEndian.PutUint32(head[4:], 1)
	binary.LittleEndian.PutUint32(head[8:], 8)
	_, _ = c.Write(append(head, body...))
}

func (f *fakeApple) serveMux(c net.Conn) {
	defer c.Close()
	msg, err := muxReceive(c)
	if err != nil {
		return
	}
	switch msg["MessageType"] {
	case "ListDevices":
		f.muxAnswer(c, map[string]any{"DeviceList": []any{
			map[string]any{"DeviceID": 7, "MessageType": "Attached", "Properties": map[string]any{"ConnectionType": "USB", "DeviceID": 7, "SerialNumber": fakeUDID}},
			map[string]any{"DeviceID": 8, "MessageType": "Attached", "Properties": map[string]any{"ConnectionType": "Network", "DeviceID": 8, "SerialNumber": fakeUDID}},
		}})
	case "ReadPairRecord":
		if f.pairing == nil || msg["PairRecordID"] != fakeUDID {
			f.muxAnswer(c, map[string]any{"MessageType": "Result", "Number": 2})
			return
		}
		f.muxAnswer(c, map[string]any{"PairRecordData": f.pairing})
	case "Connect":
		port := uint16(number(msg["PortNumber"]))
		port = port>>8 | port<<8
		if number(msg["DeviceID"]) != 7 {
			f.muxAnswer(c, map[string]any{"MessageType": "Result", "Number": 2})
			return
		}
		f.muxAnswer(c, map[string]any{"MessageType": "Result", "Number": 0})
		switch port {
		case lockdownPort:
			f.serveLockdown(c)
		case 50000:
			f.serveAFC(c)
		}
	}
}

func (f *fakeApple) serveLockdown(c net.Conn) {
	var conn net.Conn = c
	for {
		head := make([]byte, 4)
		if _, err := io.ReadFull(conn, head); err != nil {
			return
		}
		body := make([]byte, binary.BigEndian.Uint32(head))
		if _, err := io.ReadFull(conn, body); err != nil {
			return
		}
		var req map[string]any
		if _, err := plist.Unmarshal(body, &req); err != nil {
			f.t.Errorf("lockdown request: %v", err)
			return
		}
		answer := map[string]any{"Request": req["Request"]}
		secure := false
		switch req["Request"] {
		case "QueryType":
			answer["Type"] = "com.apple.mobile.lockdown"
		case "StartSession":
			if req["HostID"] != "HOST-1" || req["SystemBUID"] != "BUID-1" {
				answer["Error"] = "InvalidHostID"
			} else {
				answer["SessionID"] = "S1"
				answer["EnableSessionSSL"] = true
				secure = true
			}
		case "GetValue":
			if req["Key"] == "DeviceName" {
				answer["Value"] = "Chan's iPhone"
			}
		case "StartService":
			if req["Service"] != "com.apple.afc" {
				answer["Error"] = "InvalidService"
			} else {
				answer["Port"] = 50000
				answer["EnableServiceSSL"] = false
			}
		}
		out, _ := plist.Marshal(answer, plist.XMLFormat)
		binary.BigEndian.PutUint32(head, uint32(len(out)))
		if _, err := conn.Write(append(head, out...)); err != nil {
			return
		}
		if secure {
			s := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{f.phone}, ClientAuth: tls.RequireAnyClientCert})
			if err := s.Handshake(); err != nil {
				f.t.Errorf("TLS: %v", err)
				return
			}
			if certs := s.ConnectionState().PeerCertificates; len(certs) == 0 || certs[0].Subject.CommonName != "host" {
				f.t.Errorf("the computer did not show the pairing's certificate")
			}
			conn = s
		}
	}
}

func (f *fakeApple) serveAFC(c net.Conn) {
	handles := map[uint64]*bytes.Reader{}
	for {
		head := make([]byte, 40)
		if _, err := io.ReadFull(c, head); err != nil {
			return
		}
		if string(head[:8]) != afcMagic {
			f.t.Errorf("AFC magic %q", head[:8])
			return
		}
		data := make([]byte, binary.LittleEndian.Uint64(head[8:])-40)
		if _, err := io.ReadFull(c, data); err != nil {
			return
		}
		op := binary.LittleEndian.Uint64(head[32:])
		reply := func(op uint64, body []byte) {
			out := make([]byte, 40)
			copy(out, afcMagic)
			binary.LittleEndian.PutUint64(out[8:], uint64(40+len(body)))
			binary.LittleEndian.PutUint64(out[16:], 40)
			binary.LittleEndian.PutUint64(out[32:], op)
			_, _ = c.Write(append(out, body...))
		}
		status := func(code uint64) {
			b := make([]byte, 8)
			binary.LittleEndian.PutUint64(b, code)
			reply(afcStatus, b)
		}
		path := strings.TrimSuffix(string(data), "\x00")
		switch op {
		case afcReadDir:
			var names []string
			seen := map[string]bool{}
			for file := range f.files {
				dir, name := file[:strings.LastIndex(file, "/")], ""
				if dir == path {
					name = file[len(dir)+1:]
				} else if strings.HasPrefix(dir, path+"/") {
					name = strings.Split(dir[len(path)+1:], "/")[0]
				}
				if name != "" && !seen[name] {
					seen[name] = true
					names = append(names, name)
				}
			}
			if len(names) == 0 {
				status(8)
				continue
			}
			reply(afcData, []byte(".\x00..\x00"+strings.Join(names, "\x00")+"\x00"))
		case afcFileInfo:
			body, ok := f.files[path]
			if !ok {
				status(8)
				continue
			}
			// Taken a second apart, in the order of their numbers.
			number := 0
			for _, r := range path[strings.LastIndex(path, "_")+1:] {
				if r >= '0' && r <= '9' {
					number = number*10 + int(r-'0')
				}
			}
			reply(afcData, []byte("st_size\x00"+itoa(len(body))+"\x00st_mtime\x00"+itoa(1765160000000000000+number*1000000000+123)+"\x00st_ifmt\x00S_IFREG\x00"))
		case afcFileOpen:
			file := strings.TrimSuffix(string(data[8:]), "\x00")
			body, ok := f.files[file]
			if !ok || binary.LittleEndian.Uint64(data) != 1 {
				status(8)
				continue
			}
			f.opened = append(f.opened, file)
			h := uint64(len(handles) + 5)
			handles[h] = bytes.NewReader(body)
			b := make([]byte, 8)
			binary.LittleEndian.PutUint64(b, h)
			reply(afcFileOpenRes, b)
		case afcFileRead:
			r := handles[binary.LittleEndian.Uint64(data)]
			piece := make([]byte, binary.LittleEndian.Uint64(data[8:]))
			n, _ := r.Read(piece)
			reply(afcData, piece[:n])
		case afcFileClose:
			delete(handles, binary.LittleEndian.Uint64(data))
			status(0)
		default:
			status(1)
		}
	}
}

func itoa(n int) string { return big.NewInt(int64(n)).String() }

func TestIPhone(t *testing.T) {
	f := newFakeApple(t, true)
	d := &IOS{Dial: f.dial, PairDir: t.TempDir()}
	ctx := context.Background()
	phones, err := d.Phones(ctx)
	want := Phone{Serial: fakeUDID, Model: "Chan's iPhone", State: "device", Platform: IPhone}
	if err != nil || len(phones) != 1 || phones[0] != want {
		t.Fatalf("%+v %v", phones, err)
	}
	list, err := d.Media(ctx, fakeUDID)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range list {
		names = append(names, m.Name+"/"+m.Kind)
	}
	// Screenshots and screen recordings only, the newest first; the camera's left out.
	if strings.Join(names, " ") != "IMG_0100.png/picture IMG_0003.MP4/video IMG_0001.PNG/picture" {
		t.Fatalf("listed %v", names)
	}
	if list[2].Size != 3000000 || !list[2].Modified.Equal(time.Unix(1765160001, 0)) {
		t.Errorf("%+v", list[2])
	}
	var buf bytes.Buffer
	if err := d.Copy(ctx, fakeUDID, "/DCIM/100APPLE/IMG_0001.PNG", &buf); err != nil || buf.Len() != 3000000 {
		t.Fatalf("copy: %d bytes %v", buf.Len(), err)
	}
	for _, file := range []string{"/DCIM/100APPLE/IMG_0002.HEIC", "/DCIM/100APPLE/../100APPLE/IMG_0001.PNG", "/Downloads/a.png"} {
		if err := d.Copy(ctx, fakeUDID, file, &buf); !errors.Is(err, ErrNotMedia) {
			t.Errorf("%s copied: %v", file, err)
		}
	}
	if err := d.Remove(ctx, fakeUDID, []string{"/DCIM/100APPLE/IMG_0001.PNG"}); !errors.Is(err, ErrCannotRemove) {
		t.Errorf("remove: %v", err)
	}
	if err := d.Screenshot(ctx, fakeUDID, &buf); !errors.Is(err, ErrCannotShoot) {
		t.Errorf("screenshot: %v", err)
	}
	if _, err := d.Media(ctx, "00008030-BBBB"); !errors.Is(err, ErrNoPhone) {
		t.Errorf("another phone: %v", err)
	}
}

func TestAnIPhoneThatNeverTrusted(t *testing.T) {
	f := newFakeApple(t, false)
	d := &IOS{Dial: f.dial, PairDir: t.TempDir()}
	phones, err := d.Phones(context.Background())
	if err != nil || len(phones) != 1 || phones[0].State != "unauthorized" || phones[0].Model != "iPhone" {
		t.Fatalf("%+v %v", phones, err)
	}
	if _, err := d.Media(context.Background(), fakeUDID); !errors.Is(err, errNotTrusted) {
		t.Fatalf("media: %v", err)
	}
}

func TestNoAppleService(t *testing.T) {
	d := &IOS{Dial: func(context.Context) (net.Conn, error) { return nil, ErrNoApple }}
	if _, err := d.Phones(context.Background()); !errors.Is(err, ErrNoApple) {
		t.Fatal(err)
	}
}
