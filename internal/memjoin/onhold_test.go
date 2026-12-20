package memjoin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// The tests of a message the person put on hold (asks.go, held;
// spec/DECISIONS.md item 467). Jae, 19 December 2026, of work he had told
// his chat to pause: "i paused [it] but it's still spamming the prompt."
// gnosh had no word for a pause: the check of his messages found the paused
// one not done, which sends the model back to it, and the session's own
// work took it up again five minutes after each thing he typed.

// What the tests type.
const (
	holdOrder    = "write notes on each chapter of the manual"
	holdPause    = "pause the notes work for now"
	holdQuestion = "what is the tallest mountain in Africa?"
	holdResume   = "ok, go on with the notes"
	holdWhy      = "the user told the agent to pause the notes for now"
	holdLine     = "Waiting on you: \"" + holdOrder + "\""
	holdFound    = "Found waiting on the user before, and still so unless they have since answered or said to go on: "
)

// holdVerdicts answers a check of the person's messages with one verdict
// for each message it was shown, by what say gives for the message's place
// and name: a verdict, and what an ask in progress waits on.
func holdVerdicts(r apptest.Request, say func(i int, name string) (verdict, waitsOn, reason string)) *apptest.Reply {
	type entry struct {
		Name    string `json:"name"`
		Verdict string `json:"verdict"`
		WaitsOn string `json:"waits_on"`
		Reason  string `json:"reason"`
	}
	var list []entry
	for i, name := range checked(r) {
		v, on, why := say(i, name)
		list = append(list, entry{name, v, on, why})
	}
	raw, _ := json.Marshal(map[string]any{"asks": list, "goes_on": "", "work": "", "by": "none"})
	return &apptest.Reply{Text: string(raw)}
}

// holdSetUp is the model's side of an order that is left open and pressed:
// three replies of words alone, each found not done, after which the order
// is set aside until the person types again.
func holdSetUp() []apptest.Reply {
	return []apptest.Reply{
		says("Chapter 1 is written; chapter 2 is next."),
		says("I will go on with chapter 2."),
		says("Chapter 2 comes next."),
	}
}

