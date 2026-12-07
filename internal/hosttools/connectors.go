package hosttools

import (
	"context"

	"engineering-flow-platform-spark/internal/portalapi"
)

// SaveConnector stores a connector's form on the Portal as the member's own
// settings (portalapi.Client.SaveConnector), then reads the member's
// connectors again, so the tools on this computer get the change at once.
func (m *Manager) SaveConnector(ctx context.Context, id string, body any) (portalapi.ConnectorSaved, error) {
	saved, err := m.Portal().SaveConnector(ctx, id, body)
	return m.connectorChanged(ctx, saved, err)
}

// SetConnectorMode makes a connector follow the member's group's Default
// connectors ("system") or the member's own ("custom"), then reads the
// member's connectors again.
func (m *Manager) SetConnectorMode(ctx context.Context, id, mode string) (portalapi.ConnectorSaved, error) {
	saved, err := m.Portal().SetConnectorMode(ctx, id, mode)
	return m.connectorChanged(ctx, saved, err)
}

func (m *Manager) connectorChanged(ctx context.Context, saved portalapi.ConnectorSaved, err error) (portalapi.ConnectorSaved, error) {
	if err != nil {
		return portalapi.ConnectorSaved{}, err
	}
	// What went wrong in asking again shows in the tools' status, as after any refresh.
	_ = m.Refresh(ctx)
	return saved, nil
}
