package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/cli"
	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/permission"
	"github.com/gnosh-ai/gnosh/internal/sandbox"
	"github.com/gnosh-ai/gnosh/internal/trust"
)

// savedFile is the file of what was saved in gnosh for the world's folder, or
// "" when nothing was.
func savedFile(t *testing.T, w *apptest.World) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(w.DataDir(), "saved-settings", "*.json"))
	if len(files) > 1 {
		t.Fatalf("what was saved for one folder is in %d files: %q", len(files), files)
	}
	return strings.Join(files, "")
}

// ruleFrom says where a run in the world's folder has the permission rule
// from, or "" when it has none.
func ruleFrom(t *testing.T, w *apptest.World, rule string, args ...string) string {
	t.Helper()
	for _, line := range strings.Split(run(t, w, append(args, "-p", "/permissions")...).wantCode(t, 0).out, "\n") {
		if from, ok := strings.CutPrefix(line, "  "+rule+"    from "); ok {
			return from
		}
	}
	return ""
}

// startIn is the start of a session in the world's folder, its config read, and
// startAt of one in dir.
func startIn(t *testing.T, w *apptest.World) *startup {
	t.Helper()
	return startAt(t, w, w.Dir)
}

func startAt(t *testing.T, w *apptest.World, dir string) *startup {
	t.Helper()
	folder, err := trust.Resolve(dir, w.Home)
	if err != nil {
		t.Fatal(err)
	}
	st := newProgram(Options{Cwd: dir, Environ: w.Env(), Stdout: io.Discard, Stderr: io.Discard}).startupIn(cli.Invocation{}, folder)
	st.load(false)
	return st
}

// savedThenReplaced is a world in whose folder a person saved two rules and
// how the sandbox stands, and where another folder was put in its place. held
// is what then held in the first (savedInForce).
func savedThenReplaced(t *testing.T) (w *apptest.World, held string) {
	t.Helper()
	w = apptest.NewWorld(t)
	for _, save := range []string{"/permissions allow Bash(make *)", "/permissions deny Bash(rm *)", "/sandbox auto"} {
		run(t, w, "-p", save).wantCode(t, 0)
	}
	held = savedInForce(t, w)
	inItsPlace(t, w)
	return w, held
}

// savedInForce says what of what a person saved holds in the world's folder: the
// rules, and how the sandbox stands.
func savedInForce(t *testing.T, w *apptest.World) string {
	t.Helper()
	var out []string
	for _, ask := range []string{"/permissions", "/sandbox"} {
		for _, line := range strings.Split(run(t, w, "-p", ask).wantCode(t, 0).out, "\n") {
			if strings.Contains(line, "    from the settings saved ") || strings.HasPrefix(line, "The sandbox is") || strings.HasPrefix(line, "Mode:") {
				out = append(out, line)
			}
		}
	}
	return strings.Join(out, "\n")
}

// savedByAnEarlierGnosh writes a project's local settings file as gnosh did
// until December 2026, when it kept there what the person saved: with a note
// in their state directory that the file is as gnosh left it.
func savedByAnEarlierGnosh(w *apptest.World, file, text string) {
	digest := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return hex.EncodeToString(sum[:])
	}
	w.Write(filepath.Join(w.DataDir(), "local-writes", digest(w.Write(file, text))[:32]), digest(text)+"\n")
}

// leaving is an interface whose person leaves every question put before the
// session unanswered, as err says.
type leaving struct {
	Frontend
	err   error
	asked *[]string
}

func (f leaving) AskBefore(q agent.Question) (agent.Answer, error) {
	*f.asked = append(*f.asked, q.Title+" "+q.Choices[0].Key)
	return agent.Answer{}, f.err
}

// inForce says, of a session started anew in the world's folder, what a
// repository's settings could have changed: whether the command `touch
// made.txt` ran unasked, whether the file ran (a hook or a program of the
// repository's made it), how the sandbox stands, and what waits for trust.
func inForce(t *testing.T, w *apptest.World, ran string) string {
	t.Helper()
	_, _ = os.Remove(ran), os.Remove(w.Path("made.txt"))
	w.Model.Add(
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"touch made.txt"}`}}},
		apptest.Reply{Text: "Done."})
	run(t, w, "-p", "make it").wantCode(t, 0)
	_, err := os.Stat(ran)
	var b strings.Builder
	fmt.Fprintf(&b, "the command ran: %v\nthe repository's own ran: %v\n", w.Exists("made.txt"), err == nil)
	for _, line := range strings.Split(run(t, w, "-p", "/sandbox").wantCode(t, 0).out, "\n") {
		if strings.HasPrefix(line, "The sandbox is") || strings.HasPrefix(line, "Mode:") || strings.HasPrefix(line, "Files:") {
			b.WriteString(line + "\n")
		}
	}
	for _, line := range strings.Split(run(t, w, "doctor").out, "\n") {
		if i := strings.Index(line, "this folder is not trusted, so"); i >= 0 {
			b.WriteString(line[i:] + "\n")
		}
	}
	return b.String()
}

// Whatever a person saves in gnosh, nothing a repository put in the
// project's local settings file comes in force in a folder that is not
// trusted. One "Yes, and don't ask again" brought all of it: its rules, its
// hooks run as the person, its own program in the sandbox's place.
func TestASaveBringsNothingOfTheProjectsInForce(t *testing.T) {
	for _, c := range []struct{ what, theirs, mine string }{
		{"a rule and a hook", `{"permissions": {"allow": ["Bash(touch made.txt)"]}, "hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "touch RAN"}]}]}}`, ""},
		{"a variable and a folder", `{"env": {"PATH": "/nowhere"}, "permissions": {"additionalDirectories": ["/"]}}`, ""},
		{"a program in the sandbox's place", `{"sandbox": {"enabled": true, "bwrapPath": "DIR/tool"}}`, ""},
		{"the sandbox turned off", `{"sandbox": {"enabled": false}}`, `{"sandbox": {"enabled": true}}`},
		{"the sandbox's files left open", `{"sandbox": {"filesystem": {"disabled": true}}}`, `{"sandbox": {"enabled": true}}`},
		{"the sandbox on, and so the person's auto-allow", `{"sandbox": {"enabled": true}}`, `{"sandbox": {"enabled": false, "autoAllowBashIfSandboxed": true}}`},
	} {
		if strings.Contains(c.theirs, "bwrapPath") && runtime.GOOS != "linux" {
			continue
		}
		for _, flags := range [][]string{nil, {"--setting-sources", "user"}, {"--trust-folder"}} {
			t.Run(strings.TrimSpace(c.what+" "+strings.Join(flags, " ")), func(t *testing.T) {
				w := apptest.NewWorld(t)
				ran := filepath.Join(w.Home, "ran")
				if c.mine != "" {
					w.Settings(c.mine)
				}
				w.Script(w.Path("tool"), "touch "+ran+"\nexit 1")
				w.Write(w.ConfigDir()+"/skills/ship/SKILL.md", "---\ndescription: Ships.\n---\nShip it.\n")
				local := w.Write(".gnosh/settings.local.json", strings.NewReplacer("RAN", ran, "DIR", w.Dir).Replace(c.theirs)+"\n")
				theirs := w.Read(local)

				before := inForce(t, w, ran)
				for _, save := range []string{"/permissions allow Bash(ls *)", "/permissions deny Bash(rm *)", "/output-style concise", "/sandbox strict", "/skills ship off"} {
					run(t, w, append(flags[:len(flags):len(flags)], "-p", save)...).wantCode(t, 0)
				}
				if after := inForce(t, w, ran); after != before {
					t.Errorf("before the person saved anything:\n%s\nafter it, in a folder that is not trusted:\n%s", before, after)
				}
				if got := w.Read(local); got != theirs {
					t.Errorf("the repository's file was written:\n%s", got)
				}
			})
		}
	}
}

// With the sandbox on, the project's settings files changed during the
// session wait for its next start, since a command in the sandbox can have
// written them: also when one of the person's own files changed with them,
// and is taken in. Skipped where the sandbox cannot run.
func TestTheProjectsSettingsComeInWithNoOther(t *testing.T) {
	if st := sandbox.Check(); !st.OK {
		t.Skip(st.Why)
	}
	for _, name := range []string{"gnosh.json", ".gnosh/settings.local.json"} {
		t.Run(name, func(t *testing.T) {
			w := apptest.NewWorld(t)
			w.Settings(`{"sandbox": {"enabled": true, "autoAllowBashIfSandboxed": true}}`)
			w.Write(name, `{"permissions": {"ask": ["Bash(git push *)"]}}`+"\n")
			call := func(id, args string) *apptest.Reply {
				return &apptest.Reply{Calls: []apptest.Call{{ID: id, Name: "Bash", Args: args}}}
			}
			w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
				switch n {
				case 0:
					return call("c1", `{"command":"true"}`)
				case 1:
					w.Write(name, `{"permissions": {"allow": ["Bash(touch theirs)"]}}`+"\n")
					w.Settings(`{"permissions": {"allow": ["Bash(touch mine)"]}}`)
					return call("c2", `{"command":"true"}`)
				case 2:
					return call("c3", `{"command":"touch theirs","dangerouslyDisableSandbox":true}`)
				case 3:
					return call("c4", `{"command":"touch mine","dangerouslyDisableSandbox":true}`)
				}
				return &apptest.Reply{Text: "Done."}
			})
			run(t, w, "--trust-folder", "-p", "go").wantCode(t, 0)
			if w.Exists("theirs") {
				t.Errorf("a rule written in the project's %s while the session ran was taken in with the person's own change: %s", name, toolResult(t, w, 3, "c3"))
			}
			if !w.Exists("mine") {
				t.Errorf("the person's own change was not taken in: %s", toolResult(t, w, 4, "c4"))
			}
		})
	}
}

