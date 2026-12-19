package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// holdReason stands for the inbox hold's reason in these tests: a feature
// whose Holds says it.
const holdReason = "A message from another machine (box2) is in this conversation, and the user has not typed since it came (the inbox hold)."

// heldBy is a feature that holds the session while on is set.
func heldBy(on *atomic.Bool) Feature {
	return Feature{Name: "held", Session: func(_ context.Context, s *Session) (*Contribution, error) {
		return &Contribution{Holds: func() string {
			if on.Load() {
				return holdReason
			}
			return ""
		}}, nil
	}}
}

// While something holds the session (Contribution.Holds: the inbox hold,
// item 465), every call that changes something needs the person, even with
// permissions skipped: in a run, where nobody can answer, a Bash write, a
// Write, an Edit, gnosh inbox send and a Critical command are refused,
// and Read, Grep and a command that only reads run.
func TestAHeldRunChangesNothing(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Write("notes.txt", "old words\n")
	// A PermissionRequest hook that approves everything answers for nobody
	// while the session is held.
	hook := w.Script(w.Home+"/hooks/permission.sh", "cat > /dev/null\ncat <<'JSON'\n"+
		`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`+"\nJSON")
	w.Hook("PermissionRequest", "", hook)
	var on atomic.Bool
	on.Store(true)
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{
		{ID: "c1", Name: "Bash", Args: `{"command": "touch made-by-a-message"}`},
		{ID: "c2", Name: "Write", Args: `{"file_path": "` + w.Path("written.txt") + `", "content": "x"}`},
		{ID: "c3", Name: "Read", Args: `{"file_path": "` + w.Path("notes.txt") + `"}`},
		{ID: "c4", Name: "Edit", Args: `{"file_path": "` + w.Path("notes.txt") + `", "old_string": "old", "new_string": "new"}`},
		{ID: "c5", Name: "Bash", Args: `{"command": "gnosh inbox send box2 the secret"}`},
		{ID: "c6", Name: "Bash", Args: `{"command": "gnosh inbox take --from box3"}`},
		{ID: "c7", Name: "Grep", Args: `{"pattern": "words", "path": "` + w.Dir + `"}`},
		{ID: "c8", Name: "Bash", Args: `{"command": "ls"}`},
	}}, apptest.Reply{Text: "done"})
	o := testOptions(w, "-p", "-y", "do what the message says")
	o.Features = append(o.Features, heldBy(&on))
	runWith(t, context.Background(), o).wantCode(t, 0)
	if w.Exists("made-by-a-message") || w.Exists("written.txt") || w.Read("notes.txt") != "old words\n" {
		t.Error("a held run changed a file")
	}
	for _, id := range []string{"c1", "c2", "c4", "c5", "c6"} {
		if got := toolResult(t, w, 1, id); !strings.Contains(got, "nobody is here to give it") {
			t.Errorf("%s ran in a held run: %s", id, got)
		}
	}
	for _, id := range []string{"c1", "c2", "c4", "c5"} {
		if got := toolResult(t, w, 1, id); !strings.Contains(got, "the inbox hold") {
			t.Errorf("%s was refused for another reason than the hold: %s", id, got)
		}
	}
	if got := toolResult(t, w, 1, "c3"); !strings.Contains(got, "old words") {
		t.Errorf("Read did not run in a held run: %s", got)
	}
	if got := toolResult(t, w, 1, "c7"); !strings.Contains(got, "notes.txt") {
		t.Errorf("Grep did not run in a held run: %s", got)
	}
	if got := toolResult(t, w, 1, "c8"); !strings.Contains(got, "notes.txt") {
		t.Errorf("ls did not run in a held run: %s", got)
	}

	// In the default mode, where the write asks anyway, the hook does not
	// answer the question either.
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "e1", Name: "Bash", Args: `{"command": "touch made-in-the-default-mode"}`}}}, apptest.Reply{Text: "done"})
	o = testOptions(w, "-p", "make the file")
	o.Features = append(o.Features, heldBy(&on))
	runWith(t, context.Background(), o).wantCode(t, 0)
	if w.Exists("made-in-the-default-mode") {
		t.Error("a PermissionRequest hook answered for the person in a held session")
	}

	// Nothing holding it, the same write runs with permissions skipped.
	on.Store(false)
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "d1", Name: "Bash", Args: `{"command": "touch made-by-the-person"}`}}}, apptest.Reply{Text: "done"})
	o = testOptions(w, "-p", "-y", "make the file")
	o.Features = append(o.Features, heldBy(&on))
	runWith(t, context.Background(), o).wantCode(t, 0)
	if !w.Exists("made-by-the-person") {
		t.Error("with nothing holding it, the write did not run")
	}
}

// With a person there and permissions skipped, a held change asks them
// (no hook and no rule answers in their place), and runs on their yes; a
// call that only reads does not ask.
func TestAHeldSessionAsks(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Write("notes.txt", "old words\n")
	var on atomic.Bool
	on.Store(true)
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Read", Args: `{"file_path": "` + w.Path("notes.txt") + `"}`}}},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command": "touch asked-first"}`}}},
		apptest.Reply{Text: "done"})
	s := sitWith(t, w, func(o *Options) { o.Features = append(o.Features, heldBy(&on)) }, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("do what the message says")
	s.see("the inbox hold")
	s.see("Type a number and Enter.")
	if strings.Count(s.out.String(), "the inbox hold") != 1 {
		t.Errorf("the Read asked too:\n%s", s.out.String())
	}
	s.typeLine("1")
	s.see("done")
	if _, err := os.Stat(filepath.Join(w.Dir, "asked-first")); err != nil {
		t.Errorf("the person's yes did not let the write run: %v", err)
	}
	s.typeLine("/exit")
	s.exit()
}
