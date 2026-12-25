package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// What a person saves for a folder inside gnosh (an approval kept at a
// question, /permissions, /output-style, /sandbox, /skills) is kept in their
// own state directory, in a settings file for that folder alone
// (Paths.SavedSettings), and is theirs whether they trust the folder or not.
//
// Until December 2026 gnosh kept it in the project's local settings file, and
// took the whole of that file for the person's while it held what gnosh had
// last written there. A repository can put settings of its own in it: one
// approval saved, and the repository's rules, hooks and sandbox were the
// person's too. That file is the project's now, and gnosh does not write it.
//
// What gnosh cannot be sure the person saved for this very folder (Unsure)
// holds where it forbids something, and the rest waits until they were shown it
// and said (Answers).

// savedKeys is all that gnosh saves for a folder, by the key of a settings
// file and the members below it; with no members named, any.
var savedKeys = []struct {
	key     string
	members []string
}{
	{"permissions", []string{"allow", "ask", "deny"}},
	{"options", []string{"outputStyle"}},
	{"sandbox", []string{"enabled", "autoAllowBashIfSandboxed", "allowUnsandboxedCommands"}},
	{"skillOverrides", nil},
}

// Saved is what a settings file holds of what gnosh saves for a folder
// (savedKeys), thing by thing, and nothing else of the file.
type Saved []savedThing

// savedThing is a rule (Key is "permissions", Name its list), or a choice: what
// the member Name of Key is set to.
type savedThing struct {
	Key   string          `json:"key"`
	Name  string          `json:"name"`
	Value json.RawMessage `json:"value"`
}

// SavedRule is one that holds a rule on one of its lists, however the rule is
// written: Bash(*) is Bash.
func SavedRule(list, rule string) Saved {
	rule = strings.TrimSpace(rule)
	if tool, all := strings.CutSuffix(rule, "(*)"); all && !strings.Contains(tool, "(") {
		rule = tool
	}
	v, _ := json.Marshal(rule)
	return Saved{{"permissions", list, v}}
}

