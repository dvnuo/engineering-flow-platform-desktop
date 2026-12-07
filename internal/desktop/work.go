package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/portalapi"
	"engineering-flow-platform-spark/internal/store"
)

// What an agent is given to work with beyond the sandbox's own: its
// instructions and skills, from a folder on this computer (for anyone) or
// from an assistant type of the EFP Portal (for a member who signed in). And
// the two lists a signed-in member sees of the Portal: apps and tasks.

// AgentKitView is where an agent's instructions and skills come from, and
// what it has of them now.
type AgentKitView struct {
	Choice store.KitChoice `json:"choice"`
	Status chat.KitStatus  `json:"status"`
}

// checkKit tidies a choice and refuses one that cannot work. saved is the
// agent's choice so far: choosing it again is always allowed, so that an
// assistant type can be fetched anew while the Portal's list is not at hand.
func (a *App) checkKit(choice, saved store.KitChoice) (store.KitChoice, error) {
	switch choice.Kind {
	case store.KitNone:
		return store.KitChoice{}, nil
	case store.KitFolder:
		folder := filepath.Clean(strings.TrimSpace(choice.Folder))
		if info, err := os.Stat(folder); err != nil || !info.IsDir() || !filepath.IsAbs(folder) {
			return store.KitChoice{}, fmt.Errorf("%s is not a folder", strings.TrimSpace(choice.Folder))
		}
		return store.KitChoice{Kind: store.KitFolder, Folder: folder}, nil
	case store.KitType:
		id := strings.TrimSpace(choice.TypeID)
		if found, ok := a.toolbox().AssistantType(id); ok {
			return store.KitChoice{Kind: store.KitType, TypeID: found.ID, TypeName: found.Name}, nil
		}
		if saved.Kind == store.KitType && saved.TypeID == id && id != "" {
			return saved, nil
		}
		return store.KitChoice{}, errors.New("the EFP Portal does not offer that assistant type. Sign in to the Portal to see the ones it has")
	}
	return store.KitChoice{}, fmt.Errorf("unknown source %q", choice.Kind)
}

// kitSource is how an agent's hub finds its instructions and skills. The
// choice is read each time, so a change holds from the next start on.
func (a *App) kitSource(name string) chat.KitSource {
	return func(ctx context.Context) (string, error) {
		agent, ok := a.data().Agent(name)
		if !ok {
			return "", nil
		}
		switch agent.Kit.Kind {
		case store.KitFolder:
			if info, err := os.Stat(agent.Kit.Folder); err != nil || !info.IsDir() {
				return "", fmt.Errorf("the folder %s is no longer there", agent.Kit.Folder)
			}
			return agent.Kit.Folder, nil
		case store.KitType:
			return a.toolbox().KitFolder(ctx, agent.Kit.TypeID)
		}
		return "", nil
	}
}

func (a *App) kitView(agent store.Agent) AgentKitView {
	h, err := a.hub(agent.Name)
	if err != nil { // no lor: the kit cannot be looked at through a hub
		return AgentKitView{Choice: agent.Kit, Status: chat.EmptyKit(agent.Name, err.Error())}
	}
	return AgentKitView{Choice: agent.Kit, Status: h.KitStatus()}
}

// AgentKit says where an agent's instructions and skills come from and what
// it has of them.
func (a *App) AgentKit(name string) (AgentKitView, error) {
	agent, ok := a.data().Agent(name)
	if !ok {
		return AgentKitView{}, fmt.Errorf("no assistant named %q", name)
	}
	return a.kitView(agent), nil
}

// CheckAgentKit says whether a source of instructions and skills can be used,
// before an agent is made with it: an empty answer means it can.
func (a *App) CheckAgentKit(choice store.KitChoice) string {
	if _, err := a.checkKit(choice, store.KitChoice{}); err != nil {
		return err.Error()
	}
	return ""
}

// SetAgentKit changes where an agent's instructions and skills come from and
// brings them in: at once for an agent that is not connected, and by
// connecting anew for one that is, which starts its server again. An agent in
// the middle of a turn finishes it with what it has, and the change waits.
// Choosing the same source again fetches it anew.
func (a *App) SetAgentKit(name string, choice store.KitChoice) (AgentKitView, error) {
	st := a.data()
	agent, ok := st.Agent(name)
	if !ok {
		return AgentKitView{}, fmt.Errorf("no assistant named %q", name)
	}
	choice, err := a.checkKit(choice, agent.Kit)
	if err != nil {
		return a.kitView(agent), err
	}
	// Only the kit is written, so a model or level picked meanwhile stays.
	stored, ok, err := st.UpdateAgent(name, func(agent *store.Agent) { agent.Kit = choice })
	if !ok && err == nil {
		err = fmt.Errorf("no assistant named %q", name)
	}
	if err != nil {
		agent.Kit = choice
		return a.kitView(agent), err
	}
	agent = stored
	h, err := a.hub(name)
	if err != nil {
		return a.kitView(agent), nil // saved; it is brought in when the agent can be started
	}
	return AgentKitView{Choice: choice, Status: h.ApplyKit()}, nil
}

// PortalTasks lists the member's own tasks on the Portal.
func (a *App) PortalTasks() (portalapi.PortalTasks, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return a.toolbox().Portal().Tasks(ctx)
}

// StarterSources is the lists a starter card's field may pick from: those the
// Portal offers Spark, none while Spark is not signed in to it. A field that
// names any other is a plain text box.
func (a *App) StarterSources() ([]portalapi.SuggestionSource, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return a.toolbox().Portal().SuggestionSources(ctx)
}

// StarterSuggestions is one such list, the member's recent work, which the
// Portal reads with their own connector settings.
func (a *App) StarterSuggestions(source string, ask portalapi.SuggestionAsk) (portalapi.Suggestions, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return a.toolbox().Portal().Suggestions(ctx, source, ask)
}
