package pushlook

import (
	"context"
	"fmt"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/shellquote"
)

// TestMain lets the test binary be the gnosh that the hooks start.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == Word {
		os.Exit(Main(os.Args[2:], os.Stdin, os.Stderr))
	}
	os.Exit(m.Run())
}

const sshConfig = `# mine
Host osprey-1 git-osprey
  HostName 203.0.113.7
  User root
Host work-2 github.com-work
  HostName=github.com
Host *.example.net
  Port 2222
Host laptop web-server db-1
  HostName shop.example.org
Host router
  HostName 192.168.1.1
  ProxyJump ann@198.51.100.77:2222,heron-4
Host blog
  HostName ann.example
Match all
  HostName 198.51.100.9
`

func testNames() Names {
	return NewNames("/home/somebody", "desk-9.local", []string{"root@192.0.2.44", "osprey-1"}, []byte(sshConfig))
}

const leak = "ssh root@203.0.113.7 # /home/somebody/x\n"

// world is a repository, a host on the web that it pushes to, through a proxy
// that git's settings name, and the look between them. Of the host's
// repositories anyone reads pub.git and pub2.git, and nobody secret.git without
// a login.
type world struct {
	t         *testing.T
	base, dir string
	env       []string
	look      *Look
	url       string // the host's
	proxy     string // where it is in truth, on this machine

	mu    sync.Mutex
	asked []string // the repositories the look asked for
	mute  bool     // it does not say which commits it has
}

func newWorld(t *testing.T) *world {
	t.Helper()
	backend := filepath.Join(strings.TrimSpace(string(must(exec.Command("git", "--exec-path").Output()))), "git-http-backend")
	if _, err := os.Stat(backend); err != nil {
		t.Skip("this git cannot be a host on the web")
	}
	base := filepath.Join(must(filepath.EvalSymlinks(t.TempDir())), "it's here")
	w := &world{t: t, base: base, dir: filepath.Join(base, "repo")}
	for _, d := range []string{"repo", "home", "host"} {
		must(0, os.MkdirAll(filepath.Join(base, d), 0o755))
	}
	host := &cgi.Handler{Path: backend, Env: []string{"GIT_PROJECT_ROOT=" + filepath.Join(base, "host"), "GIT_HTTP_EXPORT_ALL=1", "REMOTE_USER=t", "GIT_CONFIG_NOSYSTEM=1", "HOME=" + base}}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		repo, _, _ := strings.Cut(r.URL.Path[1:], "/")
		look := strings.Contains(r.UserAgent(), "gnosh")
		if look && r.Method == http.MethodGet {
			w.mu.Lock()
			w.asked = append(w.asked, repo)
			w.mu.Unlock()
		}
		if _, _, ok := r.BasicAuth(); !ok && repo == "secret.git" || look && w.mute && r.Method == http.MethodPost {
			rw.Header().Set("WWW-Authenticate", `Basic realm="t"`)
			rw.WriteHeader(http.StatusUnauthorized)
			return
		}
		host.ServeHTTP(rw, r)
	}))
	t.Cleanup(srv.Close)
	w.url, w.proxy = "http://git.example.com", srv.URL
	w.env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(base, "home"), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com"}
	w.write("../home/.gitconfig", "[init]\n\tdefaultBranch = main\n[advice]\n\tdetachedHead = false\n[http]\n\tproxy = "+w.proxy+"\n")
	for _, repo := range []string{"pub", "pub2", "secret", "osprey-1"} {
		w.git("init", "-q", "--bare", filepath.Join(base, "host", repo+".git"))
	}
	w.look = must(Install(base, must(os.Executable()), testNames()))
	return w
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// pub is the address of a repository anyone reads, and secret of one with
// the login that is asked for there.
func (w *world) pub() string { return w.url + "/pub.git" }
func (w *world) secret() string {
	return strings.Replace(w.url, "://", "://t:sesame@", 1) + "/secret.git"
}

