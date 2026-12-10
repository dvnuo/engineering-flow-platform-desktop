package hosttools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/portalapi"
	"engineering-flow-platform-spark/internal/sysroots"
)

// The certificate authorities the tools trust (the Portal's
// DESKTOP_CONTRACT.md, section 3.4).
//
// The AWS CLI and the sign-in helpers aws-auth starts are Python programs that
// carry a list of their own and read no system store: on a network that
// re-signs HTTPS with the company's own authority they refuse AWS ("unable to
// get local issuer certificate") while a browser on the same computer works.
// So every tool gets AWS_CA_BUNDLE, a file Spark makes: the Portal's list (the
// public authorities, then the deployment's own), then the authorities this
// computer trusts that the list does not hold. Without the Portal's list there
// is no file and no variable: the variable replaces a program's own list, and
// one without the public authorities would refuse every address the network
// leaves as it is. A member who set AWS_CA_BUNDLE themself keeps theirs.

// Download is a file the Portal offers besides the tools.
type Download struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	URL    string `json:"url"`
}

const (
	bundleVar = "AWS_CA_BUNDLE"
	// A list of authorities is a few hundred kilobytes; one far larger is not one.
	certificatesMaxBytes = 8 << 20
	portalListPrefix     = "portal-"
	bundlePrefix         = "ca-bundle-"
)

// composeBundle is the file the tools get: the Portal's certificates as they
// came, then the computer's own that are not among them, each as a PEM block
// of its own. Nil when the Portal's list holds no certificate.
func composeBundle(portal []byte, computer [][]byte) []byte {
	seen := map[[32]byte]bool{}
	var out bytes.Buffer
	add := func(der []byte) {
		sum := sha256.Sum256(der)
		if len(der) == 0 || seen[sum] {
			return
		}
		seen[sum] = true
		_ = pem.Encode(&out, &pem.Block{Type: "CERTIFICATE", Bytes: der})
	}
	for rest := portal; ; {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type == "CERTIFICATE" {
			add(block.Bytes)
		}
	}
	if out.Len() == 0 {
		return nil
	}
	for _, der := range computer {
		add(der)
	}
	return out.Bytes()
}

func sumOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// latestBundle is the newest file an earlier run made, for the tools to use
// until the next refresh has made one anew.
func latestBundle(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	found, newest := "", time.Time{}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), bundlePrefix) || !strings.HasSuffix(e.Name(), ".pem") {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().After(newest) {
			found, newest = filepath.Join(dir, e.Name()), info.ModTime()
		}
	}
	return found
}

// startCertificatesLocked starts bringing the tools' file in line with a
// profile the Portal just gave. Only the newest of these runs does anything:
// one that an older profile started and that waited for its turn behind a
// newer one, or that a sign-out overtook, ends without a change.
func (m *Manager) startCertificatesLocked(s portalapi.Session, want *Download) {
	if m.certCtx == nil || m.certCtx.Err() != nil {
		return
	}
	m.certGen++
	ctx, gen := m.certCtx, m.certGen
	m.certRuns.Add(1)
	go func() {
		defer m.certRuns.Done()
		m.refreshCertificates(ctx, gen, s, want)
	}()
}

// stopCertificatesLocked is the sign-out's part: no file, and no run under
// way makes one.
func (m *Manager) stopCertificatesLocked() {
	m.certGen++
	m.bundle = ""
	_ = os.RemoveAll(m.dir("certs"))
}

// current says whether gen is still the newest run.
func (m *Manager) current(gen uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.certGen == gen
}

// refreshCertificates brings the tools' file in line with the Portal's
// answer and with what the computer trusts now. The runs go one at a time;
// what goes wrong leaves the file the tools had.
func (m *Manager) refreshCertificates(ctx context.Context, gen uint64, s portalapi.Session, want *Download) {
	m.certMu.Lock()
	defer m.certMu.Unlock()
	if !m.current(gen) {
		return
	}
	dir := m.dir("certs")
	if want == nil || !validSum(want.SHA256) || want.URL == "" || want.Size <= 0 || want.Size > certificatesMaxBytes {
		// A Portal with no list: the tools trust their own lists again.
		if m.setBundle(gen, "") {
			_ = os.RemoveAll(dir)
		}
		return
	}
	listFile := filepath.Join(dir, portalListPrefix+strings.ToLower(want.SHA256)+".pem")
	list, err := os.ReadFile(listFile)
	if err != nil || !strings.EqualFold(sumOf(list), want.SHA256) {
		if list, err = m.fetchCertificates(ctx, s, want); err != nil {
			return
		}
		if err := os.MkdirAll(dir, 0o700); err != nil || writeFile(listFile, list, 0o644) != nil {
			return
		}
	}
	bundle := composeBundle(list, sysroots.Roots(ctx))
	if bundle == nil {
		m.setBundle(gen, "")
		return
	}
	// A file of its own for each content: a tool that is reading the last one
	// keeps it whole, and it goes at a later refresh.
	file := filepath.Join(dir, bundlePrefix+sumOf(bundle)[:16]+".pem")
	if old, err := os.ReadFile(file); err != nil || !bytes.Equal(old, bundle) {
		if writeFile(file, bundle, 0o644) != nil {
			return
		}
	}
	m.mu.Lock()
	previous := m.bundle
	m.mu.Unlock()
	if !m.setBundle(gen, file) {
		if file != previous {
			_ = os.Remove(file)
		}
		return
	}
	// The file the tools had stays until the next change: a tool that is
	// still running reads it again for each connection it makes.
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if path := filepath.Join(dir, e.Name()); path != file && path != listFile && path != previous {
				_ = os.Remove(path)
			}
		}
	}
}

// fetchCertificates downloads the Portal's list and refuses one that is not
// what the profile said.
func (m *Manager) fetchCertificates(ctx context.Context, s portalapi.Session, want *Download) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := m.portalFor(s).Request(ctx, http.MethodGet, want.URL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := m.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the Portal answered %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, want.Size+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != want.Size || !strings.EqualFold(sumOf(data), want.SHA256) {
		return nil, fmt.Errorf("the certificate authorities do not match their checksum")
	}
	return data, nil
}

// setBundle hands the tools file from now on, unless a newer run or a
// sign-out came first; it says whether it did.
func (m *Manager) setBundle(gen uint64, file string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.certGen != gen {
		return false
	}
	m.bundle = file
	return true
}

// bundleEnvLocked is the variable that hands a tool the file, unless the
// member named a file of their own.
func (m *Manager) bundleEnvLocked() []string {
	if m.bundle == "" || os.Getenv(bundleVar) != "" {
		return nil
	}
	return []string{bundleVar + "=" + m.bundle}
}