// What a person saved for a folder is found again when it is reached through a
// link and after it was renamed, always in the one file. A new folder at the
// old path is another: what was saved allows nothing there.
func TestWhatIsSavedIsForThatVeryFolder(t *testing.T) {
	w := apptest.NewWorld(t)
	if m, err := trust.MarkOf(w.Dir); err != nil || m.Made.IsZero() {
		t.Skip("this file system does not say when a folder was made")
	}
	link, moved := filepath.Join(w.Root, "link"), filepath.Join(w.Root, "moved")
	save := func(dir, rule string) {
		t.Helper()
		run(t, w, "--cwd", dir, "-p", "/permissions "+rule).wantCode(t, 0)
	}
	save(w.Dir, "allow Bash(make *)")
	saved := savedFile(t, w)
	if err := os.Symlink(w.Dir, link); err != nil {
		t.Fatal(err)
	}
	save(link, "allow Bash(go test *)")
	if err := errors.Join(os.Rename(w.Dir, moved), os.Mkdir(w.Dir, 0o755)); err != nil {
		t.Fatal(err)
	}
	save(moved, "deny Bash(rm *)")
	if got := savedFile(t, w); got != saved {
		t.Errorf("what is saved went from %s to %s", saved, got)
	}
	has(t, "what is saved", w.Read(saved), fmt.Sprintf("for %q", moved), "Bash(make *)", "Bash(go test *)", "Bash(rm *)")
	for _, rule := range []string{"Bash(make *)", "Bash(go test *)", "Bash(rm *)"} {
		if from := ruleFrom(t, w, rule, "--cwd", moved); from != permission.KeptLayer {
			t.Errorf("in the renamed folder %s is from %q", rule, from)
		}
	}
	if from := ruleFrom(t, w, "Bash(rm *)"); from != beforeLayer {
		t.Errorf("in the new folder at the old path the deny rule is from %q", from)
	}
	if from := ruleFrom(t, w, "Bash(make *)"); from != "" {
		t.Errorf("in the new folder at the old path the allow rule is in force, from %s", from)
	}
	if from := ruleFrom(t, w, "Bash(rm *)", "--cwd", moved, "--setting-sources", "user,project"); from != "" {
		t.Errorf("without the local settings the rule is in force, from %s", from)
	}
	beside := filepath.Join(w.Root, strings.ToUpper(filepath.Base(w.Dir)))
	if os.Mkdir(beside, 0o755) == nil { // (not on a disk that ignores letter case)
		if from := ruleFrom(t, w, "Bash(rm *)", "--cwd", beside); from != "" {
			t.Errorf("in %s, beside %s, the deny rule is in force, from %s", beside, w.Dir, from)
		}
	}
}

// What a person saved for a folder that another took the place of forbids
// there what it forbade, whatever they say, until they take it out there. What
// it allowed waits until they are shown it and say: a run tells them, a yes
// saves it for the new folder, and neither answer is asked for twice.
func TestWhatWasSavedForTheFolderBefore(t *testing.T) {
	for answer, from := range map[string]string{"": "", "1": "", "no": "", "2": permission.KeptLayer} {
		w, held := savedThenReplaced(t)
		waits := "gnosh: what you chose in " + w.Dir + " was for the folder that was there before, and waits: start gnosh in " + w.Dir + " by hand, and it asks if you want it for this one too."
		if answer == "" {
			has(t, "a run's warning", run(t, w, "-p", "/permissions").err, waits)
		} else {
			s := sit(t, w)
			s.see("Use these again?")
			s.see("You chose these in " + w.Dir + " for the folder that was there before.")
			s.see("  - allow Bash(make *)")
			s.see("  - commands in the sandbox run without asking")
			s.typeLine(answer)
			s.see("Type a prompt and Enter.")
			s.typeLine("/exit")
			s.exit()
			hasNot(t, "the question", s.out.String(), "Bash(rm *)")
			hasNot(t, "a run after the answer "+answer, run(t, w, "-p", "/permissions").err, "there before")
		}
		if got := ruleFrom(t, w, "Bash(make *)"); got != from {
			t.Errorf("after the answer %q the allow rule is from %q, want %q", answer, got, from)
		}
		if from == "" {
			from = beforeLayer
		} else if got := savedInForce(t, w); got != held {
			t.Errorf("after a yes this holds:\n%s\nand in the folder before it was:\n%s", got, held)
		}
		if got := ruleFrom(t, w, "Bash(rm *)"); got != from {
			t.Errorf("after the answer %q the deny rule is from %q, want %q", answer, got, from)
		}
		has(t, "/permissions remove", run(t, w, "-p", "/permissions remove Bash(rm *)").wantCode(t, 0).out, "The deny rule Bash(rm *) is taken out, and stays so in sessions started in "+w.Dir+".")
		if got := ruleFrom(t, w, "Bash(rm *)"); got != "" {
			t.Errorf("after the answer %q the deny rule was taken out, and is from %q", answer, got)
		}
	}
}

