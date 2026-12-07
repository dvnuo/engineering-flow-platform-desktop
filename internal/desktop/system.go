package desktop

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/nativewin"
	"engineering-flow-platform-spark/internal/platform"
)

// What the page asks of the computer: its dialogs, the file manager, the
// web browser and the taskbar.

// PickLor asks the user for lor: lor.exe on Windows, and the program named
// lor anywhere else, where a program's name has no ending to filter by.
func (a *App) PickLor() (string, error) { return pickLor(a.ctx) }

// PickFolder asks the user for a folder, starting at start when it exists.
func (a *App) PickFolder(title, start string) (string, error) { return pickFolder(a.ctx, title, start) }

// The dialogs belong to the window that asks: the main window, or a window of
// one conversation (window.go), which runs them itself.

func pickLor(ctx context.Context) (string, error) {
	if !platform.IsWindows(platform.Name()) {
		return runtime.OpenFileDialog(ctx, runtime.OpenDialogOptions{Title: "lor"})
	}
	return runtime.OpenFileDialog(ctx, runtime.OpenDialogOptions{
		Title:   "lor.exe",
		Filters: []runtime.FileFilter{{DisplayName: "lor (*.exe)", Pattern: "*.exe"}},
	})
}

func pickFolder(ctx context.Context, title, start string) (string, error) {
	if folder := smokePick(); folder != "" {
		return folder, nil
	}
	opts := runtime.OpenDialogOptions{Title: title, CanCreateDirectories: true}
	if info, err := os.Stat(start); err == nil && info.IsDir() {
		opts.DefaultDirectory = start
	}
	return runtime.OpenDirectoryDialog(ctx, opts)
}

func saveText(ctx context.Context, name, text string) (string, error) {
	path, err := runtime.SaveFileDialog(ctx, runtime.SaveDialogOptions{
		DefaultFilename: name,
		Filters:         []runtime.FileFilter{{DisplayName: "Markdown (*.md)", Pattern: "*.md"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	return path, os.WriteFile(path, []byte(text), 0o644)
}

func pickFiles(ctx context.Context) ([]string, error) {
	return runtime.OpenMultipleFilesDialog(ctx, runtime.OpenDialogOptions{})
}

func openExternal(ctx context.Context, url string) {
	if strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://") {
		runtime.BrowserOpenURL(ctx, url)
	}
}

// SaveText asks where to save a text file, with name as the suggestion, and
// writes it there. It returns the path, empty when the user cancelled.
func (a *App) SaveText(name, text string) (string, error) { return saveText(a.ctx, name, text) }

// OpenWorkspace shows an agent's project folder in the file manager.
func (a *App) OpenWorkspace(agent string) error {
	info, ok := a.data().Agent(agent)
	if !ok {
		return fmt.Errorf("no assistant named %q", agent)
	}
	show := append(platform.FileManager(platform.Name()), info.Workspace)
	return exec.Command(show[0], show[1:]...).Start()
}

// Attention asks for the user's eye while the window is behind others: an
// agent finished or waits for an answer. On Windows the taskbar button
// flashes until the window is brought forward; elsewhere nothing happens yet.
func (a *App) Attention() {
	nativewin.Attention()
}

// OpenExternal opens a web link in the user's browser.
func (a *App) OpenExternal(url string) { openExternal(a.ctx, url) }
