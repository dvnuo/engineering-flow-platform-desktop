package hosttools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
)

// A member changes their connectors from the app through the Portal
// (docs/DESKTOP_CONTRACT.md of the Portal, section 13): the Portal lays a
// connector out as a form, which the page draws as it comes, and stores what
// the page sends back the way its own Connectors page does. The app does not
// look into the form; it only carries it.

// ConnectorSaved is the Portal's answer to a change: how it went, in its own
// words, and the connector's form as it is now.
type ConnectorSaved struct {
	Level     string          `json:"level"` // success, warning or error (stored, but not handed to the assistants on the Portal)
	Message   string          `json:"message"`
	Connector json.RawMessage `json:"connector"`
}

// ErrNoConnectorForms says the Portal does not let the app change this
// connector: it is older than the app, or the connector is not one it offers.
var ErrNoConnectorForms = errors.New("this EFP Portal does not let Spark change this connector; change it on the Portal's Connectors page")

func connectorPath(id string) string { return "/api/desktop/connectors/" + url.PathEscape(id) }

// ConnectorForm reads a connector's form with the member's values.
func (m *Manager) ConnectorForm(ctx context.Context, id string) (json.RawMessage, error) {
	var form json.RawMessage
	_, err := m.send(ctx, http.MethodGet, connectorPath(id), nil, &form)
	if errors.Is(err, ErrNoSupport) {
		return nil, ErrNoConnectorForms
	}
	return form, err
}

// SaveConnector stores a connector's form as the member's own settings, then
// reads the member's connectors again, so the tools on this computer get the
// change at once.
func (m *Manager) SaveConnector(ctx context.Context, id string, body any) (ConnectorSaved, error) {
	return m.changeConnector(ctx, http.MethodPut, connectorPath(id), body)
}

// SetConnectorMode makes a connector follow the member's group's Default
// connectors ("system") or the member's own ("custom").
func (m *Manager) SetConnectorMode(ctx context.Context, id, mode string) (ConnectorSaved, error) {
	return m.changeConnector(ctx, http.MethodPost, connectorPath(id)+"/mode", map[string]string{"mode": mode})
}

func (m *Manager) changeConnector(ctx context.Context, method, path string, body any) (ConnectorSaved, error) {
	var saved ConnectorSaved
	_, err := m.send(ctx, method, path, body, &saved)
	if errors.Is(err, ErrNoSupport) {
		return ConnectorSaved{}, ErrNoConnectorForms
	}
	// A change the Portal turns down (409: the connector follows the group's
	// defaults; 422: the form is not right) is told in the page's own words.
	var refused *Refusal
	if errors.As(err, &refused) && refused.Detail != "" && (refused.Code == http.StatusConflict || refused.Code == http.StatusUnprocessableEntity) {
		return ConnectorSaved{}, errors.New(refused.Detail)
	}
	if err != nil {
		return ConnectorSaved{}, err
	}
	// What went wrong in asking again shows in the tools' status, as after any refresh.
	_ = m.Refresh(ctx)
	return saved, nil
}