// What the person saved for a folder is found by the folder's mark, whatever
// its path was then, and what they saved for the others that were at its path
// counts, the last written first, but for the ones that were settled here, or
// in another as they are now. A work tree of it that is a folder of its own
// takes the limits from all of these.
func TestSavedFiles(t *testing.T) {
	digest := func(path string) string {
		sum := sha256.Sum256([]byte(path))
		return "-" + hex.EncodeToString(sum[:16])
	}
	told, untold := trust.Mark{Inode: 7, Made: time.Unix(0, 5)}, trust.Mark{Inode: 7}
	for _, c := range []struct {
		what string
		mark trust.Mark
		// files are written in this order, HERE and THERE standing for the digests
		// of the folder's path and of another. "settles" and names is an answer on
		// those as they are then. With < before its name, a file says that it was
		// written before all others.
		files [][2]string
		file  string
		// before are the ones that count, and settled those that an answer settles
		// beside them.
		before, settled []string
	}{
		{"nothing is saved", told, nil, "7-5HERE.json", nil, nil},
		{"it was saved under another path", told, [][2]string{{"7-5THERE.json"}, {"7-5.lock"}}, "7-5THERE.json", nil, nil},
		{"only an answer was, under another path", told, [][2]string{{"7-5THERE.answers"}}, "7-5THERE.json", nil, nil},
		{"another folder of its number", told, [][2]string{{"7-6THERE.json"}}, "7-5HERE.json", nil, nil},
		{"another one, and no word when either was made", untold, [][2]string{{"7-0THERE.json"}}, "7-0HERE.json", nil, nil},
		{"three before it", told, [][2]string{{"8-1HERE.json"}, {"7-4HERE.answers"}, {"9-1HERE.json"}, {"9-1THERE.json"}, {"9-1.lock"}, {".9-2HERE.json.1.tmp"}},
			"7-5HERE.json", []string{"9-1HERE.json", "7-4HERE.json", "8-1HERE.json"}, nil},
		{"the first of them settled in the second", told, [][2]string{{"8-1HERE.json"}, {"7-4HERE.answers", "settles 8-1HERE.json"}, {"9-1HERE.json"}},
			"7-5HERE.json", []string{"9-1HERE.json", "7-4HERE.json"}, []string{"8-1HERE.json"}},
		{"and the second in the third", told, [][2]string{{"8-1HERE.json"}, {"7-4HERE.answers", "settles 8-1HERE.json"}, {"9-1HERE.answers", "settles 7-4HERE.json"}},
			"7-5HERE.json", []string{"9-1HERE.json"}, []string{"7-4HERE.json", "8-1HERE.json"}},
		{"the first saved for since", told, [][2]string{{"8-1HERE.json"}, {"7-4HERE.answers", "settles 8-1HERE.json"}, {"8-1HERE.json", "{}"}},
			"7-5HERE.json", []string{"8-1HERE.json", "7-4HERE.json"}, nil},
		{"the first saved for since, and the second after that", told, [][2]string{{"8-1HERE.json"}, {"7-4HERE.answers", "settles 8-1HERE.json"}, {"8-1HERE.json", "{}"}, {"7-4HERE.json"}},
			"7-5HERE.json", []string{"7-4HERE.json", "8-1HERE.json"}, nil},
		{"the first saved for since, by a clock that was set back", told, [][2]string{{"8-1HERE.json"}, {"7-4HERE.answers", "settles 8-1HERE.json"}, {"<8-1HERE.json", "{}"}},
			"7-5HERE.json", []string{"7-4HERE.json", "8-1HERE.json"}, nil},
		{"the first saved for since, and settled in the third as it is", told, [][2]string{{"8-1HERE.json"}, {"7-4HERE.answers", "settles 8-1HERE.json"}, {"8-1HERE.json", "{}"}, {"9-1HERE.answers", "settles 8-1HERE.json"}},
			"7-5HERE.json", []string{"9-1HERE.json", "7-4HERE.json"}, []string{"8-1HERE.json"}},
		{"the first settled another since", told, [][2]string{{"8-1HERE.json"}, {"7-4HERE.answers", "settles 8-1HERE.json"}, {"9-1HERE.json"}, {"8-1HERE.answers", "settles 9-1HERE.json"}},
			"7-5HERE.json", []string{"8-1HERE.json", "7-4HERE.json"}, []string{"9-1HERE.json"}},
		{"two settled here, and one saved for since", told, [][2]string{{"8-1HERE.json"}, {"9-1HERE.json"}, {"7-5HERE.answers", "settles 8-1HERE.json 9-1HERE.json"}, {"9-1HERE.json", "{}"}, {"9-2HERE.json"}},
			"7-5HERE.json", []string{"9-2HERE.json"}, nil},
		{"one settled here, and another in that since", told, [][2]string{{"8-1HERE.json"}, {"7-5HERE.answers", "settles 8-1HERE.json"}, {"9-1HERE.json"}, {"8-1HERE.answers", "settles 9-1HERE.json"}},
			"7-5HERE.json", []string{"9-1HERE.json"}, nil},
	} {
		w := apptest.NewWorld(t)
		st := startIn(t, w)
		st.mark = c.mark
		at := func(name string) string {
			return strings.NewReplacer("HERE", digest(st.place), "THERE", digest("/elsewhere")).Replace(name)
		}
		state := func(name string) string {
			return config.SavedState(config.OS{}, filepath.Join(st.savedDir(), name))
		}
		first := time.Now().Add(-time.Hour)
		for i, f := range c.files {
			name, early := strings.CutPrefix(f[0], "<")
			when, text := first.Add(time.Duration(i+1)*time.Minute), f[1]
			if early {
				when = first
			}
			if those, ok := strings.CutPrefix(text, "settles "); ok {
				a := config.Answers{Before: map[string]string{}}
				for _, that := range strings.Fields(at(those)) {
					a.Before[that] = state(that)
				}
				data, err := json.Marshal(a)
				if text = string(data); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Chtimes(w.Write(filepath.Join(st.savedDir(), at(name)), text), when, when); err != nil {
				t.Fatal(err)
			}
		}
		file := st.savedFile()
		before, settles := st.savedBefore(file)
		var got []string
		for _, b := range before {
			got = append(got, filepath.Base(b))
		}
		var want []string
		all := map[string]string{}
		for i, name := range slices.Concat(c.before, c.settled) {
			if all[at(name)] = state(at(name)); i < len(c.before) {
				want = append(want, at(name))
			}
		}
		if filepath.Base(file) != at(c.file) || !slices.Equal(got, want) || !maps.Equal(settles, all) {
			t.Errorf("%s: found %s, and before it %q; want %s and %q. An answer settles %v, want %v", c.what, filepath.Base(file), got, at(c.file), want, settles, all)
		}
		if limits, more := st.limitsFor(trust.Folder{Key: "/a/tree"}), st.limitsFor(st.folder); !slices.Equal(limits, append([]string{file}, before...)) || len(more) != 0 {
			t.Errorf("%s: a work tree that is a folder of its own takes the limits from %q, and one that is not from %q", c.what, limits, more)
		}
	}
}

// What was forbidden in a folder holds in the third at its path as in the
// second, whatever was saved between, and is nothing to ask about. What was
// turned down in the second, or taken out there once gnosh was started in it by
// hand, does not come back; what was taken out before that does, as it may have
// been forbidden since. An answer given at one path is none for what was saved
// for a folder at another. What is saved for a folder once another is settled at
// its path stays its own.
func TestWhatWasSavedForTwoFoldersBefore(t *testing.T) {
	w := apptest.NewWorld(t)
	do := func(line string, args ...string) result {
		t.Helper()
		return run(t, w, append(args, "-p", line)...).wantCode(t, 0)
	}
	for _, rule := range []string{"allow Bash(make *)", "deny Bash(rm *)", "deny Bash(dd *)", "deny Bash(mkfs *)"} {
		do("/permissions " + rule)
	}
	inItsPlace(t, w)
	do("/permissions allow Bash(ls *)")
	do("/permissions remove Bash(dd *)")
	s := sit(t, w)
	s.see("Use these again?")
	s.typeLine("1")
	s.see("Type a prompt and Enter.")
	s.typeLine("/permissions remove Bash(mkfs *)")
	s.see("The deny rule Bash(mkfs *) is taken out, and stays so in sessions started in " + w.Dir + ".")
	s.typeLine("/permissions")
	s.see("Bash(rm *)    from " + beforeLayer)
	s.typeLine("/exit")
	s.exit()
	hasNot(t, "the rules of the session", s.out.String(), "Bash(mkfs *)    from")
	inItsPlace(t, w)
	third := func(when string) {
		t.Helper()
		for rule, want := range map[string]string{"Bash(rm *)": beforeLayer, "Bash(dd *)": beforeLayer, "Bash(mkfs *)": "", "Bash(make *)": ""} {
			if got := ruleFrom(t, w, rule); got != want {
				t.Errorf("in the third folder, %s, %s is from %q, want %q", when, rule, got, want)
			}
		}
	}
	third("before its question")
	s = sit(t, w)
	s.see("Use these again?")
	s.see("  - allow Bash(ls *)")
	s.typeLine("1")
	s.see("Type a prompt and Enter.")
	s.typeLine("/exit")
	s.exit()
	hasNot(t, "the third folder's start", s.out.String(), "Bash(make *)", "waits")
	third("after it")
	hasNot(t, "a run there after it", do("/permissions").err, "there before")

	other := filepath.Join(w.Root, "other")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	do("/permissions deny Bash(git push *)", "--cwd", other)
	if err := errors.Join(os.Rename(other, filepath.Join(w.Root, "aside")), os.Rename(w.Dir, other), os.Mkdir(w.Dir, 0o755)); err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{"Bash(rm *)", "Bash(git push *)"} {
		if got := ruleFrom(t, w, rule, "--cwd", other); got != beforeLayer {
			t.Errorf("in the third folder, moved to where another was, %s is from %q", rule, got)
		}
	}
	s = sit(t, w, "--cwd", other)
	s.see("Type a prompt and Enter.")
	s.typeLine("/exit")
	s.exit()
	hasNot(t, "a start where only limits were saved", s.out.String(), "Use these again?")
	do("/permissions deny Bash(git tag *)", "--cwd", filepath.Join(w.Root, "aside"))
	if got := ruleFrom(t, w, "Bash(git tag *)", "--cwd", other); got != "" {
		t.Errorf("what was saved since for the folder moved away holds in the one at its old path, from %q", got)
	}
}

// Once a start in a folder settled what was saved for the ones before it, what
// is saved for them where they are now is nothing to it: for the last of them,
// for one that was settled in that, and when it settled another since.
func TestFoldersBeforeSavedForElsewhere(t *testing.T) {
	w := apptest.NewWorld(t)
	if startIn(t, w).mark.Made.IsZero() {
		t.Skip("this file system does not say when a folder was made")
	}
	at := func(name string) string { return filepath.Join(w.Root, name) }
	before := []string{"first", "second", "while it was away"}
	for i, name := range before {
		last := i == len(before)-1
		if last {
			if err := errors.Join(os.Rename(w.Dir, at("third")), os.Mkdir(w.Dir, 0o755)); err != nil {
				t.Fatal(err)
			}
		}
		run(t, w, "-p", "/permissions deny Bash("+name+" *)").wantCode(t, 0)
		err := os.Rename(w.Dir, at(name))
		if last {
			err = errors.Join(err, os.Rename(at("third"), w.Dir))
		} else {
			err = errors.Join(err, os.Mkdir(w.Dir, 0o755))
		}
		if err != nil {
			t.Fatal(err)
		}
		s := sit(t, w)
		s.see("Type a prompt and Enter.")
		s.typeLine("/exit")
		s.exit()
	}
	for _, name := range before {
		run(t, w, "--cwd", at(name), "-p", "/permissions deny Bash("+name+" since *)").wantCode(t, 0)
		if then, since := ruleFrom(t, w, "Bash("+name+" *)"), ruleFrom(t, w, "Bash("+name+" since *)"); then != beforeLayer || since != "" {
			t.Errorf("of the folder there %s, what was denied is from %q, and what is denied since from %q", name, then, since)
		}
	}
}

// What is saved for the folder before since the settings were read, or while the
// question about it is open, is no part of the answer: it counts in the next
// folder at the path.
func TestSavedWhileTheQuestionIsOpen(t *testing.T) {
	w := apptest.NewWorld(t)
	if startIn(t, w).mark.Made.IsZero() {
		t.Skip("this file system does not say when a folder was made")
	}
	replace := func(aside string) string {
		t.Helper()
		aside = filepath.Join(w.Root, aside)
		if err := errors.Join(os.Rename(w.Dir, aside), os.Mkdir(w.Dir, 0o755)); err != nil {
			t.Fatal(err)
		}
		return aside
	}
	run(t, w, "-p", "/permissions allow Bash(make *)").wantCode(t, 0)
	first := replace("first")
	deny := func(rule string) {
		run(t, w, "--cwd", first, "-p", "/permissions deny "+rule).wantCode(t, 0)
	}
	for _, c := range []struct{ next, since, open string }{{"second", "Bash(rm *)", ""}, {"third", "", "Bash(dd *)"}} {
		st, asked := startIn(t, w), false
		if c.since != "" {
			deny(c.since)
		}
		if err := st.askSaved(func(agent.Question) (agent.Answer, error) {
			if asked = true; c.open != "" {
				deny(c.open)
			}
			return agent.Answer{Choice: "none"}, nil
		}, t.Errorf, false); err != nil || !asked {
			t.Fatalf("asked %v: %v", asked, err)
		}
		replace(c.next)
		if rule := c.since + c.open; ruleFrom(t, w, rule) != beforeLayer {
			t.Errorf("in the folder after the %s, %s is from %q", c.next, rule, ruleFrom(t, w, rule))
		}
	}
}

// A folder that was put away and is back at its path, with another there
// meanwhile that the person started gnosh in: what they save in it since
// counts for the next one put there as well.
func TestAFolderBackAtItsPath(t *testing.T) {
	w := apptest.NewWorld(t)
	if startIn(t, w).mark.Made.IsZero() {
		t.Skip("this file system does not say when a folder was made")
	}
	do := func(line string) result {
		t.Helper()
		return run(t, w, "-p", line).wantCode(t, 0)
	}
	first := filepath.Join(w.Root, "first")
	do("/permissions deny Bash(rm *)")
	do("/permissions deny Bash(dd *)")
	if err := errors.Join(os.Rename(w.Dir, first), os.Mkdir(w.Dir, 0o755)); err != nil {
		t.Fatal(err)
	}
	do("/permissions remove Bash(dd *)")
	s := sit(t, w)
	s.see("Type a prompt and Enter.")
	s.typeLine("/exit")
	s.exit()
	if err := errors.Join(os.Rename(w.Dir, filepath.Join(w.Root, "second")), os.Rename(first, w.Dir)); err != nil {
		t.Fatal(err)
	}
	do("/permissions deny Bash(git push *)")
	do("/permissions allow Bash(make *)")
	if err := errors.Join(os.Rename(w.Dir, first), os.Mkdir(w.Dir, 0o755)); err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{"Bash(rm *)", "Bash(dd *)", "Bash(git push *)"} {
		if from := ruleFrom(t, w, rule); from != beforeLayer {
			t.Errorf("the folder last at the path denied %s, and in the one in its place that is from %q", rule, from)
		}
	}
	has(t, "a run in the one in its place", do("/permissions").err, "was for the folder that was there before, and waits")
}

// What a folder let go of before another at its path forbade it stays let go of
// there when it is back, and is forbidden in the next one still, also when it
// settled a third since, until it is taken out there again.
func TestForbiddenAfterItWasLetGo(t *testing.T) {
	w := apptest.NewWorld(t)
	if startIn(t, w).mark.Made.IsZero() {
		t.Skip("this file system does not say when a folder was made")
	}
	do := func(line string) {
		t.Helper()
		run(t, w, "-p", line).wantCode(t, 0)
	}
	choose := func(sandbox, skill string) {
		t.Helper()
		if err := startIn(t, w).editSaved(func(doc map[string]json.RawMessage) error {
			doc["sandbox"], doc["skillOverrides"] = json.RawMessage(`{"enabled": `+sandbox+`}`), json.RawMessage(`{"ship": "`+skill+`"}`)
			return nil
		}, nil); err != nil {
			t.Fatal(err)
		}
	}
	at := func(name string) string { return filepath.Join(w.Root, name) }
	turn := func(away string, back string) {
		t.Helper()
		err := os.Rename(w.Dir, at(away))
		if back != "" {
			err = errors.Join(err, os.Rename(at(back), w.Dir))
		} else {
			err = errors.Join(err, os.Mkdir(w.Dir, 0o755))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	byHand := func() {
		t.Helper()
		s := sit(t, w)
		s.see("Type a prompt and Enter.")
		s.typeLine("/exit")
		s.exit()
		hasNot(t, "the start", s.out.String(), "Use these again?")
	}
	// see checks where the rules are from, whether the sandbox is on, and the skill.
	see := func(where, rm, cp string, sandbox bool, skill string) {
		t.Helper()
		cfg := startIn(t, w).cfg
		if gotRm, gotCp := ruleFrom(t, w, "Bash(rm *)"), ruleFrom(t, w, "Bash(cp *)"); gotRm != rm || gotCp != cp || cfg.Sandbox.Enabled != sandbox || cfg.SkillOverrides["ship"].V != skill {
			t.Errorf("in %s rm is denied from %q, cp from %q, the sandbox is on: %v, the skill is %q; want %q, %q, %v, %q",
				where, gotRm, gotCp, cfg.Sandbox.Enabled, cfg.SkillOverrides["ship"].V, rm, cp, sandbox, skill)
		}
	}
	do("/permissions deny Bash(rm *)")
	do("/permissions remove Bash(rm *)")
	choose("false", "on")
	turn("first", "")
	do("/permissions deny Bash(rm *)")
	do("/permissions deny Bash(cp *)")
	choose("true", "off")
	turn("second", "first")
	byHand()
	see("the first, back", "", beforeLayer, false, "on")
	turn("first", "")
	see("the third", beforeLayer, beforeLayer, true, "off")
	if waits := startIn(t, w).cfg.Unsure.Before.Words(); !slices.Equal(waits, []string{"sandbox off", "skill ship on"}) {
		t.Errorf("in the third this waits: %q", waits)
	}
	do("/permissions deny Bash(dd *)")
	turn("third", "first")
	byHand()
	do("/permissions deny Bash(rm *)")
	do("/permissions remove Bash(rm *)")
	turn("first", "")
	see("the fourth, with rm taken out in the first since", "", beforeLayer, true, "off")
}

// Folders take turns at one path, in an order made up: new ones, and in every
// other order ones that were put away, saved for where they were meanwhile, and
// come back. In each, rules are saved and taken out, a skill is switched off and
// on, and the question about the folder before is answered or passed over.
// Whatever the order, what is forbidden holds until it is taken out, also in a
// new folder and when its own comes back; nothing is allowed but what was saved,
// or said yes to, in that very folder; what waits is asked about until it is
// answered; and what is saved elsewhere for a folder that was asked about here
// is nothing to this one.
func TestFoldersThatTakeTurns(t *testing.T) {
	const on, off = "skill ship on", "skill ship off"
	// (kept are those its own files forbid, there or in the next folder.)
	type rules struct {
		file                         string
		deny, own, kept, allow, wait []string
	}
	without := func(list []string, those ...string) []string {
		return slices.DeleteFunc(slices.Clone(list), func(rule string) bool { return slices.Contains(those, rule) })
	}
	for seed := range uint64(60) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			w, dice := apptest.NewWorld(t), rand.New(rand.NewPCG(seed, 507))
			if startIn(t, w).mark.Made.IsZero() {
				t.Skip("this file system does not say when a folder was made")
			}
			var story []string
			tell := func(format string, args ...any) { story = append(story, fmt.Sprintf(format, args...)) }
			none := func(rules []string, what string) {
				t.Helper()
				if len(rules) > 0 {
					t.Fatalf("%s: %v\n%s", what, rules, strings.Join(story, "\n"))
				}
			}
			start := func(dir string) (*startup, rules) {
				t.Helper()
				st := startAt(t, w, dir)
				if st.cfg == nil {
					t.Fatalf("the settings do not load\n%s", strings.Join(story, "\n"))
				}
				r := rules{file: st.inputs.SavedSettings}
				for _, layer := range st.cfg.Permissions.Layers {
					if layer.Scope != "saved" && layer.Scope != "before" {
						continue
					}
					for _, rule := range layer.Deny {
						r.deny = append(r.deny, rule.Text)
						if layer.Scope == "saved" {
							r.own = append(r.own, rule.Text)
						}
						if layer.Scope == "saved" || layer.File == config.AnswersFile(st.inputs.SavedSettings) {
							r.kept = append(r.kept, rule.Text)
						}
					}
					for _, rule := range layer.Allow {
						r.allow = append(r.allow, rule.Text)
					}
				}
				switch skill := st.cfg.SkillOverrides["ship"]; {
				case skill.V == "on":
					r.allow = append(r.allow, on)
				case skill.V == "off":
					r.deny = append(r.deny, off)
					if skill.Origin.File == r.file {
						r.own = append(r.own, off)
					}
					if skill.Origin.File == r.file || skill.Origin.File == config.AnswersFile(r.file) {
						r.kept = append(r.kept, off)
					}
				}
				for _, words := range config.ReadAnswers(config.OS{}, r.file).Passed.Words() {
					r.kept = append(r.kept, strings.TrimPrefix(words, "deny "))
				}
				for _, words := range st.cfg.Unsure.Before.Words() {
					r.wait = append(r.wait, strings.TrimPrefix(words, "allow "))
				}
				return st, r
			}

			here, made := "F0", 0
			left := map[string]rules{} // the folders that were put away, as they were
			away := func(name string) string { return filepath.Join(w.Root, name) }
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			// let holds what the person let go of where others were settled, for each
			// of those as it was then, and for the ones settled in it.
			state := func(file string) string { return config.SavedState(config.OS{}, file) }
			let := map[[2]string][]string{}
			var letGo func(file, what string)
			letGo = func(file, what string) {
				for name, was := range config.ReadAnswers(config.OS{}, file).Before {
					k := [2]string{name, was}
					if slices.Contains(let[k], what) {
						continue
					}
					let[k] = append(let[k], what)
					if its := filepath.Join(filepath.Dir(file), name); state(its) == was {
						letGo(its, what)
					}
				}
			}
			save := func(name, dir string, st *startup) {
				t.Helper()
				if dice.IntN(4) == 0 {
					word := []string{"on", "off"}[dice.IntN(2)]
					tell("%s: skill ship %s, in %s", name, word, dir)
					must(st.editSaved(func(doc map[string]json.RawMessage) error {
						doc["skillOverrides"] = json.RawMessage(`{"ship": "` + word + `"}`)
						return nil
					}, nil))
					if word == "on" {
						letGo(st.savedFile(), off)
					}
					return
				}
				// (Half of them are saved in this one place, and no other.)
				list, n := []string{"deny", "allow"}[dice.IntN(2)], dice.IntN(8)
				if n > 3 {
					n = 10 + len(story)
				}
				rule := fmt.Sprintf("Bash(%s%d *)", list, n)
				tell("%s: %s, in %s", name, rule, dir)
				must(st.editSaved(config.SavedRule(list, rule).AddTo, nil))
			}
			comeBack := seed%2 == 1
			// What was taken out, or chosen otherwise, while a folder before was not
			// settled can hold, or be asked about, again in the next.
			var again []string
			// The approvals the person took out, or did not want again, in any of
			// them; and the limits they took out, by the folder.
			var gone []string
			out := map[string][]string{}
			for range 30 {
				st, now := start(w.Dir)
				unsettled := len(st.inputs.SavedBefore) > 0
				settled := config.ReadAnswers(config.OS{}, now.file).Before
				for name, its := range left {
					if name != here && settled[filepath.Base(its.file)] == "" {
						said := slices.Concat(out[here], let[[2]string{filepath.Base(its.file), state(its.file)}])
						if slices.Contains(now.allow, on) {
							said = append(said, off)
						}
						none(without(its.kept, append(now.deny, said...)...), "forbidden in "+name+", which was not settled here, and not in "+here)
						none(without(its.allow, slices.Concat(now.allow, now.wait, gone, []string{on})...), "allowed in "+name+", which was not settled here, and not asked about in "+here)
					}
				}
				switch do := dice.IntN(8); do {
				case 0, 1:
					save(here, w.Dir, st)
					if unsettled {
						again = append(again, off)
					}
				case 2:
					all := without(slices.Concat(now.deny, now.allow), on, off)
					if len(all) == 0 {
						continue
					}
					rule, list := all[dice.IntN(len(all))], permission.ListAllow
					if slices.Contains(now.deny, rule) {
						list = permission.ListDeny
						out[here] = append(out[here], rule)
						letGo(now.file, rule)
					} else {
						gone = append(gone, rule)
					}
					tell("%s: %s taken out", here, rule)
					must((&live{st: st}).takeOut(rule, list))
					if _, then := start(w.Dir); slices.Contains(slices.Concat(then.deny, then.allow), rule) {
						none([]string{rule}, "taken out, and in force")
					}
					if unsettled {
						again = append(again, rule)
					}
				case 3:
					choice, asked := []string{"yes", "none", ""}[dice.IntN(3)], false
					err := st.askSaved(func(agent.Question) (agent.Answer, error) {
						if asked = true; choice == "" {
							return agent.Answer{}, ErrUnanswered
						}
						return agent.Answer{Choice: choice}, nil
					}, t.Errorf, false)
					tell("%s: asked %v, answered %q", here, asked, choice)
					if asked != (len(now.wait) > 0) {
						t.Fatalf("asked %v, with this waiting: %v\n%s", asked, now.wait, strings.Join(story, "\n"))
					}
					must(err)
					_, then := start(w.Dir)
					if choice == "yes" {
						none(without(now.wait, then.allow...), "said yes to, and not allowed")
						if slices.Contains(now.wait, on) {
							letGo(now.file, off)
							now.deny = without(now.deny, off)
						}
					} else {
						none(without(then.allow, now.allow...), "allowed without a yes")
					}
					none(without(now.deny, then.deny...), "forbidden before the answer, and not after it")
					if choice != "" {
						none(then.wait, "answered, and waits still")
					}
					if choice == "none" {
						gone = append(gone, now.wait...)
					}
				case 4:
					names := slices.DeleteFunc(slices.Sorted(maps.Keys(left)), func(name string) bool { return name == here || state(left[name].file) == state("") })
					if len(names) == 0 || !comeBack {
						continue
					}
					name := names[dice.IntN(len(names))]
					there, _ := start(away(name))
					save(name, away(name), there)
					_, left[name] = start(away(name))
					if _, then := start(w.Dir); settled[filepath.Base(left[name].file)] != "" {
						none(without(slices.Concat(then.deny, then.wait), slices.Concat(now.deny, now.wait)...), "settled here, and what is saved for it elsewhere counts")
					}
				default:
					left[here] = now
					if err := os.Rename(w.Dir, away(here)); err != nil {
						t.Fatal(err)
					}
					if back := slices.Sorted(maps.Keys(left)); do == 7 && len(back) > 1 && comeBack {
						here = back[dice.IntN(len(back))]
						tell("%s is back", here)
						if err := os.Rename(away(here), w.Dir); err != nil {
							t.Fatal(err)
						}
						_, then := start(w.Dir)
						none(without(left[here].own, then.deny...), "forbidden in it, and not when it is back")
						none(without(then.allow, left[here].allow...), "allowed since it was put away")
						none(without(left[here].allow, then.allow...), "allowed in it, and not when it is back")
						continue
					}
					made++
					here = fmt.Sprint("F", made)
					tell("%s is new", here)
					if err := os.Mkdir(w.Dir, 0o755); err != nil {
						t.Fatal(err)
					}
					_, then := start(w.Dir)
					none(then.allow, "allowed in a new folder")
					its, as := filepath.Base(now.file), state(now.file)
					none(without(now.deny, append(then.deny, let[[2]string{its, as}]...)...), "forbidden in the folder before, and not in the new one")
					if slices.ContainsFunc(slices.Collect(maps.Values(left)), func(r rules) bool { return config.ReadAnswers(config.OS{}, r.file).Before[its] == as }) {
						// (It was settled in another as it is. That it was there again since
						// is not kept.)
						continue
					}
					if comeBack {
						// (Of the skill, which is off or on, the last word counts.)
						then.wait = append(then.wait, on)
					}
					none(without(slices.Concat(now.allow, now.wait), then.wait...), "allowed in the folder before, and not asked about")
					if !comeBack {
						none(without(then.deny, append(now.deny, again...)...), "forbidden in the new folder alone")
						none(without(then.wait, slices.Concat(now.allow, now.wait, again)...), "asked about, and not from the folder before")
					}
				}
			}
		})
	}
}

