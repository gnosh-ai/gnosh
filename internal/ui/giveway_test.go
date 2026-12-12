package ui

import (
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// The question whether to install a newer release is gnosh's own: neither
// the person nor the model asked for it, and the session puts it as a turn
// of the person's ends (app/update.go), which is when they start to write
// their next prompt. It gives way to that writing. Before, it took their
// keys once they paused: the letters were lost, a k moved its cursor, a
// digit chose, and the Enter that was to send the prompt answered the
// question (Jae, 12 December 2026, of his chat on a machine at home: "i
// told it to speed something up, it's not doing it").

// release is the question about a newer release as the session puts it,
// open until until.
func release(id string, until time.Time) agent.Question {
	return agent.Question{
		ID: id, Kind: "update", Title: "Install gnosh 1.2.0?",
		Text: "gnosh 1.2.0 was released on 12 December 2026. This is gnosh 1.1.0.",
		Choices: []agent.Choice{
			{Key: "no", Label: "Not now"},
			{Key: "yes", Label: "Yes: fetch gnosh 1.2.0 and install it"},
			{Key: "skip", Label: "Skip gnosh 1.2.0: do not offer it again"},
		},
		Data: app.QuestionData{Until: until, PersonOnly: true, ByItself: true},
	}
}

// afterTurn runs a turn of the person's prompt to its end and puts the
// question about a release, as the session does then.
func afterTurn(t *testing.T) *rig {
	t.Helper()
	g := newRig(t, 100, 30, text.NoColor)
	g.keys(`"speed up the build" <Enter>`).start()
	g.ev(said("The build keeps its modules between runs now.\n"), replyEnd(core.StopEndTurn), turnEnd(agent.EndCompleted), idle())
	g.ev(&agent.QuestionEvent{Question: release("u1", g.now.Add(2*time.Minute))})
	return g
}

// gaveWay fails the test unless the question about the release was
// closed unanswered, nothing chosen, and the prompt want went out whole
// after the first one.
func gaveWay(t *testing.T, g *rig, want string) {
	t.Helper()
	if len(g.c.answers) != 1 || g.c.answers[0].id != "u1" || g.c.answers[0].ans.Choice != app.GaveWay {
		t.Fatalf("the question was answered %+v; want it closed unanswered (%q), nothing chosen", g.c.answers, app.GaveWay)
	}
	if sent := g.c.sent(); len(sent) != 2 || sent[1] != want {
		t.Fatalf("the prompts sent: %q, and the box holds %q; want %q sent whole after the first", sent, g.box(), want)
	}
	g.liveLacks("Install gnosh 1.2.0?", "Not now")
	g.once("? Install gnosh 1.2.0? closed unanswered: you were typing")
	// The session's word that the question is over adds nothing.
	g.ev(&agent.AnswerEvent{ID: "u1", Answer: g.c.answers[0].ans})
	g.once("Install gnosh 1.2.0?")
}

// His case: the person reads the reply, pauses, and types their next
// prompt. The first key closes the question unanswered, as had its time
// run out, and is the first of the prompt, which goes out whole with the
// Enter. On the old code the Enter answered "Yes: fetch gnosh 1.2.0 and
// install it": the two k's of "make it quicker" moved the cursor there.
func TestReleaseQuestionGivesWayToThePrompt(t *testing.T) {
	g := afterTurn(t)
	g.liveHas("Install gnosh 1.2.0?", "Not now", "Yes: fetch gnosh 1.2.0 and install it")
	g.wait(3 * time.Second)
	g.keys(`"make it quicker" <Enter>`)
	gaveWay(t, g, "make it quicker")
}

// A prompt with digits, j and k in it chooses nothing: a digit picked an
// answer at once, and j and k moved the cursor. A paste gives way too: it
// went into the box, and the Enter after it answered the question.
func TestReleaseQuestionTakesNoLetterOrDigit(t *testing.T) {
	for _, tc := range []struct{ name, keys, want string }{
		{"a digit first", `"2 jobs keep failing, look at the k8s logs" <Enter>`, "2 jobs keep failing, look at the k8s logs"},
		{"j, k and a digit", `"just keep 3 of them" <Enter>`, "just keep 3 of them"},
		{"a paste", `<Paste "jk 123"> <Enter>`, "jk 123"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := afterTurn(t)
			g.wait(3 * time.Second)
			g.keys(tc.keys)
			gaveWay(t, g, tc.want)
		})
	}
}