func (w *world) git(args ...string) string {
	w.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", w.dir}, args...)...)
	cmd.Env = w.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.t.Fatalf("git %q: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (w *world) write(name, text string) {
	w.t.Helper()
	full := filepath.Join(w.dir, name)
	must(0, os.MkdirAll(filepath.Dir(full), 0o755))
	must(0, os.WriteFile(full, []byte(text), 0o755))
}

func (w *world) commit(name, text string) {
	w.write(name, text)
	w.git("add", "-A")
	w.git("commit", "-q", "-m", "change")
}

// start makes the repository, with a clean commit its remote has.
func (w *world) start(address string) {
	w.git("init", "-q")
	w.commit("a.txt", "clean\n")
	w.git("remote", "add", "origin", address)
	w.git("push", "-q", "-u", "origin", "main")
}

// branch commits a leak on a branch of its own, and goes back.
func (w *world) branch(name string) {
	w.git("checkout", "-q", "-b", name)
	w.commit("d.sh", leak)
	w.git("checkout", "-q", "main")
}

// other commits to a branch of pub.git's from another clone, as somebody else
// does, and pushes it.
func (w *world) other(branch, name, text string) {
	w.t.Helper()
	there := &world{t: w.t, base: w.base, dir: filepath.Join(w.base, "other"), env: w.env}
	if _, err := os.Stat(there.dir); err != nil {
		w.git("clone", "-q", w.pub(), there.dir)
	}
	there.git("fetch", "-q")
	there.git("checkout", "-q", "-B", branch, "origin/"+branch)
	there.commit(name, text)
	there.git("push", "-q", "origin", branch)
}

// run runs a line as one of the model's commands is run.
func (w *world) run(line string) (out string, ok bool) {
	w.t.Helper()
	cmd := exec.Command("sh", "-c", line)
	cmd.Dir, cmd.Env = w.dir, w.env
	if MayPush(line) {
		first, env := w.look.For()
		cmd.Env = append(append(slices.Clone(w.env), "PATH="+first+":"+os.Getenv("PATH")), env...)
	}
	b, err := cmd.CombinedOutput()
	return string(b), err == nil
}

// has is all that a repository of the host has, as text.
func (w *world) has(repo string) string {
	w.t.Helper()
	cmd := exec.Command("sh", "-c", `git log --all -p --format='%an %ae %cn %ce %B' && git for-each-ref --format='%(refname) %(contents)'`)
	cmd.Dir, cmd.Env = filepath.Join(w.base, "host", repo+".git"), w.env
	return string(must(cmd.CombinedOutput()))
}

// What a push sends to a repository anyone reads is looked at, whatever the
// way it is made, and one with nothing to find goes.
func TestPushes(t *testing.T) {
	t.Parallel()
	const all = "`203.0.113.7` in d.sh, `/home/somebody` in d.sh"
	for name, tt := range map[string]struct {
		want string // in the answer; "" for a push that goes
		do   func(w *world) string
	}{
		// What is read.
		"a commit": {all, func(w *world) string { w.start(w.pub()); w.commit("d.sh", leak); return "git push" }},
		"its message": {"`osprey-1` in the message of commit ", func(w *world) string {
			w.start(w.pub())
			w.git("commit", "-q", "--allow-empty", "-m", "a\n\non osprey-1")
			return "git push origin main"
		}},
		"who made it": {"`osprey-1` in who made commit ", func(w *world) string {
			w.start(w.pub())
			w.env = append(w.env, "GIT_COMMITTER_EMAIL=root@osprey-1")
			w.git("commit", "-q", "--allow-empty", "-m", "x")
			return "git push"
		}},
		"a path against a letter": {"`/home/somebody` in m.mk", func(w *world) string {
			w.start(w.pub())
			w.commit("m.mk", "CFLAGS = -I/home/somebody/include\n")
			return "git push"
		}},
		"over the edge of a piece": {"`/home/somebody` in x.map", func(w *world) string {
			w.start(w.pub())
			w.commit("x.map", strings.Repeat("a", 2*pieceBytes-20)+" /home/somebody/src "+strings.Repeat("b", pieceBytes))
			return "git push"
		}},
		"a program": {"`/home/somebody` in x.pyc", func(w *world) string {
			w.start(w.pub())
			w.commit("x.pyc", "\x00\x01\xff/home/somebody/x.py\x00\x02")
			return "git push"
		}},
		"a file's name": {"`osprey-1` in a file's name", func(w *world) string { w.start(w.pub()); w.commit("osprey-1.conf", ""); return "git push" }},
		"a home in the copy of a disk": {"`/home/somebody` in a file's name", func(w *world) string {
			w.start(w.pub())
			w.commit("disk/home/somebody/.profile", "")
			return "git push"
		}},
		"a file's new name": {"`osprey-1` in a file's name", func(w *world) string {
			w.start(w.pub())
			w.git("mv", "a.txt", "osprey-1.txt")
			w.git("commit", "-q", "-m", "x")
			return "git push"
		}},
		"a file git is told to show no changes of": {"`203.0.113.7` in x.lock", func(w *world) string {
			w.start(w.pub())
			w.write(".gitattributes", "*.lock -diff\n")
			w.commit("x.lock", leak)
			return "git push"
		}},
		"where a link leads": {"`/home/somebody` in data", func(w *world) string {
			w.start(w.pub())
			must(0, os.Symlink("/home/somebody/data", filepath.Join(w.dir, "data")))
			return "git add data && git commit -qm x && git push"
		}},
		"what a merge itself adds": {"`203.0.113.7` in a.txt", func(w *world) string {
			w.start(w.pub())
			w.git("checkout", "-q", "-b", "f")
			w.commit("f.txt", "f\n")
			w.git("checkout", "-q", "main")
			w.commit("m.txt", "m\n")
			w.git("merge", "-q", "--no-commit", "--no-ff", "f")
			w.commit("a.txt", leak)
			return "git push"
		}},
		"a tag's message": {"`osprey-1` in a tag's message", func(w *world) string {
			w.start(w.pub())
			w.git("tag", "-a", "v1", "-m", "built on osprey-1")
			return "git push --tags"
		}},
		"a commit only a tag has": {all, func(w *world) string {
			w.start(w.pub())
			w.branch("f")
			w.git("tag", "v1", "f")
			w.git("branch", "-D", "f")
			return "git push origin v1"
		}},
		"a branch's name": {"`osprey-1` in a branch's or tag's name", func(w *world) string {
			w.start(w.pub())
			w.commit("b.txt", "b\n")
			return "git push origin HEAD:refs/heads/from/osprey-1"
		}},
		"the name of a tag without a message": {"`203.0.113.7` in a branch's or tag's name", func(w *world) string {
			w.start(w.pub())
			w.git("tag", "before-203.0.113.7")
			return "git push --tags"
		}},
		"through the environment's proxy": {all, func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", leak)
			w.write("../home/.gitconfig", "")
			w.env = append(w.env, "ALL_PROXY="+w.proxy)
			return "git push"
		}},
		"who logs in at a site": {"`root@ann.example` in d.sh. Take", func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", "ssh root@ann.example # https://ann.example\n")
			return "git push"
		}},
		"what git makes up for who made it": {"`osprey-1` in who made commit ", func(w *world) string {
			w.start(w.pub())
			w.env = append(w.env, "GIT_COMMITTER_EMAIL=ann@osprey-1.lan")
			w.git("config", "user.email", "ann@example.net")
			w.git("commit", "-q", "--allow-empty", "-m", "x")
			return "git push"
		}},
		"what was taken out again": {all, func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", leak)
			w.commit("d.sh", "gone\n")
			return "git push"
		}},
		"a name shown only as part of another": {"`203.0.113.7` in d.sh", func(w *world) string {
			w.start(w.pub())
			w.commit("b.txt", "at 203.0.113.70, 203.0.113.7.9, x-osprey-1\n")
			w.git("push", "-q")
			w.commit("d.sh", leak)
			return "git push"
		}},

		// How it is pushed.
		"no hook of the repository's": {all, func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", leak)
			return "git push --no-verif origin main"
		}},
		"a new branch": {all, func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", leak)
			return "git push origin HEAD:refs/heads/x"
		}},
		"a commit by a name with blanks": {all, func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", leak)
			return "git push origin 'main@{0 days ago}:refs/heads/x'"
		}},
		"a blank of another kind in the branch's": {all, func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", leak)
			return "git push origin HEAD:refs/heads/x\u00a0y"
		}},
		"every branch": {all, func(w *world) string { w.start(w.pub()); w.branch("f"); return "git push --all" }},
		"a branch gone to": {all, func(w *world) string {
			w.start(w.pub())
			w.branch("f")
			return "git checkout -q f && git push origin HEAD"
		}},
		"a commit picked": {all, func(w *world) string { w.start(w.pub()); w.branch("f"); return "git cherry-pick f && git push" }},
		"what is committed": {all, func(w *world) string {
			w.start(w.pub())
			w.write("d.sh", leak)
			return "git add -A && git commit -qm x && git push"
		}},
		"the second of two": {all, func(w *world) string {
			w.start(w.pub())
			return pair("e.sh", "fine") + "; " + pair("d.sh", strings.TrimSpace(leak))
		}},
		"a repository the line makes": {all, func(w *world) string {
			w.start(w.secret())
			w.write("dist/d.sh", leak)
			return "cd dist && git init -q && git add . && git commit -qm x && git push " + w.pub() + " HEAD:gh-pages"
		}},
		"an address the line sets": {all, func(w *world) string {
			w.start(w.secret())
			w.commit("d.sh", leak)
			w.git("push", "-q")
			return "git remote set-url origin " + w.pub() + " && git push origin main"
		}},
		"a second address": {all, func(w *world) string {
			w.start(w.secret())
			w.git("remote", "set-url", "--add", "--push", "origin", w.secret())
			w.git("remote", "set-url", "--add", "--push", "origin", w.pub())
			w.commit("d.sh", leak)
			return "git push origin main"
		}},
		"an address git writes out": {all, func(w *world) string {
			w.start(w.secret())
			w.git("config", "url."+w.url+"/.insteadOf", "gh:")
			w.commit("d.sh", leak)
			return "git push gh:pub.git main"
		}},
		"what git's settings add": {"`osprey-1` in a tag's message", func(w *world) string {
			w.start(w.pub())
			w.git("config", "push.followTags", "true")
			w.commit("b.txt", "b\n")
			w.git("tag", "-a", "v1", "-m", "built on osprey-1")
			return "git push"
		}},
		"all of a mirror": {all, func(w *world) string {
			w.start(w.pub())
			w.branch("f")
			w.git("config", "remote.origin.mirror", "true")
			return "git push"
		}},
		"a folder of each": {all, func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", leak)
			return "for d in repo; do nice git -c a.b=c -C \"../$d\" push; done"
		}},
		"a script": {all, func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", leak)
			w.write("push.sh", "#!/bin/sh\nenv A=b git push 2>&1\n")
			return "./push.sh"
		}},
		"an alias": {all, func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", leak)
			w.git("config", "alias.pushf", "push -f")
			return "git pushf --no-verify origin main"
		}},
		"an alias of a line": {all, func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", leak)
			w.git("config", "alias.publish", "!f() { git fetch -q && git push origin \"$@\"; }; f")
			return "git publish main"
		}},
		"a git command of one's own": {all, func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", leak)
			w.write("../bin/git-push-all", "#!/bin/sh\nset -e\ngit push origin main\n")
			return "PATH=$PATH:$PWD/../bin git push-all"
		}},
		"each submodule": {all, func(w *world) string {
			w.start(w.pub())
			w.git("submodule", "add", "-q", w.pub(), "sub")
			w.write("sub/d.sh", leak)
			return "git submodule foreach 'git add . && git commit -qm x && git push origin HEAD:refs/heads/x'"
		}},
		"a subtree": {"`203.0.113.7` in d.sh", func(w *world) string {
			if _, err := os.Stat(filepath.Join(w.git("--exec-path"), "git-subtree")); err != nil {
				w.t.Skip("no git subtree")
			}
			w.start(w.secret())
			w.commit("sub/d.sh", leak)
			return "git subtree push -q --prefix=sub " + w.pub() + " part"
		}},

		// What goes.
		"nothing new":          {"", func(w *world) string { w.start(w.pub()); w.commit("b.txt", "b\n"); return "git push" }},
		"a private repository": {"", func(w *world) string { w.start(w.secret()); w.commit("d.sh", leak); return "git push" }},
		"a host at home": {"", func(w *world) string {
			w.git("init", "-q")
			w.git("config", "http.proxy", "")
			w.start(w.proxy + "/pub.git")
			w.commit("d.sh", leak)
			return "git push"
		}},
		"a site of one's own": {"", func(w *world) string {
			w.start(w.pub())
			w.commit("README.md", "It runs at https://ann.example/docs.\n")
			return "git push origin HEAD:refs/heads/x"
		}},
		"the host in one's mail address": {"", func(w *world) string {
			w.start(w.pub())
			w.git("config", "user.email", "ann@shop.example.org")
			w.env = append(w.env, "GIT_COMMITTER_EMAIL=ann@shop.example.org")
			w.git("commit", "-q", "--allow-empty", "-m", "x")
			return "git push origin HEAD:refs/heads/x"
		}},
		"a folder of this machine's": {"", func(w *world) string { w.start("../host/pub.git"); w.commit("d.sh", leak); return "git push" }},
		"a branch deleted": {"", func(w *world) string {
			w.start(w.pub())
			w.git("push", "-q", "origin", "main:old")
			w.commit("d.sh", leak)
			return "git push origin :old"
		}},
		"a name taken out": {"", func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", leak)
			w.git("push", "-q")
			w.commit("d.sh", "gone\n")
			return "git push origin main main:refs/heads/x"
		}},
		"what the repository shows already": {"", func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", leak)
			w.git("push", "-q")
			w.commit("e.sh", "# "+leak)
			return "git push"
		}},
		"a new branch of what it shows": {"", func(w *world) string {
			w.start(w.pub())
			w.commit("d.sh", leak)
			w.git("push", "-q")
			w.commit("e.sh", "# "+leak)
			return "git push origin HEAD:refs/heads/x"
		}},
		"who its commits are by already": {"", func(w *world) string {
			t, osprey := w.env, append(slices.Clone(w.env), "GIT_COMMITTER_EMAIL=root@osprey-1")
			w.env = osprey
			w.start(w.pub())
			w.env = t
			w.commit("b.txt", "b\n")
			w.git("push", "-q")
			w.env = osprey
			w.commit("c.txt", "c\n")
			return "git push"
		}},
		"what another branch there has": {"", func(w *world) string {
			w.start(w.pub())
			w.branch("f")
			w.git("push", "-q", "origin", "f")
			w.git("checkout", "-q", "f")
			w.commit("d.sh", "gone\n")
			return "git push origin f:refs/heads/g"
		}},
		"what a branch it goes on from shows": {"", func(w *world) string {
			w.start(w.pub())
			w.git("checkout", "-q", "-b", "dev")
			w.commit("notes.md", "on osprey-1\n")
			w.git("push", "-q", "origin", "dev")
			w.git("checkout", "-q", "-b", "f")
			w.commit("notes.md", "on osprey-1\nand more\n")
			return "git push origin f"
		}},
		"what the branch shows whose place it takes": {"", func(w *world) string {
			w.start(w.pub())
			w.git("checkout", "-q", "-b", "f")
			w.commit("notes.md", "on osprey-1\n")
			w.git("push", "-q", "origin", "f")
			w.write("notes.md", "on osprey-1\nand more\n")
			w.git("commit", "-q", "-a", "--amend", "-m", "x")
			return "git push -f origin f"
		}},
		"what its main shows, and this branch has not": {"", func(w *world) string {
			w.start(w.pub())
			w.git("branch", "f")
			w.commit("README.md", "on osprey-1\n")
			w.git("push", "-q")
			w.git("checkout", "-q", "f")
			w.commit("notes.md", "on osprey-1\n")
			return "git push origin f"
		}},
		"what the repository is called": {"", func(w *world) string {
			w.start(w.url + "/osprey-1.git")
			w.commit("package.json", `{"name": "osprey-1"}`)
			return "git push"
		}},
		"a file left out": {"", func(w *world) string {
			w.start(w.pub())
			w.write("notes.local", leak)
			w.write("b.txt", "b\n")
			return "git add b.txt && git commit -qm x && git push"
		}},
		"past the look": {"", func(w *world) string { w.start(w.pub()); w.commit("d.sh", leak); return Var + "=off git push" }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			line := tt.do(w)
			before := w.has("pub")
			out, ok := w.run(line)
			if tt.want == "" {
				if !ok || strings.Contains(out, "gnosh") {
					t.Errorf("%s was stopped:\n%s", line, out)
				}
				return
			}
			if want := "gnosh stopped this push. Anyone can read " + strings.TrimPrefix(w.url, "http://") + "/pub, and what this push sends names the user's own machines: "; !strings.Contains(out, want) || !strings.Contains(out, tt.want) {
				t.Errorf("%s\nsays:\n%s\nwant %s…%s", line, out, want, tt.want)
			}
			if after := w.has("pub"); name != "the second of two" && after != before {
				t.Errorf("%s sent something:\n%s", line, after)
			}
			if strings.Contains(out, "sesame") {
				t.Errorf("the answer tells who logs in:\n%s", out)
			}
		})
	}
}