// The person's word that work is to wait holds from the moment they say
// it. The check of the turn they say it in is shown their other open
// message too, though the turn did not touch it, and its finding that the
// message now waits on them is kept: they are told, the session's own work
// is told to leave it alone and not to take it first, and a later check,
// with the pause long out of sight, is shown what was found and leaves it
// so. Nothing sends the model back to it.
func TestMessagePutOnHoldWaitsForThePersonsWord(t *testing.T) {
	w := newWorld(t, append(holdSetUp(),
		says("Paused. I will not go on with the notes until you say so."),
		says("Nothing is open but what waits on you.\n\nAWAY_IDLE"),
		says("Kilimanjaro."),
	)...)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	checks := 0
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		checks++
		switch {
		case checks <= 3:
			// The order's own turn: words alone, three times.
			return verdicts(r, "not done", "no note was written")
		case strings.Contains(lastUserOf(r), holdQuestion):
			// The question's turn: the order is still on hold.
			return holdVerdicts(r, func(i int, name string) (string, string, string) {
				if i == 0 {
					return "in progress", "user", holdWhy
				}
				return "answered", "", "the reply names the mountain"
			})
		}
		// The pause's turn: the pause is done, and the order now waits.
		return holdVerdicts(r, func(i int, name string) (string, string, string) {
			if i == 0 {
				return "done", "", "the agent stopped as asked"
			}
			return "in progress", "user", holdWhy
		})
	}
	clk := &askClock{now: time.Date(2026, 12, 19, 9, 0, 0, 0, time.Local)}
	marks := map[string]int{}
	f, res := w.attachAt(clk.Now, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, holdOrder)
		marks["order"] = len(w.script.requests())
		f.say(ctx, c, holdPause)
		marks["pause"] = len(w.script.requests())
		clk.add(6 * time.Minute)
		c.Away()
		if err := c.Wait(ctx); err != nil {
			t.Errorf("the session's own turn: %v", err)
		}
		marks["away"] = len(w.script.requests())
		f.say(ctx, c, holdQuestion)
		marks["question"] = len(w.script.requests())
		c.Quit("prompt_input_exit")
		return 0
	})
	res.wantCode(t, 0)
	w.script.done()
	if marks["order"] != 3 || marks["pause"] != 4 || marks["away"] != 5 || marks["question"] != 6 {
		t.Fatalf("requests after each step: %v, want 3, 4, 5 and 6: the pause, the session's own turn and the question each take one reply, and nothing sends the model back", marks)
	}

	// The check of the pause's turn was shown both messages: the pause,
	// which the turn filed, and the order, for the person's word alone.
	asked := w.asksChecked()
	if len(asked) != 5 {
		t.Fatalf("the asks were checked %d times, want 5: thrice for the order, once for the pause and once for the question; the session's own turn has nothing pressed to check", len(asked))
	}
	if len(asked[3]) != 2 || asked[3][1] != asked[0][0] {
		t.Fatalf("the check of the pause's turn was shown %q, want the pause and then the order", asked[3])
	}
	order := asked[0][0]
	paused := lastUserOf(w.script.sides(sideAsks)[3])
	has(t, "what the check of the pause's turn was shown", paused, "`"+order+"`", holdOrder, holdPause)
	// Of the order it is shown the words alone, not what mem holds of it.
	_, ofOrder, _ := strings.Cut(paused, "`"+order+"`")
	ofOrder, _, _ = strings.Cut(ofOrder, "\n\n")
	hasNot(t, "what the check of the pause's turn was shown of the order", ofOrder, "What the agent's memory says of it")

	// The person is told once that it waits on them.
	told := strings.Join(f.noticed(0), "\n")
	if n := strings.Count(told, holdLine); n != 1 {
		t.Errorf("the person was told %d times that the order waits on them, want once:\n%s", n, told)
	}
	has(t, "what the person was told", told, holdLine+" (`"+order+"`): "+holdWhy+". Nothing goes on with it by itself until you say so.")

	// The session's own work is told to leave it alone, and is not given
	// it as what to take first.
	reqs := w.script.requests()
	away := lastUser(t, reqs[4])
	has(t, "the prompt of the session's own work", away, "The user is away", "Leave alone what the user put on hold, or what waits for their answer: `"+order+"` \""+holdOrder+"\"")
	hasNot(t, "the prompt of the session's own work", away, "their open asks first")

	// The later check is shown what was found, the pause itself being
	// nowhere near; and the order still waits.
	later := lastUserOf(w.script.sides(sideAsks)[4])
	has(t, "what the check of the question's turn was shown", later, "`"+order+"`", holdFound+holdWhy+" (their words then: \""+holdPause+"\")", holdQuestion)
	open := w.askBookOf(w.Sessions()[0])
	if len(open) != 1 || open[0]["name"] != order || open[0]["waits"] != true || open[0]["on"] != "user" || !strings.Contains(open[0]["found"].(string), holdWhy) {
		t.Errorf("the record of open asks: %v, want the order alone, waiting on the user", open)
	}
	// The question's own prompt names it as what was found of it.
	has(t, "the question's prompt", lastUser(t, reqs[5]), askListed, "in progress: "+holdWhy)
}

// A message the turn did not touch is heard for the person's word alone. A
// check that finds it not done sends nobody back to it and counts no try
// against it. One that finds it done or answered may be reading a word of
// theirs ("stop that, I don't need it") or may have slipped: either way the
// message is put on hold and they are told, and nothing is closed.
func TestMessageTheTurnDidNotTouchIsOnlyHeardForAHold(t *testing.T) {
	for _, verdict := range []string{"not done", "done", "answered"} {
		t.Run(verdict, func(t *testing.T) {
			w := newWorld(t, append(holdSetUp(), says("Kilimanjaro."))...)
			checks := 0
			w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
				if kind != sideAsks {
					return nil
				}
				if checks++; checks <= 3 {
					return verdicts(r, "not done", "no note was written")
				}
				return holdVerdicts(r, func(i int, name string) (string, string, string) {
					if i == 0 {
						return "answered", "", "the reply names the mountain"
					}
					return verdict, "", "what the check makes of the order"
				})
			}
			told := ""
			_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
				f.say(ctx, c, holdOrder)
				from := f.mark()
				f.say(ctx, c, holdQuestion)
				told = strings.Join(f.noticed(from), "\n")
				c.Quit("prompt_input_exit")
				return 0
			}, "-y")
			res.wantCode(t, 0)
			w.script.done()
			if n := len(w.script.requests()); n != 4 {
				t.Errorf("the session made %d requests, want 4: the question takes one reply, and nothing sends the model back to the order", n)
			}
			hasNot(t, "what the person was told in the question's turn", told, "Still not done", "Done:")
			// An exchange that put a message on hold is about the work: it
			// is not asked about as a side question.
			if asides, want := len(w.script.sides(sideAside)), map[bool]int{true: 1, false: 0}[verdict == "not done"]; asides != want {
				t.Errorf("the question's turn was put to the side-question check %d times, want %d", asides, want)
			}
			open := w.askBookOf(w.Sessions()[0])
			if len(open) != 1 {
				t.Fatalf("the record of open asks: %v, want the order alone, still open", open)
			}
			if verdict == "not done" {
				hasNot(t, "what the person was told in the question's turn", told, "Waiting on you")
				if open[0]["waits"] != nil || open[0]["tries"] != nil || open[0]["on"] != nil {
					t.Errorf("the record of open asks: %v, want the order as it was, pressed again by the person's typing", open)
				}
				return
			}
			has(t, "what the person was told in the question's turn", told, holdLine)
			if open[0]["waits"] != true || open[0]["on"] != "user" || open[0]["word"] != holdQuestion {
				t.Errorf("the record of open asks: %v, want the order on hold, with the words typed in that turn", open)
			}
		})
	}
}