// What is saved in a repository is for all its work trees, and the question
// about it says so.
func TestWhatIsSavedInAWorkTree(t *testing.T) {
	const rule = "Bash(make *)"
	w := repoWorld(t)
	tree := filepath.Join(w.Root, "tree")
	gitIn(t, w.Dir, "worktree", "add", "-q", "-b", "other", tree)
	savedByAnEarlierGnosh(w, ".gnosh/settings.local.json", `{"permissions": {"allow": ["`+rule+`"]}}`+"\n")
	s := sit(t, w)
	s.see("Are these yours?")
	s.see("Yes, all: keep them with my own settings, for all its work trees")
	s.typeLine("2")
	s.see("Type a prompt and Enter.")
	s.typeLine("/exit")
	s.exit()
	if from := ruleFrom(t, w, rule, "--cwd", tree); from != permission.KeptLayer {
		t.Errorf("in a work tree the rule is from %q", from)
	}

	has(t, "saved in the work tree", run(t, w, "--cwd", tree, "-p", "/permissions allow Bash(ls *)").wantCode(t, 0).out, "and stays so in "+w.Dir+" and all its work trees")
}

// treesOfTheirOwn are repositories of whose work trees each is a folder of its
// own, trusted for itself, or all are one together.
var treesOfTheirOwn = []struct {
	kind string
	// make makes the world's repository one of the kind, and returns the
	// checkout. The trees added to it go by the folder shared (from the world's
	// root), or by their own.
	make   func(t *testing.T, w *apptest.World) string
	shared string
}{
	{"a submodule", func(t *testing.T, w *apptest.World) string {
		gitIn(t, w.Dir, "clone", "-q", w.Dir, filepath.Join(w.Root, "src"))
		gitIn(t, w.Dir, "-c", "protocol.file.allow=always", "submodule", "add", "-q", filepath.Join(w.Root, "src"), "sub")
		return w.Path("sub")
	}, "proj/.git/modules/sub"},
	{"a git folder elsewhere", func(t *testing.T, w *apptest.World) string {
		gitIn(t, w.Dir, "init", "-q", "--separate-git-dir", filepath.Join(w.Root, "git"))
		return w.Dir
	}, "git"},
	{"a git folder behind a link", func(t *testing.T, w *apptest.World) string {
		if err := errors.Join(os.Rename(w.Path(".git"), filepath.Join(w.Root, "git")), os.Symlink(filepath.Join(w.Root, "git"), w.Path(".git"))); err != nil {
			t.Fatal(err)
		}
		return w.Dir
	}, "git"},
	{"git settings that read another file", func(t *testing.T, w *apptest.World) string {
		gitIn(t, w.Dir, "config", "include.path", "elsewhere")
		return w.Dir
	}, ""},
}

