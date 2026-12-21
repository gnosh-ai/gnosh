//go:build !linux

package shelltool

// guardHere says the memory guard works on this system: it does not.
const guardHere = false

// readBounds has no bounds to read on this system: the memory guard is
// Linux's alone (memguard.go), and off here.
func readBounds() []memBound { return nil }

// procWeight cannot weigh a process on this system.
func procWeight(pid int) (held, swap int64) { return 0, 0 }

// scanSessions cannot list processes on this system.
func scanSessions(want map[int]bool, mark string, seen map[procKey]markSeen) map[int][]procInfo {
	return nil
}