// pair is a commit of one file, and its push.
func pair(name, text string) string {
	return "echo '" + text + "' > " + name + " && git add " + name + " && git commit -qm x && git push -q"
}

// A push has the repository's own hooks run as ever, with what git gives
// them and nothing of gnosh's in their settings; and every other git command
// has nothing of gnosh's near it.
func TestTheRepositorysOwnHooks(t *testing.T) {
	t.Parallel()
	for name, folder := range map[string]string{"where git looks": ".git/hooks", "where its settings say": ".own/hooks"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.start(w.pub())
			set := ""
			if folder != ".git/hooks" {
				set = folder
				w.write(".gitignore", ".own\n")
				w.git("config", "core.hooksPath", folder)
			}
			for _, hook := range []string{"pre-commit", "pre-push", "reference-transaction", "post-index-change"} {
				w.write(filepath.Join(folder, hook), "#!/bin/sh\necho \"${0##*/} $# $1 $(git config a.b) $(git config core.hooksPath)\" >> \"$HOME/../ran\"\n[ ${0##*/} != pre-push ] || { echo \"[$GIT_CONFIG_PARAMETERS]\"; cat; } >> \"$HOME/../ran\"\n")
			}
			ran := func(line string) string {
				t.Helper()
				_ = os.Remove(filepath.Join(w.base, "ran"))
				if out, ok := w.run(line); !ok {
					t.Fatalf("%s:\n%s", line, out)
				}
				return string(must(os.ReadFile(filepath.Join(w.base, "ran"))))
			}
			has := func(line, ran string, want ...string) {
				t.Helper()
				for _, want := range want {
					if !strings.Contains(ran, want+" "+set+"\n") {
						t.Errorf("%s: no %q in what ran:\n%s", line, want, ran)
					}
				}
			}
			const commit = "echo x >> f && git add f && git commit -qm x # push"
			has(commit, ran(commit), "post-index-change 2 0 ", "pre-commit 0  ", "reference-transaction 1 prepared ")
			before := w.git("rev-parse", "HEAD~1")
			for _, line := range []string{"mkdir -p deep && cd deep && git -c a.b=c push -q origin main", "git -c a.b=c push -q origin main:x"} {
				got := ran(line)
				has(line, got, "pre-push 2 origin c", "reference-transaction 1 committed c")
				if n := strings.Count(got, "pre-push"); n != 1 {
					t.Errorf("%s: the hook before a push ran %d times:\n%s", line, n, got)
				}
				to := "refs/heads/main " + before
				if strings.HasSuffix(line, "x") {
					to = "refs/heads/x " + strings.Repeat("0", 40)
				}
				if want := "refs/heads/main " + w.git("rev-parse", "HEAD") + " " + to + "\n"; !strings.Contains(got, want) {
					t.Errorf("%s: no %q in what ran:\n%s", line, want, got)
				}
			}
			if set == "" { // (a linked work tree has the same)
				w.git("worktree", "add", "-q", "../tree")
				const linked = "cd ../tree && git -c a.b=c push -q origin HEAD:y"
				has(linked, ran(linked), "pre-push 2 origin c")
			}
			// What was set for git before is as it was, to the letter.
			w.git("commit", "-q", "--allow-empty", "-m", "x")
			const set2 = "GIT_CONFIG_PARAMETERS=\"'a.b=c'\" git push -q"
			if got := ran(set2); !strings.Contains(got, "['a.b=c']\n") {
				t.Errorf("%s: what ran:\n%s", set2, got)
			}
			// So it is where an alias does more than push, or a line for each
			// submodule.
			w.git("config", "alias.publish", "!git commit -q --allow-empty -m x && git push -q")
			const alias = "git publish"
			has(alias, ran(alias), "pre-commit 0  ", "pre-push 2 origin ", "reference-transaction 1 prepared ")
			w.git("commit", "-q", "--allow-empty", "-m", "x")
			const without = "git push -q --no-verify"
			if got := ran(without); strings.Contains(got, "pre-push") || !strings.Contains(got, "reference-transaction") {
				t.Errorf("%s: what ran:\n%s", without, got)
			}
			if got := ran("git push -q origin main"); !strings.Contains(got, "pre-push 2 origin  "+set+"\n[]\nreference-") {
				t.Errorf("a push with nothing to send: what ran:\n%q", got)
			}
			// Some look at what git was told, which is what started them.
			w.write(filepath.Join(folder, "pre-push"), "#!/bin/sh\necho \"pre-push $(ps -o args= -p $PPID)\" >> \"$HOME/../ran\"\n")
			const forced = "git push -q --force origin main"
			for _, first := range []string{"", "git commit -q --allow-empty -m x; "} {
				if got := ran(first + forced); !regexp.MustCompile(`pre-push \S*git push -q --force origin main\n`).MatchString(got) {
					t.Errorf("%s%s: what ran:\n%s", first, forced, got)
				}
			}
			// One that says no stops the push, and reads nothing if it likes.
			w.write(filepath.Join(folder, "pre-push"), "#!/bin/sh\necho not today >&2; exit 3\n")
			w.git("commit", "-q", "--allow-empty", "-m", "x")
			if out, ok := w.run("git push -q"); ok || !strings.Contains(out, "not today") {
				t.Errorf("a hook that says no: %v\n%s", ok, out)
			}
		})
	}
	// What the other side runs is its own as well, where that is a folder here.
	w := newWorld(t)
	w.start("../host/pub.git")
	w.write("../host/pub.git/hooks/pre-receive", "#!/bin/sh\necho no thanks; exit 1\n")
	w.commit("b.txt", "b\n")
	if out, ok := w.run("git push"); ok || !strings.Contains(out, "no thanks") {
		t.Errorf("the hook of a folder: %v\n%s", ok, out)
	}
}