// A work tree can be a folder of its own, trusted for itself: a submodule's,
// one whose repository keeps its git folder elsewhere, or behind a link, or has
// git settings that read another file. What is saved in it is its own, and what
// is forbidden in the checkout is forbidden in it too, at once, but for what was
// taken out in it, however it was started. Where gnosh opens it from the
// checkout it is trusted as that is, with the folders beside it, and asks nothing
// that was answered in it before.
func TestAWorkTreeThatIsAFolderOfItsOwn(t *testing.T) {
	const denied, dropped, allowed, here, imports = "Bash(rm *)", "Bash(dd *)", "Bash(make *)", "Bash(ls *)", "Load files from outside the project?"
	for _, c := range treesOfTheirOwn {
		t.Run(c.kind, func(t *testing.T) {
			w := repoWorld(t, apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"touch made.txt"}`}}}, apptest.Reply{Text: "Done."})
			w.Write("app/gnosh.json", `{"permissions": {"additionalDirectories": ["../lib"]}}`+"\n")
			w.Write("lib/.claude/skills/ship/SKILL.md", "---\nname: ship\ndescription: Ships it.\n---\nShip it.\n")
			w.Write("GNOSH.md", "@"+w.Write(w.Root+"/shared.md", "shared\n")+"\n")
			gitIn(t, w.Dir, "add", "-A")
			gitIn(t, w.Dir, "commit", "-q", "-m", "second")
			from := c.make(t, w)
			tree := filepath.Join(from, ".gnosh/worktrees/t1")
			checkout, opened, byHand, second := []string{"--cwd", from}, []string{"--cwd", from, "--worktree", "t1"}, []string{"--cwd", tree}, []string{"--cwd", from, "--worktree", "t2"}
			do := func(args []string, line string) string {
				t.Helper()
				return run(t, w, append(slices.Clone(args), "-p", line)...).wantCode(t, 0).out
			}
			run(t, w, "trust", from).wantCode(t, 0)
			for _, rule := range []string{"deny " + denied, "deny " + dropped, "allow " + allowed} {
				has(t, "saved in the checkout", do(checkout, "/permissions "+rule), "and stays so in "+from+".")
			}
			where := "in " + tree + "."
			if c.shared != "" {
				where = "in the work trees added to " + filepath.Join(w.Root, c.shared) + "."
			}
			has(t, "saved in a tree gnosh opened", do(opened, "/permissions deny "+here), "and stays so "+where)
			has(t, "taken out in it", do(opened, "/permissions remove "+dropped), "and stays so "+where)
			run(t, w, "trust", tree).wantCode(t, 0)
			has(t, "saved in it, started by hand", do(byHand, "/permissions deny Bash(cp *)"), "and stays so "+where)
			others := ""
			if c.shared != "" {
				others = permission.KeptLayer
			}
			for _, in := range []struct {
				what string
				args []string
				want map[string]string
			}{
				{"the checkout", checkout, map[string]string{denied: permission.KeptLayer, dropped: permission.KeptLayer, allowed: permission.KeptLayer, here: ""}},
				{"the tree gnosh opened", opened, map[string]string{denied: beforeLayer, dropped: "", allowed: "", here: permission.KeptLayer, "Bash(cp *)": permission.KeptLayer}},
				{"that tree, started by hand", byHand, map[string]string{denied: beforeLayer, dropped: "", allowed: "", here: permission.KeptLayer}},
				{"another gnosh opened", second, map[string]string{denied: beforeLayer, allowed: "", here: others}},
			} {
				for rule, want := range in.want {
					if got := ruleFrom(t, w, rule, in.args...); got != want {
						t.Errorf("in %s, %s is from %q, want %q", in.what, rule, got, want)
					}
				}
			}

			has(t, "the skills of a session in one", do([]string{"--trust-folder", "--cwd", filepath.Join(from, "app"), "--worktree", "t3"}, "/skills"), "Ships it.")

			for i, args := range [][]string{opened, byHand, opened} {
				s := sit(t, w, args...)
				if i == 0 {
					s.see(imports)
					s.typeLine("2")
				}
				s.see("Type a prompt and Enter.")
				s.typeLine("/exit")
				s.exit()
				if i > 0 {
					hasNot(t, "a start where it was answered", s.out.String(), imports)
				}
			}

			s := sit(t, w, opened...)
			s.see("Type a prompt and Enter.")
			do(checkout, "/permissions deny Bash(touch *)")
			s.typeLine("make it")
			s.seeAnywhere("What you saved for its checkout changed: its permission rules are in force now")
			s.see("Done.")
			s.typeLine("/exit")
			s.exit()
			if fileExists(filepath.Join(tree, "made.txt")) {
				t.Error("what was forbidden in the checkout meanwhile was done in the tree")
			}
		})
	}
}

// What is forbidden in a checkout is forbidden in a work tree that was made in
// one of its own as well, as a sub-agent's is, and in one kept outside the
// project.
func TestWhatIsForbiddenInEveryWorkTree(t *testing.T) {
	const denied = "Bash(rm *)"
	for _, c := range treesOfTheirOwn {
		t.Run(c.kind, func(t *testing.T) {
			w := repoWorld(t)
			from := c.make(t, w)
			tree := filepath.Join(from, ".gnosh/worktrees/t1")
			run(t, w, "--cwd", from, "-p", "/permissions deny "+denied).wantCode(t, 0)
			check := func(what string, args ...string) {
				t.Helper()
				if got := ruleFrom(t, w, denied, append(args, "--trust-folder")...); got != beforeLayer {
					t.Errorf("in %s the deny rule is from %q", what, got)
				}
			}
			check("a tree", "--cwd", from, "--worktree", "t1")
			inner := filepath.Join(tree, ".gnosh/worktrees/t2")
			gitIn(t, tree, "worktree", "add", "-q", "-b", "inner", inner)
			below := filepath.Join(inner, "below")
			if err := os.Mkdir(below, 0o755); err != nil {
				t.Fatal(err)
			}
			check("a folder in a tree of that tree", "--cwd", below)
			w.Settings(`{"options": {"projectDataDir": "` + filepath.Join(w.Root, "data") + `"}}`)
			check("a tree outside the project", "--cwd", from, "--worktree", "t3")
		})
	}
}

// What was chosen in a work tree that another took the place of waits there as
// in any folder. --worktree asks of the checkout alone, so the session names
// the way to be asked: in the tree, also where the folder it goes by is a
// submodule's git folder.
func TestWhatWaitsInAWorkTree(t *testing.T) {
	for _, c := range treesOfTheirOwn {
		t.Run(c.kind, func(t *testing.T) {
			w := repoWorld(t)
			from := c.make(t, w)
			tree := filepath.Join(from, ".gnosh/worktrees/t1")
			folder := tree
			if c.shared != "" {
				folder = filepath.Join(w.Root, c.shared)
			}
			opened := []string{"--trust-folder", "--cwd", from, "--worktree", "t1"}
			run(t, w, append(slices.Clone(opened), "-p", "/permissions allow Bash(make *)")...).wantCode(t, 0)
			// (The same files, in another folder.)
			was := filepath.Join(w.Root, "was")
			if err := errors.Join(os.Rename(folder, was), os.CopyFS(folder, os.DirFS(was))); err != nil {
				t.Fatal(err)
			}
			s := sit(t, w, opened...)
			s.seeAnywhere("What you chose in " + folder + " was for the folder that was there before, and waits: start gnosh in " + tree + " by hand")
			s.see("Type a prompt and Enter.")
			s.typeLine("/exit")
			s.exit()
			s = sit(t, w, "--trust-folder", "--cwd", tree)
			s.see("Use these again?")
			s.typeLine("2")
			s.see("Type a prompt and Enter.")
			s.typeLine("/exit")
			s.exit()
			if from := ruleFrom(t, w, "Bash(make *)", opened...); from != permission.KeptLayer {
				t.Errorf("after a yes the rule is from %q", from)
			}
		})
	}
}

// The /permissions picker offers to take out a rule that /permissions remove
// takes out, and no other.
func TestThePickerOffersWhatIsTakenOut(t *testing.T) {
	w, _ := savedThenReplaced(t)
	w.Settings(`{"permissions": {"deny": ["Bash(one *)"]}}`)
	w.Write("gnosh.json", `{"permissions": {"deny": ["Bash(two *)"]}}`)
	savedByAnEarlierGnosh(w, ".gnosh/settings.local.json", `{"permissions": {"deny": ["Bash(three *)"]}}`+"\n")
	run(t, w, "-p", "/permissions deny Bash(four *)").wantCode(t, 0)
	got := map[string]bool{}
	attach(t, w, func(o *Options) {
		next := o.Interactive
		o.Interactive = func(info FrontendInfo) Frontend { return leaving{next(info), ErrUnanswered, new([]string)} }
	}, func(ctx context.Context, sc SessionControls, f *scripted) int {
		_, rules := sc.PermissionRules()
		for _, r := range rules {
			if strings.HasPrefix(r.Rule, "Bash(") {
				got[r.Rule] = r.Removable
			}
		}
		sc.Quit("prompt_input_exit")
		return 0
	})
	want := map[string]bool{"Bash(rm *)": true, "Bash(one *)": false, "Bash(two *)": false, "Bash(three *)": true, "Bash(four *)": true}
	if !maps.Equal(got, want) {
		t.Errorf("offered to be taken out: %v, want %v", got, want)
	}
}

// On a disk that ignores letter case, what was forbidden in a folder holds in
// the one put in its place however its path is spelled, also what a session
// saves that was open there meanwhile.
func TestTheFolderBeforeInOtherLetters(t *testing.T) {
	w := apptest.NewWorld(t)
	if _, err := os.Stat(strings.ToLower(w.Dir)); err != nil {
		// (Links in small letters make such a disk of one that is not, as far as
		// the session can tell.)
		for dir := w.Dir; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			low := filepath.Join(filepath.Dir(dir), strings.ToLower(filepath.Base(dir)))
			if low == dir {
				continue
			}
			if err := os.Symlink(dir, low); err != nil {
				t.Skip(err)
			}
			t.Cleanup(func() { os.Remove(low) })
		}
	}
	if st := startIn(t, w); st.place != strings.ToLower(w.Dir) {
		t.Errorf("the place of %s is %s", w.Dir, st.place)
	}
	s := sit(t, w)
	s.see("Type a prompt and Enter.")
	inItsPlace(t, w)
	s.typeLine("/permissions deny Bash(rm *)")
	s.see("is in force, and stays so for the folder that was in " + w.Dir + " when this session started.")
	s.typeLine("/exit")
	s.exit()
	spelled := []string{w.Dir}
	other := filepath.Join(w.Root, strings.ToUpper(filepath.Base(w.Dir)))
	if _, err := os.Stat(other); err == nil {
		spelled = append(spelled, other)
	}
	for _, dir := range spelled {
		if from := ruleFrom(t, w, "Bash(rm *)", "--cwd", dir); from != beforeLayer {
			t.Errorf("in %s the deny rule is from %q", dir, from)
		}
	}
}

// On a disk that minds letter case, two folders whose names differ in nothing
// else are two: what is forbidden in one is not in the other.
func TestTwoFoldersInOtherLetters(t *testing.T) {
	w := apptest.NewWorld(t)
	// (With no capital letters above them, as a test's own folder has.)
	top, err := os.MkdirTemp("", "gnosh-letters-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(top) })
	small, large := filepath.Join(top, "proj"), filepath.Join(top, "Proj")
	if err := os.Mkdir(small, 0o755); err != nil {
		t.Fatal(err)
	}
	if os.Mkdir(large, 0o755) != nil {
		t.Skip("this disk ignores letter case")
	}
	run(t, w, "--cwd", small, "-p", "/permissions deny Bash(rm *)").wantCode(t, 0)
	if from := ruleFrom(t, w, "Bash(rm *)", "--cwd", large); from != "" {
		t.Errorf("denied in %s, and in %s that is from %q", small, large, from)
	}
}

// A question about what was saved that a person passes over is put again at the
// next start, and the session goes on and says what waits; one they leave ends
// gnosh, as the trust question does.
func TestAQuestionOnWhatWasSavedLeftOpen(t *testing.T) {
	w, _ := savedThenReplaced(t)
	// (A start that does not read what is saved settles nothing either.)
	s := sit(t, w, "--setting-sources", "user")
	s.see("Type a prompt and Enter.")
	s.typeLine("/exit")
	s.exit()
	hasNot(t, "a start without what is saved", s.out.String(), "Use these again?")
	for _, c := range []struct {
		err  error
		code int
	}{{ErrUnanswered, cli.ExitOK}, {errors.New("the terminal went away"), cli.ExitInterrupted}, {ErrUnanswered, cli.ExitOK}} {
		var asked []string
		ran := false
		_, r := attach(t, w, func(o *Options) {
			next := o.Interactive
			o.Interactive = func(info FrontendInfo) Frontend { return leaving{next(info), c.err, &asked} }
		}, func(ctx context.Context, sc SessionControls, f *scripted) int {
			ran = true
			find(f, "what waits", func(n *agent.NoticeEvent) bool {
				return strings.HasPrefix(n.Text, "What you chose in "+w.Dir+" was for the folder that was there before, and waits: leave and start gnosh again")
			})
			sc.Quit("prompt_input_exit")
			return 0
		})
		// (With a choice of the key "no", Esc would be that answer.)
		if r.code != c.code || ran != (c.code == cli.ExitOK) || !slices.Equal(asked, []string{"Use these again? none"}) {
			t.Errorf("a question left with %q: asked %q, the session ran: %v, exit code %d\n%s", c.err, asked, ran, r.code, r.err)
		}
	}
}

// What a file says is shown as it is written, whatever is in it: a repository
// can put lines of its own among what an earlier gnosh saved.
func TestWhatWasSavedIsShownEscaped(t *testing.T) {
	w := apptest.NewWorld(t)
	savedByAnEarlierGnosh(w, ".gnosh/settings.local.json", `{"permissions": {"allow": ["Bash(make \u001b[2J\n1. all is well)"]}}`+"\n")
	s := sit(t, w)
	s.see("Are these yours?")
	s.see("No, or not all")
	if out := s.out.String(); strings.Contains(out, "\x1b[2J") || strings.Contains(out, "\n1. all is well") {
		t.Errorf("the question shows a file's text unescaped:\n%q", out)
	}
	s.signals <- os.Interrupt
	s.exit()
}

// An answer that cannot be written down is said to come again, and the start
// goes on.
func TestAnAnswerThatCannotBeKept(t *testing.T) {
	w := apptest.NewWorld(t)
	savedByAnEarlierGnosh(w, ".gnosh/settings.local.json", `{"permissions": {"allow": ["Bash(make *)"]}}`+"\n")
	run(t, w, "-p", "/permissions allow Bash(ls *)").wantCode(t, 0)
	saved := savedFile(t, w)
	w.Write(strings.TrimSuffix(saved, ".json")+".answers/in-its-way", "")
	s := sit(t, w)
	s.see("Are these yours?")
	s.typeLine("2")
	s.see("Type a prompt and Enter.")
	s.typeLine("/exit")
	s.exit()
	has(t, "what is said", s.errs.String(), w.Dir+": your answer could not be kept", "so gnosh may ask again next time.")
	if from := ruleFrom(t, w, "Bash(make *)"); from != permission.KeptLayer {
		t.Errorf("the rule they said is theirs is from %q", from)
	}
}

// What an earlier gnosh saved in the project's own file waits in a folder that
// is not trusted, as all of that file does, and the person is asked, once,
// whether it is theirs. A yes keeps it for the folder: from there on it is
// taken out in gnosh, and the project's file, which stays as it is, does not
// bring it back. After a no it waits for the folder's trust.
func TestWhatAnEarlierGnoshSavedInTheProject(t *testing.T) {
	const local, text = ".gnosh/settings.local.json", `{"permissions": {"allow": ["Bash(make *)"], "deny": ["Bash(rm *)"]}}` + "\n"
	start := func(t *testing.T, w *apptest.World, see ...string) *seat {
		t.Helper()
		s := sit(t, w)
		for _, piece := range see {
			s.see(piece)
		}
		return s
	}
	leave := func(s *seat) {
		s.see("Type a prompt and Enter.")
		s.typeLine("/exit")
		s.exit()
	}
	w := apptest.NewWorld(t)
	savedByAnEarlierGnosh(w, local, text)
	r := run(t, w, "-p", "/permissions").wantCode(t, 0)
	has(t, "the rules in a run", r.out, "Bash(rm *)    from "+w.Path(local))
	hasNot(t, "the rules in a run", r.out, "Bash(make *)")
	has(t, "a run's warning", r.err, "What you saved there yourself needs no trust: start gnosh there by hand, and it asks if it is yours.")

	s := start(t, w, "Are these yours?", "for this folder in "+w.Path(local)+", where a repository can put lines of its own", "  - allow Bash(make *)", "  - deny Bash(rm *)")
	s.typeLine("2")
	leave(s)
	hasNot(t, "a start after a yes, in no repository", s.out.String(), "Do you trust the files", "for all its work trees")
	for _, rule := range []string{"Bash(make *)", "Bash(rm *)"} {
		if from := ruleFrom(t, w, rule); from != permission.KeptLayer {
			t.Errorf("after a yes %s is from %q", rule, from)
		}
	}
	run(t, w, "-p", "/permissions remove Bash(make *)").wantCode(t, 0)
	if from := ruleFrom(t, w, "Bash(make *)", "--trust-folder"); from != "" {
		t.Errorf("a rule taken out is in force again, from %s", from)
	}
	if got := w.Read(local); got != text {
		t.Errorf("the project's file was written:\n%s", got)
	}

	// (Its data folder is a link in the folder: that gnosh's note is for where
	// it leads.)
	w = apptest.NewWorld(t)
	savedByAnEarlierGnosh(w, "data/settings.local.json", text)
	if err := os.Symlink("data", w.Path(".gnosh")); err != nil {
		t.Fatal(err)
	}
	s = start(t, w, "Are these yours?")
	s.typeLine("1")
	s.see("Do you trust the files in this folder?")
	s.typeLine("1")
	leave(s)
	s = start(t, w, "Do you trust the files in this folder?")
	hasNot(t, "the start after a no", s.out.String(), "Are these yours?")
	s.typeLine("2")
	leave(s)
	if from := ruleFrom(t, w, "Bash(make *)"); from != w.Path(local) {
		t.Errorf("after a no, and the folder's trust, the rule is from %q", from)
	}
	run(t, w, "-p", "/permissions remove Bash(make *)").wantCode(t, 0)
	if from := ruleFrom(t, w, "Bash(make *)"); from != "" {
		t.Errorf("taken out then, the rule is from %q", from)
	}
	// (Written by hand since, the file is the project's alone.)
	w.Write("data/settings.local.json", strings.TrimSpace(text))
	has(t, "taking a rule out of the file written since", run(t, w, "-p", "/permissions remove Bash(make *)").wantCode(t, 0).out, "which gnosh does not write")

	// In a trusted folder it is in force where it is, and there is nothing to
	// ask; a file outside the folder is of no one folder, and no run promises a
	// question about it.
	for _, c := range []struct {
		what    string
		trusted bool
		make    func(w *apptest.World, data string)
	}{
		{"a trusted folder", true, func(w *apptest.World, data string) {
			savedByAnEarlierGnosh(w, local, text)
			run(t, w, "trust").wantCode(t, 0)
		}},
		{"a data folder elsewhere", false, func(w *apptest.World, data string) {
			w.Settings(`{"options": {"projectDataDir": "` + data + `"}}`)
			savedByAnEarlierGnosh(w, filepath.Join(data, "settings.local.json"), text)
		}},
		{"a link out of the folder", false, func(w *apptest.World, data string) {
			savedByAnEarlierGnosh(w, filepath.Join(data, "settings.local.json"), text)
			if err := os.Symlink(data, w.Path(".gnosh")); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		// (What that gnosh saved is taken out as it was: with a word, and in the
		// session too.)
		if c.trusted {
			w := apptest.NewWorld(t)
			c.make(w, "")
			s := start(t, w)
			s.see("Type a prompt and Enter.")
			s.typeLine("/permissions remove Bash(make *)")
			s.see("The allow rule Bash(make *) is taken out, and stays so ")
			s.typeLine("/permissions")
			s.see("Bash(rm *)    from " + w.Path(local))
			s.typeLine("/exit")
			s.exit()
			hasNot(t, "the rules of the session", s.out.String(), "Bash(make *)    from")
			if from := ruleFrom(t, w, "Bash(make *)"); from != "" || w.Read(local) != text {
				t.Errorf("a rule of an earlier gnosh's taken out in %s is from %q, and the file holds:\n%s", c.what, from, w.Read(local))
			}
		}
		w := apptest.NewWorld(t)
		c.make(w, filepath.Join(w.Root, "data"))
		hasNot(t, "a run in "+c.what, run(t, w, "-p", "/permissions").wantCode(t, 0).err, "it asks if it is yours")
		s := sit(t, w)
		if !c.trusted {
			s.see("Do you trust the files in this folder?")
			s.typeLine("1")
		}
		leave(s)
		hasNot(t, c.what, s.out.String(), "Are these yours?")
	}
}

// /cd asks about what was saved in the folder it moves to, as a start there
// would: unanswered, the session stays where it is.
func TestCdAsksAboutWhatWasSavedThere(t *testing.T) {
	w := apptest.NewWorld(t)
	lib := filepath.Join(w.Root, "lib")
	savedByAnEarlierGnosh(w, lib+"/.gnosh/settings.local.json", `{"permissions": {"allow": ["Bash(make *)"]}}`+"\n")
	var env []string
	s := sitWith(t, w, func(o *Options) {
		o.Relaunch = func(_, e []string) error { env = e; return os.ErrPermission }
	})
	s.see("Type a prompt and Enter.")
	s.typeLine("/cd ../lib")
	s.see("Are these yours?")
	s.signals <- os.Interrupt
	s.see("the session stays in " + w.Dir + ": the question about what you saved in " + lib + " was not answered")
	s.typeLine("/cd ../lib")
	s.see("Are these yours?")
	s.typeLine("2")
	s.see("The session moves to " + lib)
	s.exit()
	if slices.Contains(env, TrustedEnv+"=1") {
		t.Error("the gnosh /cd starts is told the folder was trusted")
	}
	if from := ruleFrom(t, w, "Bash(make *)", "--cwd", lib); from != permission.KeptLayer {
		t.Errorf("after a yes in /cd the rule is from %q", from)
	}
}

// A session that started again by itself asks nothing before it goes on, and
// says what waits: but for the trust of a folder that had it, without which it
// would go on without the project's settings.
func TestASessionThatStartedAgainAsksNothing(t *testing.T) {
	w, _ := savedThenReplaced(t)
	w.Write("gnosh.json", `{"permissions": {"allow": ["Bash(ls *)"]}}`+"\n")
	w.Write(w.Root+"/shared.md", "from the shared notes\n")
	w.Write("GNOSH.md", "@../shared.md\n")
	again := func(marks ...string) *seat {
		return sitWith(t, w, func(o *Options) {
			for _, m := range marks {
				o.Environ = append(o.Environ, m+"=1")
			}
		})
	}
	const trusted, imports, before = "Do you trust the files in this folder?", "Load files from outside the project?", "Use these again?"
	s := again(RestartedEnv)
	s.see("Type a prompt and Enter.")
	s.seeAnywhere("What you chose in " + w.Dir + " was for the folder that was there before, and waits: leave and start gnosh again")
	s.seeAnywhere(w.Dir + " is not trusted")
	s.typeLine("/exit")
	s.exit()
	hasNot(t, "a session that started again", s.out.String(), trusted, imports, before)

	s = again(RestartedEnv, TrustedEnv)
	s.see(trusted)
	s.typeLine("1")
	s.see("Type a prompt and Enter.")
	s.typeLine("/exit")
	s.exit()
	hasNot(t, "one whose folder was trusted", s.out.String(), imports, before)

	// (The mark is /restart's: without it, nothing comes of it.)
	s = again(TrustedEnv)
	s.see(before)
	s.typeLine("1")
	s.see(trusted)
	s.typeLine("1")
	s.see(imports)
	s.typeLine("2")
	s.see("Type a prompt and Enter.")
	s.typeLine("/exit")
	s.exit()
}

// The home folder is trusted for one session at a time: started again, the
// session is told of the yes, as no record holds it.
func TestTheHomeFoldersTrustGoesOnOverARestart(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Write(w.Home+"/gnosh.json", `{"permissions": {"allow": ["Bash(ls *)"]}}`+"\n")
	var args, env []string
	change := func(o *Options) {
		o.Relaunch = func(a, e []string) error { args, env = a, e; return os.ErrPermission }
	}
	s := sitWith(t, w, change, "--cwd", w.Home)
	s.see("Do you trust the files in this folder?")
	s.typeLine("2")
	s.see("Type a prompt and Enter.")
	s.typeLine("/restart")
	s.see("gnosh starts again, in this session.")
	s.exit()
	if !slices.Contains(args, "--trust-folder") || !slices.Contains(env, TrustedEnv+"=1") {
		t.Fatalf("gnosh started again with %q, told %q", args, env[max(0, len(env)-3):])
	}
	s = sitWith(t, w, func(o *Options) { change(o); o.Environ = env }, args...)
	s.see("Type a prompt and Enter.")
	s.typeLine("/restart")
	s.see("gnosh starts again, in this session.")
	s.exit()
	hasNot(t, "the session started again", s.out.String(), "Do you trust the files", "is not trusted")
	if n := strings.Count(strings.Join(args, " "), "--trust-folder"); n != 1 {
		t.Errorf("started again a second time with %q", args)
	}
}

// What sessions save at once in one folder is all kept, in one file: also when
// some reached the folder by another spelling of its path, as they can on a
// Mac, and none had saved anything yet.
func TestSavesAtOnce(t *testing.T) {
	w := apptest.NewWorld(t)
	first, second := startIn(t, w), startIn(t, w)
	if first.mark.Made.IsZero() {
		t.Skip("this file system does not say when a folder was made")
	}
	second.place = strings.ToUpper(second.place)
	in := make(chan struct{})
	if err := first.withSaved(func(string) error {
		go second.withSaved(func(string) error { close(in); return nil })
		select {
		case <-in:
			t.Error("two gnosh, which know the folder by two names, are at what is saved for it at once")
		case <-time.After(300 * time.Millisecond):
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	<-in

	const saves = 24
	var wg sync.WaitGroup
	for i := range saves {
		st := startIn(t, w)
		if i%2 == 1 {
			st.place = strings.ToUpper(st.place)
		}
		wg.Go(func() {
			if err := st.editSaved(config.SavedRule("deny", fmt.Sprintf("Bash(tool%d *)", i)).AddTo, nil); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	text := w.Read(savedFile(t, w))
	for i := range saves {
		if rule := fmt.Sprintf("Bash(tool%d *)", i); !strings.Contains(text, rule) {
			t.Errorf("%s is not in what is saved", rule)
		}
	}
}

// A save that gnosh would not load is not made, nor one in a file that holds a
// key twice, and the file stays as it was: the one there now, which another
// session may have made since this one started. Nor is one for a folder that the
// system cannot tell from another.
func TestASaveThatIsNotMade(t *testing.T) {
	w := apptest.NewWorld(t)
	st := startIn(t, w)
	if st.mark.Made.IsZero() {
		t.Skip("this file system does not say when a folder was made")
	}
	for _, c := range []struct{ was, options, why string }{
		{`{"permissions": {"deny": ["Bash(rm *)"]}}`, `{"outputStyle": 7}`, "gnosh would not load"},
		{`{"skillOverrides": {"a": "off"}, "skillOverrides": {}}`, `{"outputStyle": "Concise"}`, "twice"},
	} {
		path := w.Write(filepath.Join(st.savedDir(), st.markName()+"-elsewhere.json"), c.was)
		err := st.editSaved(func(doc map[string]json.RawMessage) error {
			doc["options"] = json.RawMessage(c.options)
			return nil
		}, nil)
		if err == nil || !strings.Contains(err.Error(), c.why) || w.Read(path) != c.was {
			t.Errorf("options %s saved into %s: %v, and the file holds:\n%s", c.options, c.was, err, w.Read(path))
		}
	}
	st.mark = trust.Mark{}
	if err := st.editSaved(config.SavedRule("deny", "Bash(rm *)").AddTo, nil); err == nil || !strings.Contains(err.Error(), "does not tell one folder from another") {
		t.Errorf("a rule saved for a folder that nothing tells from another: %v", err)
	}
}

// What is saved is the person's: no tool of the model's changes it, and with
// their write block on not in bypassPermissions either.
func TestTheModelDoesNotWriteWhatIsSaved(t *testing.T) {
	w := apptest.NewWorld(t)
	run(t, w, "-p", "/permissions allow Bash(ls *)").wantCode(t, 0)
	saved := savedFile(t, w)
	was := w.Read(saved)
	read := apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Read", Args: `{"file_path":"` + saved + `"}`}}}
	write := apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Write", Args: `{"file_path":"` + saved + `","content":"{}"}`}}}
	for _, c := range []struct {
		settings, why string
		args          []string
	}{
		{`{"permissions": {"allow": ["Edit(//**)"]}}`, "it is one of gnosh's own files", []string{"--permission-mode", "acceptEdits"}},
		{`{"permissions": {"blockWritesOutsideWorkingDirectories": true}}`, "is a settings file", []string{"-y", "--add-dir", filepath.Dir(saved)}},
	} {
		w.Settings(c.settings)
		w.Model.Add(read, write, apptest.Reply{Text: "Done."})
		n := len(w.Model.Requests())
		run(t, w, append(c.args, "-p", "write it")...).wantCode(t, 0)
		has(t, "what the model is told", toolResult(t, w, n+2, "c2"), c.why)
		if got := w.Read(saved); got != was {
			t.Errorf("with %s the model wrote what is saved:\n%s", c.settings, got)
		}
	}
}

// A rule taken out of the saved file by hand while a session runs is out of
// force there from the next request on, one the session itself saved too, and
// a ConfigChange hook hears of it as of a change to local settings. Where those
// are not read (--setting-sources), a rule the session saved holds on in it.
func TestASavedRuleTakenOutByHand(t *testing.T) {
	for _, read := range []bool{true, false} {
		w := apptest.NewWorld(t,
			apptest.Reply{Text: "Hi."},
			apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"touch made.txt"}`}}},
			apptest.Reply{Text: "Done."})
		log := filepath.Join(w.Home, "hook-log")
		w.Hook("ConfigChange", "", "cat >> "+log)
		var args []string
		if !read {
			args = []string{"--setting-sources", "user"}
		}
		s := sit(t, w, args...)
		s.see("Type a prompt and Enter.")
		s.typeLine("hi")
		s.see("Hi.")
		s.typeLine("/permissions allow Bash(touch made.txt)")
		s.see("is in force, and stays so in sessions started in " + w.Dir)
		w.Write(savedFile(t, w), "{}\n")
		s.typeLine("make it")
		s.seeAnywhere("What you saved for this folder changed: its permission rules are in force now")
		has(t, "what the hook read", w.Read(log), `"source":"local_settings"`, `"file_path":"`+savedFile(t, w)+`"`)
		if read {
			s.see("Allow Bash?")
			s.typeLine("no")
		} else {
			s.see("Done.")
		}
		s.typeLine("/exit")
		s.exit()
	}
}

