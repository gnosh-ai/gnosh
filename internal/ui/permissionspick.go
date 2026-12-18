package ui

import (
	"errors"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/ui/editor"
	"github.com/gnosh-ai/gnosh/internal/ui/menu"
)

// /permissions with nothing after it is a picker, as Claude Code's
// /permissions is: a rule typed into one of the three rows that add one is
// added (/permissions allow, ask or deny, which keeps it in the project's
// local settings file), and a rule picked from the list is taken out,
// after a yes (/permissions remove). A rule from a file gnosh does not
// write is named with its file, and left.
//
// Its first row changes the permission mode, which Claude Code's does not
// (Jae, 17 December 2026: "make it possible from /permissions"): a list of
// the modes Shift+Tab goes through, and BYPASS PERMISSIONS with them in
// every session. Where skipping permissions is not within reach (the
// session was started without -y or --allow-dangerously-skip-permissions,
// as one a login starts is), picking it asks first, with no as the
// answer the cursor starts on, as Claude Code's warning about that mode
// does; after a yes it is within reach for the rest of the run, and
// Shift+Tab goes on to it too.

// permissionsLister is a session whose controls list the rules in force
// (app.SessionControls).
type permissionsLister interface {
	PermissionRules() (mode string, rules []app.PermissionRule)
}

// skipper is a session whose controls switch to skipping permissions on
// the person's yes (app.SessionControls).
type skipper interface {
	SkipPermissions() error
}

// permissionsWords are the lines that open the picker.
var permissionsWords = map[string]bool{"/permissions": true}

// modeRow is the picker's first row, which changes the mode.
const modeRow = "Change the mode: manual mode, accept edits, plan mode or BYPASS PERMISSIONS"

// addRows are the picker's rows after the mode's: a rule typed into one
// is added to that list.
var addRows = []struct{ list, label string }{
	{"allow", "Add an allow rule: runs without a question"},
	{"ask", "Add an ask rule: always asks"},
	{"deny", "Add a deny rule: never runs"},
}

// choosePermissions opens the picker.
func (s *session) choosePermissions(line string) bool {
	pl, ok := s.c.(permissionsLister)
	if !ok {
		return false
	}
	mode, rules := pl.PermissionRules()
	s.ed.AddHistory(editor.Draft{Text: line})
	opts := []menu.Option{{Label: modeRow}}
	for _, a := range addRows {
		opts = append(opts, menu.Option{Label: a.label, Text: menu.TextRequired, Placeholder: "a rule, as Bash(go test *) or Read(./docs/**)"})
	}
	for _, r := range rules {
		about := "from " + showPath(s.cwd, s.home, r.Source)
		if r.Held {
			about += s.th.Sep + "waits for the folder to be trusted"
		}
		opts = append(opts, menu.Option{Label: r.List + "  " + oneLine(r.Rule), Description: about})
	}
	opts = append(opts, menu.Option{Label: "Done"})
	title := "Permissions (" + modeShown(mode) + "). Change the mode in the first row, type a rule into one of the next three to add it, or pick a rule to take it out."
	pick := &question{q: agent.Question{Kind: "permissions", Title: title}}
	pick.ui = menu.NewSelect(menu.SelectOptions{Title: title, Options: opts, CancelHint: "done", Theme: s.th.Menu, Metrics: s.m})
	pick.local = func(res menu.Result) {
		switch i := res.Index - 1; {
		case res.Cancelled || res.Index < 0:
		case i < 0:
			s.modeMenu(mode)
		case i < len(addRows):
			if rule := strings.TrimSpace(res.Text); rule != "" {
				s.run("/permissions " + addRows[i].list + " " + rule)
			}
		case i-len(addRows) < len(rules):
			s.removeRuleMenu(rules[i-len(addRows)])
		}
	}
	s.openLocal(pick)
	return true
}

// modeShown is a mode in the status line's words: "manual mode", not
// "default".
func modeShown(mode string) string {
	if shown, ok := modeNames[mode]; ok {
		return shown
	}
	return oneLine(mode) + " mode"
}

