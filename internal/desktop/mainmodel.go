package desktop

import (
	"strings"

	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/store"
)

// MainModel names the model a main assistant works with when the member
// picked none for it: main.MainModel, which the pipeline sets, handed over by
// Main. It is a model's id as the model menu has it (provider/model), or
// several with commas between them, of which the first one the assistant's
// sandbox offers is taken: sandboxes of two generations then each find
// theirs. Empty, a main assistant works with the platform's default like
// any other.
//
// The name comes from the platform and is not worked out here. What
// OpenCode lists says a model's price, family and date, and none of them
// says which model is the larger one a platform means (the README's Its
// model has what the list of OpenCode 1.19.6 would have had Spark pick), and
// the list is a catalogue's: it does not say that the platform's account
// may use a model.
var MainModel = ""

// demoMainModel is the demo mode's: the larger of the two its stand-in
// OpenCode has of the default's kind.
const demoMainModel = "google-vertex/gemini-3.7-pro"

// ModelMenu is the models an assistant's sandbox offers. Default is the one
// a message goes to when none is picked: the platform's, or for the main
// assistant the one named for it (MainModel) when the sandbox offers it.
// Platform is the platform's own then, and empty otherwise.
type ModelMenu struct {
	Default  string           `json:"default"`
	Items    []opencode.Model `json:"items"`
	Platform string           `json:"platform,omitempty"`
}

// mainModels is the models named for a main assistant, the first wanted most.
func (a *App) mainModels() []string {
	named := MainModel
	if a.main.Settings().Demo {
		named = demoMainModel
	}
	var out []string
	for _, id := range strings.Split(named, ",") {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// mainModelOf is the first of the named models that the sandbox offers; ""
// when it offers none of them.
func mainModelOf(models opencode.Models, named []string) string {
	for _, id := range named {
		for _, m := range models.Items {
			if m.ID == id {
				return id
			}
		}
	}
	return ""
}

// modelMenu is an assistant's model menu: the sandbox's, with the main
// assistant's own default in place of the platform's.
func (a *App) modelMenu(agent string, models opencode.Models) ModelMenu {
	menu := ModelMenu{Default: models.Default, Items: models.Items}
	if !a.isMain(agent) {
		return menu
	}
	if id := mainModelOf(models, a.mainModels()); id != "" && id != models.Default {
		menu.Default, menu.Platform = id, models.Default
	}
	return menu
}

// modelFor is the model a message Spark sends an assistant goes to: the one
// picked for it, else for the main assistant the one named for it. "" leaves
// the choice to OpenCode: the platform's default.
func (a *App) modelFor(agent store.Agent) string {
	if agent.Model != "" || !agent.Main || len(a.mainModels()) == 0 {
		return agent.Model
	}
	h, err := a.hub(agent.Name)
	if err != nil {
		return ""
	}
	models, err := h.Models()
	if err != nil {
		return ""
	}
	return mainModelOf(models, a.mainModels())
}
