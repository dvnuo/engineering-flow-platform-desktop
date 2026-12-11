package desktop

import (
	"errors"
	"fmt"
	"path/filepath"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/store"
)

// An assistant asks Spark for a command by writing a request into its
// project's .spark/host folder, and Spark runs what is there as that
// assistant: nothing in a request says which sandbox wrote it. Another
// assistant whose project folder is the main assistant's, holds it, or lies
// in its .spark folder writes that folder from its own sandbox, and so could
// have Spark run the main assistant's own commands (efp assistant, efp
// memory, efp recall, efp connector) as the main assistant. While there is
// such an assistant, those commands are off. Spark lets one project folder
// lie inside another's, and what else such an assistant reaches of the
// other's is as it was.

// mainOnly lets one of the main assistant's own commands run for agent: it
// is notMain for any other assistant, and the reason it is off for the main
// one while another assistant could ask for it in its name.
func (a *App) mainOnly(agent, notMain string) error {
	main, ok := a.data().Agent(agent)
	if !ok || !main.Main {
		return errors.New(notMain)
	}
	other, how, found := a.folderOverMain(main)
	if !found {
		return nil
	}
	// The Assistants view shows the other assistant by what the member calls
	// it (titles.go).
	return fmt.Errorf("off while the project folder of the assistant %q%s (%s) %s: that assistant could run this command as you. "+
		"Tell the member; removing %q in Spark's Assistants view, or adding it again over another folder, turns it back on",
		other.Name, calledNote(other), other.Workspace, how, shownName(other))
}

// folderOverMain finds another assistant whose sandbox writes the main
// assistant's .spark folder: its project folder is the main assistant's,
// holds it, lies in that .spark folder, or holds where that .spark folder
// leads when it is a link. how says which, in words that follow "the project
// folder of the assistant".
func (a *App) folderOverMain(main store.Agent) (other store.Agent, how string, found bool) {
	spark := filepath.Join(main.Workspace, chat.FolderName)
	for _, agent := range a.data().Agents() {
		switch {
		case agent.Name == main.Name, !filepath.IsAbs(agent.Workspace):
		case sameFolder(agent.Workspace, main.Workspace, caselessFolders):
			return agent, "is yours too", true
		case holdsFolder(agent.Workspace, main.Workspace, caselessFolders):
			return agent, "holds yours", true
		case holdsFolder(spark, agent.Workspace, caselessFolders):
			return agent, "lies in your .spark folder", true
		case holdsFolder(agent.Workspace, spark, caselessFolders):
			return agent, "holds your .spark folder", true
		}
	}
	return store.Agent{}, "", false
}

// holdsFolder reports whether the folder inner is the folder outer or lies in
// it, however the two are written. inner is followed through its links as far
// as it exists, and each folder it lies in is compared with outer as
// sameFolder compares two: a link, another case, a short name, a link on the
// way to outer.
func holdsFolder(outer, inner string, caseless bool) bool {
	path := realPath(inner)
	for {
		if sameFolder(outer, path, caseless) {
			return true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}

// realPath is path with the links and junctions of the part of it that
// exists followed, and the rest as it is written.
func realPath(path string) string {
	path = filepath.Clean(path)
	rest := ""
	for {
		if real, err := followLinks(path); err == nil {
			return filepath.Join(real, rest)
		}
		parent := filepath.Dir(path)
		if parent == path {
			return filepath.Join(path, rest)
		}
		path, rest = parent, filepath.Join(filepath.Base(path), rest)
	}
}