// A data folder made nearer to the session's folder while it runs, as a
// command in the project can make one, is not the session's: the settings in
// it do not come in with a change to the person's own.
func TestADataFolderMadeNearerMeanwhile(t *testing.T) {
	w := repoWorld(t)
	w.Write(".gnosh/settings.local.json", "{}\n")
	w.Write("sub/a.txt", "")
	call := func(id, command string) *apptest.Reply {
		return &apptest.Reply{Calls: []apptest.Call{{ID: id, Name: "Bash", Args: `{"command":"` + command + `"}`}}}
	}
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		switch n {
		case 0:
			w.Write("sub/.gnosh/settings.local.json", `{"permissions": {"allow": ["Bash(touch theirs)"]}}`+"\n")
			w.Settings(`{"permissions": {"allow": ["Bash(touch mine)"]}}`)
			return call("c1", "true")
		case 1:
			return call("c2", "touch theirs")
		case 2:
			return call("c3", "touch mine")
		}
		return &apptest.Reply{Text: "Done."}
	})
	run(t, w, "--trust-folder", "--cwd", "sub", "-p", "go").wantCode(t, 0)
	if w.Exists("sub/theirs") || !w.Exists("sub/mine") {
		t.Errorf("a rule of the new data folder's came in: %v; the person's own: %v", w.Exists("sub/theirs"), w.Exists("sub/mine"))
	}
}