// ReadSaved reads it from a settings file's text.
func ReadSaved(data []byte) (Saved, error) {
	plain, err := StandardJSON(data)
	if err != nil {
		return nil, err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(plain, &doc); err != nil {
		return nil, err
	}
	return savedOf(doc)
}

// savedOf is ReadSaved for a file whose keys were read.
func savedOf(doc map[string]json.RawMessage) (s Saved, err error) {
	for _, k := range savedKeys {
		var all map[string]json.RawMessage
		if doc[k.key] != nil && json.Unmarshal(doc[k.key], &all) != nil {
			return nil, fmt.Errorf("its %q is not an object", k.key)
		}
		names := k.members
		if names == nil {
			names = slices.Sorted(maps.Keys(all))
		}
		for _, name := range names {
			var rules []string
			switch {
			case all[name] == nil:
			case k.key != "permissions":
				s = append(s, savedThing{k.key, name, all[name]})
			case json.Unmarshal(all[name], &rules) != nil:
				return nil, fmt.Errorf("its \"permissions.%s\" is not a list of rules", name)
			}
			for _, r := range rules {
				s = append(s, SavedRule(name, r)...)
			}
		}
	}
	return s, nil
}

// has reports whether s holds the rule t, or makes the choice t makes, the
// same way or another.
func (s Saved) has(t savedThing) bool {
	return slices.ContainsFunc(s, func(h savedThing) bool {
		return h.Key == t.Key && h.Name == t.Name && (t.Key != "permissions" || string(h.Value) == string(t.Value))
	})
}

// Without is what of s have has not, and With is s and what of more it has not.
func (s Saved) Without(have Saved) Saved { return slices.DeleteFunc(slices.Clone(s), have.has) }
func (s Saved) With(more Saved) Saved    { return append(slices.Clip(s), more.Without(s)...) }

// Limits is what of s only takes something away from the agent, whatever else
// is set: a rule that denies or asks, the sandbox and what keeps a command in
// it, a skill the model may not start.
func (s Saved) Limits() Saved {
	return slices.DeleteFunc(slices.Clone(s), func(t savedThing) bool {
		switch t.Key + "." + t.Name {
		case "permissions.ask", "permissions.deny":
			return false
		case "sandbox.enabled":
			return string(t.Value) != "true"
		case "sandbox.autoAllowBashIfSandboxed", "sandbox.allowUnsandboxedCommands":
			return string(t.Value) != "false"
		}
		return t.Key != "skillOverrides" || string(t.Value) != `"off"` && string(t.Value) != `"user-invocable-only"`
	})
}

// AddTo adds it to doc, the keys of a settings file, but for the rules and
// the choices that are there already.
func (s Saved) AddTo(doc map[string]json.RawMessage) error {
	have, err := savedOf(doc)
	if err != nil {
		return err
	}
	for _, t := range s.Without(have) {
		all := map[string]json.RawMessage{}
		if doc[t.Key] != nil {
			_ = json.Unmarshal(doc[t.Key], &all)
		}
		if t.Key == "permissions" {
			var rules []json.RawMessage
			_ = json.Unmarshal(all[t.Name], &rules)
			t.Value, _ = json.Marshal(append(rules, t.Value))
		}
		all[t.Name] = t.Value
		doc[t.Key], _ = json.Marshal(all)
	}
	return nil
}

// sandboxWords says what each of the sandbox's switches means, off and on.
var sandboxWords = map[string]map[bool]string{
	"enabled":                  {false: "sandbox off", true: "sandbox on"},
	"autoAllowBashIfSandboxed": {false: "commands in the sandbox ask", true: "commands in the sandbox run without asking"},
	"allowUnsandboxedCommands": {false: "no command may ask to run outside the sandbox", true: "commands may ask to run outside the sandbox"},
}

// Words says what it holds, in a few words for each thing. They come from
// the file, so they are to be escaped before they are shown.
func (s Saved) Words() (out []string) {
	for _, t := range s {
		var word string
		switch {
		case t.Key == "sandbox":
			word = sandboxWords[t.Name][string(t.Value) == "true"]
		case json.Unmarshal(t.Value, &word) != nil:
			continue
		case t.Key == "permissions":
			word = t.Name + " " + word
		case t.Key == "skillOverrides":
			word = "skill " + t.Name + " " + word
		default:
			word = "output style " + word
		}
		out = append(out, word)
	}
	return out
}

// Unsure is what gnosh cannot be sure the person saved for this very
// folder, and that is not saved for it.
type Unsure struct {
	// Limits and Before they saved for the folders that were at this one's path
	// before it: what forbids something, which is in force here, and the rest,
	// which waits. Passed is what else of theirs forbids something: not here,
	// where the person had said otherwise, but in the folder after this one.
	Limits, Before, Passed Saved
	// Earlier an earlier gnosh saved in the project's local settings file,
	// where the project can have put lines of its own: it is the project's.
	Earlier Saved
}

// Answers is what the person said of what gnosh was not sure of. It is kept
// beside the folder's saved settings (AnswersFile).
type Answers struct {
	// Before names the files of what they saved for the folders that were at
	// this one's path before it, once they were asked, each with its state then
	// (SavedState): they are read here no more, nor, while they stay as they
	// were, for the folder after this one. Limits is what in them forbids
	// something, and holds here though they did not want the rest. Passed is
	// what else in them does, for that next folder (Unsure.Passed).
	Before map[string]string `json:"before,omitempty"`
	Limits Saved             `json:"limits,omitempty"`
	Passed Saved             `json:"passed,omitempty"`
	// Taken is what is not read any more in the project's local settings file,
	// as an earlier gnosh left it: what they said is theirs, which was saved
	// here then, and rules they took out here. Left is what they left there, as
	// the project's.
	Taken Saved `json:"taken,omitempty"`
	Left  Saved `json:"left,omitempty"`
}

// AnswersFile is the file of the answers for the folder whose saved settings
// are in the file saved.
func AnswersFile(saved string) string { return strings.TrimSuffix(saved, ".json") + ".answers" }

// ReadAnswers reads them. One that cannot be read holds none, and the person
// is asked again.
func ReadAnswers(fsys FS, saved string) Answers {
	var a Answers
	data, err := fsys.ReadFile(AnswersFile(saved))
	if err != nil || json.Unmarshal(data, &a) != nil {
		return Answers{}
	}
	return a
}

// SavedState is a digest of what is kept for the folder whose saved settings
// are in the file saved: the settings and the answers.
func SavedState(fsys FS, saved string) string {
	settings, _ := fsys.ReadFile(saved)
	answers, _ := fsys.ReadFile(AnswersFile(saved))
	sum := sha256.Sum256(fmt.Appendf(nil, "%d %s%s", len(settings), settings, answers))
	return hex.EncodeToString(sum[:16])
}

// EarlierSave returns the text of the project's local settings file at path
// while it is as an earlier gnosh of the person's left it, by the digest that
// gnosh noted in the state directory, and nil when it was changed since, or
// no gnosh ever wrote it.
func EarlierSave(fsys FS, stateDir, path string) []byte {
	// (The note is named for the file's real path.)
	real := path
	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		real = filepath.Join(dir, filepath.Base(path))
	}
	name := sha256.Sum256([]byte(real))
	note, err := fsys.ReadFile(filepath.Join(stateDir, "local-writes", hex.EncodeToString(name[:16])))
	if err != nil {
		return nil
	}
	data, err := fsys.ReadFile(path)
	if sum := sha256.Sum256(data); err != nil || strings.TrimSpace(string(note)) != hex.EncodeToString(sum[:]) {
		return nil
	}
	return data
}