// A person who had begun their next prompt when the question came keeps
// every key: it is not put while the box holds words of theirs (the
// answer app.NotPut, and the session puts it as a later turn ends), so
// the rest of the prompt after their pause is theirs. On the old code it
// was put, the keys after the pause went to it, and the Enter answered
// it, with the first half of the prompt left in the box. A prompt brought
// back with Up as the question came is words of theirs as well.
func TestReleaseQuestionWaitsWhileThePromptIsWritten(t *testing.T) {
	for _, tc := range []struct{ name, before, after, want string }{
		{"typed", `"make it"`, `" quicker" <Enter>`, "make it quicker"},
		{"brought back with Up", ``, `<Enter>`, "speed up the build"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newRig(t, 100, 30, text.NoColor)
			g.keys(`"speed up the build" <Enter>`).start()
			g.ev(said("The build keeps its modules between runs now.\n"), replyEnd(core.StopEndTurn), turnEnd(agent.EndCompleted), idle())
			if tc.before != "" {
				g.keys(tc.before)
			}
			g.ev(&agent.QuestionEvent{Question: release("u1", g.now.Add(2*time.Minute))})
			if tc.before == "" {
				// Up as the question came: keys typed before it could be
				// read go to the box.
				g.keys(`<Up>`)
			}
			g.wait(2 * time.Second)
			g.keys(tc.after)
			want := app.NotPut
			if tc.before == "" {
				// (Put, and closed as the prompt came back.)
				want = app.GaveWay
			}
			if len(g.c.answers) != 1 || g.c.answers[0].id != "u1" || g.c.answers[0].ans.Choice != want {
				t.Fatalf("the question was answered %+v; want %q, nothing chosen", g.c.answers, want)
			}
			if sent := g.c.sent(); len(sent) != 2 || sent[1] != tc.want {
				t.Fatalf("the prompts sent: %q, and the box holds %q; want %q sent whole after the first", sent, g.box(), tc.want)
			}
			g.liveLacks("Install gnosh 1.2.0?")
			if tc.before != "" {
				g.committedLacks("Install gnosh 1.2.0?")
			}
		})
	}
}

// A question that gives way, waiting behind one the model asked (a
// sub-agent's in the background, say), is not put when its turn comes
// while the box holds words: the question behind it comes up instead.
func TestReleaseQuestionBehindAnotherWaitsForTheBox(t *testing.T) {
	g := newRig(t, 100, 30, text.NoColor)
	g.keys(`"clean up" <Enter>`).start()
	g.ev(toolCall("c1", "Bash"), replyEnd(core.StopToolUse), toolStart("c1", "Bash", map[string]any{"command": "rm -rf build"}))
	g.ev(&agent.QuestionEvent{Question: permission("p1")})
	g.ev(&agent.QuestionEvent{Question: release("u1", g.now.Add(2*time.Minute))})
	g.ev(&agent.QuestionEvent{Question: permission("p2")})
	// Typed before the first question could be read: into the box.
	g.keys(`"and then"`)
	g.wait(3 * time.Second).keys(`<Enter>`)
	if len(g.c.answers) != 2 || g.c.answers[0].ans.Choice != "yes" || g.c.answers[1].id != "u1" || g.c.answers[1].ans.Choice != app.NotPut {
		t.Fatalf("answered %+v; want the first question yes, and the one about the release not put", g.c.answers)
	}
	g.liveHas("Allow Bash?").liveLacks("Install gnosh 1.2.0?")
	if g.box() != "and then" {
		t.Fatalf("the box holds %q", g.box())
	}
}

