//go:build darwin && cgo

package computer

/*
#cgo LDFLAGS: -framework CoreGraphics -framework CoreFoundation
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>

// Seconds since the keyboard or the mouse of this session was last used.
static double sparkIdleSeconds(void) {
	return CGEventSourceSecondsSinceLastEventType(kCGEventSourceStateCombinedSessionState, kCGAnyInputEventType);
}

// 1 when the screen is locked or the session is not the one on the screen,
// 0 when not, -1 when the system does not say.
static int sparkScreenLocked(void) {
	CFDictionaryRef session = CGSessionCopyCurrentDictionary();
	if (session == NULL) return -1;
	int locked = 0;
	CFTypeRef value = CFDictionaryGetValue(session, CFSTR("CGSSessionScreenIsLocked"));
	if (value != NULL && CFGetTypeID(value) == CFBooleanGetTypeID() && CFBooleanGetValue((CFBooleanRef)value)) locked = 1;
	value = CFDictionaryGetValue(session, kCGSessionOnConsoleKey);
	if (value != NULL && CFGetTypeID(value) == CFBooleanGetTypeID() && !CFBooleanGetValue((CFBooleanRef)value)) locked = 1;
	CFRelease(session);
	return locked;
}
*/
import "C"

import (
	"time"

	"engineering-flow-platform-spark/internal/schedule"
)

func presence() schedule.Presence {
	p := schedule.Presence{Idle: time.Duration(float64(C.sparkIdleSeconds()) * float64(time.Second))}
	switch C.sparkScreenLocked() {
	case 1:
		p.Known, p.Locked = true, true
	case 0:
		p.Known = true
	}
	return p
}