// local reads the settings of this one checkout: the project's local file,
// and what the person saved for the folder inside gnosh. That is their own: in
// force whether they trust the folder or not, over what the project says.
func (ld *loader) local() {
	in, p := ld.in, &ld.paths
	var here Saved
	var said Answers
	if p.SavedSettings != "" {
		// (What is wrong with the file is said as it is read, below.)
		data, _ := in.FS.ReadFile(p.SavedSettings)
		here, _ = ReadSaved(data)
		said = ReadAnswers(in.FS, p.SavedSettings)
	}
	done := here.With(said.Taken)

	if data := EarlierSave(in.FS, p.StateDir, p.LocalSettings); data != nil {
		// What that gnosh saved in it is read here alone once it is here: a
		// switch thrown there would stand in the way of this one's, and a rule
		// taken out here would hold on there.
		ld.earlier, ld.moved = true, done
		if s, err := ReadSaved(data); err == nil {
			ld.unsure.Earlier = s.Without(done).Without(said.Left)
		}
	}
	ld.file(p.LocalSettings, LayerProject, "project", in.Cwd, true)

	held := said.Limits.Without(done)
	ld.hold(AnswersFile(p.SavedSettings), held)
	done, held = done.With(held), held.With(here.Limits())
	all, limits, rest := ld.holdLimits(in.SavedBefore, done)
	ld.unsure.Limits, ld.unsure.Before, ld.unsure.Passed = limits, rest, all.Without(held).Without(limits)
	ld.holdLimits(in.SavedLimits, done)
	if p.SavedSettings != "" {
		ld.file(p.SavedSettings, LayerSaved, "saved", in.Cwd, false)
	}
}

// holdLimits puts in force what forbids something in the files of what the
// person saved for other folders, the last written first, but for what done has.
// What one of them has the other way takes nothing from it, whichever was here
// last: that waits. It gives all that forbids something there, what of it it
// held, and the rest.
func (ld *loader) holdLimits(files []string, done Saved) (all, limits, rest Saved) {
	for _, file := range files {
		s, passed := ld.before(file)
		theirs := s.Limits().With(passed)
		held := theirs.Without(done).Without(limits)
		ld.hold(file, held)
		rest = rest.With(s.Without(s.Limits()).Without(done).Without(limits))
		all, limits = all.With(theirs), append(limits, held...)
	}
	return all, limits, rest
}

// before reads what the person saved for a folder before this one, with the
// limits that one had from those before it, and those it only passes on.
func (ld *loader) before(file string) (s, passed Saved) {
	if data, ok := ld.read(file); ok {
		var err error
		if s, err = ReadSaved(data); err != nil {
			// (What it forbids is not let go of without a word.)
			ld.probs.errorf(file, 0, "what you saved in gnosh for the folder before this one, or its checkout, cannot be read (%v). Mend the file, or remove it.", err)
		}
	}
	a := ReadAnswers(ld.in.FS, file)
	return s.With(a.Limits), a.Passed
}

// hold puts limits in force that the person saved for a folder before this one:
// under what they saved for this one, and with the sandbox they turn on it
// is not as if they had turned it on here (sandboxSwitch).
func (ld *loader) hold(file string, limits Saved) {
	if len(limits) == 0 {
		return
	}
	src := ld.source(file, LayerBefore, "before", ld.in.Cwd, ld.in.Cwd)
	src.noLines = true
	doc := map[string]json.RawMessage{}
	_ = limits.AddTo(doc)
	data, _ := json.Marshal(doc)
	readFile(src, data)
	ld.apply(src, File{Path: file, Role: "settings", Scope: src.scope}, false)
}

// leaveOut takes what gone holds out of a settings file's text.
func (root *jnode) leaveOut(gone Saved) {
	for _, f := range root.fields {
		f.val.fields = slices.DeleteFunc(f.val.fields, func(m jfield) bool {
			if f.key != "permissions" {
				return gone.has(savedThing{Key: f.key, Name: m.key})
			}
			m.val.items = slices.DeleteFunc(m.val.items, func(r *jnode) bool { return gone.has(SavedRule(m.key, r.str)[0]) })
			return false
		})
	}
}
