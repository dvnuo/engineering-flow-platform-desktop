package store

import (
	"errors"
	"strings"
	"testing"
)

// An agent is added only when the check allows it, which sees every agent as
// stored and may change the one to be added.
func TestAnAgentIsPutOnlyWhenTheCheckAllowsIt(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PutAgent(Agent{Name: "ops", Title: "Billing"}); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	if _, err := st.PutAgentChecked(Agent{Name: "billing"}, func(agent *Agent, all []Agent) error {
		for _, other := range all {
			if strings.EqualFold(other.Title, agent.Name) {
				return refused
			}
		}
		return nil
	}); err != refused {
		t.Fatalf("the check's refusal: %v", err)
	}
	if _, ok := st.Agent("billing"); ok {
		t.Fatal("a refused agent was added")
	}
	got, err := st.PutAgentChecked(Agent{Name: "docs", Title: "Billing"}, func(agent *Agent, all []Agent) error {
		if len(all) != 1 || all[0].Name != "ops" {
			t.Errorf("the check saw %+v", all)
		}
		agent.Title = ""
		return nil
	})
	if err != nil || got.Name != "docs" || got.Title != "" {
		t.Fatalf("added as %+v, %v", got, err)
	}
	if kept, _ := st.Agent("docs"); kept.Title != "" {
		t.Fatalf("kept as %+v", kept)
	}
}

// The copies of an agent named as Windows names a device (CON, NUL, COM1, in
// any case) are kept: on Windows no file or folder can be called so.
func TestTheCacheOfAnAgentNamedAsADeviceIsKept(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"COM1", "con", "Aux", "nul", "prn", "lpt9", "ok"} {
		st.SaveCache(agent, "sessions", []string{"kept"})
		var back []string
		st.LoadCache(agent, "sessions", &back)
		if len(back) != 1 || back[0] != "kept" {
			t.Errorf("the copy of %q read back as %q", agent, back)
		}
	}
	// Nor does it take the folder of an agent with another name.
	if cachePath("con", "x") == cachePath("con_", "x") || cachePath("con", "x") == cachePath("con-", "x") {
		t.Fatal("two agents share a folder of the cache")
	}
	for name, want := range map[string]bool{
		"CON": true, "con": true, "nul": true, "Com0": true, "COM9": true, "lpt1": true,
		"com10": false, "con-2": false, "console": false, "lpt": false, "comx": false, "": false,
	} {
		if got := DeviceName(name); got != want {
			t.Errorf("DeviceName(%q) = %v", name, got)
		}
	}
}
