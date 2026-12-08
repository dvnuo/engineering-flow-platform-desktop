//go:build darwin && !cgo

package browser

import "context"

// Without cgo there is no WebKit to call, and no browser: a Mac's build of
// Spark always has cgo (Wails needs it). This lets the code be checked for a
// Mac on another system (GOOS=darwin go vet).

func wkAvailable() bool { return false }

func wkOpen(context.Context, uint64, string) error { return errUnsupported }

func wkNavigate(context.Context, uint64, string) error { return errUnsupported }

func wkGo(context.Context, uint64, int) error { return errUnsupported }

func wkPlace(context.Context, uint64, rect, bool) error { return errUnsupported }

func wkAnswer(context.Context, uint64, bool, string) error { return errUnsupported }

func wkClose(context.Context, uint64) error { return nil }

func wkScript(context.Context, uint64, string) ([]byte, error) { return nil, errUnsupported }

func wkMouse(context.Context, uint64, int, float64, float64) error { return errUnsupported }

func wkPicture(context.Context, uint64, bool, float64, float64) ([]byte, error) {
	return nil, errUnsupported
}

func wkPopOut(context.Context, uint64, int, string, bool) error { return errUnsupported }

func wkDock(context.Context, uint64) error { return nil }

func wkRetitle(context.Context, uint64, string, bool) error { return nil }

func wkRaise(context.Context, uint64) error { return nil }

func wkScreen(context.Context, uint64) ([]byte, error) { return nil, errUnsupported }

func wkFrame(context.Context, uint64, rect) error { return errUnsupported }

func wkLetGo(context.Context) error { return nil }

func wkForget(context.Context, string) (bool, error) { return false, nil }
