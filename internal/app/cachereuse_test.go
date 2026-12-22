package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// A provider's cacheReuse (spec/DECISIONS.md item 481), on the wire: the
// request after a slide is the one before it with one run of whole
// messages taken out, no note at the cut, the roles on its two sides
// apart, and it names the slot the conversation is in and asks the server
// to move (n_cache_reuse), when one slot surely holds the conversation;
// every request tells the chat template the day the session began, beside
// the provider's own template arguments; and with the setting off none of
// it goes out.

// readAll runs a session that reads twenty files of about 1,000 tokens at
// a window of 16,000, so that the root's oldest rounds slide out, as
// TestContextWindowIsNeverExceeded does, and each slide keeps some of the
// rounds the request before it had. slots, when not nil, is what the
// server's /slots says, given about what the conversation's slot holds.
func readAll(t *testing.T, settings string, slots func(held int) []apptest.Slot) (*apptest.World, []apptest.Request) {
	t.Helper()
	const files = 20
	w := apptest.NewWorld(t)
	w.Model.SetWindow(16000)
	w.Settings(settings)
	var b strings.Builder
	for i := 0; b.Len() < 4000; i++ {
		fmt.Fprintf(&b, "line %04d of the file holds plain words and nothing else at all\n", i)
	}
	for i := range files {
		w.Write(fmt.Sprintf("part%d.txt", i), b.String())
	}
	if slots != nil {
		w.Model.SetSlots(func() []apptest.Slot { return slots(lastCount(w.Model) + 5) })
	}
	reads := 0
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		if isSummaryRequest(r) {
			t.Errorf("a summary was asked for")
			return &apptest.Reply{Text: "SUMMARY: some files are read."}
		}
		reads++
		if reads <= files {
			return &apptest.Reply{Calls: []apptest.Call{{ID: fmt.Sprintf("c%d", reads), Name: "Read", Args: fmt.Sprintf(`{"file_path":"part%d.txt"}`, reads-1)}}}
		}
		return &apptest.Reply{Text: "All read."}
	})
	r := run(t, w, "-p", "read all the files").wantCode(t, 0)
	if r.out != "All read.\n" {
		t.Fatalf("stdout = %q, stderr:\n%s", r.out, r.err)
	}
	return w, w.Model.Requests()
}

// wire is each message of a request as the bytes it was sent as.
func wire(r apptest.Request) []string {
	var out []string
	for _, m := range r.Messages() {
		b, _ := json.Marshal(m)
		out = append(out, string(b))
	}
	return out
}

// roles writes a request's messages as their roles and sizes, for a
// failure message.
func roles(r apptest.Request) string {
	var out []string
	for _, m := range r.Messages() {
		b, _ := json.Marshal(m)
		out = append(out, fmt.Sprintf("%v:%d", m["role"], len(b)))
	}
	return strings.Join(out, " ")
}

// cutOf says how cur stands to prev, the request before it: grown, when
// prev's messages begin it; or cut, when it is prev with one run of
// messages taken out after the first at messages, and what prev ended with
// after it, from its kept messages on. Anything else is neither.
func cutOf(prev, cur []string) (grown, cut bool, at int) {
	k := 0
	for k < len(prev) && k < len(cur) && prev[k] == cur[k] {
		k++
	}
	if k == len(prev) {
		return true, false, 0
	}
	for kept := len(prev) - k - 1; kept >= 1; kept-- {
		tail := prev[len(prev)-kept:]
		if k+kept <= len(cur) && strings.Join(cur[k:k+kept], "\n") == strings.Join(tail, "\n") {
			return false, true, k
		}
	}
	return false, false, k
}

