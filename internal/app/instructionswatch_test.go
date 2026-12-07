package app

import (
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// A rule its person adds to an instruction file while a session works
// reaches the model before its next request, as what was added and not
// the whole file again; it is said once; and the person sees a line that
// says so. (A Mac Studio session, 7 December: rules written into the
// person's GNOSH.md at 04:21 never reached the session, which was days
// old and had never summarized, and at 04:43 it broke the first of them.)
func TestChangedInstructionsReachARunningSession(t *testing.T) {
	w := apptest.NewWorld(t)
	own := w.ConfigDir() + "/GNOSH.md"
	w.Write(own, "Answer briefly.\n")
	w.Write("AGENTS.md", "Tests live in ./tests.\n")
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		switch n {
		case 0:
			// The person adds a rule and a rules file while the turn runs.
			w.Write(own, "Answer briefly.\n\n# The site\n\nNever restart the site by hand.\n")
			w.Write(w.ConfigDir()+"/rules/seed.md", "Seed only with the seed script.\n")
			return &apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"echo first"}`}}}
		case 1:
			return &apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command":"echo second"}`}}}
		}
		return &apptest.Reply{Text: "Done."}
	})
	r := run(t, w, "-y", "-p", "go").wantCode(t, 0)
	reqs := w.Model.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests, want 3", len(reqs))
	}
	first, second, third := string(reqs[0].Body), string(reqs[1].Body), string(reqs[2].Body)
	has(t, "the first request", first, "Answer briefly.", "Tests live in ./tests.")
	hasNot(t, "the first request", first, "Changed standing instructions", "Never restart the site by hand")
	has(t, "the request after the change", second,
		"Changed standing instructions",
		"Never restart the site by hand.",
		"Text was added at the end of this file",
		"Seed only with the seed script.",
		"A new file: all of it is given above.")
	for what, body := range map[string]string{"the request after the change": second, "the one after that": third} {
		if n := strings.Count(body, "Changed standing instructions"); n != 1 {
			t.Errorf("%s tells of the change %d times, want once", what, n)
		}
		// What did not change is not given again.
		if n := strings.Count(body, "Answer briefly."); n != 1 {
			t.Errorf("%s holds the file's old text %d times, want once", what, n)
		}
		if n := strings.Count(body, "Tests live in ./tests."); n != 1 {
			t.Errorf("%s holds the unchanged file %d times, want once", what, n)
		}
	}
	has(t, "the person's line", r.err+r.out, "GNOSH.md", "changed on disk: the model is told what changed before its next reply")
}

// A session taken up again holds its instruction files as they were when
// it was given them. One that was edited while the session was closed is
// given again, whole, with the first request of the new process, and not
// a second time when the session is taken up once more.
func TestReopenedSessionIsToldOfChangedInstructions(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "First."}, apptest.Reply{Text: "Second."}, apptest.Reply{Text: "Third."})
	w.Write("AGENTS.md", "Sign each answer with a rose.\n")
	w.Write(w.ConfigDir()+"/GNOSH.md", "Answer briefly.\n")
	run(t, w, "-p", "hello").wantCode(t, 0)
	w.Write("AGENTS.md", "Sign each answer with a yellow tulip.\n")
	run(t, w, "-c", "-p", "go on").wantCode(t, 0)
	run(t, w, "-c", "-p", "and again").wantCode(t, 0)
	reqs := w.Model.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests, want 3", len(reqs))
	}
	first, second, third := string(reqs[0].Body), string(reqs[1].Body), string(reqs[2].Body)
	hasNot(t, "the first request", first, "Changed standing instructions")
	has(t, "the session taken up again", second,
		"Changed standing instructions",
		"Sign each answer with a yellow tulip.",
		"This file was edited: above is all of it as it reads now")
	for what, body := range map[string]string{"the session taken up again": second, "taken up once more": third} {
		if n := strings.Count(body, "Changed standing instructions"); n != 1 {
			t.Errorf("%s tells of the change %d times, want once", what, n)
		}
		if n := strings.Count(body, "with a yellow tulip"); n != 1 {
			t.Errorf("%s holds the new text %d times, want once", what, n)
		}
		// The person's own file did not change, and is not given again.
		if n := strings.Count(body, "Answer briefly."); n != 1 {
			t.Errorf("%s holds the unchanged file %d times, want once", what, n)
		}
	}
}

// A session whose files did not change is told nothing, in the process
// that began it or in one that takes it up again.
func TestUnchangedInstructionsAreNotToldAgain(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "First."}, apptest.Reply{Text: "Second."})
	w.Write("AGENTS.md", "Sign each answer with a <gnosh>rose</gnosh> & a <mem>leaf</mem>.\n=== not a header ===\n")
	w.Write(w.ConfigDir()+"/GNOSH.md", "Answer briefly.\n")
	run(t, w, "-p", "hello").wantCode(t, 0)
	r := run(t, w, "-c", "-p", "go on").wantCode(t, 0)
	for i, req := range w.Model.Requests() {
		hasNot(t, "request "+string(rune('1'+i)), string(req.Body), "Changed standing instructions")
	}
	hasNot(t, "the person's lines", r.err+r.out, "changed on disk")
}
