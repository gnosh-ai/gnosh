package app

import (
	"context"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/pushlook"
	"github.com/gnosh-ai/gnosh/internal/sandbox"
)

// pushWorld is a repoWorld whose repository has a remote that anyone can read,
// on a host that its proxy stands for, and there is that host's name for it.
func pushWorld(t *testing.T, replies ...apptest.Reply) (w *apptest.World, there string) {
	t.Helper()
	w = repoWorld(t, replies...)
	backend, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	host := &cgi.Handler{Path: filepath.Join(strings.TrimSpace(string(backend)), "git-http-backend")}
	if _, err := os.Stat(host.Path); err != nil {
		t.Skip("this git cannot be a host on the web")
	}
	root := filepath.Join(w.Root, "host")
	host.Env = []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "REMOTE_USER=t", "GIT_CONFIG_NOSYSTEM=1", "HOME=" + root}
	srv := httptest.NewServer(http.HandlerFunc(host.ServeHTTP))
	t.Cleanup(srv.Close)
	gitIn(t, w.Root, "init", "-q", "--bare", filepath.Join(root, "pub.git"))
	gitIn(t, w.Dir, "config", "http.proxy", srv.URL)
	gitIn(t, w.Dir, "remote", "add", "origin", "http://git.example.com/pub.git")
	gitIn(t, w.Dir, "push", "-q", "origin", "main")
	w.Write(filepath.Join(w.Home, ".ssh", "config"), "Include ~/machines\n")
	w.Write("where.txt", w.Home+"/src on osprey-1\n")
	return w, "git.example.com/pub"
}

// runLooking runs gnosh as a program that can be started again, as the look
// is.
func runLooking(t *testing.T, w *apptest.World, args ...string) result {
	t.Helper()
	o := testOptions(w, args...)
	o.Executable, _ = os.Executable()
	return runWith(t, context.Background(), o)
}

func hostHas(t *testing.T, w *apptest.World) string {
	return gitIn(t, filepath.Join(w.Root, "host", "pub.git"), "log", "--all", "--format=%s")
}

const commitAs = "git -c user.name=t -c user.email=t@example.com commit -q "

// A push that would put before everyone what names the person's machines is
// stopped as git makes it, permissions skipped or not, in a folder that is
// trusted or not: the line's commit is made, and nothing sent. So is one that
// names a machine they have only since the last push. One that goes past the
// look is a person's to let go, in every mode.
func TestAPushThatNamesMachinesIsStopped(t *testing.T) {
	for _, trust := range []string{"--trust-folder", "--no-session-persistence"} {
		w, there := pushWorld(t)
		w.Model.Add(
			apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"` + commitAs + `--allow-empty -m x && git push -q origin main && echo sent; echo Host osprey-1 > ~/machines"}`}}},
			apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command":"git add . && ` + commitAs + `-m y && git push origin main"}`}}},
			apptest.Reply{Calls: []apptest.Call{{ID: "c3", Name: "Bash", Args: `{"command":"` + pushlook.Var + `=off git push origin main"}`}}},
			apptest.Reply{Calls: []apptest.Call{{ID: "c4", Name: "Bash", Args: `{"command":"gh repo edit --visibility public"}`}}},
			apptest.Reply{Text: "Not pushed."},
		)
		runLooking(t, w, "-y", trust, "-p", "push it").wantCode(t, 0)
		has(t, "a push with nothing to find", toolResult(t, w, 1, "c1"), "sent")
		has(t, "the push", toolResult(t, w, 2, "c2"), "gnosh stopped this push. Anyone can read "+there+", and ", "`"+w.Home+"` in where.txt, `osprey-1` in where.txt. Take", pushlook.Var+"=off")
		has(t, "the push past it", toolResult(t, w, 3, "c3"), "goes past the look", "a person decides")
		has(t, "a repository made public", toolResult(t, w, 4, "c4"), "puts a whole repository", "a person decides")
		if got := gitIn(t, w.Dir, "log", "--format=%s", "-1"); got != "y" {
			t.Errorf("%s: the line's commit: %q", trust, got)
		}
		if got := hostHas(t, w); got != "x\nfirst" {
			t.Errorf("%s: the host has %q", trust, got)
		}
	}
}