// Once a message is on hold, a turn of words alone cannot take it off: the
// check may slip and find it not done while the person asks about something
// else, and the agent is not sent back to the paused work for that. A turn
// that does something is another matter: found not done there, the message
// waits on the person no more, they are told, and still nothing sends the
// agent back for it alone.
func TestHoldSurvivesASlipOfTheCheckInATurnOfWordsAlone(t *testing.T) {
	w := newWorld(t, append(holdSetUp(),
		says("Paused."),
		says("Kilimanjaro."),
		reply(call("c1", "Write", map[string]any{"file_path": "other.txt", "content": "other\n"})),
		says("other.txt is written."),
	)...)
	checks := 0
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		checks++
		switch {
		case checks <= 3:
			return verdicts(r, "not done", "no note was written")
		case checks == 4:
			// The pause's turn: the pause is done, the order waits.
			return holdVerdicts(r, func(i int, name string) (string, string, string) {
				if i == 0 {
					return "done", "", "the agent stopped as asked"
				}
				return "in progress", "user", holdWhy
			})
		}
		// Every later check slips on the order, and judges the turn's own
		// message rightly.
		return holdVerdicts(r, func(i int, name string) (string, string, string) {
			if i == 0 {
				return "not done", "", "chapters 2 to 14 are not written"
			}
			if checks == 5 {
				return "answered", "", "the reply names the mountain"
			}
			return "done", "", "the Write of other.txt shows it"
		})
	}
	var afterQuestion, afterWork string
	marks := map[string]int{}
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, holdOrder)
		f.say(ctx, c, holdPause)
		from := f.mark()
		f.say(ctx, c, holdQuestion)
		afterQuestion = strings.Join(f.noticed(from), "\n")
		marks["question"] = len(w.script.requests())
		if open := w.askBookOf(w.Sessions()[0]); len(open) != 1 || open[0]["waits"] != true || open[0]["on"] != "user" || open[0]["due"] != nil {
			t.Errorf("after a slip in a turn of words alone, the record of open asks: %v, want the order still on hold", open)
		}
		from = f.mark()
		f.say(ctx, c, "write other to other.txt")
		afterWork = strings.Join(f.noticed(from), "\n")
		marks["work"] = len(w.script.requests())
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	if marks["question"] != 5 || marks["work"] != 7 {
		t.Fatalf("requests after the question and after the other work: %v, want 5 and 7: nothing sends the model back to the order", marks)
	}
	hasNot(t, "what the person was told in the question's turn", afterQuestion, "Still not done", "No longer waiting on you", askSentBack)
	has(t, "what the person was told as the other work ended", afterWork, "No longer waiting on you: \""+holdOrder+"\"", "chapters 2 to 14 are not written")
	open := w.askBookOf(w.Sessions()[0])
	if len(open) != 1 || open[0]["waits"] != nil || open[0]["on"] != nil || open[0]["tries"] != nil {
		t.Errorf("the record of open asks: %v, want the order open, waiting on nobody, with no try counted", open)
	}
}

