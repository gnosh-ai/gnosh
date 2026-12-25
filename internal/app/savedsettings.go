package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/cli"
	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/filelock"
	"github.com/gnosh-ai/gnosh/internal/permission"
	"github.com/gnosh-ai/gnosh/internal/trust"
)

// This file keeps what the person saves for a folder inside gnosh: an
// approval kept at a question, /permissions, /output-style, /sandbox and
// /skills. It is theirs whether they trust the folder or not, so it is kept
// where nothing in the folder can write: in their own state directory, in a
// settings file for that very folder. gnosh writes no settings file in a
// project (config/saved.go says why).

// beforeLayer names, as permission.KeptLayer does, the rules the person saved
// for the folder before the session's, or for its checkout (config.LayerBefore):
// those that forbid something, which hold here too (config.Saved.Limits).
var beforeLayer = config.LayerBefore.String()

// startupIn is the start of a session in the folder, before its config is
// read.
func (p *program) startupIn(inv cli.Invocation, folder trust.Folder) *startup {
	st := &startup{p: p, inv: inv}
	st.in(folder)
	return st
}

// in makes folder the one the session starts in.
func (st *startup) in(folder trust.Folder) {
	st.folder, st.gitPrograms, st.place = folder, trust.GitPrograms(folder), folder.Key
	st.mark, _ = trust.MarkOf(folder.Key)
	// (On a disk that ignores letter case, as a Mac's does, every spelling of
	// the path is this one. That is seen now: another folder can take the place
	// while the session runs.)
	low := strings.ToLower(folder.Key)
	if m, err := trust.MarkOf(low); err == nil && m.Same(st.mark) {
		st.place = low
	}
	// A work tree gnosh made lies in its checkout, which can be another folder
	// than the tree is: what is forbidden there is forbidden in it, whoever
	// starts gnosh in it.
	st.savedLimits = nil
	if trees := outerTrees(folder.Root, ownDir); trees != "" {
		if of, err := trust.Resolve(filepath.Dir(filepath.Dir(trees)), st.p.home); err == nil {
			st.savedLimits = st.p.startupIn(st.inv, of).limitsFor(folder)
		}
	}
}

// limitsFor gives the files of which what forbids something holds in tree, a
// work tree of the session's folder, too (config.Inputs.SavedLimits). Where the
// two are one folder, as most often, tree reads what is saved as its own.
func (st *startup) limitsFor(tree trust.Folder) []string {
	saved := st.savedFile()
	if tree.Key == st.folder.Key || saved == "" {
		return st.savedLimits
	}
	before, _ := st.savedBefore(saved)
	return slices.Concat([]string{saved}, before, st.savedLimits)
}

// savedDir is the folder of the files of saved settings. markName is what the
// names of this folder's begin with, its mark, and placeName what those of
// every folder first saved for at its path end with.
func (st *startup) savedDir() string { return filepath.Join(st.p.stateDir(), "saved-settings") }

func (st *startup) placeName() string {
	sum := sha256.Sum256([]byte(st.place))
	return "-" + hex.EncodeToString(sum[:16])
}

func (st *startup) markName() string {
	made := int64(0)
	if !st.mark.Made.IsZero() {
		made = st.mark.Made.UnixNano()
	}
	return fmt.Sprintf("%d-%d", st.mark.Inode, made)
}

// savedFile is the file of what the person saved for the session's folder (a
// repository's is for all of it, its work trees too), there or not yet; none
// where the system does not tell one folder from another. Its name is the
// folder's mark and a digest of its path, so that it is found again when the
// folder was renamed or is reached by another name, and never for another
// folder put at its path. It is looked for each time: a session that reached
// the folder by another name may have made it since.
func (st *startup) savedFile() string {
	if st.mark.Inode == 0 {
		return ""
	}
	name := st.markName() + st.placeName()
	entries, _ := os.ReadDir(st.savedDir())
	for _, e := range entries {
		// (Where the system does not say when a folder was made, its number
		// alone tells it from no folder of another path. The lock is named for
		// the mark only.)
		if strings.HasPrefix(e.Name(), st.markName()+"-") && !st.mark.Made.IsZero() {
			name, _, _ = strings.Cut(e.Name(), ".")
		}
	}
	return filepath.Join(st.savedDir(), name+".json")
}