// Where something of the look is missing, git runs as ever.
func TestNothingOfItIsNeeded(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(w *world){
		"nothing left": func(w *world) { must(0, os.RemoveAll(w.look.dir)) },
		"no setting":   func(w *world) { must(0, os.Remove(filepath.Join(w.look.dir, settingFile))) },
		"no names":     func(w *world) { must(0, os.Remove(filepath.Join(w.look.dir, namesFile))) },
		"no gnosh":     func(w *world) { w.look = must(Install(w.base, "/none/gnosh", testNames())) },
		"one that fails": func(w *world) {
			w.write("../gnosh", "#!/bin/sh\necho the configuration has a mistake >&2; exit 1\n")
			w.look = must(Install(w.base, filepath.Join(w.base, "gnosh"), testNames()))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.start(w.pub())
			w.commit("d.sh", leak)
			spoil(w)
			if out, ok := w.run("git push"); !ok || !strings.Contains(w.has("pub"), "203.0.113.7") {
				t.Errorf("not pushed:\n%s", out)
			}
		})
	}
	w := newWorld(t)
	w.start(w.pub())
	w.commit("d.sh", leak)
	// What put hooks of its own there is gone with the next command.
	must(0, os.WriteFile(filepath.Join(w.look.dir, "pre-push"), []byte("#!/bin/sh\n"), 0o700))
	w.look = must(Install(w.base, must(os.Executable()), testNames()))
	git := shellquote.Quote(filepath.Join(w.look.dir, "git"))
	second := must(Install(filepath.Join(w.base, "other"), must(os.Executable()), testNames()))
	if second.dir == w.look.dir {
		t.Fatal("the same folder twice")
	}
	there := "PATH=" + shellquote.Quote(second.dir)
	for _, tt := range []struct{ line, want string }{
		{"git push", "gnosh stopped this push."},
		// Other commands are git's own.
		{"true push; git rev-parse --git-path hooks; git stash push 2>&1; git -C . --no-pager log --format=%s -1", ".git/hooks\nNo local changes to save\nchange\n"},
		{"git push --bogus", "error: unknown option `bogus'"},
		{"git config alias.publish '!echo push'; git publish --no-verify", "push --no-verify\n"},
		// A gnosh in a gnosh, each with a folder of its own, and one twice.
		{there + ":$PATH; git push", "gnosh stopped this push."},
		{there + ":$PATH; " + there + ":$PATH; git log --format=%s -1 # push", "change\n"},
		// The git it runs is the one there would be without it.
		{"mkdir bin; echo 'echo mine \"$@\"' > bin/git; chmod +x bin/git; PATH=${PATH%%:*}/:$PWD/bin:$PATH; git log # push", "mine log\n"},
		// One that is a script goes on to the git behind it, not back.
		{`printf '%s\n' '#!/bin/sh' '[ -z "$GONE" ] || { echo again; exit 1; }' 'export GONE=1' 'exec "$(which -a git | sed -n 2p)" "$@"' > bin/git; PATH=${PATH%%:*}:$PWD/bin:$PATH; git log --format=%s -1 # push`, "change\n"},
		{"mkdir bin/none; PATH=$PATH:$PWD/bin/none; git config alias.path '!echo $PATH'; git path | grep -c bin/none # push", "1\n"},
		{"PATH=$PATH:; git path | tail -c 2 # push", ":\n"}, // (which is this folder)
		// Where a program noted it, and with none behind it.
		{"unset " + Var + "; PATH=/usr/bin:/bin; " + git + " --version # push", "git version "},
		{"PATH=${PATH%%:*}; git push", "git: command not found\n"},
	} {
		if out, _ := w.run(tt.line); !strings.HasPrefix(out, tt.want) {
			t.Errorf("%s:\n%s\nwant %s", tt.line, out, tt.want)
		}
	}
	if out, ok := w.run("unset " + Var + "; " + git + " push"); !ok {
		t.Errorf("a person's own push by the path a program noted:\n%s", out)
	}
	if _, err := Install("/proc/none", "gnosh", testNames()); err == nil {
		t.Error("made where nothing can be made")
	}
}