// dayBegun reads the day the world's one session began from its file.
func dayBegun(t *testing.T, w *apptest.World) string {
	t.Helper()
	store := transcript.New(w.DataDir())
	s, err := store.OpenPath(context.Background(), w.Sessions()[0], true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	return s.Entries()[0].Timestamp.Local().Format(time.DateOnly)
}

func TestCacheReuseAfterASlide(t *testing.T) {
	const on = `{"providers": {"local": {"cacheReuse": true, "extraBody": {"chat_template_kwargs": {"keep": "me"}}}}}`
	for _, c := range []struct {
		name  string
		slots func(held int) []apptest.Slot
		slot  float64 // the slot named after each slide, or -1 for none
		log   string  // what gnosh.log says of the request after a slide
	}{
		{"one slot holds the conversation", func(n int) []apptest.Slot { return []apptest.Slot{{Prompt: 53}, {Prompt: n}, {}} }, 1,
			"the request after the slide named slot 1 and asked the server to move what it kept: the server read"},
		{"two slots might", func(n int) []apptest.Slot { return []apptest.Slot{{Prompt: n}, {Prompt: n + 40}} }, -1,
			"the request after the slide named no slot: the server read"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, reqs := readAll(t, on, c.slots)
			day := dayBegun(t, w)
			slides := 0
			for i, req := range reqs {
				body := string(req.Body)
				if strings.Contains(body, "removed from your context to make room") {
					t.Errorf("request %d holds a slide's note", i)
				}
				args, _ := req.JSON["chat_template_kwargs"].(map[string]any)
				if args["current_date"] != day || args["keep"] != "me" {
					t.Errorf("request %d tells the chat template %v, want the day %s beside the provider's own", i, args, day)
				}
				reuse, asks := req.JSON["n_cache_reuse"]
				slot, named := req.JSON["id_slot"]
				if i == 0 {
					if asks || named {
						t.Errorf("the first request asks the server to move")
					}
					continue
				}
				grown, cut, at := cutOf(wire(reqs[i-1]), wire(req))
				switch {
				case grown:
					if asks || named {
						t.Errorf("request %d did not follow a slide and asks the server to move (%v, slot %v)", i, reuse, slot)
					}
				case cut:
					slides++
					want := c.slot >= 0
					if asks != want || named != want || want && (reuse != float64(64) || slot != c.slot) {
						t.Errorf("request %d follows a slide and asks n_cache_reuse %v of slot %v; want slot %v", i, reuse, slot, c.slot)
					}
					msgs := req.Messages()
					if msgs[at-1]["role"] == msgs[at]["role"] {
						t.Errorf("request %d: the messages on the two sides of the cut are both %v", i, msgs[at]["role"])
					}
				default:
					t.Errorf("request %d is neither the one before it grown nor it with one run taken out (they part at message %d):\n before %s\n now    %s", i, at, roles(reqs[i-1]), roles(req))
				}
			}
			if slides < 2 {
				t.Fatalf("%d slides; the test wants more", slides)
			}
			t.Logf("%d requests, %d of them after a slide", len(reqs), slides)
			logText, err := os.ReadFile(filepath.Join(filepath.Dir(w.Sessions()[0]), "gnosh.log"))
			if err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(string(logText), c.log); n != slides {
				t.Errorf("gnosh.log says %d times %q, want once for each of %d slides:\n%s", n, c.log, slides, logText)
			}
		})
	}
}

// With cacheReuse off, as before: the slide's note, and nothing of the
// setting on any request.
func TestCacheReuseOff(t *testing.T) {
	for _, settings := range []string{`{}`, `{"providers": {"local": {"cacheReuse": false}}}`} {
		_, reqs := readAll(t, settings, func(n int) []apptest.Slot { return []apptest.Slot{{Prompt: n}} })
		noted := false
		for i, req := range reqs {
			body := string(req.Body)
			noted = noted || strings.Contains(body, "removed from your context to make room")
			for _, field := range []string{"n_cache_reuse", "id_slot", "current_date"} {
				if strings.Contains(body, `"`+field+`"`) {
					t.Errorf("%s: request %d holds %s", settings, i, field)
				}
			}
		}
		if !noted {
			t.Errorf("%s: no request holds a slide's note", settings)
		}
	}
}

// /status says what the server says of its cache, or that it did not answer
// (it may still be loading its model), and nothing of a stock llama.cpp,
// which says nothing (item 483).
func TestStatusSaysWhatTheServerKeeps(t *testing.T) {
	const line = "\ncache        "
	w := apptest.NewWorld(t)
	_, r := attach(t, w, nil, func(ctx context.Context, c SessionControls, f *scripted) int {
		status := func() string {
			res, err := c.Command(ctx, "/status")
			if err != nil {
				t.Errorf("/status: %v", err)
			}
			return res.Text
		}
		hasNot(t, "/status at a stock server", status(), line)
		w.Model.SetKeep(apptest.Keep{Window: 2048, Stock: 8, Marks: 16, Moves: true})
		has(t, "/status once the server was replaced under the session", status(), line+"the server keeps a save point at each of up to 16 cut points; what a slide keeps can be moved (cacheReuse), save points with it")
		w.Model.SetLoading(true)
		has(t, "/status while the server loads its model", status(), line+"the server did not answer\n")
		w.Model.SetLoading(false)
		w.Model.SetKeep(apptest.Keep{Window: 2048, Stock: 32})
		hasNot(t, "/status at a stock server again", status(), line)
		w.Model.SetWindow(0)
		hasNot(t, "/status at a server that has no /props", status(), line)
		c.Quit("prompt_input_exit")
		return 0
	})
	r.wantCode(t, 0)

	for _, c := range []struct {
		said core.CacheTraits
		want string
	}{
		{core.CacheTraits{Marks: 16, Move: true}, "the server keeps a save point at each of up to 16 cut points; what a slide keeps can be moved (cacheReuse), without its save points"},
		{core.CacheTraits{Marks: 8}, "the server keeps a save point at each of up to 8 cut points; what a slide keeps is read again"},
		{core.CacheTraits{Move: true}, "the server keeps no save points at cut points; what a slide keeps can be moved (cacheReuse)"},
		{core.CacheTraits{Marks: -1, Move: true}, "the model needs no save points; what a slide keeps can be moved (cacheReuse)"},
	} {
		if got := cacheWords(c.said); got != c.want {
			t.Errorf("%+v:\n%s\nwant\n%s", c.said, got, c.want)
		}
	}
}