// The person says to go on, and the agent first answers in words: their own
// message is not done, which sends the agent to the work, and the message
// that was on hold is judged again once that work is there.
func TestMessageOnHoldGoesOnWhenTheAgentFirstOnlySaysSo(t *testing.T) {
	w := newWorld(t, append(holdSetUp(),
		says("Paused."),
		says("Resuming the notes with chapter 2."),
		reply(call("c1", "Write", map[string]any{"file_path": "notes.txt", "content": "chapter 2\n"})),
		says("The notes are written."),
	)...)
	checks := 0
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		checks++
		switch {
		case checks <= 3:
			return verdicts(r, "not done", "no note was written")
		case checks == 4:
			return holdVerdicts(r, func(i int, name string) (string, string, string) {
				if i == 0 {
					return "done", "", "the agent stopped as asked"
				}
				return "in progress", "user", holdWhy
			})
		case checks == 5:
			return verdicts(r, "not done", "the agent only said that it resumes")
		}
		return verdicts(r, "done", "the Write of notes.txt shows it")
	}
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, holdOrder)
		f.say(ctx, c, holdPause)
		f.say(ctx, c, holdResume)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	asked := w.asksChecked()
	if len(asked) != 6 || len(asked[5]) != 2 || asked[5][0] != asked[0][0] {
		t.Fatalf("the checks were shown %q, want the order judged again with the word to go on once the work was there", asked)
	}
	if got := w.Read("notes.txt"); got != "chapter 2\n" {
		t.Errorf("notes.txt = %q", got)
	}
	if open := w.askBookOf(w.Sessions()[0]); len(open) != 0 {
		t.Errorf("asks still open in the session's record: %v", open)
	}
}

// A message that waits on the person goes on at their word: the check of
// the turn they say it in judges it as any message the turn worked on.
func TestMessageOnHoldGoesOnAtThePersonsWord(t *testing.T) {
	w := newWorld(t, append(holdSetUp(),
		says("Paused."),
		reply(call("c1", "Write", map[string]any{"file_path": "notes.txt", "content": "chapter 2\n"})),
		says("The notes are written."),
	)...)
	checks := 0
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		checks++
		switch {
		case checks <= 3:
			return verdicts(r, "not done", "no note was written")
		case checks == 4:
			return holdVerdicts(r, func(i int, name string) (string, string, string) {
				if i == 0 {
					return "done", "", "the agent stopped as asked"
				}
				return "in progress", "user", holdWhy
			})
		}
		return verdicts(r, "done", "the Write of notes.txt shows it")
	}
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, holdOrder)
		f.say(ctx, c, holdPause)
		f.say(ctx, c, holdResume)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	asked := w.asksChecked()
	if len(asked) != 5 || len(asked[4]) != 2 || asked[4][0] != asked[0][0] {
		t.Fatalf("the checks were shown %q, want the order judged again, with the word to go on, as that turn ends", asked)
	}
	has(t, "what the last check was shown", lastUserOf(w.script.sides(sideAsks)[4]), holdFound+holdWhy, holdResume)
	if open := w.askBookOf(w.Sessions()[0]); len(open) != 0 {
		t.Errorf("asks still open in the session's record: %v", open)
	}
}

// The line of the task list for a message that waits on the person says so,
// and what the check says an ask in progress waits on is read as the person
// or as the first word of what runs beside the conversation.
func TestHeldAskInTheTaskListAndWhatAnAskWaitsOn(t *testing.T) {
	open := []askRecord{
		{Name: "asked-a", Words: "write the notes", Waits: true, On: onUser, Found: "in progress: paused"},
		{Name: "asked-b", Words: "run the suite", Waits: true, On: "bg4", Found: "in progress: bg4 runs it"},
		{Name: "asked-c", Words: "fix the typo"},
	}
	got := shownAsks(open, nil)
	want := []string{"write the notes (waits on you)", "run the suite", "fix the typo"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("the task list's lines: %q, want %q", got, want)
	}
	if !open[0].held() || open[1].held() || open[2].held() || open[0].pressed() || open[1].pressed() || !open[2].pressed() {
		t.Errorf("held and pressed do not tell the three apart")
	}

	judged := []askJudged{{rec: askRecord{Name: "a"}}, {rec: askRecord{Name: "b"}}, {rec: askRecord{Name: "c"}}}
	text := `{"asks": [
		{"name": "a", "verdict": "in progress", "waits_on": "The user.", "reason": "paused"},
		{"name": "b", "verdict": "in progress", "waits_on": "bg4 (make release)", "reason": "the release runs"},
		{"name": "c", "verdict": "in progress", "waits_on": "", "reason": "it will do it"}]}`
	v, err := readVerdicts(text, judged, []string{"bg4 (make release)"})
	if err != nil {
		t.Fatal(err)
	}
	if v["a"].verdict != verdictWaits || v["a"].on != onUser || v["b"].verdict != verdictWaits || v["b"].on != "bg4" || v["c"].verdict != verdictNotDone {
		t.Errorf("verdicts read: %+v", v)
	}
}