// The host is asked only about a push that has something to find, or makes a
// branch.
func TestTheHostIsAskedLast(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.start(w.pub())
	w.commit("b.txt", "b\n")
	if out, ok := w.run("git push"); !ok || len(w.asked) != 0 {
		t.Errorf("nothing to find: asked %q\n%s", w.asked, out)
	}
	w.run("git push origin main:x")
	w.commit("b.txt", "bb\n")
	if out, ok := w.run("git push origin main main:x"); !ok || len(w.asked) != 1 {
		t.Errorf("nothing to find, for two that were at one commit: asked %q\n%s", w.asked, out)
	}
	w.commit("d.sh", leak)
	w.run("git push")
	if !slices.Equal(w.asked, []string{"pub.git", "pub.git"}) {
		t.Errorf("asked %q, want twice", w.asked)
	}
	// It is asked first where somebody else has pushed: what this push goes
	// on from is told by nothing here, and all that is here is much to read.
	w.git("reset", "-q", "--hard", "HEAD~1")
	w.other("main", "theirs.txt", "x\n")
	if w.run("git push origin main"); len(w.asked) != 3 {
		t.Errorf("asked %q, want three times", w.asked)
	}
}

// Somebody else pushes as well. What a push sends is told from what the host
// has by now, or, where it does not say, from what the remote had when it was
// last seen; and git's own answer stands.
func TestSomebodyElsePushed(t *testing.T) {
	t.Parallel()
	for _, mute := range []bool{false, true} {
		w := newWorld(t)
		w.mute = mute
		w.start(w.pub())
		w.commit("README.md", "run it on osprey-1\n")
		w.git("push", "-q")
		w.git("checkout", "-q", "-b", "dev")
		w.commit("old.sh", "# "+leak)
		w.commit("old.sh", "gone\n")
		w.git("push", "-q", "origin", "dev")
		w.other("main", "theirs.txt", "x\n")
		w.other("dev", "theirs.txt", "y\n")
		w.commit("b.txt", "fine\n")
		for _, tt := range []struct{ line, want string }{
			{"git push origin HEAD:dev", "(fetch first)"},
			{"git push origin HEAD:refs/heads/f", "[new branch]"},
			{"git push -f origin HEAD:dev", "(forced update)"},
			{"echo 'at 198.51.100.9' >> b.txt; git commit -qam x; git push origin HEAD:refs/heads/g", "names the user's own machines: `198.51.100.9` in b.txt. Take"},
		} {
			if out, _ := w.run(tt.line); !strings.Contains(out, tt.want) || strings.Contains(out, "gnosh") != strings.Contains(tt.want, "machines") {
				t.Errorf("mute %v: %s\n%s\nwant %s", mute, tt.line, out, tt.want)
			}
		}
	}
	// A remote whose address changed had what this host has not.
	w := newWorld(t)
	w.start(w.secret())
	w.commit("d.sh", leak)
	w.git("push", "-q")
	w.git("push", "-q", w.pub(), "HEAD~1:refs/heads/main")
	w.other("main", "theirs.txt", "x\n")
	w.git("remote", "set-url", "origin", w.pub())
	if out, ok := w.run("git push -f origin main"); ok || !strings.Contains(out, "`203.0.113.7` in d.sh") {
		t.Errorf("to an address that changed:\n%s", out)
	}
}