// With nothing typed the cursor keys and Enter answer the question as
// they did, and stop at its ends. Its options carry no numbers, and the
// line of its keys offers none, since a digit is the first key of a
// prompt; on the old code they read "1. Not now" and "1-3 pick".
func TestReleaseQuestionTakesTheCursorKeys(t *testing.T) {
	for _, tc := range []struct{ keys, choice, record string }{
		{`<Enter>`, "no", "? Install gnosh 1.2.0? Not now"},
		{`<Down> <Enter>`, "yes", "? Install gnosh 1.2.0? Yes: fetch gnosh 1.2.0 and install it"},
		{`<Down> <Down> <Down> <Enter>`, "skip", "? Install gnosh 1.2.0? Skip gnosh 1.2.0: do not offer it again"},
	} {
		t.Run(tc.choice, func(t *testing.T) {
			g := afterTurn(t)
			g.liveHas("> Not now", "Enter choose").liveLacks("1. Not now", "2. Yes", "1-3 pick")
			g.wait(3 * time.Second)
			g.keys(tc.keys)
			if len(g.c.answers) != 1 || g.c.answers[0].id != "u1" || g.c.answers[0].ans.Choice != tc.choice {
				t.Fatalf("%s answered %+v, want %q", tc.keys, g.c.answers, tc.choice)
			}
			g.once(tc.record)
			if sent := g.c.sent(); len(sent) != 1 || g.box() != "" {
				t.Fatalf("an answer also sent %q, and left %q in the box", sent[1:], g.box())
			}
		})
	}
}

// Up, pressed for the history out of habit as the person turns to their
// next prompt (Jae uses it all the time: item 430), stays on "Not now",
// once or twice, and the Enter after it is not now: nothing is skipped or
// installed. The cursor went round from "Not now" to "Skip gnosh 1.2.0: do
// not offer it again", so that the Enter passed the release over on the
// whole machine, and with a second Up on to "Yes", which installed it.
func TestReleaseQuestionUpStaysOnNotNow(t *testing.T) {
	for _, keys := range []string{`<Up> <Enter>`, `<Up> <Up> <Enter>`} {
		t.Run(keys, func(t *testing.T) {
			g := afterTurn(t)
			g.wait(3 * time.Second)
			g.keys(keys)
			if len(g.c.answers) != 1 || g.c.answers[0].id != "u1" || g.c.answers[0].ans.Choice != "no" {
				t.Fatalf("%s answered %+v; want not now (%q), and nothing skipped", keys, g.c.answers, "no")
			}
			g.once("? Install gnosh 1.2.0? Not now").committedLacks("Skip gnosh 1.2.0", "Yes: fetch")
		})
	}
}

// Only a question gnosh put by itself gives way. One the model asked for
// keeps the keys as it did: once the person has paused, a "2" answers a
// permission question and the model's own question (AskUserQuestion).
// The question about a release, put after the same turn, takes the same
// key as the first of a prompt.
func TestOnlyAQuestionPutByItselfGivesWay(t *testing.T) {
	g := newRig(t, 100, 30, text.NoColor)
	g.keys(`"clean up" <Enter>`).start()
	g.ev(toolCall("c1", "Bash"), replyEnd(core.StopToolUse), toolStart("c1", "Bash", map[string]any{"command": "rm -rf build"}))
	g.ev(&agent.QuestionEvent{Question: permission("p1")})
	g.wait(3 * time.Second).keys(`"2"`)
	if len(g.c.answers) != 1 || g.c.answers[0].id != "p1" || g.c.answers[0].ans.Choice != "always:0" || g.box() != "" {
		t.Fatalf("a 2 on the permission question: answered %+v, box %q; want the second answer, as before", g.c.answers, g.box())
	}

	g = newRig(t, 100, 30, text.NoColor)
	g.keys(`"ask me" <Enter>`).start()
	form := app.QuestionForm{Questions: []app.FormQuestion{
		{Question: "Which database?", Header: "Database", Options: []app.FormOption{{Label: "SQLite"}, {Label: "Postgres"}}},
	}}
	g.ev(&agent.QuestionEvent{Question: agent.Question{ID: "q1", Kind: "question", Tool: "AskUserQuestion", Title: "The model has a question", Data: form}})
	g.wait(3 * time.Second).keys(`"2"`)
	if len(g.c.answers) != 1 || g.c.answers[0].id != "q1" || g.box() != "" {
		t.Fatalf("a 2 on the model's question: answered %+v, box %q; want it answered, as before", g.c.answers, g.box())
	}
	if got, _ := g.c.answers[0].ans.Data.(map[string]string); got["Which database?"] != "Postgres" {
		t.Fatalf("a 2 on the model's question answered %v, want Postgres", got)
	}

	g = afterTurn(t)
	g.wait(3 * time.Second).keys(`"2"`)
	if len(g.c.answers) != 1 || g.c.answers[0].ans.Choice != app.GaveWay || g.box() != "2" {
		t.Fatalf("a 2 on the question about a release: answered %+v, box %q; want it closed unanswered and the 2 in the box", g.c.answers, g.box())
	}
}
