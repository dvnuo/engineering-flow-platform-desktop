//go:build !windows && !(darwin && cgo)

package computer

import "engineering-flow-platform-spark/internal/schedule"

// Where nothing is read, a condition on the member's presence cannot be met.
func presence() schedule.Presence { return schedule.Presence{} }
