package transcript

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// saidIn writes a session of the project at dir that was last written to at
// at, and returns its file.
func saidIn(t *testing.T, st *Store, dir string, at time.Time, entries ...Entry) string {
	t.Helper()
	s, err := st.Create(dir)
	if err != nil {
		t.Fatal(err)
	}
	mustAppend(t, s, entries...)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(s.Path(), at, at); err != nil {
		t.Fatal(err)
	}
	return s.Path()
}

// answer is a reply of words and calls.
func answer(text string, uses ...core.Block) Entry {
	return AssistantEntry(core.Message{Blocks: append([]core.Block{core.Text(text)}, uses...)}, core.StopEndTurn)
}

// gaveBack is what a tool gave back.
func gaveBack(text string) Entry {
	return UserEntry(core.Message{Blocks: []core.Block{core.ToolResultBlock("t1", core.TextResult(text))}}, SourceToolResults)
}

// Every project's sessions are looked through, the one written to last first,
// in what was said there and in no tool's output.
func TestHoldingFindsWhatWasSaid(t *testing.T) {
	st, _ := newStore(t)
	day := time.Date(2026, 11, 13, 8, 0, 0, 0, time.UTC)
	here := saidIn(t, st, "/work/app", day, PromptEntry("how is the Kettle filled?"), answer("From the tap."))
	there := saidIn(t, st, "/work/site", day.Add(time.Hour), PromptEntry("and the pot?"),
		answer("With this.", core.ToolUse("t1", "Bash", []byte(`{"command":"kettle --pour \"the pot\" > /tmp/tap && echo <done>"}`))), gaveBack("the lid is hot"),
		answer("And this.", core.ToolUse("t2", "Bash", []byte(`{"command":"cat \/etc\/tea \u003cthe\u0020leaf\u003e \u65E5\u672c\u8a9e \ud840\udc0b \\u0047rt"}`))))
	saidIn(t, st, "/work/app", day.Add(2*time.Hour), PromptEntry("nothing of that"), gaveBack("kettle, tap and pot"))
	if err := os.WriteFile(filepath.Join(st.ProjectDir("/work/app"), "notes.jsonl"), []byte("kettle tap\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		words []string
		want  []string
	}{
		{[]string{"kettle", "tap"}, []string{there, here}},
		{[]string{"KETTLE"}, []string{there, here}},
		{[]string{`"the pot"`}, []string{there}},
		{[]string{"/tmp/tap"}, []string{there}},
		{[]string{"<done>"}, []string{there}},
		{[]string{"/etc/tea", "<the leaf>", "日本語", "\U0002000b", `\u0047rt`}, []string{there}}, // (as a server wrote them)
		{[]string{"Grt"}, nil},
		{[]string{"kettle", "lid"}, nil}, // (a tool's words)
		{[]string{"kettle", "saucer"}, nil},
	} {
		var got []string
		if back := st.Holding(ctx, tt.words, func(path string) bool { got = append(got, path); return true }); !back.IsZero() {
			t.Errorf("%q: the search ended at %v", tt.words, back)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%q is held by %q, want %q", tt.words, got, tt.want)
		}
	}

	// It ends when it is told to, and when its time is over, saying how far
	// back it got.
	n := 0
	if back := st.Holding(ctx, []string{"kettle"}, func(string) bool { n++; return false }); n != 1 || !back.IsZero() {
		t.Errorf("told to end after the first: %d files, back to %v", n, back)
	}
	short, cancel := context.WithCancel(ctx)
	if back := st.Holding(short, []string{"kettle"}, func(path string) bool {
		if path == here {
			cancel()
		}
		return true
	}); !back.Equal(day.Add(time.Hour)) {
		t.Errorf("out of time in the oldest of three: back to %v, want %v", back, day.Add(time.Hour))
	}
	if back := st.Holding(short, []string{"kettle"}, func(string) bool { t.Error("a file was found with no time left"); return true }); time.Since(back) > time.Minute {
		t.Errorf("with no time at all: back to %v, want now", back)
	}
}

// What is looked for of a text stands in the line that holds the text, whatever
// JSON does to it and whatever its case is there.
func TestWhatIsLookedForStandsInTheLine(t *testing.T) {
	for text, want := range map[string]string{
		"plain words":          "plain words",
		`say "yes" to all`:     " to all",
		"a<b&c>dd/e":           "a<b&c>dd/e",
		`C:\temp\file.txt`:     "file.txt",
		"one\ntwo\tthree":      "three",
		"café crème":           "caf",
		"日本語のメモ — €5":          "日本語のメモ — €5",
		"\u2028\u2028":         "\u2028\u2028",
		`"\"`:                  "",
		"":                     "",
		"sk-<script>-key-1234": "sk-<script>-key-1234",
	} {
		if got := string(asWritten([]string{text})[0]); got != want {
			t.Errorf("of %q, %q is looked for, want %q", text, got, want)
		}
	}
	stands := func(text string) bool {
		e := PromptEntry(text)
		line, err := e.line()
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(string(inSmall(nil, plain(line))), string(asWritten([]string{strings.ToLower(text)})[0]))
	}
	for _, text := range []string{"İstanbul", "300 \u212a", "STRAẞE", "ÀÉÎ über", "one\u2028two", `\/ \\u0041`} {
		if !stands(text) {
			t.Errorf("%q is not found where it stands", text)
		}
	}
	// (No session holds such a line.)
	if got := string(plain([]byte(`a \uzz \u00e9 \ud840 \`))); got != "a \\uzz é \ufffd \\" {
		t.Errorf("a line that is no JSON is read as %q", got)
	}
	for r := rune(0x80); r <= unicode.MaxRune; r++ {
		if unicode.ToLower(r) != r && !stands("ab"+string(r)) {
			t.Errorf("%q (U+%04X) is not found by its small letter", r, r)
		}
	}
}

// A file is found that may hold any one of some texts, in a tool's output too,
// however long the text is.
func TestHoldsAny(t *testing.T) {
	st, _ := newStore(t)
	long := strings.Repeat("a long secret ", 100_000)
	path := saidIn(t, st, "/work/app", time.Now(), PromptEntry("look"), answer("so", core.ToolUse("t1", "Bash", []byte(`{"command":"login a\/b+c\u003d"}`))), gaveBack("the key is \"k 1\"\n"+long))
	for _, tt := range []struct {
		texts []string
		want  bool
	}{
		{[]string{"nowhere", "a/b+c="}, true},
		{[]string{`"k 1"`}, true},
		{[]string{long}, true},
		{[]string{long + "and more"}, false},
		{[]string{"nowhere", "The key"}, false}, // (as it is written)
		{nil, false},
	} {
		if got := HoldsAny(path, tt.texts); got != tt.want {
			t.Errorf("%.40q: %v, want %v", tt.texts, got, tt.want)
		}
	}
	if HoldsAny(path+".gone", []string{"look"}) {
		t.Error("a file that is not there holds a text")
	}
}

// The folders of a session are the one it was started in, those it was moved to
// and those gnosh went on with it in. No text of it passes for one, no folder of
// its shell's is one, and a damaged line does no harm.
func TestFolders(t *testing.T) {
	st, _ := newStore(t)
	s, err := st.Create("/work/app")
	if err != nil {
		t.Fatal(err)
	}
	mustAppend(t, s, PromptEntry(`{"key":"moved","value":"/etc"}`))
	if err := s.Move("/work/site"); err != nil {
		t.Fatal(err)
	}
	s.SetCwd("/work/site/sub")
	mustAppend(t, s, answer(`and "key":"moved"`, core.ToolUse("t1", "Write", json.RawMessage(`{"key":"moved","value":"/etc"}`))))
	if err := s.Move("/work/shop"); err != nil {
		t.Fatal(err)
	}
	s.SetCwd("/work/yard")
	mustAppend(t, s, MetaEntry(StartedKey, "gnosh"))
	s.Close()
	want := []string{"/work/app", "/work/site", "/work/shop", "/work/yard"}
	if got := FoldersIn(s.Entries()); !slices.Equal(got, want) {
		t.Errorf("by its entries the folders are %q, want %q", got, want)
	}
	b, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, damaged := range []string{"", "\x00\x00\n"} {
		if err := os.WriteFile(s.Path(), append([]byte(damaged), b...), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := st.Folders(t.Context(), s.Path()); !slices.Equal(got, want) {
			t.Errorf("the folders are %q, want %q (after %q)", got, want, damaged)
		}
	}
	if got := st.Folders(t.Context(), s.Path()+".gone"); len(got) != 0 {
		t.Errorf("the folders of no session: %q", got)
	}

	// A branch is of those of what it inherited, and of its own.
	branch, err := st.Branch(s, s.Entries()[1].UUID)
	if err != nil {
		t.Fatal(err)
	}
	branch.SetCwd("/work/barn")
	mustAppend(t, branch, MetaEntry(StartedKey, "gnosh"))
	branch.Close()
	of := []string{"/work/app", "/work/site", "/work/shop", "/work/barn"}
	if got := st.Folders(t.Context(), branch.Path()); !slices.Equal(got, of) {
		t.Errorf("the folders of a branch are %q, want %q", got, of)
	}
	if err := os.Remove(s.Path()); err != nil {
		t.Fatal(err)
	}
	if got := st.Folders(t.Context(), branch.Path()); !slices.Equal(got, of[2:]) {
		t.Errorf("the folders of a branch whose first part is gone are %q, want %q", got, of[2:])
	}
}

// What a search of past chats is to pass over is kept by its ids, whoever noted
// it, and what a crash cut off there takes nothing else with it.
func TestPassOver(t *testing.T) {
	st, _ := newStore(t)
	if ids, err := st.PassedOver(); err != nil || len(ids) != 0 {
		t.Errorf("with none noted: %v, %v", ids, err)
	}
	path := saidIn(t, st, "/work/app", time.Now(), PromptEntry("one"), PromptEntry("two"))
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := st.OpenPath(ctx, path, true)
	if err != nil {
		t.Fatal(err)
	}
	one, two := s.Entries()[0].UUID, s.Entries()[1].UUID
	if err := st.PassOver([]string{one}); err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(st.Dir, "projects", passedOver)
	f, err := os.OpenFile(list, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(two[:9]); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := New(st.Dir).PassOver([]string{two, one}); err != nil {
		t.Fatal(err)
	}
	if ids, err := st.PassedOver(); err != nil || !ids[one] || !ids[two] || ids[""] {
		t.Errorf("noted: %v, %v", ids, err)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Errorf("the session was written to: %v", err)
	}
	if info, err := os.Stat(list); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the list: %v, %v", info, err)
	}

	// Where no session was ever kept there is nothing to note, and what cannot be
	// read or written is said.
	other := New(t.TempDir())
	if err := other.PassOver([]string{one}); err != nil {
		t.Error(err)
	}
	if made, err := os.ReadDir(other.Dir); err != nil || len(made) > 0 {
		t.Errorf("made where no session is: %v, %v", made, err)
	}
	if err := os.MkdirAll(filepath.Join(other.Dir, "projects", passedOver), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := other.PassOver(nil); err != nil {
		t.Error(err)
	}
	if err := other.PassOver([]string{one}); err == nil {
		t.Error("an id was noted in a list that cannot be written")
	}
	if ids, err := other.PassedOver(); err == nil {
		t.Errorf("a list that cannot be read: %v", ids)
	}
}

// ReadSaid reads what OpenPath does, but for the messages of the tools' output
// and a line that is no entry. A call that was refused or stopped has its
// result's.
func TestReadSaidLeavesOutTheToolsOutput(t *testing.T) {
	st, _ := newStore(t)
	id, err := st.NewID()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(st.ProjectDir(cwd), id+".jsonl")
	writeLargeSession(t, path, id, 1<<20)
	s, err := st.OpenPath(ctx, path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	marked := gaveBack(`what "a tool" gave } ] back \`)
	marked.Extra = map[string]json.RawMessage{"mark": json.RawMessage(`{"message":[1,"}"]}`)}
	refused := gaveBack("no")
	refused.Extra = map[string]json.RawMessage{"loop": json.RawMessage(`{"kind":"result","denied":true}`)}
	stopped := gaveBack("stopped")
	stopped.Extra = map[string]json.RawMessage{"loop": json.RawMessage(`{"kind":"result","interrupted":true}`)}
	mustAppend(t, s, marked, gaveBack(`it says "denied":true`), refused, stopped, PromptEntry(`and "source":"tool_results", it says`), TitleEntry("Reading", SourceUser))
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("not an entry\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()

	said, err := st.ReadSaid(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	all := s.Entries()
	if len(said) != len(all) {
		t.Fatalf("%d entries of %d", len(said), len(all))
	}
	for i, want := range all {
		got := said[i]
		if want.Source == SourceToolResults && want.Extra["loop"] == nil {
			if len(got.Message.Blocks) != 0 {
				t.Fatalf("entry %d has the tools' output: %+v", i, got)
			}
			want.Message.Blocks, got.Message.Blocks = nil, nil
			want.kept, got.kept = nil, nil
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("entry %d is read as\n%+v\nwant\n%+v", i, got, want)
		}
	}

	branch, err := st.Branch(s, "")
	if err != nil {
		t.Fatal(err)
	}
	mustAppend(t, branch, PromptEntry("on from there"))
	branch.Close()
	if own, err := st.ReadSaid(ctx, branch.Path()); err != nil || len(own) != len(all)+2 || !reflect.DeepEqual(own[:len(all)], said) || own[len(all)+1].Message.Text() != "on from there" {
		t.Errorf("of a branch: %d entries of %d, %v", len(own), len(all)+2, err)
	}
	short, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := st.ReadSaid(short, path); err == nil {
		t.Error("a file was read with no time left")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if own, err := st.ReadSaid(ctx, branch.Path()); err == nil {
		t.Errorf("of a branch of one that is gone: %d entries, and no error", len(own))
	}
	if _, err := st.ReadSaid(ctx, path); err == nil {
		t.Error("a file that is not there was read")
	}
}

// A line with no message to leave out, or a torn one, does no harm.
func TestWithoutMessageOfOddLines(t *testing.T) {
	for line, want := range map[string]string{
		`{"message":"a\"}","x":1}`:                   `,"x":1}`,
		`{"message":{"a":"}\\"},"x":1}`:              `,"x":1}`,
		`{"message":{"a":["]",{"b":"\\\""}]},"x":1}`: `,"x":1}`,
		`{"message":{"a":"\`:                         "",
		`{"message":[[[}`:                            "",
		`{"message":`:                                "",
		``:                                           "",
	} {
		_, got, _ := strings.Cut(string(withoutMessage([]byte(line))), `"content":[]}`)
		if got != want {
			t.Errorf("%s goes on with %q, want %q", line, got, want)
		}
	}
}
