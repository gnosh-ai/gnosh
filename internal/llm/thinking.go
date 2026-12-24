package llm

import (
	"errors"
	"regexp"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// This file is the thinking a request sends the model back on the
// chat-completions types (Config.HistoryThinking). A reasoning model plans
// in it, and between the steps of a turn it goes on from what it thought:
// one that is not given it thinks the whole of it again at every step.
// Its chat template leaves out the thinking of turns that are over.

// ResendsThinking reports whether the thinking of the turn in progress goes
// back to model with each request (core.ThinkingResender).
func (p *provider) ResendsThinking(model string) bool {
	_, refused := p.noThinking.Load(model)
	return p.historyThinking != "drop" && !refused
}

// thinkingFrom returns the index of the first message of req whose thinking
// is sent.
func (p *provider) thinkingFrom(req *core.Request) int {
	switch {
	case !p.ResendsThinking(req.Model):
		return len(req.Messages)
	case p.historyThinking == "turn":
		return core.TurnInProgress(req.Messages)
	}
	return 0
}

// thinkingField is what the server calls the thinking of a message.
func (p *provider) thinkingField() string {
	if p.saysReasoning.Load() {
		return "reasoning"
	}
	return "reasoning_content"
}

// namesThinking finds that field in a server's refusal, and no field whose
// name only begins like it (reasoning_effort).
var namesThinking = regexp.MustCompile(`\breasoning(_content)?\b`)

// afterThinkingError reports whether err is a server that does not take the
// thinking send holds: it is then to be sent the request again, and is sent
// none from now on.
func (p *provider) afterThinkingError(send *core.Request, err error) bool {
	var pe *core.ProviderError
	if p.kind == TypeAnthropic || !errors.As(err, &pe) || pe.Status < 400 || pe.Status >= 500 ||
		!namesThinking.MatchString(strings.ToLower(pe.Message+"\n"+pe.Body)) {
		return false
	}
	for _, m := range send.Messages[p.thinkingFrom(send):] {
		if m.Role == core.RoleAssistant && thinkingOf(m) != "" {
			p.noThinking.Store(send.Model, true)
			return true
		}
	}
	return false
}

// thinkingOf returns a message's thinking, its blocks a blank line apart.
func thinkingOf(m core.Message) string {
	var parts []string
	for _, b := range m.Blocks {
		if b.Type == core.BlockThinking && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}