// savedBefore finds the files of what the person saved for the folders that
// were at the path of the session's folder before it, whose own file is file:
// those that count here, the last written first (config.Inputs.SavedBefore),
// and all that an answer settles, with what each holds (config.Answers.Before).
//
// One that was settled here counts no more, and what it settles is nothing to
// this folder. Another does not count while a third settles it as it is now:
// what it forbids that one has, or the person took it out there.
func (st *startup) savedBefore(file string) (before []string, settles map[string]string) {
	if file == "" {
		return nil, nil
	}
	here, written := config.ReadAnswers(config.OS{}, file).Before, map[string]time.Time{}
	entries, _ := os.ReadDir(st.savedDir())
	for _, e := range entries {
		// (The settings or the answers, which can be there alone.)
		stem, _, _ := strings.Cut(e.Name(), ".")
		at := filepath.Join(st.savedDir(), stem+".json")
		if !strings.HasSuffix(stem, st.placeName()) || at == file || here[filepath.Base(at)] != "" {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().After(written[at]) {
			written[at] = info.ModTime()
		}
	}
	settles = map[string]string{}
	for at := range written {
		settles[filepath.Base(at)] = config.SavedState(config.OS{}, at)
	}
	done := map[string]bool{}
	for at := range written {
		for name, held := range config.ReadAnswers(config.OS{}, at).Before {
			if settles[name] == held {
				done[name] = true
			}
		}
	}
	for at := range written {
		if !done[filepath.Base(at)] {
			before = append(before, at)
		}
	}
	slices.SortFunc(before, func(a, b string) int {
		return cmp.Or(written[b].Compare(written[a]), strings.Compare(a, b))
	})
	return before, settles
}

// inputsNow is what the start read its config from, with what is saved for
// the folder now.
func (st *startup) inputsNow() config.Inputs {
	in := st.inputs
	in.SavedSettings = st.savedFile()
	in.SavedBefore, _ = st.savedBefore(in.SavedSettings)
	return in
}

// withSaved runs do with the file of what is saved for the session's folder
// kept from every other gnosh.
func (st *startup) withSaved(do func(path string) error) error {
	if st.mark.Inode == 0 {
		return errors.New("this system does not tell one folder from another that is put in its place, and what is saved is for the one folder")
	}
	if err := os.MkdirAll(st.savedDir(), 0o700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	release, err := filelock.File(ctx, filepath.Join(st.savedDir(), st.markName()+".lock"))
	if err != nil {
		return fmt.Errorf("the settings file is being written by another gnosh: %w", err)
	}
	defer release()
	return do(st.savedFile())
}

// editSaved changes what is saved for the session's folder: change is handed
// the keys of its file, under the folder's lock, and an error from it leaves
// the file as it is. A file gnosh would not load is not written. wrote, when
// not nil, is told of the write and of how the file stood before it.
//
// The file is read as every config file is, so comments a person put in it and
// a comma after a last item do not stop a save; but it is written again whole,
// as plain JSON, and they are not in what is written.
func (st *startup) editSaved(change func(doc map[string]json.RawMessage) error, wrote func(path string, before fileStamp)) error {
	return st.withSaved(func(path string) error {
		before := stampOf(path)
		doc := map[string]json.RawMessage{}
		if data, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(data))) > 0 {
			plain, err := config.StandardJSON(data)
			if err == nil {
				if dup := config.DuplicateKey(plain); dup != "" {
					// (Read last-wins, the first of the two would be lost.)
					return fmt.Errorf("%s holds %q twice, which gnosh does not load, so it was left as it is; take one out", path, dup)
				}
				err = json.Unmarshal(plain, &doc)
			}
			if err != nil {
				return fmt.Errorf("%s is not JSON gnosh can read (%v); it was left as it is", path, err)
			}
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := change(doc); err != nil {
			return fmt.Errorf("%s was left as it is: %w", path, err)
		}
		content, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return err
		}
		content = fmt.Appendf(nil, "// Saved in gnosh for %q.\n%s\n", st.folder.Key, content)
		in := st.inputs
		in.SavedSettings = path
		if _, err := config.CheckWrite(in, path, content); err != nil {
			return fmt.Errorf("gnosh would not load %s with the change in it, so it was not written: %w", path, err)
		}
		if err := config.WriteFileAtomic(path, content, 0o600); err != nil {
			return err
		}
		if wrote != nil {
			wrote(path, before)
		}
		return nil
	})
}

