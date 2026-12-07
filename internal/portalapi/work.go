package portalapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// What a signed-in member gets from the Portal besides connectors and tools:
// the instructions and skills of an assistant type, a look at their tasks,
// which the app opens in the browser (it starts nothing on the Portal), and
// where Spark's own use goes.

// Kit fetches the instructions and skills of an assistant type as a zip, laid
// out as the Portal hands them out. known is the mark (ETag) of the copy from
// last time, "" for none: when the Portal says that copy is still the latest,
// fresh is false and save is not called. Otherwise save is given the zip as it
// arrives, and etag is the new copy's mark. Ended is not told of a 401 or 426:
// the next look at the Portal notes it.
func (c Client) Kit(ctx context.Context, id, known string, save func(zip io.Reader) error) (etag string, fresh bool, err error) {
	if c.Token == "" {
		return "", false, errors.New("Spark is not signed in to the EFP Portal, which is where an assistant type's instructions and skills come from")
	}
	ask, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := c.Request(ask, http.MethodGet, "/api/desktop/kits/"+url.PathEscape(id), nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Accept", "application/zip, application/json")
	if known != "" {
		req.Header.Set("If-None-Match", known)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return "", false, fmt.Errorf("the EFP Portal cannot be reached: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotModified:
		return known, false, nil
	case http.StatusOK:
	case http.StatusUnauthorized:
		return "", false, ErrSignedOut
	case http.StatusUpgradeRequired:
		return "", false, ErrTooOld
	case http.StatusNotFound:
		return "", false, errors.New("the EFP Portal no longer offers this assistant type")
	default:
		return "", false, problem(resp)
	}
	if err := save(resp.Body); err != nil {
		return "", false, err
	}
	return strings.TrimSpace(resp.Header.Get("ETag")), true, nil
}

// PortalTask is one of the member's tasks on the Portal.
type PortalTask struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Assistant string `json:"assistant"`
	Created   string `json:"created"` // UTC, as the Portal writes a time
	Updated   string `json:"updated"`
	Page      string `json:"page"`
}

// PortalTasks is the member's own tasks, newest first.
type PortalTasks struct {
	Page  string       `json:"page"`
	Tasks []PortalTask `json:"tasks"`
}

// Tasks asks the Portal for the member's tasks.
func (c Client) Tasks(ctx context.Context) (PortalTasks, error) {
	list := PortalTasks{Tasks: []PortalTask{}}
	if err := c.read(ctx, "/api/desktop/tasks", &list); err != nil {
		return PortalTasks{Tasks: []PortalTask{}}, err
	}
	if list.Tasks == nil {
		list.Tasks = []PortalTask{}
	}
	list.Page = onPortal(c.Portal, list.Page)
	for i := range list.Tasks {
		list.Tasks[i].Page = onPortal(c.Portal, list.Tasks[i].Page)
	}
	return list, nil
}

// PostUsage sends the Portal a report of what Spark used (the Portal's
// DESKTOP_CONTRACT.md, section 14): with the sign-in when the Client has
// one, else for the installation alone. Only a call with the sign-in tells
// Ended of a 401 or 426.
func (c Client) PostUsage(ctx context.Context, report any) error {
	if c.Portal == "" {
		return errors.New("no EFP Portal address is set")
	}
	data, err := json.Marshal(report)
	if err != nil {
		return err
	}
	ask, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := c.Request(ask, http.MethodPost, "/api/desktop/usage", bytes.NewReader(data))
	if err != nil {
		return err
	}
	err = c.do(req, nil)
	if c.Token != "" {
		c.note(ctx, err)
	}
	return err
}