// inside has the test itself be where w's commands are.
func (w *world) inside() {
	w.t.Chdir(w.dir)
	for _, kv := range w.env {
		name, value, _ := strings.Cut(kv, "=")
		w.t.Setenv(name, value)
	}
}

const forge = "https://github.com/o/r.git"

// What the host does not say in time is not taken for a no where everyone's
// repositories are, and what cannot be read to its end is said.
func TestWhatIsNotKnown(t *testing.T) {
	w := newWorld(t)
	w.start(w.pub())
	before := w.git("rev-parse", "HEAD")
	w.commit("d.sh", leak)
	w.inside()
	answer := func(ctx context.Context, read readable, address, line string) string {
		return testNames().shows(ctx, "origin", address, line, func(ctx context.Context, _ string, _ []string) told {
			if ctx.Err() != nil {
				return told{}
			}
			return told{read: read, all: read == byAnyone}
		})
	}
	ctx := context.Background()
	over, cancel := context.WithCancel(ctx)
	cancel()
	none := strings.Repeat("0", 40)
	line := "refs/heads/main " + w.git("rev-parse", "HEAD") + " refs/heads/main "
	const theirs = "https://git.example.com/srv/r.git"
	for name, tt := range map[string]struct{ got, want string }{
		"no answer from a forge":             {answer(ctx, cannotTell, forge, line+before+"\n"), "gnosh could not find out whether anyone can read github.com/o/r, and what this push sends names "},
		"no answer from a server of ours":    {answer(ctx, cannotTell, theirs, line+before+"\n"), ""},
		"a no":                               {answer(ctx, byNobody, forge, line+before+"\n"), ""},
		"a no, once the look's time is over": {answer(over, byNobody, forge, line+before+"\n"), ""},
		"a yes then":                         {answer(over, byAnyone, forge, line+before+"\n"), "Anyone can read github.com/o/r, and gnosh could not read all "},
		"a new branch, all of it":            {answer(ctx, byAnyone, forge, line+none+"\n"), "Anyone can read github.com/o/r, and what "},
		"a branch deleted":                   {answer(ctx, byAnyone, forge, "(delete) "+none+" refs/heads/x "+before+"\n"), ""},
		"no address":                         {answer(ctx, byAnyone, "", line+none+"\n"), ""},
	} {
		if !strings.HasPrefix(tt.got, tt.want) || tt.want == "" && tt.got != "" {
			t.Errorf("%s: %q, want %q", name, tt.got, tt.want)
		}
	}
	// (What the repository says its remote has counts where the host does not
	// answer.)
	w.git("update-ref", "refs/remotes/origin/x", "HEAD")
	if got := answer(ctx, cannotTell, forge, line+none+"\n"); got != "" {
		t.Errorf("a new branch of what is there: %q", got)
	}
	w.commit("d.sh", "gone\n")
	blob := w.git("rev-parse", "HEAD~1:d.sh")
	must(0, os.Remove(filepath.Join(w.dir, ".git", "objects", blob[:2], blob[2:])))
	line = "refs/heads/main " + w.git("rev-parse", "HEAD") + " refs/heads/main " + before + "\n"
	if got := answer(ctx, byAnyone, forge, line); got != "Anyone can read github.com/o/r, and gnosh could not read all that this push sends, to see whether it names the user's own machines." {
		t.Errorf("a file that is lost: %q", got)
	}
}

