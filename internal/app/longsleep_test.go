package app

import (
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// A session that is told when a background command ends refuses a command
// of the model's that sleeps for a minute or more in the foreground,
// wherever in the command the sleep stands, and says what to do instead:
// the turn is not held up, and the model reads the refusal at once. The
// rule (shelltool.Options.LongSleep) was built on 27 November 2026 and not
// switched on in a session; on the Studio one session then slept 18 of 22
// hours in commands like the one here, each a look at a command in the
// background that it would have been told the end of (Jae, 8 December 2026:
// "it was just waiting on something and not using time wisely", and to that
// session: "why are you just sleeping").
func TestLongForegroundSleepIsRefusedInASession(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"ps aux | grep '[b]ench' | wc -l; sleep 560; tail -8 bench.out","description":"wait for the benchmark"}`}}},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command":"sleep 2; echo looked","description":"a short wait"}`}}},
		apptest.Reply{Text: "I am told when the benchmark ends, and go on with the notes."},
	)
	began := time.Now()
	run(t, w, "-y", "-p", "watch the benchmark").wantCode(t, 0)
	if took := time.Since(began); took > time.Minute {
		t.Errorf("the run took %v: the long sleep was run", took)
	}
	reqs := w.Model.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests, want the call that sleeps, a short wait, and the answer", len(reqs))
	}
	has(t, "the request after the long sleep", string(reqs[1].Body),
		"the command sleeps for 560 s",
		"a foreground command that waits holds up the whole turn",
		"you are told when it ends",
		"Until then take other work that does not need it, or end your turn")
	// A short wait is a command like any other.
	if body := string(reqs[2].Body); !strings.Contains(body, "looked") || strings.Contains(body, "the command sleeps for 2") {
		t.Errorf("the short wait did not run as a command:\n%s", clipBody(body))
	}
}

// With the noLocalBuilds option a session refuses a command of the model's
// that builds or tests on its machine, and says where such work goes; with
// the option unset the command runs. On the Studio one session ran Go's
// builds, tests and a ten-hour benchmark 81 times in a day on the machine
// its model is served from, against the user's standing rule that such
// work runs on rented machines, which it knew and set aside ("the module is
// small and the Studio was idle"). A rule in words is weighed; this one is
// held (Jae, 8 December 2026: "it was doing development locally. it should
// never do that. figure out why it failed, and fix it so it doesn't do
// that").
func TestNoLocalBuildsInASession(t *testing.T) {
	for _, on := range []bool{true, false} {
		w := apptest.NewWorld(t,
			apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"mkdir -p ref && cd ref && make test 2>&1 | tail -3","description":"run the tests"}`}}},
			apptest.Reply{Text: "The tests belong on the build machine: I will send the code there."},
		)
		if on {
			w.Settings(`{"options": {"noLocalBuilds": true}}`)
		}
		run(t, w, "-y", "-p", "run the tests").wantCode(t, 0)
		reqs := w.Model.Requests()
		if len(reqs) != 2 {
			t.Fatalf("on %v: %d requests, want the call and the answer", on, len(reqs))
		}
		body := string(reqs[1].Body)
		refused := strings.Contains(body, "on this machine nothing is built, tested or run from source")
		if refused != on {
			t.Errorf("with noLocalBuilds %v the command was refused: %v\n%s", on, refused, clipBody(body))
		}
		if on {
			has(t, "the refusal", body, "the command runs make", "their instructions name the machine for such work", "Do not look for another way to run it here")
			if w.Exists("ref") {
				t.Errorf("the refused command ran: it made its folder")
			}
		}
	}
}

// clipBody is the end of a request's body, for a failure message.
func clipBody(body string) string {
	if len(body) <= 1500 {
		return body
	}
	return "…" + body[len(body)-1500:]
}
