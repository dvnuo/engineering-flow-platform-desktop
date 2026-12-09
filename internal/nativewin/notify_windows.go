//go:build windows

package nativewin

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Windows' notifications are a COM service, and what sets them up (Wails,
// with go-toast) takes for granted that the thread it runs on is in one of
// COM's apartments: on a thread that is in none, registering what answers a
// click fails with "CoInitialize has not been called", and no notification
// is ever sent. A Go thread is in an apartment only when something else in
// the process has entered the multithreaded one by then, which a Spark
// started out of sight at sign-in cannot count on. So Spark keeps one thread
// of its own in that apartment for as long as it runs: what is set up on it
// works, and every other thread that enters none is in it too.

var (
	apartmentOnce sync.Once
	apartmentJobs chan func()
)

// InApartment runs f on Spark's thread in COM's multithreaded apartment and
// waits for it.
func InApartment(f func()) {
	apartmentOnce.Do(func() {
		apartmentJobs = make(chan func())
		go func() {
			// Never unlocked: the apartment lasts while a thread is in it.
			runtime.LockOSThread()
			_ = windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
			for job := range apartmentJobs {
				job()
			}
		}()
	})
	done := make(chan struct{})
	apartmentJobs <- func() {
		defer close(done)
		f()
	}
	<-done
}

// NameNotifications has Windows show Spark's notifications under name. Wails
// registers the program under its file's name ("Spark.exe") and shows that,
// and it keeps a name that is there already: this one, written first.
func NameNotifications(name string) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\AppUserModelId\`+filepath.Base(exe), registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	_ = k.SetStringValue("DisplayName", name)
}