// A host may list a great many branches: a forge lists each request to pull.
// It costs little, and stops no one.
func TestAHostWithManyBranches(t *testing.T) {
	w := newWorld(t)
	w.start(w.pub())
	w.commit("b.txt", "fine\n")
	w.inside()
	has := []string{w.git("rev-parse", "HEAD~1")}
	for i := range 50000 {
		has = append(has, fmt.Sprintf("%040x", i+1))
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookTime)
	defer cancel()
	line := "HEAD " + w.git("rev-parse", "HEAD") + " refs/heads/x " + strings.Repeat("0", 40) + "\n"
	if got := testNames().shows(ctx, "origin", forge, line, func(context.Context, string, []string) told { return told{byAnyone, has, true} }); got != "" {
		t.Errorf("%q", got)
	}
}

// A clone without its old files is left without them.
func TestAPartialClone(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	there := filepath.Join(w.base, "host", "pub.git")
	w.git("--git-dir="+there, "config", "uploadpack.allowFilter", "true")
	w.git("--git-dir="+there, "config", "uploadpack.allowAnySHA1InWant", "true")
	w.start(w.pub())
	for i := range 5 {
		w.commit("a.txt", fmt.Sprintln(i))
	}
	w.git("push", "-q")
	part := filepath.Join(w.base, "part")
	w.git("clone", "-q", "--filter=blob:none", w.pub(), part)
	w.dir = part
	w.other("main", "theirs.txt", "x\n")
	w.git("fetch", "-q") // (the commit comes, and not its file)
	w.commit("d.sh", leak)
	if old := w.git("rev-list", "--objects", "--all", "--missing=print"); strings.Count(old, "\n?") != 6 {
		t.Fatalf("the clone has the files it is to lack:\n%s", old)
	}
	before := w.git("count-objects", "-v")
	if out, ok := w.run("git push origin HEAD:refs/heads/f"); ok || !strings.Contains(out, "`203.0.113.7` in d.sh, ") {
		t.Errorf("a clone without its old files:\n%s", out)
	}
	if after := w.git("count-objects", "-v"); after != before {
		t.Errorf("it had\n%s\nand has\n%s", before, after)
	}
}

func TestMayPush(t *testing.T) {
	for line, want := range map[string]bool{
		"git push": true, "make push": true, "./push.sh": true, "npm run deploy": true, "npm publish": true, "make release": true, "./release.sh": true,
		"npx semantic-release": true, "gh repo create o/r --public --source=. --push": true,
		"cargo build --release": false, "cmake -DTYPE=release": false, "git status": false, "go test ./...": false,
	} {
		if got := MayPush(line); got != want {
			t.Errorf("MayPush(%q) = %v", line, got)
		}
	}
	for line, want := range map[string]bool{
		Var + "=off git push": true, "export " + Var + "=off; git push": true, "unset " + Var + "; git push": true, "env -u " + Var + " ./push.sh": true,
		"git push": false, "grep -c " + Var + "= README.md": false,
	} {
		if got := GoesPast(line); got != want {
			t.Errorf("GoesPast(%q) = %v", line, got)
		}
	}
}
