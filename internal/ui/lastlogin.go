package ui

import (
	"context"
	"os"
	"os/exec"
	"os/user"
	"strings"
	"time"
)

// The last login, in gnosh's bar opened (Jae, 20 December 2026: "Last
// login: Wed Dec  9 22:16:11 on ttys019 should be avail only when expanding
// the header bar"; spec/DECISIONS.md item 470): what the machine's login
// records say of the newest login of the person gnosh runs for, as last(1)
// lists them, in the words login(1) greets with. The line the terminal
// prints as it opens is the terminal's own, and goes with a ~/.hushlogin;
// the bar is where it is then.

// lastLoginFor is how long last(1) may take.
const lastLoginFor = 2 * time.Second

// lastLogin is what last(1) says of the newest login of the person gnosh
// runs for, as lastLoginText words it; "" when it says nothing of one.
func lastLogin() string {
	name := os.Getenv("USER")
	if u, err := user.Current(); err == nil && u.Username != "" {
		name = u.Username
	}
	if name == "" {
		return ""
	}
	// (-n is util-linux's and the BSDs', macOS's among them; a last(1)
	// that has no -n lists them all, the newest first all the same.)
	for _, args := range [][]string{{"-n", "20", name}, {name}} {
		ctx, cancel := context.WithTimeout(context.Background(), lastLoginFor)
		out, err := exec.CommandContext(ctx, "last", args...).Output()
		cancel()
		if err == nil || len(out) > 0 {
			return lastLoginText(string(out), name)
		}
	}
	return ""
}

// lastLoginText finds name's newest login in last(1)'s list, the newest
// first, and says it as login(1) does:
//
//	Last login: Sat Dec 19 17:02 from 198.51.100.4
//	Last login: Wed Dec 9 22:16 on ttys019
//
// "from" the machine it came from, "on" the terminal of one at the machine
// itself, with ", still logged in" while it lasts. The panes tmux records
// as logins (from "tmux(...)", on Linux) are no one's login, and are passed
// over; "" when there is none.
func lastLoginText(out, name string) string {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 6 || f[0] != name {
			continue
		}
		// The terminal, the machine it came from where it came over the
		// network, and when: a weekday, a month, a day and a time.
		at := 2
		if !weekday(f[2]) {
			at = 3
		}
		if len(f) < at+4 || !weekday(f[at]) {
			continue
		}
		where := " on " + f[1]
		if at == 3 {
			if strings.HasPrefix(f[2], "tmux(") {
				continue
			}
			where = " from " + f[2]
		}
		s := "Last login: " + strings.Join(f[at:at+4], " ") + where
		if strings.Contains(line, "still logged in") {
			s += ", still logged in"
		}
		return s
	}
	return ""
}

// weekday reports whether s is a weekday as last(1) writes it.
func weekday(s string) bool {
	switch s {
	case "Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun":
		return true
	}
	return false
}
