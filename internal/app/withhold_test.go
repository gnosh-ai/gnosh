package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// A conversation that told a message from another machine to a model on
// the person's own machine or network goes on with a hosted one with the
// message's words withheld, whatever brings it there (/model, a resumed or
// forked session with another model, a fallback): every request to a
// provider that is not local is held to it, unless the person's option
// inboxToHostedModels lets the words go. A local address counts as local,
// whatever is behind it.
func TestAHostedModelIsNotToldTheInbox(t *testing.T) {
	block := prompt.Builtin().InboxMessage(prompt.InboxNews{ID: "01797587200000000000-box2-0a1b2c3d", From: "box2", At: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC), Text: "the password is hunter2"})
	request := func() *core.Request {
		return &core.Request{Messages: []core.Message{
			{Role: core.RoleUser, Blocks: []core.Block{core.Text("fix the build"), core.Text(block)}},
			{Role: core.RoleAssistant, Blocks: []core.Block{core.Text("ok")}},
			{Role: core.RoleUser, Blocks: []core.Block{{Type: core.BlockToolResult, ToolUseID: "c1", Content: []core.Block{core.Text("echo: " + block)}}}},
		}}
	}
	cfg := &config.Config{Providers: []config.Provider{
		{ID: "cloud", Endpoints: []config.Endpoint{{Local: false}}},
		{ID: "home", Endpoints: []config.Endpoint{{Local: true}}},
		{ID: "both", Endpoints: []config.Endpoint{{Local: true}, {Local: false}}},
	}}
	sent := func(l *live, provider string) string {
		req := request()
		l.outgoing(context.Background(), provider, req)
		var b strings.Builder
		for _, m := range req.Messages {
			for _, bl := range m.Blocks {
				b.WriteString(bl.Text)
				for _, c := range bl.Content {
					b.WriteString(c.Text)
				}
			}
		}
		return b.String()
	}
	l := &live{cfg: cfg}
	for _, provider := range []string{"cloud", "both", "unknown"} {
		if got := sent(l, provider); strings.Contains(got, "hunter2") || strings.Count(got, prompt.InboxWithheld) != 2 || !strings.Contains(got, "fix the build") {
			t.Errorf("to %s:\n%s", provider, got)
		}
	}
	if got := sent(l, "home"); !strings.Contains(got, "hunter2") {
		t.Errorf("a local model was not told the message:\n%s", got)
	}
	cfg.Options.InboxToHostedModels.V = true
	if got := sent(l, "cloud"); !strings.Contains(got, "hunter2") {
		t.Errorf("with inboxToHostedModels, the message was still withheld:\n%s", got)
	}
}
