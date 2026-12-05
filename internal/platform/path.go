package platform

import "strings"

// SearchPath is the PATH for an app a Mac started from the Dock or the
// Finder. Such an app is given the system's own folders and no others, so
// lor, and anything a tool starts in turn, would not be found where a
// terminal finds them. The folders command-line programs are usually kept in
// are added behind what is there already; home is the member's own folder.
func SearchPath(current, home string) string {
	var folders []string
	have := map[string]bool{}
	add := func(folder string) {
		if folder != "" && !have[folder] {
			have[folder] = true
			folders = append(folders, folder)
		}
	}
	for _, folder := range strings.Split(current, ":") {
		add(folder)
	}
	for _, folder := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		add(folder)
	}
	if home != "" {
		add(home + "/.local/bin")
		add(home + "/bin")
	}
	return strings.Join(folders, ":")
}

// FileManager is the program that shows a folder to the member, with the
// arguments that come before the folder.
func FileManager(name string) []string {
	switch {
	case IsWindows(name):
		return []string{"explorer.exe"}
	case IsMac(name):
		return []string{"/usr/bin/open"}
	}
	return []string{"xdg-open"}
}
