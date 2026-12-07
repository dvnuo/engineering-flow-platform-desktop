package bridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// ErrMainGone is what a call meets once the main window has closed.
var ErrMainGone = errors.New("the main window of Spark has closed")

// Client is a window's way to the main window's process.
type Client struct {
	spec Spec
	http *http.Client
}

// ParseSpec reads the Spec a window's process was started with (Env).
func ParseSpec(raw string) (Spec, error) {
	var spec Spec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil || spec.Bridge == "" || spec.ID == "" {
		return Spec{}, errors.New("a window started without what it shows")
	}
	return spec, nil
}

// NewClient is the way to the bridge spec names.
func NewClient(spec Spec) *Client {
	return &Client{spec: spec, http: &http.Client{}}
}

// Spec is what the window was started with.
func (c *Client) Spec() Spec { return c.spec }

func (c *Client) request(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.spec.Bridge+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.spec.Secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, ErrMainGone
	}
	return res, nil
}

// Shows tells the main window's process that this window went on to another
// conversation: the main window leaves that one to this window.
func (c *Client) Shows(ctx context.Context, target Target) error {
	body, _ := json.Marshal(map[string]any{"id": c.spec.ID, "target": target})
	res, err := c.request(ctx, http.MethodPost, "/shows", body)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return fmt.Errorf("the main window did not take the change: %s", res.Status)
	}
	return nil
}

// Call runs a method of the main window's App, with arguments in JSON, and
// gives its answer in JSON.
func (c *Client) Call(ctx context.Context, method string, args []json.RawMessage) (json.RawMessage, error) {
	if args == nil {
		args = []json.RawMessage{}
	}
	body, _ := json.Marshal(call{Method: method, Args: args})
	res, err := c.request(ctx, http.MethodPost, "/call", body)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		text, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return nil, fmt.Errorf("the main window refused %s: %s", method, strings.TrimSpace(string(text)))
	}
	var out answer
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("the main window's answer to %s could not be read: %w", method, err)
	}
	if out.Error != "" {
		return nil, errors.New(out.Error)
	}
	return out.Result, nil
}

// Listen hears what the main window's page is told and passes each event to
// emit, and calls show when the window is asked to come forward, until the
// main window ends, the stream breaks or ctx is done.
func (c *Client) Listen(ctx context.Context, emit func(name string, data []byte), show func()) {
	res, err := c.request(ctx, http.MethodGet, "/events?id="+c.spec.ID, nil)
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return
	}
	readEvents(res.Body, func(name string, data []byte) bool {
		switch name {
		case evQuit:
			return false
		case evShow:
			show()
		default:
			emit(name, data)
		}
		return true
	})
}

// readEvents reads server-sent events until the stream ends or handle says
// to stop.
func readEvents(r io.Reader, handle func(name string, data []byte) bool) {
	lines := bufio.NewReader(r)
	var name string
	var data []byte
	for {
		line, err := lines.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = append(data, strings.TrimPrefix(line, "data: ")...)
		case line == "" && name != "":
			if !handle(name, data) {
				return
			}
			name, data = "", nil
		}
		if err != nil {
			return
		}
	}
}
