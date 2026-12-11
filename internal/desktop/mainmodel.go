package desktop

import (
	"strings"

	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/store"
)

// MainModel names the model a main assistant works with when the member
// picked none for it: what the build names (main.MainModel, which the
// pipeline sets), or DefaultMainModel when the build names nothing; Main
// hands it over. It is one model or several with commas between them, of
// which the first one the assistant's sandbox offers is taken: sandboxes of
// two generations then each find theirs. A model is named as the model menu
// has it (provider/model), or by the model alone (gpt-6.1-sol), which is
// that model from whichever provider the sandbox has it. Empty, a main
// assistant works with the platform's default like any other.
//
// The name comes from the platform and is not worked out here. What
// OpenCode lists says a model's price, family and date, and none of them
// says which model is the larger one a platform means (docs/MAIN-ASSISTANT.md,
// Its model, has what the list of OpenCode 1.19.6 would have had Spark pick), and
// the list is a catalogue's: it does not say that the platform's account
// may use a model.
var MainModel = ""

// DefaultMainModel is the model a build names when its pipeline names none:
// GPT-6.1 Sol, the larger model of the platform's default kind, without a
// provider, since the platform serves it through GitHub Copilot today
// (github-copilot/gpt-6.1-sol) and a sandbox that has it from another is
// served as well. A sandbox that does not offer it has the platform's
// default.
const DefaultMainModel = "gpt-6.1-sol"

// noMainModel is what a build names to have no model for a main assistant:
// the platform's default, as before there was one to name.
const noMainModel = "none"

// namedMainModel is what a build's own word for the main assistant's model
// (main.MainModel) comes to.
func namedMainModel(build string) string {
	switch build = strings.TrimSpace(build); {
	case build == "":
		return DefaultMainModel
	case strings.EqualFold(build, noMainModel):
		return ""
	}
	return build
}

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

// mainModelOf is the first of the named models that the sandbox offers, as
// the sandbox spells its id; "" when it offers none of them. A name with a
// provider is that one model. A name without is the model whichever
// provider has it: the provider of the platform's default first, so that a
// main assistant stays with the account the others use, then the others in
// the menu's order.
func mainModelOf(models opencode.Models, named []string) string {
	home, _, _ := strings.Cut(models.Default, "/")
	for _, name := range named {
		found := ""
		for _, m := range models.Items {
			provider, model, _ := strings.Cut(m.ID, "/")
			switch {
			case strings.Contains(name, "/"):
				if strings.EqualFold(m.ID, name) {
					return m.ID
				}
			case !strings.EqualFold(model, name):
			case provider == home:
				return m.ID
			case found == "":
				found = m.ID
			}
		}
		if found != "" {
			return found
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