// editSavedSettings is editSaved while the session runs. (What gnosh writes it
// has put in force already, unless the file held a change of the person's that
// was not yet taken in.)
func (l *live) editSavedSettings(change func(doc map[string]json.RawMessage) error) error {
	return l.st.editSaved(change, l.sawOwnWrite)
}

// editSavedRules changes the permission rules saved for the folder: change is
// handed the allow, ask and deny lists.
func (l *live) editSavedRules(change func(lists map[string][]string)) error {
	return l.editSavedSettings(func(doc map[string]json.RawMessage) error {
		perms := map[string]json.RawMessage{}
		if raw, ok := doc["permissions"]; ok {
			if err := json.Unmarshal(raw, &perms); err != nil {
				return fmt.Errorf("its \"permissions\" are not an object (%v)", err)
			}
		}
		names := []string{"allow", "ask", "deny"}
		lists := map[string][]string{}
		for _, name := range names {
			if raw, ok := perms[name]; ok {
				var rules []string
				if err := json.Unmarshal(raw, &rules); err != nil {
					return fmt.Errorf("its \"permissions.%s\" is not a list of rules (%v)", name, err)
				}
				lists[name] = rules
			}
		}
		change(lists)
		for _, name := range names {
			rules := lists[name]
			if _, had := perms[name]; len(rules) == 0 && !had {
				continue
			}
			raw, err := json.Marshal(append([]string{}, rules...))
			if err != nil {
				return err
			}
			perms[name] = raw
		}
		raw, err := json.Marshal(perms)
		doc["permissions"] = raw
		return err
	})
}

// saveRules saves allow rules for the folder.
func (l *live) saveRules(rules []string) error {
	return l.editSavedRules(func(lists map[string][]string) {
		for _, r := range rules {
			if !slices.Contains(lists["allow"], r) {
				lists["allow"] = append(lists["allow"], r)
			}
		}
	})
}

// savedWhere says where what the person saves now holds, for the end of a
// sentence.
func (l *live) savedWhere() string {
	f := l.st.folder
	name := trust.Escape(l.tilde(f.Key))
	now, _ := trust.MarkOf(f.Key)
	switch {
	case !l.st.mark.Same(now):
		return "for the folder that was in " + name + " when this session started"
	case !f.Repo:
		return "in sessions started in " + name
	case f.Key == f.CommonDir:
		// (A submodule's, say, whose checkout is a folder of its own.)
		return "in the work trees added to " + name
	case f.HasWorktrees():
		return "in " + name + " and all its work trees"
	}
	return "in " + name
}

// earlier is what an earlier gnosh of the person's kept in the project's own
// file, and they are to be asked about (config.Unsure): nothing of a file that
// lies outside the folder, which is of no one folder.
func (st *startup) earlier() config.Saved {
	if _, out := trust.LeadsOut(filepath.Dir(st.cfg.Paths.LocalSettings), st.folder.Root); out {
		return nil
	}
	return st.cfg.Unsure.Earlier
}

