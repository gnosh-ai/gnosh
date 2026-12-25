package ui

import (
	"slices"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// /permissions with nothing after it lists the rules in force under a row
// that changes the mode and three rows that add a rule: a rule typed into
// a row runs /permissions allow, ask or deny; a rule picked is taken out
// after a yes, as /permissions remove, and one from a file gnosh does not
// write is only named.
func TestPermissionsPicker(t *testing.T) {
	g := newRig(t, 140, 30, text.NoColor, func(c *controls) {
		c.rules = []app.PermissionRule{
			{List: "deny", Rule: "Bash(rm *)", Source: "the settings saved for this folder", Removable: true},
			{List: "allow", Rule: "Read", Source: "/home/u/.config/gnosh/gnosh.json"},
		}
		c.info.Commands = append(c.info.Commands, "permissions")
	})
	ran := func() []string {
		g.c.mu.Lock()
		defer g.c.mu.Unlock()
		return slices.Clone(g.c.commands)
	}
	g.keys(`"/permissions" <Enter>`)
	g.liveHas("Permissions (manual mode)", "Change the mode: manual mode, accept edits, plan mode or BYPASS PERMISSIONS",
		"Add an allow rule", "Add an ask rule", "Add a deny rule", "deny  Bash(rm *)", "allow  Read", "Done")
	// The second row: a rule typed is added.
	g.keys(`<Down> <Enter> "Bash(go test *)" <Enter>`)
	// The fifth: the deny rule, taken out after a yes.
	g.keys(`"/permissions" <Enter> <Down>*4 <Enter>`)
	g.liveHas("Take out the deny rule Bash(rm *)?", "Yes, take it out")
	g.keys(`<Enter>`)
	// The sixth: a rule in the person's own file is only named.
	g.keys(`"/permissions" <Enter> <Down>*5 <Enter>`)
	g.liveHas("which gnosh does not write")
	if got := ran(); !slices.Equal(got, []string{"/permissions allow Bash(go test *)", "/permissions remove deny Bash(rm *)"}) {
		t.Fatalf("ran %q", got)
	}
}

// The first row of /permissions changes the mode: the modes Shift+Tab goes
// through, the one in use marked and the cursor on it. BYPASS PERMISSIONS
// is offered in every session (Jae: "make it possible from /permissions",
// for the sessions a login starts without -y): where it is not within
// reach it asks first, the cursor on no, and Up does not go round to yes;
// a yes switches, and from then on Shift+Tab and the picker go to it with
// no question. A setting that forbids it is said, and nothing is asked.
func TestPermissionsPickerMode(t *testing.T) {
	g := newRig(t, 140, 30, text.NoColor, func(c *controls) {
		c.info.Commands = append(c.info.Commands, "permissions")
	})
	state := func() (mode string, skips int) {
		g.c.mu.Lock()
		defer g.c.mu.Unlock()
		return g.c.mode, g.c.skips
	}
	want := func(mode string, skips int) {
		t.Helper()
		if m, n := state(); m != mode || n != skips {
			t.Fatalf("the mode is %s after %d yeses, want %s after %d\n%s", m, n, mode, skips, g.dump())
		}
	}
	g.keys(`"/permissions" <Enter> <Enter>`)
	g.liveHas("Which permission mode?", "manual mode", "in use", "accept edits", "plan mode", "BYPASS PERMISSIONS", "Keep the mode as it is")
	g.keys(`<Down> <Enter>`)
	want("acceptEdits", 0)
	g.liveHas("Permission mode: accept edits.")

	// Skipping permissions is not within reach: it asks, and no is where
	// the cursor starts.
	g.keys(`"/permissions" <Enter> <Enter> <Down>*2 <Enter>`)
	g.liveHas("Skip every permission question from now on?", "No, keep asking", "Yes, skip them")
	g.keys(`<Enter>`)
	want("acceptEdits", 0)
	g.keys(`"/permissions" <Enter> <Enter> <Down>*2 <Enter> <Up> <Enter>`)
	want("acceptEdits", 0)
	g.keys(`"/permissions" <Enter> <Enter> <Down>*2 <Enter> <Down> <Enter>`)
	want("bypassPermissions", 1)
	g.liveHas("[BYPASS PERMISSIONS]").once("warning: The permission mode is now BYPASS PERMISSIONS")

	// Within reach now: Shift+Tab leaves it and comes round to it again,
	// and the picker goes to it, with no question.
	g.keys(`<Shift+Tab>`).liveHas("manual mode").liveLacks("BYPASS PERMISSIONS]")
	g.keys(`<Shift+Tab>*3`)
	want("bypassPermissions", 1)
	g.keys(`<Shift+Tab> "/permissions" <Enter> <Enter> <Down>*3 <Enter>`)
	want("bypassPermissions", 1)
	g.liveLacks("Skip every permission question")
	// The mode in use, picked, is said.
	g.keys(`"/permissions" <Enter> <Enter> <Enter>`)
	g.liveHas("The permission mode is BYPASS PERMISSIONS already.")
	want("bypassPermissions", 1)

	// A setting forbids skipping permissions: said, and nothing asked.
	g = newRig(t, 160, 30, text.NoColor, func(c *controls) {
		c.noBypass = true
		c.info.Commands = append(c.info.Commands, "permissions")
	})
	g.keys(`"/permissions" <Enter> <Enter> <Down>*3 <Enter>`)
	g.liveHas("The permission mode stays manual mode", "disableBypassPermissionsMode").liveLacks("Skip every permission question")
	want("default", 0)
}
