package app

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// TestLiveSlotFiles tries the keeping of a conversation on a model
// server's disk (slotfile.go) against a llama.cpp server that runs, from
// the session's first turn to a prompt after the server was started again.
// It is skipped unless it is told where the server is:
//
//	GNOSH_LIVE_LLAMA          the server's address, as http://127.0.0.1:18080/v1;
//	                          it was started with --slot-save-path
//	GNOSH_LIVE_LLAMA_MODEL    the model's name there ("tiny" when not given)
//	GNOSH_LIVE_LLAMA_RESTART  a command that starts the server again, and
//	                          returns when it answers
//
// A small model on a machine without a graphics card will do: the test
// asks for a few words, with no tools, and gives every step minutes.
func TestLiveSlotFiles(t *testing.T) {
	base, restart := os.Getenv("GNOSH_LIVE_LLAMA"), os.Getenv("GNOSH_LIVE_LLAMA_RESTART")
	if base == "" || restart == "" {
		t.Skip("no llama.cpp server to try it against (GNOSH_LIVE_LLAMA and GNOSH_LIVE_LLAMA_RESTART)")
	}
	model := os.Getenv("GNOSH_LIVE_LLAMA_MODEL")
	if model == "" {
		model = "tiny"
	}
	w := apptest.NewWorld(t)
	w.Settings(`{"providers": {"live": {"type": "llamacpp", "baseUrl": "` + base + `"}},
		"models": {"live/` + model + `": {"maxOutputTokens": 24}}, "model": "live/` + model + `"}`)
	live := func(o *Options) {
		o.RereadLook = time.Second
		o.RereadLeast = 1000
		o.SlotSaveAfter = 2 * time.Second
	}
	// within waits for piece after what was seen so far, for longer than a
	// scripted server is given, and returns how long it took.
	within := func(s *seat, piece string, limit time.Duration) time.Duration {
		t.Helper()
		began := time.Now()
		for {
			screen := s.out.String()
			if i := strings.Index(screen[s.pos:], piece); i >= 0 {
				s.pos += i + len(piece)
				return time.Since(began)
			}
			if time.Since(began) > limit {
				t.Fatalf("the screen did not show %q within %s.\nthe screen:\n%s\nstderr:\n%s", piece, limit, clip(screen), s.errs.String())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	// Words enough that the conversation is worth keeping, whatever the
	// session's own prompt comes to.
	var filler strings.Builder
	for i := 1; i <= 900; i++ {
		filler.WriteString(" item ")
		filler.WriteString(string(rune('a' + i%26)))
		filler.WriteString(string(rune('a' + i/26%26)))
	}

	s := sitWith(t, w, live, "--tools", "")
	s.typeLine("Here is a list:" + filler.String() + ". Say the one word hello.")
	first := within(s, "-- done in ", 20*time.Minute)
	within(s, slotSaid, 5*time.Minute)
	saved := s.out.String()
	s.typeLine("/exit")
	s.exit()

	if out, err := exec.Command("sh", "-c", restart).CombinedOutput(); err != nil {
		t.Fatalf("the server was not started again: %v\n%s", err, out)
	}

	s = sitWith(t, w, live, "-c", "--tools", "")
	within(s, "so this session had the server load it back from its disk (", 10*time.Minute)
	within(s, " tokens the file did not hold.", time.Minute)
	loaded := s.out.String()
	s.typeLine("Say the one word bye.")
	after := within(s, "-- done in ", 20*time.Minute)
	s.typeLine("/exit")
	s.exit()

	line := func(screen, piece string) string {
		for _, l := range strings.Split(screen, "\n") {
			if strings.Contains(l, piece) {
				return strings.TrimSpace(l)
			}
		}
		return ""
	}
	t.Logf("the first turn, which read everything: %s", first.Round(time.Second))
	t.Logf("said of the file: %s", line(saved, slotSaid))
	t.Logf("said after the server was started again: %s", line(loaded, "load it back from its disk"))
	t.Logf("the turn after the server was started again: %s", after.Round(time.Second))
	if after > first/2 {
		t.Errorf("after the server was started again and the file loaded, a turn took %s, where the first turn, which read everything, took %s", after.Round(time.Second), first.Round(time.Second))
	}
}
