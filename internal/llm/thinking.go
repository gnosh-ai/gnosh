package llm

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// This file is the thinking a request sends the model back on the
// chat-completions types (Config.HistoryThinking). A reasoning model plans
// in it, and between the steps of a turn it goes on from what it thought:
// one that is not given it thinks the whole of it again at every step.
// Its chat template leaves out the thinking of turns that are over.

// refusal is a model whose server refused the thinking of a request, and what
// the request had called it.
type refusal struct{ model, field string }

// ResendsThinking reports whether the thinking of the turn in progress would go
// back to the model with req (core.ThinkingResender). Anthropic's API wants it
// back whatever room there is.
func (p *provider) ResendsThinking(req *core.Request) bool {
	if p.historyThinking == "drop" || req.NoPastThinking && p.kind != TypeAnthropic {
		return false
	}
	_, refused := p.noThinking.Load(refusal{req.Model, p.thinkingField()})
	return !refused
}

// thinkingFrom returns the index of the first message of req whose thinking
// is sent.
func (p *provider) thinkingFrom(req *core.Request) int {
	switch {
	case !p.ResendsThinking(req):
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

// namesThinking finds a name for it in a server's refusal, and no longer name
// it is part of: another field's (reasoning_effort), a model's
// (phi-4-reasoning).
var namesThinking = regexp.MustCompile(`(^|[^\w/-])reasoning(_content)?([^\w/-]|$)`)

// afterThinkingError reports whether err is a server that does not take the
// thinking send holds: it is then to be sent the request again, and is sent
// none under that name from now on. (It may have another for it, which its
// answers tell.)
func (p *provider) afterThinkingError(send *core.Request, err error) bool {
	var pe *core.ProviderError
	if p.kind == TypeAnthropic || !errors.As(err, &pe) ||
		pe.Status != http.StatusBadRequest && pe.Status != http.StatusUnprocessableEntity ||
		!namesThinking.MatchString(strings.ToLower(pe.Message+"\n"+pe.Body)) {
		return false
	}
	for _, m := range send.Messages[p.thinkingFrom(send):] {
		if m.Role == core.RoleAssistant && thinkingOf(m) != "" {
			p.noThinking.Store(refusal{send.Model, p.thinkingField()}, true)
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
