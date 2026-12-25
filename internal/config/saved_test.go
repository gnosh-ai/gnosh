package config

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// savedIn is what gnosh saves for a folder in a settings file's text, and
// answersText the text of a file of answers.
func savedIn(t *testing.T, text string) Saved {
	t.Helper()
	s, err := ReadSaved([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func answersText(t *testing.T, a Answers) string {
	t.Helper()
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// What the person saved for a folder inside gnosh is theirs: in force in a
// folder that is not trusted too, over what the project says, and under
// the command line. A path in it is the folder's, not the state
// directory's, where the file lies.
func TestSavedSettings(t *testing.T) {
	fsys := newFS().
		put(userJSON, `{"skillOverrides": {"deploy": "off", "notes": "off"}, "sandbox": {"enabled": true}}`).
		put(projJSON, `{"permissions": {"allow": ["Bash"]}, "options": {"outputStyle": "Theirs"}, "skillOverrides": {"deploy": "name-only", "notes": "name-only"}}`).
		put(savedJSON, `// Saved in gnosh for "/work/proj".
{"permissions": {"allow": ["Bash(go test *)"], "deny": ["Read(/secret)"]}, "options": {"outputStyle": "Mine"},
 "sandbox": {"enabled": false, "filesystem": {"denyRead": ["./keys"]}}, "skillOverrides": {"deploy": "on"}}`)
	for _, trusted := range []bool{false, true} {
		in := inputs(fsys)
		in.Trusted = trusted
		cfg, problems := load(t, in)
		if cfg == nil || len(problems) != 0 {
			t.Fatalf("trusted %v: %s", trusted, showProblems(problems))
		}
		allow, notes := []string{"Bash(go test *)"}, "off"
		if trusted {
			allow, notes = []string{"Bash", "Bash(go test *)"}, "name-only"
		}
		if got := ruleTexts(cfg, "allow"); !slices.Equal(got, allow) {
			t.Errorf("trusted %v: allow %q, want %q", trusted, got, allow)
		}
		if got := ruleTexts(cfg, "deny"); !slices.Equal(got, []string{"Read(/secret)"}) {
			t.Errorf("trusted %v: deny %q", trusted, got)
		}
		last := cfg.Permissions.Layers[len(cfg.Permissions.Layers)-1]
		if last.Scope != "saved" || last.BaseDir != testCwd {
			t.Errorf("trusted %v: the saved rules are %+v", trusted, last)
		}
		if s := cfg.Options.OutputStyle; s.V != "Mine" || s.Origin.String() != LayerSaved.String() {
			t.Errorf("trusted %v: the output style is %+v", trusted, s)
		}
		if cfg.Sandbox.Enabled || len(cfg.Sandbox.DenyRead) != 1 || cfg.Sandbox.DenyRead[0].V != testCwd+"/keys" {
			t.Errorf("trusted %v: the sandbox is %+v", trusted, cfg.Sandbox)
		}
		if cfg.SkillOverrides["deploy"].V != "on" || cfg.SkillOverrides["notes"].V != notes {
			t.Errorf("trusted %v: skills %+v", trusted, cfg.SkillOverrides)
		}
	}
	// The command line stands before it, before a project's too.
	in := inputs(fsys)
	in.Flags.Settings = `{"options": {"outputStyle": "Once"}, "sandbox": {"enabled": true}, "skillOverrides": {"deploy": "off", "notes": "on"}}`
	cfg := mustLoad(t, in)
	if cfg.Options.OutputStyle.V != "Once" || !cfg.Sandbox.Enabled || cfg.SkillOverrides["deploy"].V != "off" || cfg.SkillOverrides["notes"].V != "on" {
		t.Errorf("--settings: style %q, sandbox %v, skills %+v", cfg.Options.OutputStyle.V, cfg.Sandbox.Enabled, cfg.SkillOverrides)
	}
}

// Saved holds what gnosh saves for a folder of a file and nothing else of
// it, says it in words, and adds to another file what that one has not.
func TestSaved(t *testing.T) {
	words := func(what string, s Saved, want ...string) {
		t.Helper()
		if got := s.Words(); !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", what, got, want)
		}
	}
	s := savedIn(t, `{
  // a person's comment
  "permissions": {"allow": ["Bash(go test *)", "Read(*)"], "deny": ["Bash(git push *)"], "ask": [], "defaultMode": "plan"},
  "hooks": {"Stop": []},
  "options": {"outputStyle": "Concise", "debug": true},
  "sandbox": {"enabled": false, "allowUnsandboxedCommands": false, "bwrapPath": "/x"},
  "skillOverrides": {"notes": "off", "deploy": "name-only"},
}`)
	words("it", s, "allow Bash(go test *)", "allow Read", "deny Bash(git push *)", "output style Concise",
		"sandbox off", "no command may ask to run outside the sandbox", "skill deploy name-only", "skill notes off")
	have := savedIn(t, `{"permissions": {"allow": ["Read"], "deny": []}, "sandbox": {"enabled": true}, "skillOverrides": {"notes": "on"}}`)
	words("what the other has not", s.Without(have), "allow Bash(go test *)", "deny Bash(git push *)", "output style Concise",
		"no command may ask to run outside the sandbox", "skill deploy name-only")
	words("without itself", s.Without(s))
	words("rules as they are written", savedIn(t, `{"permissions": {"deny": [" Bash(*) ", "Bash(*$(*)"]}}`), "deny Bash", "deny Bash(*$(*)")
	words("the other with it", have.With(s), "allow Read", "sandbox on", "skill notes on", "allow Bash(go test *)", "deny Bash(git push *)",
		"output style Concise", "no command may ask to run outside the sandbox", "skill deploy name-only")

	doc := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(`{"permissions": {"allow": ["Read"], "defaultMode": "plan"}, "sandbox": {"enabled": true}, "env": {"A": "b"}}`), &doc); err != nil {
		t.Fatal(err)
	}
	if err := s.AddTo(doc); err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(doc)
	if want := `{"env":{"A":"b"},"options":{"outputStyle":"Concise"},"permissions":{"allow":["Read","Bash(go test *)"],"defaultMode":"plan","deny":["Bash(git push *)"]},"sandbox":{"allowUnsandboxedCommands":false,"enabled":true},"skillOverrides":{"deploy":"name-only","notes":"off"}}`; string(got) != want {
		t.Errorf("added to another file:\n got %s\nwant %s", got, want)
	}
	for _, bad := range []string{`{"permissions": []}`, `{"permissions": {"allow": "Bash"}}`, `[`, `[]`} {
		if _, err := ReadSaved([]byte(bad)); err == nil {
			t.Errorf("%s was read", bad)
		}
	}
}

// A limit is a thing the loader puts in force from a project that is not
// trusted too, and everything else gnosh saves could give something.
func TestSavedLimits(t *testing.T) {
	const limits = `{"permissions": {"ask": ["Edit"], "deny": ["Read(/secret)"]}, "sandbox": {"enabled": true, "autoAllowBashIfSandboxed": false, "allowUnsandboxedCommands": false}, "skillOverrides": {"notes": "off", "deploy": "user-invocable-only"}}`
	const rest = `{"permissions": {"allow": ["Bash"]}, "options": {"outputStyle": "Mine"}, "sandbox": {"enabled": false, "autoAllowBashIfSandboxed": true, "allowUnsandboxedCommands": true}, "skillOverrides": {"a": "on", "b": "name-only"}}`
	if s := savedIn(t, limits); len(s.Limits()) != len(s) {
		t.Errorf("of %q only %q are limits", s.Words(), s.Limits().Words())
	}
	if got := savedIn(t, rest).Limits(); len(got) != 0 {
		t.Errorf("taken for limits: %q", got.Words())
	}
	in := inputs(newFS().put(projJSON, limits))
	in.Trusted = false
	if cfg := mustLoad(t, in); len(cfg.Held) != 0 {
		t.Errorf("limits that wait in a folder that is not trusted: %+v", cfg.Held)
	}
}

// noteOf is an earlier gnosh's note that it wrote content in the project's
// local settings file: where it is, and what it holds.
func noteOf(content string) (path, note string) {
	sum := sha256.Sum256([]byte(localJSON))
	path = "/home/dev/.local/share/gnosh/local-writes/" + hex.EncodeToString(sum[:16])
	sum = sha256.Sum256([]byte(content))
	return path, hex.EncodeToString(sum[:]) + "\n"
}

// What an earlier gnosh saved in the project's local settings file is the
// project's, as the rest of the file is, and the person can be asked about
// it. While the file is as that gnosh left it, what is saved for the folder
// now, or was taken over from it, is not read there any more: a switch thrown
// there does not stand in the way of this gnosh's, nothing waits that was
// approved again, and a rule taken out stays out.
func TestEarlierSave(t *testing.T) {
	const was = `{"permissions": {"allow": ["Bash", "Read"], "deny": ["WebFetch"]}, "options": {"debug": true},
 "sandbox": {"enabled": true}, "skillOverrides": {"notes": "off"}}`
	all := []string{"allow Bash", "allow Read", "deny WebFetch", "sandbox on", "skill notes off"}
	for _, c := range []struct {
		name, saved string
		answers     Answers
		// changed is that something else wrote the file since.
		changed bool
		// unsure is what can be asked about, allow and sandbox what is in
		// force in a trusted folder, and deny and held what is in one that is
		// not, and what waits there.
		unsure, allow, deny []string
		sandbox             bool
		held                int
	}{
		{name: "nothing is saved for the folder",
			unsure: all, allow: []string{"Bash", "Read"}, deny: []string{"WebFetch"}, sandbox: true, held: 3},
		{name: "one rule was approved again",
			saved:  `{"permissions": {"allow": ["Bash"]}}`,
			unsure: all[1:], allow: []string{"Read", "Bash"}, deny: []string{"WebFetch"}, sandbox: true, held: 2},
		{name: "the sandbox was turned off here",
			saved:  `{"sandbox": {"enabled": false}}`,
			unsure: []string{all[0], all[1], all[2], all[4]}, allow: []string{"Bash", "Read"}, deny: []string{"WebFetch"}, held: 3},
		{name: "all of it was taken over, and then taken out",
			answers: Answers{Taken: savedIn(t, was)}, held: 1},
		{name: "it was left to the project",
			answers: Answers{Left: savedIn(t, was)},
			allow:   []string{"Bash", "Read"}, deny: []string{"WebFetch"}, sandbox: true, held: 3},
		{name: "something else wrote the file since",
			saved: `{"sandbox": {"enabled": false}}`, answers: Answers{Taken: savedIn(t, was)}, changed: true,
			allow: []string{"Bash", "Read"}, deny: []string{"WebFetch"}, sandbox: true, held: 3},
	} {
		fsys := newFS().put(localJSON, was)
		path, note := noteOf(was)
		if c.changed {
			_, note = noteOf(was + "\n")
		}
		fsys.put(path, note).put(AnswersFile(savedJSON), answersText(t, c.answers))
		if c.saved != "" {
			fsys.put(savedJSON, c.saved)
		}
		if !c.changed {
			// (It is the person's own writing, in a folder of another's: that
			// stops nothing.)
			fsys.owners[localJSON] = testUID + 1
		}
		in := inputs(fsys)
		cfg := mustLoad(t, in)
		if got := ruleTexts(cfg, "allow"); !slices.Equal(got, c.allow) {
			t.Errorf("%s: allow %q in a trusted folder, want %q", c.name, got, c.allow)
		}
		if cfg.Sandbox.Enabled != c.sandbox || !cfg.Options.Debug.V {
			t.Errorf("%s: sandbox %v, debug %v in a trusted folder", c.name, cfg.Sandbox.Enabled, cfg.Options.Debug.V)
		}
		in.Trusted = false
		cfg = mustLoad(t, in)
		if got := cfg.Unsure.Earlier.Words(); !slices.Equal(got, c.unsure) || len(cfg.Unsure.Before) != 0 {
			t.Errorf("%s: can be asked about:\n got %q\nwant %q", c.name, got, c.unsure)
		}
		if got := ruleTexts(cfg, "deny"); !slices.Equal(got, c.deny) || len(cfg.Held) != c.held {
			t.Errorf("%s: deny %q and %d held in a folder that is not, want %q and %d", c.name, got, len(cfg.Held), c.deny, c.held)
		}
		// It is not read at all without the source.
		in.Flags.SettingSources = []string{"user", "project"}
		if cfg = mustLoad(t, in); len(cfg.Unsure.Earlier) != 0 || len(cfg.Held) != 0 {
			t.Errorf("%s: read without its source: %+v, %d held", c.name, cfg.Unsure, len(cfg.Held))
		}
	}
}

// What was saved for a folder that was here before holds where it forbids
// something, in a folder that is not trusted and in one that is, and nothing
// of it is the project's to trust; the rest waits. What is saved for the
// folder that is here now stands before both.
func TestSavedBefore(t *testing.T) {
	const dir = "/home/dev/.local/share/gnosh/saved-settings/"
	const beforeJSON, betweenJSON = dir + "before.json", dir + "between.json"
	fsys := newFS().
		put(userJSON, `{"skillOverrides": {"deploy": "off"}, "sandbox": {"autoAllowBashIfSandboxed": true}}`).
		put(projJSON, `{"skillOverrides": {"lint": "on"}}`).
		put(beforeJSON, `// Saved in gnosh for "/work/proj".
{"permissions": {"allow": ["Bash"], "ask": ["Edit"], "deny": ["WebFetch", "Read(/secret)"]}, "options": {"outputStyle": "Mine"},
 "sandbox": {"enabled": true, "autoAllowBashIfSandboxed": true, "allowUnsandboxedCommands": false},
 "skillOverrides": {"deploy": "on", "lint": "off", "notes": "name-only"}, "env": {"A": "b"}}`)
	// see loads the config with the files of the folders before, and checks the
	// deny rules in force, the sandbox, and how much of what was saved before
	// holds, and waits.
	see := func(name string, trusted bool, files, deny []string, sandbox bool, limits, before int) *Config {
		t.Helper()
		in := inputs(fsys)
		in.Trusted, in.SavedBefore = trusted, files
		cfg, problems := load(t, in)
		if cfg == nil || len(problems) != 0 {
			t.Fatalf("%s: %s", name, showProblems(problems))
		}
		if len(cfg.Held) != 0 || slices.Contains(cfg.HeldFiles(), beforeJSON) {
			t.Errorf("%s: the project's to trust: %+v, %q", name, cfg.Held, cfg.HeldFiles())
		}
		if got := ruleTexts(cfg, "deny"); !slices.Equal(got, deny) || cfg.Sandbox.Enabled != sandbox {
			t.Errorf("%s: deny %q, sandbox %v; want %q, %v", name, got, cfg.Sandbox.Enabled, deny, sandbox)
		}
		if u := cfg.Unsure; len(u.Limits) != limits || len(u.Before) != before {
			t.Errorf("%s: of what was saved before, %q hold and %q wait; want %d and %d", name, u.Limits.Words(), u.Before.Words(), limits, before)
		}
		return cfg
	}
	for _, trusted := range []bool{false, true} {
		cfg := see("unanswered", trusted, []string{beforeJSON}, []string{"WebFetch", "Read(/secret)"}, true, 6, 5)
		if allow, ask := ruleTexts(cfg, "allow"), ruleTexts(cfg, "ask"); len(allow) != 0 || !slices.Equal(ask, []string{"Edit"}) {
			t.Errorf("trusted %v: allow %q, ask %q", trusted, allow, ask)
		}
		if l := cfg.Permissions.Layers[0]; l.Scope != "before" || l.File != beforeJSON || l.BaseDir != testCwd {
			t.Errorf("trusted %v: its rules are %+v", trusted, l)
		}
		if s := cfg.Sandbox; s.AutoAllow || s.AllowUnsandboxed || s.Origin.String() != LayerBefore.String() || cfg.Options.OutputStyle.Set || len(cfg.Env) != 0 {
			t.Errorf("trusted %v: sandbox %+v, output style %+v, env %v", trusted, s, cfg.Options.OutputStyle, cfg.Env)
		}
		if s := cfg.SkillOverrides; s["deploy"].V != "off" || s["lint"].V != "off" || s["notes"].Set {
			t.Errorf("trusted %v: skills %+v", trusted, s)
		}
		findings := Doctor(context.Background(), cfg, nil, Probes{})
		wantFinding(t, findings, "config", Fine, "read "+beforeJSON, "what it forbids holds here too")
		wantFinding(t, findings, "config", Note, "waits: gnosh asks about it when you start it here by hand")
		if text := cfg.String(); !strings.Contains(text, beforeJSON+"  (what it forbids: ") {
			t.Errorf("trusted %v: the dump does not say what was read of it:\n%s", trusted, text)
		}
	}

	fsys.put(savedJSON, `{"permissions": {"allow": ["Bash"]}, "sandbox": {"enabled": false}, "skillOverrides": {"lint": "on"}}`)
	cfg := see("some of it chosen here", false, []string{beforeJSON}, []string{"WebFetch", "Read(/secret)"}, false, 4, 4)
	if passed := cfg.Unsure.Passed.Words(); cfg.SkillOverrides["lint"].V != "on" || !slices.Equal(passed, []string{"sandbox on", "skill lint off"}) {
		t.Errorf("a skill switched on here: %+v; for the next folder: %q", cfg.SkillOverrides, passed)
	}
	delete(fsys.files, savedJSON)

	// A skill that only the person may start there is so here too, but where the
	// person's own settings, or the project's, say off; and the command line
	// stands before it.
	for _, trusted := range []bool{false, true} {
		in := inputs(newFS().
			put(userJSON, `{"skillOverrides": {"a": "off", "b": "on", "e": "off"}}`).
			put(projJSON, `{"skillOverrides": {"c": "off", "d": "on", "e": "on"}}`).
			put(beforeJSON, `{"skillOverrides": {"a": "user-invocable-only", "b": "user-invocable-only", "c": "user-invocable-only", "d": "user-invocable-only", "e": "user-invocable-only", "f": "off"}}`))
		in.Trusted, in.SavedBefore, in.Flags.Settings = trusted, []string{beforeJSON}, `{"skillOverrides": {"f": "on"}}`
		var got []string
		for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
			got = append(got, mustLoad(t, in).SkillOverrides[name].V)
		}
		want := []string{"off", "user-invocable-only", "off", "user-invocable-only", "off", "on"}
		if trusted {
			want[4] = "user-invocable-only"
		}
		if !slices.Equal(got, want) {
			t.Errorf("trusted %v: skills a to f are %q, want %q", trusted, got, want)
		}
	}

	// Of two, both hold, whichever was written last, with the limits that one
	// had from others, and what is in both once. What the later one has the other
	// way waits, and what the earlier one has so is forgotten.
	fsys.put(betweenJSON, `{"permissions": {"ask": ["Edit"], "deny": ["Bash(git push *)"]}, "sandbox": {"enabled": false}}`).
		put(AnswersFile(betweenJSON), answersText(t, Answers{Taken: SavedRule("deny", "WebFetch"), Limits: SavedRule("deny", "Write")}))
	cfg = see("of two", false, []string{betweenJSON, beforeJSON}, []string{"Bash(git push *)", "Write", "WebFetch", "Read(/secret)"}, true, 8, 6)
	if waits := cfg.Unsure.Before.Words(); !slices.Contains(waits, "sandbox off") {
		t.Errorf("of two, the later one has the sandbox off, and this waits: %q", waits)
	}
	see("of two, the other way round", false, []string{beforeJSON, betweenJSON}, []string{"WebFetch", "Read(/secret)", "Bash(git push *)", "Write"}, true, 8, 5)

	// Those of the checkout a tree was made from hold too, and nothing of them
	// waits; a sandbox that is on there does not run commands unasked here.
	in := inputs(fsys)
	in.SavedBefore, in.SavedLimits = []string{betweenJSON}, []string{beforeJSON}
	cfg = mustLoad(t, in)
	if deny, s, u := ruleTexts(cfg, "deny"), cfg.Sandbox, cfg.Unsure; !slices.Equal(deny, []string{"Bash(git push *)", "Write", "WebFetch", "Read(/secret)"}) ||
		!s.Enabled || s.AutoAllow || s.AllowUnsandboxed || len(u.Limits) != 3 || !slices.Equal(u.Before.Words(), []string{"sandbox off"}) {
		t.Errorf("in a tree: deny %q, sandbox %+v; %q hold and %q wait", deny, s, u.Limits.Words(), u.Before.Words())
	}
	fsys.put(savedJSON, `{"sandbox": {"enabled": false}}`).put(AnswersFile(savedJSON), answersText(t, Answers{Taken: SavedRule("deny", "Read(/secret)")}))
	if cfg = mustLoad(t, in); cfg.Sandbox.Enabled || slices.Contains(ruleTexts(cfg, "deny"), "Read(/secret)") {
		t.Errorf("chosen otherwise, and taken out, in the tree: sandbox %+v, deny %q", cfg.Sandbox, ruleTexts(cfg, "deny"))
	}
	delete(fsys.files, savedJSON)

	// Once they were asked, the app leaves the files out, and what forbids
	// something holds from the answers: but for what was taken out since.
	fsys.put(AnswersFile(savedJSON), answersText(t, Answers{Taken: SavedRule("deny", "WebFetch"),
		Limits: savedIn(t, `{"permissions": {"deny": ["WebFetch", "Read(/secret)"]}, "sandbox": {"enabled": true}}`)}))
	see("answered", false, nil, []string{"Read(/secret)"}, true, 0, 0)

	// What forbids something in another file and does not hold here, for what
	// was said here, is for the next folder. There it holds, though the one that
	// passes it on has it the other way, which waits.
	fsys.put(savedJSON, `{"permissions": {"ask": ["Edit"]}, "skillOverrides": {"lint": "on"}}`)
	cfg = see("answered, and another found", false, []string{beforeJSON}, []string{"Read(/secret)"}, true, 1, 5)
	if passed := cfg.Unsure.Passed.Words(); !slices.Equal(passed, []string{"deny WebFetch", "skill lint off"}) {
		t.Errorf("for the next folder: %q", passed)
	}
	delete(fsys.files, savedJSON)
	delete(fsys.files, AnswersFile(savedJSON))
	fsys.put(AnswersFile(betweenJSON), answersText(t, Answers{Passed: savedIn(t, `{"permissions": {"deny": ["WebFetch"]}, "sandbox": {"enabled": true}}`)}))
	cfg = see("passed on", false, []string{betweenJSON}, []string{"Bash(git push *)", "WebFetch"}, true, 4, 1)
	if u := cfg.Unsure; !slices.Equal(u.Before.Words(), []string{"sandbox off"}) || len(u.Passed) != 0 {
		t.Errorf("passed on: %q waits, and for the next folder: %q", u.Before.Words(), u.Passed.Words())
	}

	// A sandbox that was off there is not off here, and that is no project's
	// doing to warn of.
	fsys.put(userJSON, `{"sandbox": {"enabled": true}}`).put(beforeJSON, `{"sandbox": {"enabled": false}}`)
	see("off there", true, []string{beforeJSON}, nil, true, 0, 1)

	// A mistake in it is one here, and names the file: what it forbids is not
	// let go of in silence.
	for _, text := range []string{`{"permissions": {"deny": ["Nothing", "WebFetch"]}}`, `{"permissions": {"deny": "WebFetch"}}`, `{"permissions": {"deny": ["WebFetch"]}`, `{"sandbox": true}`} {
		in := inputs(fsys.put(beforeJSON, text))
		in.SavedBefore = []string{beforeJSON}
		if cfg, problems := load(t, in); cfg != nil || len(problems) != 1 || problems[0].File != beforeJSON {
			t.Errorf("%s: %s", text, showProblems(problems))
		}
	}
}
