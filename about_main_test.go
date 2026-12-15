package main

import (
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// The whole program, mem and frames in it, asked how it works (Jae, 15
// December 2026: "i asked a simple question, how do rules work in terms of
// gnosh architecture, and it takes a while, too long to think"): the pages
// that answer stand after mem's line, which asks the model to look in mem
// before it answers, so that they have the last word; the reply is the first
// and only one; and an ordinary prompt still ends with mem's line.
func TestBinaryAnswersAboutItself(t *testing.T) {
	w := apptest.NewWorld(t)
	asksAnswered(w)
	w.Model.Add(apptest.Reply{Text: "There are three kinds of rules."}, apptest.Reply{Text: "It is renamed."})
	r := gnosh(t, w, "-y", "-p", "how do rules work in terms of gnosh architecture").wantCode(t, 0)
	if !strings.Contains(r.out, "There are three kinds of rules.") {
		t.Errorf("the answer: %q", r.out)
	}
	gnosh(t, w, "-y", "-c", "-p", "rename the port flag").wantCode(t, 0)

	own := ownRequests(w)
	if len(own) != 2 {
		t.Fatalf("%d requests of the session's own, want one for each prompt", len(own))
	}
	last := func(req apptest.Request) string {
		msgs := req.Messages()
		return strings.TrimSpace(apptest.Text(msgs[len(msgs)-1]))
	}
	texts := prompt.Builtin()
	asked, memLine := last(own[0]), strings.TrimSuffix(texts.MemLine(), prompt.Close)
	guide := strings.TrimPrefix(texts.About([]string{"about-rules", "about-gnosh"}, nil, "-"), prompt.Open)
	_, guide, _ = strings.Cut(guide, "(-).") // which build it is differs
	if !strings.HasSuffix(asked, guide) {
		t.Errorf("the question does not end with the guide's pages:\n%s", asked)
	}
	if at := strings.Index(asked, memLine); at < 0 || at > strings.Index(asked, guide) {
		t.Errorf("mem's line is not before the guide:\n%s", asked)
	}
	order := last(own[1])
	if strings.Contains(order, "how gnosh itself works") || !strings.Contains(order, memLine) {
		t.Errorf("the order that followed went out as:\n%s", order)
	}
	checkSession(t, w)
}