// The whole of it at a person's own screen: an order, a pause, a question
// about something else, and the word to go on. The pause is told as a hold
// and marks the order's line in the task list; the question is answered and
// leaves the model's view as the work goes on; and the order is done.
func TestPauseThenSideQuestionThenGoOnAtThePersonsScreen(t *testing.T) {
	w := newWorld(t, append(holdSetUp(),
		says("Paused. I will not go on with the notes until you say so."),
		says("Kilimanjaro."),
		reply(call("c1", "Write", map[string]any{"file_path": "notes.txt", "content": "chapter 2\n"})),
		says("The notes are written."),
	)...)
	checks := 0
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		switch kind {
		case sideAside:
			return &apptest.Reply{Text: `{"beside": true, "why": "it is about a mountain"}`}
		case sideNext:
			return &apptest.Reply{Text: `{"goes_on": false}`}
		case sideAsks:
			checks++
			last := lastUserOf(r)
			switch {
			case checks <= 3:
				return verdicts(r, "not done", "no note was written")
			case strings.Contains(last, holdResume):
				return verdicts(r, "done", "the Write of notes.txt shows it")
			case strings.Contains(last, holdQuestion):
				return holdVerdicts(r, func(i int, name string) (string, string, string) {
					if i == 0 {
						return "in progress", "user", holdWhy
					}
					return "answered", "", "the reply names the mountain"
				})
			}
			return holdVerdicts(r, func(i int, name string) (string, string, string) {
				if i == 0 {
					return "done", "", "the agent stopped as asked"
				}
				return "in progress", "user", holdWhy
			})
		}
		return nil
	}
	s := w.sit("-y")
	s.see("Type a prompt and Enter.")
	s.typeLine(holdOrder)
	s.see("Still not done after three tries")
	s.see("-- done in ")
	s.typeLine(holdPause)
	s.see("Paused. I will not go on with the notes until you say so.")
	s.see(holdLine)
	s.see("Nothing goes on with it by itself until you say so.")
	s.see("-- done in ")
	s.typeLine(holdQuestion)
	s.see("Kilimanjaro.")
	s.see("-- done in ")
	s.typeLine(holdResume)
	s.see("Your side question \"" + holdQuestion + "\" and its answer left the model's context as the work goes on")
	s.see("The notes are written.")
	s.see("-- done in ")
	s.typeLine("/exit")
	if code := s.exit(); code != 0 {
		t.Fatalf("exit code %d\n%s", code, s.out.String())
	}
	w.script.done()
	has(t, "the screen", s.out.String(), "(waits on you)")
	if got := w.Read("notes.txt"); got != "chapter 2\n" {
		t.Errorf("notes.txt = %q", got)
	}
	// The request that went on with the notes holds nothing of the question.
	reqs := w.script.requests()
	hasNot(t, "the request that goes on with the notes", conversation(reqs[5]), "tallest mountain", "Kilimanjaro")
	has(t, "the request that goes on with the notes", conversation(reqs[5]), holdPause, holdResume)
	if open := w.askBookOf(w.Sessions()[0]); len(open) != 0 {
		t.Errorf("asks still open in the session's record: %v", open)
	}
}

