package portalapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Spark apps are pages that run inside Spark, on the member's own computer.
// The Portal keeps each one's files as a zip, its bundle, and lists the ones
// the member may open now (docs/DESKTOP_CONTRACT.md, section 11 of the
// Portal). This is the Portal's side of them: the list, a bundle, an icon.
// The one way an app reaches past its own pages to the member's tools is
// hosttools' Manager.RunConnector.

// SparkApp is one Spark app the member may open now.
type SparkApp struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Owner       string   `json:"owner"`
	Mine        bool     `json:"mine"`
	Version     string   `json:"version"` // the start of the commit it runs
	Entry       string   `json:"entry"`   // the page it opens with, inside the bundle
	Permissions []string `json:"permissions"`
	Bundle      struct {
		Size   int64  `json:"size"`
		SHA256 string `json:"sha256"`
		URL    string `json:"url"`
	} `json:"bundle"`
	Icon string `json:"icon"` // an address on the Portal; "" for none
	Page string `json:"page"` // its page on the Portal
}

// SparkApps is the Portal's list.
type SparkApps struct {
	Enabled bool       `json:"enabled"` // false: this Portal has no apps
	Page    string     `json:"page"`    // the Portal's own list
	Apps    []SparkApp `json:"apps"`
}

// The most one app's files may be: what the Portal itself allows a bundle.
const (
	MaxBundleBytes = 24 << 20 // the zip; its files are at most 20 MB together
	MaxBundleFiles = 1000
	maxIconBytes   = 256 << 10
)

var (
	appID     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	hexSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Apps asks the Portal for the Spark apps the member may open now. An app
// the list leaves out is one Spark must no longer open.
func (c Client) Apps(ctx context.Context) (SparkApps, error) {
	list := SparkApps{Apps: []SparkApp{}}
	if err := c.read(ctx, "/api/desktop/apps", &list); err != nil {
		return SparkApps{Apps: []SparkApp{}}, err
	}
	kept := []SparkApp{}
	for _, app := range list.Apps {
		// Only what can be checked and kept: an id that is a folder name, a bundle with its digest.
		if !appID.MatchString(app.ID) || !hexSHA256.MatchString(app.Bundle.SHA256) || app.Bundle.Size <= 0 || app.Bundle.Size > MaxBundleBytes {
			continue
		}
		if app.Permissions == nil {
			app.Permissions = []string{}
		}
		app.Page = onPortal(c.Portal, app.Page)
		kept = append(kept, app)
	}
	list.Apps = kept
	list.Page = onPortal(c.Portal, list.Page)
	return list, nil
}

// fetch reads one address of the Portal that answers with a file, at most
// limit bytes of it. Ended is not told of a 401 or 426: the next look at the
// Portal notes it.
func (c Client) fetch(ctx context.Context, address string, limit int64) ([]byte, string, error) {
	if c.Token == "" {
		return nil, "", errors.New("Spark is not signed in to the EFP Portal, which is where apps come from")
	}
	if !strings.HasPrefix(address, "/api/desktop/apps/") {
		return nil, "", errors.New("that is not an address of an app on the EFP Portal")
	}
	ask, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := c.Request(ask, http.MethodGet, address, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("the EFP Portal cannot be reached: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return nil, "", ErrSignedOut
	case http.StatusUpgradeRequired:
		return nil, "", ErrTooOld
	case http.StatusNotFound:
		return nil, "", ErrAppGone
	default:
		return nil, "", problem(resp)
	}
	// One byte more than allowed is read, so that a larger answer is noticed.
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", fmt.Errorf("the download from the EFP Portal broke off: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, "", errors.New("the EFP Portal's download is larger than it said")
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// ErrAppGone is the Portal saying the member may no longer open the app.
var ErrAppGone = errors.New("this app is no longer available to you on the EFP Portal")

// AppBundle downloads the app's bundle and checks it against the list: its
// size and SHA-256 must be the ones the list named.
func (c Client) AppBundle(ctx context.Context, app SparkApp) ([]byte, error) {
	if !appID.MatchString(app.ID) || !hexSHA256.MatchString(app.Bundle.SHA256) {
		return nil, errors.New("that is not an app of the EFP Portal's list")
	}
	data, _, err := c.fetch(ctx, "/api/desktop/apps/"+url.PathEscape(app.ID)+"/bundle", app.Bundle.Size)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != app.Bundle.Size || hex.EncodeToString(sum[:]) != app.Bundle.SHA256 {
		return nil, errors.New("the app's files from the EFP Portal are not the ones it listed; nothing of them was opened")
	}
	return data, nil
}

// AppIcon downloads the app's icon: a PNG, JPEG, GIF or WebP image, never markup.
func (c Client) AppIcon(ctx context.Context, app SparkApp) ([]byte, string, error) {
	if !appID.MatchString(app.ID) || app.Icon == "" {
		return nil, "", errors.New("this app has no icon")
	}
	data, _, err := c.fetch(ctx, "/api/desktop/apps/"+url.PathEscape(app.ID)+"/icon", maxIconBytes)
	if err != nil {
		return nil, "", err
	}
	kind := http.DetectContentType(data)
	switch kind {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return data, kind, nil
	}
	return nil, "", errors.New("the app's icon is not a picture Spark shows")
}
