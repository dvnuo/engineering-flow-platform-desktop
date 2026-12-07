package apppublish

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ManifestFile is the manifest's path in an app's folder.
const ManifestFile = "efp-app.json"

// WithOwner returns files with owner, the member's Portal username, among the
// "owners" of the app's manifest: the Portal registers an app from Spark only
// for a member its manifest names, since the account that reads app
// repositories reads every member's. A manifest that names the member already
// is sent as it is; any other is written again with the name added, as
// two-space JSON with its keys sorted. The folder itself is left alone.
func WithOwner(files []File, owner string) ([]File, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return nil, errors.New("the EFP Portal did not say your username, which the app's efp-app.json has to list under owners")
	}
	out := append([]File(nil), files...)
	for i, f := range out {
		if f.Path != ManifestFile {
			continue
		}
		var manifest map[string]json.RawMessage
		if err := json.Unmarshal(f.Data, &manifest); err != nil {
			return nil, fmt.Errorf("%s is not a JSON object: %w", ManifestFile, err)
		}
		var owners []string
		if raw, ok := manifest["owners"]; ok && string(raw) != "null" {
			if err := json.Unmarshal(raw, &owners); err != nil {
				return nil, fmt.Errorf(`"owners" in %s is not a list of usernames`, ManifestFile)
			}
		}
		for _, name := range owners {
			if strings.EqualFold(strings.TrimSpace(name), owner) {
				return out, nil
			}
		}
		owners = append(owners, owner)
		raw, err := json.Marshal(owners)
		if err != nil {
			return nil, err
		}
		manifest["owners"] = raw
		data, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			return nil, err
		}
		out[i] = File{Path: f.Path, Data: append(data, '\n')}
		return out, nil
	}
	return nil, fmt.Errorf("the app has no %s", ManifestFile)
}
