// Package nativewin is what Spark asks of the system about its own window:
// its handle, a flash of its taskbar button, letting another process of the
// app come forward, a picture of what it shows, and an icon in the
// notification area while it is hidden. Windows only for now; on other
// systems each says it has nothing to do.
package nativewin

// TrayWords are what the notification-area icon says, in the member's language.
type TrayWords struct {
	Tip  string // shown when the pointer rests on the icon
	Open string // the menu item that shows the window
	Quit string // the menu item that ends Spark
}
