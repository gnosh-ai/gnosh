package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// firstRun takes the world's own choice of awayAfter away, as on a machine
// where gnosh never ran.
func firstRun(t *testing.T, w *apptest.World) {
	t.Helper()
	data := `{"providers": {"local": {"type": "llamacpp", "baseUrl": "` + w.Model.URL + `"}}, "model": "local/test-model"}`
	if err := os.WriteFile(w.SettingsFile(), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// /away turns work while the person is away on and off, at once and for
// later sessions, as the awayAfter option; a bare /away turns it over. Until
// something chooses it the interface is told to ask (AskAway), and that the
// model's server is the person's own (OwnServer: the world's is local).
func TestAwayToggle(t *testing.T) {
	w := apptest.NewWorld(t)
	firstRun(t, w)
	state := filepath.Join(w.DataDir(), "state.json")
	_, r := attach(t, w, nil, func(ctx context.Context, c SessionControls, f *scripted) int {
		if info := c.Info(); !info.AskAway || !info.OwnServer || info.AwayAfter != 0 {
			t.Errorf("before a choice: ask %v, own %v, after %v", info.AskAway, info.OwnServer, info.AwayAfter)
		}
		for _, step := range []struct {
			line string
			want time.Duration
		}{
			{"/away", time.Minute},
			{"/away", 0},
			{"/away 300", 5 * time.Minute},
			{"/away off", 0},
			{"/away on", time.Minute},
		} {
			if _, err := c.Command(ctx, step.line); err != nil {
				t.Errorf("%s: %v", step.line, err)
			}
			if info := c.Info(); info.AwayAfter != step.want || info.AskAway {
				t.Errorf("after %s: after %v, ask %v; want %v", step.line, info.AwayAfter, info.AskAway, step.want)
			}
		}
		if _, err := c.Command(ctx, "/away soon"); err == nil || !strings.Contains(err.Error(), "/away takes on, off, or seconds") {
			t.Errorf("/away soon: %v", err)
		}
		c.Quit("prompt_input_exit")
		return 0
	})
	r.wantCode(t, 0)
	if saved, _ := os.ReadFile(state); !strings.Contains(string(saved), `"awayAfter": 60`) {
		t.Errorf("the state file after /away on:\n%s", saved)
	}
	// A later session has the choice, and does not ask.
	_, r = attach(t, w, nil, func(ctx context.Context, c SessionControls, f *scripted) int {
		if info := c.Info(); info.AskAway || info.AwayAfter != time.Minute {
			t.Errorf("a later session: ask %v, after %v", info.AskAway, info.AwayAfter)
		}
		c.Quit("prompt_input_exit")
		return 0
	})
	r.wantCode(t, 0)
}

// A model's server is the person's own on this machine or their network,
// and a third party's elsewhere.
func TestOwnServer(t *testing.T) {
	for address, own := range map[string]bool{
		"http://127.0.0.1:8080/v1": true, "localhost:11434": true, "http://studio.local:8080": true,
		"http://100.101.102.103:8080": true, "https://api.anthropic.com": false, "": false, "api.openai.com": false,
	} {
		if got := ownServer(address); got != own {
			t.Errorf("%q: own %v", address, got)
		}
	}
}