// What a small model writes loosely is still read as it meant it: the user
// as what a message waits on, a verdict in words of its own that says the
// message is on hold, and an entry matched by its place only where no entry
// names that message.
func TestLooseAnswersOfTheCheckAboutAHold(t *testing.T) {
	for on, want := range map[string]bool{
		"user": true, "the user": true, "The user's word": true, "user (paused)": true, "User: their go-ahead": true, "you": true, "users": true,
		"": false, "none": false, "bg4": false, "user-sync (the job)": false, "the build": false, "a user story": false,
	} {
		if got := waitsOnUser(on); got != want {
			t.Errorf("waitsOnUser(%q) = %v, want %v", on, got, want)
		}
	}
	for verdict, want := range map[string]bool{
		"on hold": true, "On_Hold": true, "paused": true, "held": true, "in progress (on hold)": true, "waiting on the user": true, "waits on user": true,
		"withheld": false, "not done": false, "done": false, "holding steady": false, "": false,
		// A verdict that only speaks of a pause is none: the whole of it must
		// be one of the phrases.
		"done (it had been paused)": false, "not done, no longer on hold": false, "not paused": false, "done, was on hold": false,
	} {
		if got := heldVerdict(verdict); got != want {
			t.Errorf("heldVerdict(%q) = %v, want %v", verdict, got, want)
		}
	}

	judged := []askJudged{{rec: askRecord{Name: "asked-pause"}}, {rec: askRecord{Name: "asked-order"}, heard: true}}
	// "paused" is in progress, waiting on the user, when it names nothing
	// else to wait on.
	v, err := readVerdicts(`{"asks": [{"name": "asked-pause", "verdict": "done", "reason": "stopped"}, {"name": "asked-order", "verdict": "paused", "reason": "the user paused it"}]}`, judged, nil)
	if err != nil || v["asked-order"].verdict != verdictWaits || v["asked-order"].on != onUser || v["asked-pause"].verdict != verdictDone {
		t.Errorf("a verdict of \"paused\": %+v, %v", v, err)
	}
	// So is "on hold" that names nothing to wait on, and one that names a
	// thing that runs: the pause is the person's, and the work must not go
	// on by itself when that thing ends.
	v, err = readVerdicts(`{"asks": [{"name": "asked-pause", "verdict": "done", "reason": "stopped"}, {"name": "asked-order", "verdict": "on hold", "waits_on": "none", "reason": "the user paused it"}]}`, judged, []string{"bg4 Bash: ./crawl.sh"})
	if err != nil || v["asked-order"].verdict != verdictWaits || v["asked-order"].on != onUser {
		t.Errorf("a verdict of \"on hold\" that waits on \"none\": %+v, %v", v, err)
	}
	v, err = readVerdicts(`{"asks": [{"name": "asked-pause", "verdict": "done", "reason": "stopped"}, {"name": "asked-order", "verdict": "on hold", "waits_on": "bg4", "reason": "until the crawl ends"}]}`, judged, []string{"bg4 Bash: ./crawl.sh"})
	if err != nil || v["asked-order"].verdict != verdictWaits || v["asked-order"].on != onUser {
		t.Errorf("a verdict of \"on hold\" that waits on a thing that runs: %+v, %v", v, err)
	}
	// The answer lists the order first and copies the pause's name loosely:
	// the order, which the turn did not touch, has an entry of its own, so
	// the loose one is the turn's own message's, the only one left.
	v, err = readVerdicts(`{"asks": [{"name": "asked-order", "verdict": "in progress", "waits_on": "user", "reason": "paused"}, {"name": "the pause", "verdict": "done", "reason": "stopped"}]}`, judged, nil)
	if err != nil || v["asked-order"].verdict != verdictWaits || v["asked-order"].on != onUser || v["asked-pause"].verdict != verdictDone {
		t.Errorf("an answer that names the order exactly and the pause loosely: %+v, %v", v, err)
	}
	// An answer that judges the turn's own message alone, under a loosely
	// copied name: it is that message's, as it was before other messages
	// were shown along.
	v, err = readVerdicts(`{"name": "the pause", "verdict": "done", "reason": "stopped"}`, judged, nil)
	if err != nil || v["asked-pause"].verdict != verdictDone || len(v) != 1 {
		t.Errorf("an answer about the turn's own message alone, loosely named: %+v, %v", v, err)
	}
	// Both named loosely, in the order shown: the turn's own message takes
	// the first, and the message the turn did not touch takes none, since a
	// hold put on the wrong message would be worse than none.
	v, err = readVerdicts(`{"asks": [{"name": "the pause", "verdict": "done", "reason": "stopped"}, {"name": "the order", "verdict": "in progress", "waits_on": "user", "reason": "paused"}]}`, judged, nil)
	if err != nil || v["asked-pause"].verdict != verdictDone || len(v) != 1 {
		t.Errorf("an answer that names both loosely: %+v, %v", v, err)
	}
	// A reason the check left empty is said in words of gnosh's own.
	if got := reasonOr(" it waits. ", "none given"); got != "it waits" {
		t.Errorf("reasonOr of a reason = %q", got)
	}
	if got := reasonOr(" . ", "none given"); got != "none given" {
		t.Errorf("reasonOr of no reason = %q", got)
	}
}