// modeAbout says what each mode the picker offers does.
var modeAbout = map[string]string{
	"default":           "runs what only reads, and asks before the rest",
	"acceptEdits":       "also edits files in the working folders without a question",
	"plan":              "looks and plans, and changes nothing",
	"bypassPermissions": "runs everything without a question, but what a deny or ask rule names and the removals gnosh always asks about",
}

// modeMenu lists the modes, the one in force marked and the cursor on it,
// and switches to the one picked.
func (s *session) modeMenu(mode string) {
	var opts []menu.Option
	sel := len(modeOrder)
	for i, m := range modeOrder {
		about := modeAbout[m]
		if m == mode {
			about, sel = "in use"+s.th.Sep+about, i
		}
		opts = append(opts, menu.Option{Label: modeNames[m], Description: about})
	}
	opts = append(opts, menu.Option{Label: "Keep the mode as it is"})
	pick := &question{q: agent.Question{Kind: "permissions", Title: "Which permission mode?"}}
	pick.ui = menu.NewSelect(menu.SelectOptions{Title: pick.q.Title, Options: opts, Selected: sel, CancelHint: "keep it", Theme: s.th.Menu, Metrics: s.m})
	pick.local = func(res menu.Result) {
		if res.Cancelled || res.Index < 0 || res.Index >= len(modeOrder) {
			return
		}
		next := modeOrder[res.Index]
		if next == mode {
			s.flash("The permission mode is " + modeShown(mode) + " already.")
			return
		}
		err := s.c.SetMode(next)
		switch {
		case err == nil:
			s.modeSwitched(next)
		case next == "bypassPermissions" && errors.Is(err, app.ErrBypassOutOfReach):
			s.skipMenu()
		default:
			s.flash("The permission mode stays " + modeShown(mode) + ": " + err.Error() + ".")
		}
	}
	s.openLocal(pick)
}

// skipMenu asks before permissions are skipped in a session that was not
// started with that within reach, the cursor on no; a yes switches, and
// puts the mode within reach for the rest of the run.
func (s *session) skipMenu() {
	sk, ok := s.c.(skipper)
	if !ok {
		s.flash("Switching to BYPASS PERMISSIONS here is not joined to this build: start gnosh with -y.")
		return
	}
	title := "Skip every permission question from now on? Nothing asks before it runs, but what a deny or ask rule names and the removals gnosh always asks about."
	pick := &question{q: agent.Question{Kind: "permissions", Title: title}}
	pick.ui = menu.NewSelect(menu.SelectOptions{Title: title, Options: []menu.Option{
		{Label: "No, keep asking"},
		{Label: "Yes, skip them", Description: "BYPASS PERMISSIONS until Shift+Tab or /permissions changes the mode"},
	}, CancelHint: "keep asking", NoWrap: true, Theme: s.th.Menu, Metrics: s.m})
	pick.local = func(res menu.Result) {
		if res.Cancelled || res.Index != 1 {
			return
		}
		if err := sk.SkipPermissions(); err != nil {
			s.flash("Permissions are not skipped: " + err.Error() + ".")
			return
		}
		s.modeSwitched("bypassPermissions")
	}
	s.openLocal(pick)
}

// removeRuleMenu asks before a rule is taken out, or says where one is
// that gnosh does not write.
func (s *session) removeRuleMenu(r app.PermissionRule) {
	if !r.Removable {
		s.flash("The " + r.List + " rule " + oneLine(r.Rule) + " is in " + showPath(s.cwd, s.home, r.Source) + ", which gnosh does not write: take it out there.")
		return
	}
	title := "Take out the " + r.List + " rule " + oneLine(r.Rule) + "?"
	pick := &question{q: agent.Question{Kind: "permissions", Title: title}}
	pick.ui = menu.NewSelect(menu.SelectOptions{Title: title, Options: []menu.Option{
		{Label: "Yes, take it out", Description: "from " + showPath(s.cwd, s.home, r.Source)},
		{Label: "No, keep it"},
	}, CancelHint: "keep it", Theme: s.th.Menu, Metrics: s.m})
	pick.local = func(res menu.Result) {
		if !res.Cancelled && res.Index == 0 {
			s.run("/permissions remove " + r.List + " " + r.Rule)
		}
	}
	s.openLocal(pick)
}