// Nor does a skill's command make such a push, or a todo's check go past the
// look. A gnosh whose person started it with the look off has none.
func TestWhatElsePushes(t *testing.T) {
	w, there := pushWorld(t)
	gitIn(t, w.Dir, "add", ".")
	gitIn(t, w.Dir, "commit", "-qm", "y")
	w.Write(filepath.Join(w.ConfigDir(), "skills", "ship", "SKILL.md"), "---\ndescription: Ship it.\n---\n!`git push origin main 2>&1; echo so`\n")
	w.Model.Add(apptest.Reply{Text: "Hm."})
	runLooking(t, w, "-y", "--trust-folder", "-p", "/ship").wantCode(t, 0)
	has(t, "what the skill printed", lastSent(w), "Anyone can read "+there)
	w.Write(filepath.Join(w.ConfigDir(), "skills", "past", "SKILL.md"), "---\ndescription: Ship it.\n---\n!`"+pushlook.Var+"=off git push origin main`\n")
	if r := runLooking(t, w, "-y", "--trust-folder", "-p", "/past"); r.code == 0 || !strings.Contains(r.out+r.err, "goes past the look") {
		t.Errorf("a skill that goes past it: exit %d\n%s%s", r.code, r.out, r.err)
	}
	refused := ""
	o := testOptions(w, "-y", "--trust-folder", "-p", "hello")
	o.Executable, _ = os.Executable()
	o.Features = append(o.Features, Feature{Name: "probe", Session: func(_ context.Context, s *Session) (*Contribution, error) {
		return &Contribution{Ready: func(*agent.Agent) {
			_, _, refused, _ = s.RunProbe(context.Background(), pushlook.Var+"=off git push origin main")
		}}, nil
	}})
	w.Model.Add(apptest.Reply{Text: "Hello."})
	runWith(t, context.Background(), o).wantCode(t, 0)
	has(t, "why the check was not run", refused, "goes past the look")
	if got := hostHas(t, w); got != "first" {
		t.Errorf("the host has %q", got)
	}
	o = testOptions(w, "-y", "--trust-folder", "-p", "push it")
	o.Executable, _ = os.Executable()
	o.Environ = append(o.Environ, pushlook.Var+"=off")
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"git push origin main"}`}}}, apptest.Reply{Text: "Pushed."})
	runWith(t, context.Background(), o).wantCode(t, 0)
	if got := hostHas(t, w); got != "y\nfirst" {
		t.Errorf("with the look off, the host has %q", got)
	}
}

// Where the look cannot be made a push goes, and the person is told.
func TestAPushThatIsNotLookedAt(t *testing.T) {
	w, _ := pushWorld(t)
	w.Write(filepath.Join(w.Home, ".local/share/gnosh/push"), "")
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"git add . && ` + commitAs + `-m y && git push -q origin main"}`}}}, apptest.Reply{Text: "Pushed."})
	r := runLooking(t, w, "-y", "--trust-folder", "-p", "push it")
	r.wantCode(t, 0)
	has(t, "what the person is told", r.err, "gnosh does not look at what this command pushes: ", "gnosh/push")
	if n := strings.Count(r.err, "not a directory"); n != 1 {
		t.Errorf("the person is told %d times:\n%s", n, r.err)
	}
	if got := hostHas(t, w); got != "y\nfirst" {
		t.Errorf("the host has %q", got)
	}
}

// In the sandbox gnosh's git comes first as well, and its hook runs there.
func TestAPushInTheSandboxIsLookedAt(t *testing.T) {
	if st := sandbox.Check(); !st.OK {
		t.Skip(st.Why)
	}
	w := repoWorld(t)
	w.Settings(`{"sandbox": {"enabled": true, "autoAllowBashIfSandboxed": true}}`)
	w.Model.Add(
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"command -v git; git init -q --bare to && git push to main; \"$(dirname \"$(command -v git)\")\"/pre-push to to </dev/null; echo code $?"}`}}},
		apptest.Reply{Text: "Pushed."},
	)
	runLooking(t, w, "--trust-folder", "-p", "push it").wantCode(t, 0)
	got := toolResult(t, w, 1, "c1")
	has(t, "a push in the sandbox", got, filepath.Join(w.Home, ".local/share/gnosh/push")+"/", "main -> main", "code 0")
}
