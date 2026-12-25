package llm

import (
	"cmp"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// This file is the thinking a request sends the model back on the
// chat-completions types (Config.HistoryThinking). A reasoning model plans
// in it, and between the steps of a turn it goes on from what it thought:
// one that is not given it thinks the whole of it again at every step. Most
// chat templates leave out the thinking of turns that are over; a server that
// wants it in every reply reads that too (thinkingField).

// ThinkingFrom returns where in req's messages the thinking begins that goes
// back to the model with them (core.ThinkingResender).
func (p *provider) ThinkingFrom(req *core.Request) int {
	return p.thinkingFrom(req, p.thinkingField(req.Model))
}

// thinkingFrom is ThinkingFrom for a request sent with field. Anthropic's API
// wants the thinking back whatever room there is.
func (p *provider) thinkingFrom(req *core.Request, field thinkingField) int {
	from, none := req.ThinkingFrom, len(req.Messages)
	switch {
	case p.historyThinking == "drop":
		return none
	case p.kind == TypeAnthropic:
		return 0
	case field.name == "":
		return none
	case p.historyThinking == "turn" && !field.every:
		from = max(from, core.TurnInProgress(req.Messages))
	}
	return min(from, none)
}

// thinkingField is the field of a reply that a model's thinking goes back in.
type thinkingField struct {
	name  string // as the server's answers give it, or else its refusal; "" before either
	every bool   // it goes in every reply, a space where the thinking is left out
	none  bool   // the server does not take it: it has no name
}

func (p *provider) thinkingField(model string) thinkingField {
	v, _ := p.thinkingFields.Load(model)
	field, _ := v.(thinkingField)
	return field
}

// after is what to send in place of f once a server has refused it, and called the
// field named. The server may miss it in a reply, as the APIs of DeepSeek and Kimi
// do in a conversation with tools, or not take it: so every reply has it next, and
// once that is refused too, none has. more is false once none had it.
func (f thinkingField) after(named string) (next thinkingField, more bool) {
	switch {
	case f.none:
		return f, false
	case !f.every:
		// (Its answers know the name better: a refusal may come from a template,
		// or from a server behind this one.)
		return thinkingField{name: cmp.Or(f.name, named), every: true}, true
	case f.name == "reasoning":
		// (A word too, which its refusal may have used for the longer name.)
		return thinkingField{name: "reasoning_content", every: true}, true
	}
	return thinkingField{none: true}, true
}

// namesThinking finds a name for the field in a server's refusal, and no longer
// name it is part of: another field's (reasoning_effort), a model's
// (phi-4-reasoning).
var namesThinking = regexp.MustCompile(`(?:^|[^\w/-])(reasoning(?:_content)?)(?:[^\w/-]|$)`)

// refusedThinking returns the name err has for the field, when it may be a server's
// refusal of the thinking in send, and "" when it is not. (A request that is too
// long is made to fit by who sent it, whatever made it so long.)
func (p *provider) refusedThinking(send *core.Request, err error) string {
	var pe *core.ProviderError
	if p.kind == TypeAnthropic || !errors.As(err, &pe) || pe.Kind == core.ErrContextTooLong ||
		pe.Status != http.StatusBadRequest && pe.Status != http.StatusUnprocessableEntity ||
		!slices.ContainsFunc(send.Messages, func(m core.Message) bool { return m.Role == core.RoleAssistant }) {
		return ""
	}
	named := ""
	for _, m := range namesThinking.FindAllStringSubmatch(strings.ToLower(pe.Message+"\n"+pe.Body), -1) {
		named = max(named, m[1]) // (where both stand there, "reasoning" is a word of the server's own)
	}
	return named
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