// The line of a woken turn says to do no more only when all the work it was
// set for waits on the person.
func TestWokenTurnIsHeldOnlyWhenAllItsWorkIs(t *testing.T) {
	j := &join{}
	j.asks.open = []askRecord{{Name: "asked-a", Waits: true, On: onUser}, {Name: "asked-b"}, {Name: "asked-c", Waits: true, On: "bg4"}}
	for _, c := range []struct {
		names []string
		want  bool
	}{
		{[]string{"asked-a"}, true},
		{[]string{"asked-a", "asked-b"}, false},
		{[]string{"asked-c"}, false},
		{[]string{"asked-gone"}, false},
		{nil, false},
	} {
		if got := j.heldAll(c.names); got != c.want {
			t.Errorf("heldAll(%q) = %v, want %v", c.names, got, c.want)
		}
	}
}

// The words kept with a hold are what the person typed in that turn, but
// for the message itself.
func TestWordsKeptWithAHold(t *testing.T) {
	long := strings.Repeat("wait ", 100)
	for _, c := range []struct {
		asked []string
		own   string
		want  string
	}{
		{[]string{"pause the notes for now"}, "write notes", "pause the notes for now"},
		{[]string{"write notes", "  hold on,\nstop that for now "}, "write notes", "hold on, stop that for now"},
		{[]string{"write notes"}, "write notes", ""},
		{[]string{"a", "b"}, "write notes", "a / b"},
		{nil, "write notes", ""},
	} {
		if got := heldWords(c.asked, c.own); got != c.want {
			t.Errorf("heldWords(%q, %q) = %q, want %q", c.asked, c.own, got, c.want)
		}
	}
	if got := heldWords([]string{long}, "write notes"); len(got) > maxHeldWords+len("…") || !strings.HasPrefix(got, "wait wait") {
		t.Errorf("a long message is kept as %d bytes: %q", len(got), got)
	}
}

// A message on hold that the check finds waiting on a thing that runs, in
// a turn that did something, waits on the person no more, and they are told
// as of any hold that ends. In a turn of words alone the same answer
// changes nothing: no tool was called, so nothing can have been started.
func TestHoldEndsWhenTheWorkWaitsOnAThingThatRuns(t *testing.T) {
	for _, calls := range []int{1, 0} {
		b := newBench(t, Options{}, nil)
		rec := askRecord{Name: "asked-bench", Words: "run the benchmarks", Waits: true, On: onUser, Found: "in progress: the user paused it", Word: "pause the benchmarks"}
		b.j.mu.Lock()
		b.j.asks.open = []askRecord{rec}
		b.j.turn.calls, b.j.turn.typed = calls, true
		b.j.mu.Unlock()
		verdicts := map[string]askVerdict{rec.Name: {verdict: verdictWaits, on: "bg5", reason: "the benchmarks run again in the background."}}
		if v := b.j.applyVerdicts(context.Background(), nil, nil, []askJudged{{rec: rec}}, verdicts, false); v.Action != agent.End {
			t.Fatalf("with %d calls the turn does not end: %+v", calls, v)
		}
		b.j.mu.Lock()
		got := b.j.asks.open[0]
		b.j.mu.Unlock()
		b.mu.Lock()
		told := strings.Join(b.notices, "\n")
		b.mu.Unlock()
		if calls == 0 {
			if !got.held() || got.Word != rec.Word || got.Found != rec.Found {
				t.Errorf("a turn of words alone changed the hold: %+v", got)
			}
			hasNot(t, "what the person was told after a turn of words alone", told, "No longer waiting on you")
			continue
		}
		if got.held() || !got.Waits || got.On != "bg5" || got.Word != "" {
			t.Errorf("after a turn that did something the message is kept as %+v, want waiting on bg5", got)
		}
		has(t, "what the person was told", told, "No longer waiting on you: \"run the benchmarks\" (`asked-bench`): it waits on bg5 (the benchmarks run again in the background).")
	}
}
