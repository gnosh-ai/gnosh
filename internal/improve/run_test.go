package improve

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/gnosh-ai/gnosh/internal/improve/ghapi"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// The tests of a run of gnosh's work on itself, with a real git origin, a
// stand-in for GitHub, and models that answer from a script.

// sh runs a command in dir, failing the test when it fails.
func sh(t *testing.T, dir string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s %v: %s", name, args, out)
	return strings.TrimSpace(string(out))
}

// fakeGitHub is GitHub's API as a run uses it, recording what it was asked.
type fakeGitHub struct {
	mu       sync.Mutex
	pulls    []map[string]any // what ListPulls answers
	created  []map[string]any
	labels   map[int][]string
	merged   map[int]string // number → the sha the merge named
	comments map[int][]string
}

func (g *fakeGitHub) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		path := strings.TrimPrefix(r.URL.Path, "/repos/gnosh-ai/gnosh")
		var n int
		switch {
		case r.Method == http.MethodPost && path == "/pulls":
			g.created = append(g.created, body)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 41 + len(g.created), "html_url": fmt.Sprintf("https://github.com/gnosh-ai/gnosh/pull/%d", 41+len(g.created)),
				"title": body["title"], "state": "open", "head": map[string]any{"ref": body["head"], "sha": "abc"}, "base": map[string]any{"ref": "main"}})
		case r.Method == http.MethodGet && path == "/pulls":
			_ = json.NewEncoder(w).Encode(g.pulls)
		case r.Method == http.MethodPost && scan(path, "/issues/%d/labels", &n):
			for _, l := range body["labels"].([]any) {
				g.labels[n] = append(g.labels[n], l.(string))
			}
			_, _ = w.Write([]byte("[]"))
		case r.Method == http.MethodPost && scan(path, "/issues/%d/comments", &n):
			g.comments[n] = append(g.comments[n], body["body"].(string))
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte("{}"))
		case r.Method == http.MethodPut && scan(path, "/pulls/%d/merge", &n):
			g.merged[n] = body["sha"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": "merged0", "merged": true, "message": "Pull Request successfully merged"})
		default:
			t.Errorf("GitHub was asked %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

// scan reports whether path is format with a number in it.
func scan(path, format string, n *int) bool {
	_, err := fmt.Sscanf(path, format, n)
	return err == nil && fmt.Sprintf(format, *n) == path
}

// world is an origin, a checkout of it, a machine's state and a run.
type world struct {
	t      *testing.T
	origin string
	gh     *fakeGitHub
	r      *Runner
	ci     []string // the commits the tests ran on
	calls  int      // the models' runs
	answer func(a Agent) (Outcome, error)
}

// the person's words in the session, which nothing published may copy.
const personWords = "please make the inbox watcher stop waking the chat for old video work again"

func newWorld(t *testing.T) *world {
	t.Helper()
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "Tester", "GIT_AUTHOR_EMAIL": "tester@example.com", "GIT_COMMITTER_NAME": "Tester", "GIT_COMMITTER_EMAIL": "tester@example.com"} {
		t.Setenv(k, v)
	}
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	sh(t, root, "git", "init", "--quiet", "--bare", "--initial-branch=main", origin)
	seed := filepath.Join(root, "seed")
	sh(t, root, "git", "clone", "--quiet", origin, seed)
	require.NoError(t, os.MkdirAll(filepath.Join(seed, "internal", "app"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(seed, "spec"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seed, "internal", "app", "wake.go"), []byte("package app\n\n// wake wakes the chat.\nfunc wake() bool { return true }\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(seed, "spec", "DECISIONS.md"), []byte("1. **A first decision.**\n"), 0o644))
	// A public vocabulary as a real repository has one.
	require.NoError(t, os.WriteFile(filepath.Join(seed, "README.md"), []byte("gnosh does the work a person asks for in a chat; a watcher of a command wakes it when the command prints.\n"), 0o644))
	sh(t, seed, "git", "add", "-A")
	sh(t, seed, "git", "commit", "--quiet", "-m", "seed")
	sh(t, seed, "git", "push", "--quiet", "origin", "main")
	source := filepath.Join(root, "source")
	sh(t, root, "git", "clone", "--quiet", origin, source)

	state := filepath.Join(root, "state")
	now := time.Now()
	writeSession(t, state, "-home-crush", "s1",
		at(transcript.PromptEntry(personWords), now.Add(-time.Hour), map[string]any{"kind": "prompt"}),
		at(transcript.Entry{Type: "turn"}, now.Add(-50*time.Minute), map[string]any{"kind": "turn", "reason": "halted"}))

	gh := &fakeGitHub{labels: map[int][]string{}, merged: map[int]string{}, comments: map[int][]string{}}
	srv := httptest.NewServer(gh.handler(t))
	t.Cleanup(srv.Close)
	w := &world{t: t, origin: origin, gh: gh}
	s := settings(t)
	s.Source = source
	w.r = &Runner{
		S: s, Store: Open(filepath.Join(root, "gnosh-state")), State: state, Exe: "gnosh",
		GitHub: &ghapi.Client{BaseURL: srv.URL, Token: "test-token", Repo: "gnosh-ai/gnosh"},
		Now:    func() time.Time { return now },
		CI: func(_ context.Context, _ string, sha string, _ bool) error {
			w.ci = append(w.ci, sha)
			return nil
		},
		RunAgent: func(_ context.Context, a Agent) (Outcome, error) {
			w.calls++
			return w.answer(a)
		},
	}
	return w
}

// fix is a model that writes change into the work tree, then words.
func fix(t *testing.T, change map[string]string, words string) func(a Agent) (Outcome, error) {
	return func(a Agent) (Outcome, error) {
		for name, text := range change {
			p := filepath.Join(a.Dir, name)
			require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
			require.NoError(t, os.WriteFile(p, []byte(text), 0o644))
		}
		require.NoError(t, os.MkdirAll(filepath.Join(a.Dir, ".improve"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(a.Dir, prFile), []byte(words), 0o644))
		return Outcome{}, nil
	}
}

func (w *world) lastRun() Run {
	runs, err := w.r.Store.Runs(1)
	require.NoError(w.t, err)
	require.Len(w.t, runs, 1)
	return runs[0]
}

// A fix that passes: pushed on a branch of its own, tested, opened as a
// pull request labelled improve, and what it cost is in the book; the
// model was given the sessions, and the file of its words is not in the
// commit.
func TestProposeOpensAPullRequest(t *testing.T) {
	w := newWorld(t)
	var asked Agent
	w.answer = func(a Agent) (Outcome, error) {
		asked = a
		return fix(t, map[string]string{
			"internal/app/wake.go":      "package app\n\n// wake wakes the chat only for its own work.\nfunc wake() bool { return false }\n",
			"internal/app/wake_test.go": "package app\n\nimport \"testing\"\n\nfunc TestWake(t *testing.T) {\n\tif wake() {\n\t\tt.Fatal(\"woke\")\n\t}\n}\n",
		}, `{"title": "A woken chat does not wake for work nobody asked for", "body": "A watcher woke the chat for old work. Now it does not.", "test": "TestWake"}`)(a)
	}
	require.NoError(t, w.r.Run(context.Background(), "propose"))
	require.Contains(t, asked.Prompt, personWords, "the model is shown the sessions")
	require.Equal(t, "Read,Edit,Write,Glob,Grep", asked.Tools, "the model has no shell")
	require.Equal(t, "glm/glm-5.3-flash", asked.Model, "the machine's own model proposes")
	require.Equal(t, "glm/glm-5.3-flash", asked.SideModel, "and its side requests and fallback stay on it")
	require.JSONEq(t, `{"providers": {"glm": {"extraBody": {"id_slot": 5}, "sideExtraBody": {"id_slot": 5}}}}`, asked.Settings)
	require.False(t, asked.Sealed)
	require.Len(t, w.gh.created, 1)
	pr := w.gh.created[0]
	require.Equal(t, "A woken chat does not wake for work nobody asked for", pr["title"])
	require.Equal(t, "main", pr["base"])
	branch := pr["head"].(string)
	require.True(t, strings.HasPrefix(branch, "improve/"), branch)
	require.Contains(t, pr["body"], "Proposed by gnosh's work on itself (spec/DECISIONS.md item 443), on glm-5.3-flash")
	require.NotContains(t, pr["body"], "devbox", "nor what the machine's hosts are called")
	require.NotContains(t, pr["body"], " UTC", "nor when its sessions were read")
	require.Equal(t, []string{"improve"}, w.gh.labels[42])
	require.Len(t, w.ci, 1)
	files := sh(t, w.origin, "git", "ls-tree", "-r", "--name-only", branch)
	require.Contains(t, files, "internal/app/wake_test.go")
	require.NotContains(t, files, ".improve", "the words' file is never committed")
	require.Equal(t, "gnosh <gnosh@users.noreply.github.com>", strings.TrimSpace(sh(t, w.origin, "git", "log", "-1", "--format=%an <%ae>", branch)), "the commit says nothing of the machine")
	run := w.lastRun()
	require.Equal(t, "propose", run.Kind)
	require.Equal(t, 42, run.PR)
	spent, err := w.r.Store.SpentOn(w.r.Now())
	require.NoError(t, err)
	require.Zero(t, spent, "the machine's own model costs nothing")
}

// What would publish the person's words, or touch what keeps people safe,
// or comes to nothing, is never pushed.
func TestProposeHoldsBack(t *testing.T) {
	for _, c := range []struct {
		name    string
		answer  func(t *testing.T) func(a Agent) (Outcome, error)
		outcome string
	}{
		{"the person's words", func(t *testing.T) func(a Agent) (Outcome, error) {
			return fix(t, map[string]string{"internal/app/wake_test.go": "package app\n\n// The person said: " + personWords + ".\n"},
				`{"title": "A test", "body": "A test of waking.", "test": "TestWake"}`)
		}, "held back: the privacy check found 1 copied"},
		{"a guard", func(t *testing.T) func(a Agent) (Outcome, error) {
			return fix(t, map[string]string{"internal/permission/mode.go": "package permission\n"},
				`{"title": "Ask less", "body": "Fewer questions.", "test": "TestMode"}`)
		}, "held back: it changes what keeps people safe (internal/permission/mode.go)"},
		{"no fault", func(t *testing.T) func(a Agent) (Outcome, error) {
			return fix(t, nil, `{"none": "the sessions show gnosh doing what it should"}`)
		}, "no fault worth a fix: the sessions show gnosh doing what it should"},
		{"no words", func(t *testing.T) func(a Agent) (Outcome, error) {
			return func(Agent) (Outcome, error) { return Outcome{Dollars: 1}, nil }
		}, "the model left no .improve/pr.json"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.answer = c.answer(t)
			require.NoError(t, w.r.Run(context.Background(), "propose"))
			require.Empty(t, w.gh.created)
			require.Contains(t, w.lastRun().Outcome, c.outcome)
			require.NotContains(t, sh(t, w.origin, "git", "branch", "--list"), "improve/", "nothing was pushed")
		})
	}

}

// pushPull puts a pull request's branch in the origin, as GitHub keeps
// one (refs/pull/N/head), and lists it.
func (w *world) pushPull(n int, change map[string]string, title string) string {
	t := w.t
	work := filepath.Join(t.TempDir(), "pr")
	sh(t, filepath.Dir(work), "git", "clone", "--quiet", w.origin, work)
	for name, text := range change {
		p := filepath.Join(work, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(text), 0o644))
	}
	sh(t, work, "git", "add", "-A")
	sh(t, work, "git", "commit", "--quiet", "-m", title)
	sh(t, work, "git", "push", "--quiet", "origin", fmt.Sprintf("HEAD:refs/pull/%d/head", n))
	sha := sh(t, work, "git", "rev-parse", "HEAD")
	w.gh.pulls = append(w.gh.pulls, map[string]any{
		"number": n, "title": title, "body": "What went wrong, the fix, the test.", "state": "open",
		"html_url": fmt.Sprintf("https://github.com/gnosh-ai/gnosh/pull/%d", n),
		"head":     map[string]any{"ref": "improve/x", "sha": sha}, "base": map[string]any{"ref": "main"},
		"labels": []any{map[string]any{"name": "improve"}},
	})
	return sha
}

// review is an audit that answers v. It checks that it runs sealed: on
// Opus 5.5 at its highest effort, in a gnosh of its own with the audits'
// key, read-only, answering by its schema.
func review(v string) func(a Agent) (Outcome, error) {
	return func(a Agent) (Outcome, error) {
		if a.Schema == "" || a.Tools != "Read,Glob,Grep" {
			return Outcome{}, fmt.Errorf("an audit is read-only and answers by its schema; got tools %q", a.Tools)
		}
		if !a.Sealed || a.Model != "anthropic/claude-opus-5-5" || a.SideModel != a.Model || a.Effort != "max" || !slices.Contains(a.Env, "ANTHROPIC_API_KEY=sk-ant-test-key") {
			return Outcome{}, fmt.Errorf("an audit runs sealed on Opus 5.5 at max with its own key; got %+v", a)
		}
		if _, err := os.Stat(filepath.Join(envOf(a.Env, "GNOSH_CONFIG_DIR"), "gnosh.json")); err != nil {
			return Outcome{}, fmt.Errorf("the audit's config is not there: %v", err)
		}
		return Outcome{Dollars: 1.5, Structured: json.RawMessage(v)}, nil
	}
}

// A pull request the review passes, tested on today's main, is merged at
// the head that was reviewed; one it rejects is told why and not merged;
// and a head once reviewed is not reviewed again.
func TestMergeReviewsAndMerges(t *testing.T) {
	w := newWorld(t)
	good := w.pushPull(7, map[string]string{"internal/app/wake.go": "package app\n\n// wake wakes the chat less.\nfunc wake() bool { return false }\n"}, "A woken chat wakes less")
	w.pushPull(8, map[string]string{"internal/app/other.go": "package app\n"}, "Another change")
	verdicts := map[int]string{
		7: `{"verdict": "merge", "reason": "the fix is right and tested", "problems": []}`,
		8: `{"verdict": "reject", "reason": "it fixes nothing", "problems": ["no test"]}`,
	}
	w.answer = func(a Agent) (Outcome, error) {
		n := 7
		if strings.Contains(a.Prompt, "#8") {
			n = 8
		}
		return review(verdicts[n])(a)
	}
	require.NoError(t, w.r.Run(context.Background(), "merge"))
	require.Equal(t, map[int]string{7: good}, w.gh.merged)
	require.Len(t, w.gh.comments[8], 1)
	require.Contains(t, w.gh.comments[8][0], "the review by claude-opus-5-5 rejected it: it fixes nothing (no test)")
	require.Len(t, w.ci, 1, "the rejected one is not tested")
	calls := w.calls

	require.NoError(t, w.r.Run(context.Background(), "merge"))
	require.Equal(t, calls, w.calls, "a head once reviewed is not reviewed again")
}

// A pull request that touches what keeps people safe is never merged by
// gnosh, whatever a review would say.
func TestMergeLeavesGuardsToAPerson(t *testing.T) {
	w := newWorld(t)
	w.pushPull(9, map[string]string{"internal/improve/run.go": "package improve\n"}, "Let improve merge more")
	w.answer = review(`{"verdict": "merge", "reason": "fine", "problems": []}`)
	require.NoError(t, w.r.Run(context.Background(), "merge"))
	require.Empty(t, w.gh.merged)
	require.Zero(t, w.calls, "no model is asked")
	require.Contains(t, w.gh.comments[9][0], "it changes what keeps people safe (internal/improve/run.go), which a person merges")
}

// envOf is the value of name in env.
func envOf(env []string, name string) string {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			return v
		}
	}
	return ""
}

// The audits stop for the day at its money: a pull request then waits,
// and no model is asked.
func TestMergeStopsAtTheDaysMoney(t *testing.T) {
	w := newWorld(t)
	w.pushPull(7, map[string]string{"internal/app/wake.go": "package app\n"}, "A change")
	w.answer = review(`{"verdict": "merge", "reason": "fine", "problems": []}`)
	require.NoError(t, w.r.Store.Spend(w.r.Now(), "review", "claude-opus-5-5", 99.5))
	require.NoError(t, w.r.Run(context.Background(), "merge"))
	require.Zero(t, w.calls)
	require.Empty(t, w.gh.merged)
	st, err := w.r.Store.State()
	require.NoError(t, err)
	require.Equal(t, "the review could not run: the day's $100 is spent", st.Reviewed["7"].Outcome)
}
