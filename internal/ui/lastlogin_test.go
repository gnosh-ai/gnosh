package ui

import "testing"

// The last login as the bar says it, from last(1)'s list, the newest first:
// on macOS one at the machine itself is "on" its terminal and one over ssh
// "from" its machine; on Linux the panes tmux records are passed over, and
// so are other people's logins, the machine's reboots and the list's foot.
func TestLastLoginText(t *testing.T) {
	for _, c := range []struct {
		name, out, want string
	}{
		{"a login at the Mac",
			"jae        ttys019                         Wed Dec  9 22:16 - 22:16  (00:00)\n",
			"Last login: Wed Dec 9 22:16 on ttys019"},
		{"one still on",
			"jae        ttys005                         Sat Dec 19 17:02   still logged in\njae        ttys010                         Sat Dec 19 15:58   still logged in\n",
			"Last login: Sat Dec 19 17:02 on ttys005, still logged in"},
		{"over ssh, to a Mac",
			"jae        ttys012  198.51.100.4          Sat Dec 19 16:40 - 17:00  (00:20)\n",
			"Last login: Sat Dec 19 16:40 from 198.51.100.4"},
		{"Linux, after tmux's panes and someone else",
			"root     pts/2        tmux(1173384).%0 Sun Dec 20 01:24 - 01:24  (00:00)\n" +
				"jae      pts/3        tmux(12).%1      Sun Dec 20 01:20   still logged in\n" +
				"bob      pts/4        10.0.0.9         Sun Dec 20 01:10   still logged in\n" +
				"reboot   system boot  6.8.0-60-generic Sat Dec 19 06:40   still running\n" +
				"jae      pts/1        203.0.113.7      Sat Dec 19 22:05 - 23:59  (01:54)\n\n" +
				"wtmp begins Mon Dec  1 00:00:01 2026\n",
			"Last login: Sat Dec 19 22:05 from 203.0.113.7"},
		{"nothing of this person's",
			"bob      pts/4        10.0.0.9         Sun Dec 20 01:10   still logged in\n\nwtmp begins Mon Dec  1 00:00:01 2026\n",
			""},
		{"nothing at all", "", ""},
	} {
		user := "jae"
		if got := lastLoginText(c.out, user); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
