package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// The first run asks whether to keep working while the person is away,
// saying what it costs and where the model is; On is where the cursor
// starts for a server of the person's own, Off for anyone else's; the
// answer is /away on or off, and Esc asks again next time. Once chosen,
// nothing is asked.
func TestFirstRunAsksAboutAway(t *testing.T) {
	start := func(set func(*controls)) *rig {
		g := newRig(t, 100, 30, text.NoColor, func(c *controls) {
			c.info.AskAway, c.info.Interactive = true, true
			c.info.Commands = append(c.info.Commands, "away")
			set(c)
		})
		g.s.askAway()
		g.frame()
		return g
	}
	ran := func(g *rig) []string {
		g.c.mu.Lock()
		defer g.c.mu.Unlock()
		return slices.Clone(g.c.commands)
	}

	own := start(func(c *controls) {
		c.info.Model, c.info.Address, c.info.OwnServer = "qwen", "http://127.0.0.1:8080/v1", true
	})
	own.liveHas("Keep working while you're away?", "requests to qwen (127.0.0.1, on your own machine or network)",
		"you pay for: that costs while you're away", "Hardware you own: leave it on", "work while I'm away", "wait for me", "ask next time")
	own.keys(`<Enter>`)
	if got := ran(own); !slices.Equal(got, []string{"/away on"}) {
		t.Fatalf("own server, Enter: ran %q", got)
	}

	paid := start(func(c *controls) { c.info.Model, c.info.Provider = "claude-opus-5-5", "anthropic" })
	paid.liveHas("requests to claude-opus-5-5 (anthropic)")
	paid.keys(`<Enter>`)
	if got := ran(paid); !slices.Equal(got, []string{"/away off"}) {
		t.Fatalf("a third party's server, Enter: ran %q", got)
	}

	later := start(func(*controls) {})
	later.keys(`<Esc>`)
	if got := ran(later); len(got) != 0 {
		t.Fatalf("Esc ran %q", got)
	}

	chosen := newRig(t, 100, 30, text.NoColor, func(c *controls) { c.info.Interactive = true })
	chosen.s.askAway()
	chosen.frame()
	chosen.liveLacks("Keep working while you're away?")
}

// With the program itself, on a machine where nothing chose it yet: the
// question comes as the session starts; Enter takes the answer the cursor
// is on (On: the world's model server is local), which is said and kept;
// the next start asks nothing.
func TestFirstRunAwayWithTheProgram(t *testing.T) {
	w := apptest.NewWorld(t)
	data := `{"providers": {"local": {"type": "llamacpp", "baseUrl": "` + w.Model.URL + `"}}, "model": "local/test-model"}`
	if err := os.WriteFile(w.SettingsFile(), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	p := runProgram(t, w)
	p.has("Keep working while you're away?", "on your own machine or network")
	p.keys(`<Enter>`)
	p.has("Away work is on: after 60 s idle")
	p.keys(`<Ctrl+D> <Ctrl+D>`)
	if code := p.end(); code != 0 {
		t.Fatalf("exit code %d\nstderr:\n%s", code, p.errs.String())
	}
	if state, _ := os.ReadFile(filepath.Join(w.DataDir(), "state.json")); !strings.Contains(string(state), `"awayAfter": 60`) {
		t.Errorf("the state file:\n%s", state)
	}
	again := runProgram(t, w)
	again.has("Ask for something")
	if strings.Contains(again.ft.text(), "Keep working while you're away?") {
		t.Errorf("the next start asked again:\n%s", again.ft.text())
	}
	again.keys(`<Ctrl+D> <Ctrl+D>`)
	if code := again.end(); code != 0 {
		t.Fatalf("exit code %d\nstderr:\n%s", code, again.errs.String())
	}
}