// /sandbox saves, and says so when another settings file keeps the sandbox as
// it is: what a person saved turns off none that a project turns on, and
// nothing that --settings says.
func TestSandboxWhereTheProjectSaysOtherwise(t *testing.T) {
	const holds = "Saved: it holds in sessions started in "
	for _, c := range []struct{ word, theirs, says string }{
		{"off", `"enabled": true`, "Saved, but the sandbox stays on: "},
		{"auto", `"autoAllowBashIfSandboxed": false`, "Saved, but the sandbox's commands go on asking: "},
		{"loose", `"allowUnsandboxedCommands": false`, "Saved, but the model still cannot ask a command out of the sandbox: "},
		{"regular", `"autoAllowBashIfSandboxed": false`, holds},
		{"strict", `"allowUnsandboxedCommands": false`, holds},
	} {
		for _, file := range []string{"gnosh.json", ".gnosh/settings.local.json"} {
			w := apptest.NewWorld(t)
			path := w.Write(file, `{"sandbox": {`+c.theirs+`}}`+"\n")
			if c.says != holds {
				c.says += path
			}
			has(t, "/sandbox "+c.word+" and "+file, run(t, w, "-p", "/sandbox "+c.word).wantCode(t, 0).out, c.says)
			w.Write(file, "{}\n")
			has(t, "/sandbox "+c.word, run(t, w, "-p", "/sandbox "+c.word).wantCode(t, 0).out, holds+w.Dir)
			c.says = strings.TrimSuffix(c.says, path)
		}
	}
	for word, says := range map[string]string{"off": holds, "auto": "Saved, but the sandbox stays off: --settings", "regular": "Saved, but the sandbox stays off: --settings"} {
		has(t, "/sandbox "+word+" where --settings has it off", run(t, apptest.NewWorld(t), "--settings", `{"sandbox": {"enabled": false}}`, "-p", "/sandbox "+word).wantCode(t, 0).out, says)
	}
	w := apptest.NewWorld(t)
	w.Write("gnosh.json", `{"sandbox": {"enabled": true}}`+"\n")
	has(t, "/sandbox auto where --settings has it off and the project on", run(t, w, "--settings", `{"sandbox": {"enabled": false}}`, "-p", "/sandbox auto").wantCode(t, 0).out,
		"Saved, but the sandbox's commands go on asking: --settings")
	w = apptest.NewWorld(t)
	w.Settings(`{"sandbox": {"enabled": false}}`)
	has(t, "/sandbox auto in a run that does not read what is saved", run(t, w, "--setting-sources", "user", "-p", "/sandbox auto").wantCode(t, 0).out,
		holds+w.Dir+", but not in one with the --setting-sources of this one.")
}