// askSaved settles, before a session opens in the folder, what gnosh cannot be
// sure the person saved for it (config.Unsure), by showing it and asking, once:
// what they chose for the folders that were here before, but for what forbids
// something, which holds here whatever they say; and what an earlier gnosh kept
// in the project's own file. (In a trusted folder that file is in force as it
// is.) A yes saves it for the folder, and the config is read again after an
// answer; say is told of one that could not be kept. The error is that the
// person left instead of answering; a question they only passed over is put at
// the next start.
func (st *startup) askSaved(ask func(agent.Question) (agent.Answer, error), say func(format string, args ...any), trusted bool) error {
	here := trust.Escape(homeTilde(st.p.home, st.folder.Key))
	put := func(shown, all config.Saved, title, text, no, yes string, note func(a *config.Answers, yes bool)) error {
		text += "\n"
		for _, w := range shown.Words() {
			text += "\n  - " + trust.Escape(w)
		}
		// (No choice has the key "no", which Esc would give: what was passed
		// over is not to be answered so.)
		ans, err := ask(agent.Question{Kind: "trust", Title: title, Text: text,
			Choices: []agent.Choice{{Key: "none", Label: no}, {Key: "yes", Label: yes}}})
		if errors.Is(err, ErrUnanswered) {
			return nil
		} else if err != nil {
			return err
		}
		theirs := ans.Choice == "yes"
		if theirs {
			err = st.editSaved(all.AddTo, nil)
		}
		if err == nil {
			err = st.answer(func(a *config.Answers) { note(a, theirs) })
		}
		if err != nil {
			say("%s: your answer could not be kept (%v), so gnosh may ask again next time.", here, err)
		}
		st.load(st.trusted)
		return nil
	}

	u, settles := st.cfg.Unsure, st.settles
	before := func(a *config.Answers, yes bool) {
		if !yes {
			a.Limits = a.Limits.With(u.Limits)
		}
		a.Passed = a.Passed.With(u.Passed)
		// (One that is settled here stays as it was then.)
		maps.Copy(settles, a.Before)
		a.Before = settles
	}
	if len(u.Before) > 0 {
		// (With what forbids something, which is not shown as it holds either
		// way: a sandbox that is their own again runs commands unasked where
		// they had it so.)
		if err := put(u.Before, u.Before.With(u.Limits), "Use these again?",
			"You chose these in "+here+" for the folder that was there before. The one there now is another: made, restored or moved there since.",
			"No: start without them", "Yes: use them for this one too", before); err != nil || st.cfg == nil {
			return err
		}
	} else if len(u.Limits) > 0 {
		// (Where that cannot be kept, they are read where they are.)
		_ = st.answer(func(a *config.Answers) { before(a, false) })
	}

	shown := st.earlier()
	if trusted || len(shown) == 0 {
		return nil
	}
	yes := "Yes, all: keep them with my own settings"
	if st.folder.HasWorktrees() {
		yes += ", for all its work trees"
	}
	return put(shown, shown, "Are these yours?",
		"An earlier gnosh kept what you saved for this folder in "+trust.Escape(homeTilde(st.p.home, st.cfg.Paths.LocalSettings))+", where a repository can put lines of its own. It holds:",
		"No, or not all: they wait until I trust the folder", yes,
		func(a *config.Answers, yes bool) {
			if yes {
				a.Taken = a.Taken.With(shown)
			} else {
				a.Left = a.Left.With(shown)
			}
		})
}

// answer changes the folder's answers.
func (st *startup) answer(change func(a *config.Answers)) error {
	return st.withSaved(func(path string) error {
		a := config.ReadAnswers(st.inputs.FS, path)
		change(&a)
		data, err := json.MarshalIndent(a, "", "  ")
		if err != nil {
			return err
		}
		return config.WriteFileAtomic(config.AnswersFile(path), append(data, '\n'), 0o600)
	})
}

// takeOut takes a rule off one of the lists saved for the folder, and out of
// what holds there from elsewhere, or is passed on: from a folder before it,
// and from the project's file, where an earlier gnosh kept it.
func (l *live) takeOut(rule string, list permission.List) error {
	err := l.editSavedRules(func(lists map[string][]string) {
		lists[string(list)] = slices.DeleteFunc(lists[string(list)], func(s string) bool {
			r, err := permission.ParseRule(s)
			return s == rule || err == nil && r.String() == rule
		})
	})
	if err != nil {
		return err
	}
	out := config.SavedRule(string(list), rule)
	return l.st.answer(func(a *config.Answers) {
		a.Limits, a.Passed, a.Taken = a.Limits.Without(out), a.Passed.Without(out), a.Taken.With(out)
	})
}

// waits says what of the person's and the project's settings is not in force
// in the folder for want of an answer, and how to have gnosh ask: for a run,
// which nobody attends, and for a session that goes on without asking (one
// that started again), which they leave.
func (st *startup) waits(leave bool) []string {
	again := func(where string) string {
		if leave {
			return "leave and start gnosh again"
		}
		return "start gnosh " + where + " by hand"
	}
	var out []string
	if n := st.decision.Notice; n != "" {
		if len(st.earlier()) > 0 {
			n += " What you saved there yourself needs no trust: " + again("there") + ", and it asks if it is yours."
		}
		out = append(out, n)
	}
	if len(st.cfg.Unsure.Before) > 0 {
		// (Started in a submodule's git folder, which its work trees go by, gnosh
		// takes the repository around it for the folder.)
		out = append(out, fmt.Sprintf("gnosh: what you chose in %s was for the folder that was there before, and waits: %s, and it asks if you want it for this one too.",
			trust.Escape(homeTilde(st.p.home, st.folder.Key)), again("in "+trust.Escape(homeTilde(st.p.home, st.folder.Start)))))
	}
	return out
}
