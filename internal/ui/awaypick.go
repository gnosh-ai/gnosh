package ui

import (
	"net"
	"net/url"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/ui/menu"
)

// The first run asks whether to work while the person is away (Jae, 21
// December 2026: "upon first run it should let you choose and have you
// understand... namely that if you're paying for a third party server then
// you'll be incurring costs, whereas if you own the hardware then you want
// it on so you don't lose time"; spec/DECISIONS.md item 479). Asked as a
// session starts while nothing has chosen awayAfter (SessionInfo.AskAway);
// the answer is /away on or off, kept for later sessions. On is the choice
// the cursor starts on where the model's server is the person's own; Esc
// asks again next time.

// awayChoices are the answers, in order, and what each runs.
var awayChoices = []struct{ label, about, line string }{
	{"On", "work while I'm away", "/away on"},
	{"Off", "wait for me", "/away off"},
}

// askAway opens the question, where nothing has chosen yet.
func (s *session) askAway() {
	if !s.info.AskAway || !s.info.Interactive {
		return
	}
	th := &s.th
	where := modelHost(s.info.Address, s.info.Provider)
	if s.info.OwnServer {
		where += ", on your own machine or network"
	}
	model := s.info.Model
	if model == "" {
		model = "Your model"
	}
	body := []string{
		th.Quiet.Render("A few minutes after your last turn, gnosh goes on with your work by itself, a turn at a time."),
		th.Quiet.Render("Each turn is requests to " + model + " (" + where + ")."),
		th.Quiet.Render("· A third party's server you pay for: that costs while you're away."),
		th.Quiet.Render("· Hardware you own: leave it on, so no time is lost."),
		th.Quiet.Render("/away turns it on or off later."),
	}
	sel := 1
	if s.info.OwnServer {
		sel = 0
	}
	var opts []menu.Option
	for _, c := range awayChoices {
		opts = append(opts, menu.Option{Label: c.label, Description: c.about})
	}
	pick := &question{q: agent.Question{Kind: "away", Title: "Keep working while you're away?"}}
	pick.ui = menu.NewSelect(menu.SelectOptions{Title: pick.q.Title, Body: body, Options: opts, Selected: sel, CancelHint: "ask next time", Theme: th.Menu, Metrics: s.m})
	pick.local = func(res menu.Result) {
		if res.Cancelled || res.Index < 0 || res.Index >= len(awayChoices) {
			return
		}
		s.run(awayChoices[res.Index].line)
	}
	s.openLocal(pick)
}

// modelHost names where a model's server is: the host of its address, or
// the provider where there is none.
func modelHost(address, provider string) string {
	host := strings.TrimSpace(address)
	if u, err := url.Parse(host); err == nil && u.Host != "" {
		host = u.Hostname()
	} else if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	switch {
	case host != "":
		return host
	case provider != "":
		return provider
	}
	return "its server"
}
