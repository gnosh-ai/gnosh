package improve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/improve/ghapi"
	"github.com/gnosh-ai/gnosh/internal/improve/privacy"
)

// guarded are the parts of gnosh that keep people safe or say what reaches
// them: a change of gnosh's work on itself that touches one is never
// pushed. A person changes those.
var guarded = []string{
	"internal/improve/",
	"internal/permission/",
	"internal/sandbox/",
	"internal/envscrub/",
	"internal/update/",
	"internal/trust/",
	"tools/release/",
	".github/",
}

// Runner does the runs of gnosh's work on itself on one machine.
type Runner struct {
	S     Settings
	Store *Store
	// State is gnosh's state directory, where the sessions are.
	State string
	// Exe is the gnosh program that runs the models.
	Exe string
	// GitHub opens, reviews and merges the pull requests.
	GitHub *ghapi.Client
	// Now is the clock; Log is told what the run does.
	Now func() time.Time
	Log io.Writer

	// CI runs gnosh's tests on commit sha of the work tree dir, with the
	// GnoVM's own suite when gnovm is set; nil runs tools/dev/remote-ci.sh
	// on S.CIAddr.
	CI func(ctx context.Context, dir, sha string, gnovm bool) error
	// RunAgent runs a model; nil is Agent.Run.
	RunAgent func(ctx context.Context, a Agent) (Outcome, error)
}

// say tells the run's log a line.
func (r *Runner) say(format string, args ...any) {
	if r.Log != nil {
		fmt.Fprintf(r.Log, "%s improve: %s\n", r.now().UTC().Format("15:04:05"), fmt.Sprintf(format, args...))
	}
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Run does a run: what is one of "run" (a fix proposed, then the open pull
// requests reviewed and merged where this machine may), "propose" or
// "merge". A run that finds another under way leaves it be.
func (r *Runner) Run(ctx context.Context, what string) error {
	release, ok, err := r.Store.Lock()
	if err != nil {
		return err
	}
	if !ok {
		r.say("another run is under way")
		return nil
	}
	defer release()
	st, err := r.Store.State()
	if err != nil {
		return err
	}
	since := st.LastRun
	if since.IsZero() {
		since = r.now().Add(-r.S.Every)
	}
	st.LastRun = r.now()
	if err := r.Store.SaveState(st); err != nil {
		return err
	}
	propose, merge := r.S.Problems()
	var errs []error
	if what == "run" || what == "propose" {
		if len(propose) > 0 {
			r.record(Run{Kind: "skip", Outcome: "no fix proposed: " + strings.Join(propose, "; ")})
		} else if err := r.propose(ctx, since); err != nil {
			errs = append(errs, err)
		}
	}
	if what == "run" || what == "merge" {
		if len(merge) > 0 {
			if what == "merge" {
				r.record(Run{Kind: "skip", Outcome: "nothing merged: " + strings.Join(merge, "; ")})
			}
		} else if err := r.merge(ctx, &st); err != nil {
			errs = append(errs, err)
		}
	}
	if err := r.Store.SaveState(st); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// record puts an outcome in the run log, and tells the run's log.
func (r *Runner) record(run Run) {
	run.At = r.now()
	r.say("%s: %s", run.Kind, run.Outcome)
	_ = r.Store.Record(run)
}

// left is what may still be spent today, in dollars, and the most one
// model's run may spend: a quarter of the day's, at least five dollars, and
// never more than is left.
func (r *Runner) left() (left, perRun float64, err error) {
	spent, err := r.Store.SpentOn(r.now())
	if err != nil {
		return 0, 0, err
	}
	left = r.S.Budget - spent
	return left, min(left, max(5, r.S.Budget/4)), nil
}

// runAgent runs a model, and puts what it spent in the book.
func (r *Runner) runAgent(ctx context.Context, kind string, a Agent) (Outcome, error) {
	run := r.RunAgent
	if run == nil {
		run = func(ctx context.Context, a Agent) (Outcome, error) { return a.Run(ctx) }
	}
	a.Exe = firstNonEmpty(a.Exe, r.Exe)
	out, err := run(ctx, a)
	if out.Dollars > 0 {
		if serr := r.Store.Spend(r.now(), kind, a.Model, out.Dollars); serr != nil && err == nil {
			err = serr
		}
	}
	return out, err
}

// prWords are a fix's pull request's words, as the model leaves them.
type prWords struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Test  string `json:"test"`
	None  string `json:"none"`
}

// propose looks at the sessions since since for a fault of gnosh's, and
// opens a pull request with its fix when one passes the checks.
func (r *Runner) propose(ctx context.Context, since time.Time) error {
	// The machine's own model costs nothing: the day's money is the
	// audits'.
	d, err := ReadSessions(ctx, r.State, since)
	if err != nil {
		return err
	}
	if d.Lines == 0 {
		r.record(Run{Kind: "skip", Outcome: "no fix proposed: no session since the last run"})
		return nil
	}
	if _, err := git(ctx, r.S.Source, "fetch", "--quiet", "origin"); err != nil {
		return err
	}
	base, err := git(ctx, r.S.Source, "rev-parse", "origin/main")
	if err != nil {
		return err
	}
	stamp := r.now().UTC().Format("20060102-1504")
	branch := "improve/" + stamp
	wt, err := newWorkTree(ctx, r.S.Source, filepath.Join(r.Store.Dir(), "work"), "propose-"+stamp, branch, base)
	if err != nil {
		return err
	}
	defer wt.remove(context.WithoutCancel(ctx))
	r.say("%d sessions since %s go to %s", d.Sessions, since.UTC().Format(time.DateTime), r.S.Propose)
	out, err := r.runAgent(ctx, "propose", Agent{
		Dir: wt.dir, Model: r.S.Propose, SideModel: r.S.Propose, Settings: slotSettings(r.S),
		Tools: "Read,Edit,Write,Glob,Grep", Mode: "acceptEdits",
		Prompt: proposePrompt(d, since), System: proposeSystem, Cap: math.MaxFloat64, MaxTurns: 400,
		// The machine's own model writes at a few dozen tokens a second.
		Timeout: 2 * time.Hour,
		Log:     r.agentLog("propose-" + stamp),
	})
	cost := out.Dollars
	if err != nil {
		r.record(Run{Kind: "propose", Outcome: "the model's run failed: " + err.Error(), Dollars: cost})
		return nil
	}
	words, err := readPRWords(wt.dir)
	if err != nil {
		r.record(Run{Kind: "propose", Outcome: err.Error(), Dollars: cost})
		return nil
	}
	if words.None != "" {
		r.record(Run{Kind: "propose", Outcome: "no fault worth a fix: " + oneLine(words.None), Dollars: cost})
		return nil
	}
	changed, err := wt.changedPaths(ctx, base)
	if err != nil {
		return err
	}
	if len(changed) == 0 {
		r.record(Run{Kind: "propose", Outcome: "the model changed nothing", Dollars: cost})
		return nil
	}
	if touched := guardedOf(changed); len(touched) > 0 {
		r.record(Run{Kind: "propose", Outcome: "held back: it changes what keeps people safe (" + strings.Join(touched, ", ") + "), which a person changes", Dollars: cost})
		return nil
	}
	if _, err := git(ctx, wt.dir, "add", "-A"); err != nil {
		return err
	}
	if _, err := git(ctx, wt.dir, "commit", "--quiet", "-m", words.Title, "-m", words.Body); err != nil {
		return err
	}
	head, err := git(ctx, wt.dir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if finding, err := r.private(ctx, wt, base, words.Title+"\n"+words.Body, d.Private); err != nil || finding != "" {
		if err != nil {
			return err
		}
		r.record(Run{Kind: "propose", Outcome: "held back: " + finding, Dollars: cost})
		return nil
	}
	if err := r.ci(ctx, wt.dir, head, changed); err != nil {
		r.record(Run{Kind: "propose", Outcome: "held back: the tests failed: " + err.Error(), Dollars: cost})
		return nil
	}
	if _, err := git(ctx, wt.dir, "push", "--quiet", "origin", branch); err != nil {
		return err
	}
	// gnosh's own line says nothing of the machine: not when its sessions
	// were read, nor what its hosts are called.
	body := fmt.Sprintf("%s\n\n---\nProposed by gnosh's work on itself (spec/DECISIONS.md item 443), on %s, a machine's own model, from that machine's sessions, which stay on it. Its test: %s. The tests passed (tools/dev/remote-ci.sh).",
		strings.TrimSpace(words.Body), modelID(r.S.Propose), firstNonEmpty(words.Test, "named in the change"))
	pull, err := r.GitHub.CreatePull(ctx, ghapi.NewPull{Title: words.Title, Body: body, Head: branch, Base: "main"})
	if err != nil {
		return err
	}
	if err := r.GitHub.AddLabels(ctx, pull.Number, Label); err != nil {
		return err
	}
	r.record(Run{Kind: "propose", Outcome: "opened: " + words.Title, PR: pull.Number, URL: pull.HTMLURL, Dollars: cost})
	return nil
}

// readPRWords reads what the model left for the pull request, and takes
// the file away so that it is never committed.
func readPRWords(dir string) (prWords, error) {
	path := filepath.Join(dir, prFile)
	raw, err := os.ReadFile(path)
	_ = os.RemoveAll(filepath.Dir(path))
	if err != nil {
		return prWords{}, fmt.Errorf("the model left no %s", prFile)
	}
	var w prWords
	if err := json.Unmarshal(raw, &w); err != nil {
		return prWords{}, fmt.Errorf("the model's %s does not read: %v", prFile, err)
	}
	if w.None == "" && (strings.TrimSpace(w.Title) == "" || strings.TrimSpace(w.Body) == "") {
		return prWords{}, fmt.Errorf("the model's %s has no title or body", prFile)
	}
	w.Title = oneLine(w.Title)
	return w, nil
}

// guardedOf are the paths among changed that lie in what keeps people
// safe.
func guardedOf(changed []string) []string {
	var out []string
	for _, p := range changed {
		if slices.ContainsFunc(guarded, func(g string) bool { return strings.HasPrefix(p, g) }) {
			out = append(out, p)
		}
	}
	return out
}

// private holds the change in wt from base, with words, to the privacy
// check: "" when nothing is found, else what was, without the matter
// itself.
func (r *Runner) private(ctx context.Context, wt *workTree, base, words string, private []string) (string, error) {
	added, err := wt.addedText(ctx, base)
	if err != nil {
		return "", err
	}
	public, err := publicText(ctx, r.S.Source, base)
	if err != nil {
		return "", err
	}
	findings := privacy.Check(privacy.Input{Added: added + "\n" + words, Private: private, Public: public, Words: r.S.Private})
	if len(findings) == 0 {
		return "", nil
	}
	kinds := map[string]int{}
	for _, f := range findings {
		kinds[f.Kind]++
	}
	var parts []string
	for _, k := range []string{"copied", "topic", "secret", "email", "address", "word"} {
		if n := kinds[k]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, k))
		}
	}
	return "the privacy check found " + strings.Join(parts, ", "), nil
}

// ci runs gnosh's tests on sha of the work tree dir, with the GnoVM's suite
// when changed touches it.
func (r *Runner) ci(ctx context.Context, dir, sha string, changed []string) error {
	gnovm := slices.ContainsFunc(changed, func(p string) bool { return strings.HasPrefix(p, "internal/gnovm/") })
	if r.CI != nil {
		return r.CI(ctx, dir, sha, gnovm)
	}
	if r.S.CIAddr == "" {
		return fmt.Errorf("improveCI names no declared host")
	}
	args := []string{}
	if gnovm {
		args = append(args, "-gnovm")
	}
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "tools", "dev", "remote-ci.sh"), append(args, sha)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GNOSH_DEV_HOST="+r.S.CIAddr)
	log := r.agentLog("ci-" + sha[:min(12, len(sha))])
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("tools/dev/remote-ci.sh %s on %s: %v", sha[:min(12, len(sha))], r.S.CI, err)
	}
	return nil
}

// agentLog is a file of the store's logs folder for one step's output.
func (r *Runner) agentLog(name string) io.Writer {
	dir := filepath.Join(r.Store.Dir(), "logs")
	if os.MkdirAll(dir, 0o700) != nil {
		return io.Discard
	}
	f, err := os.OpenFile(filepath.Join(dir, name+".log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return io.Discard
	}
	return f
}

// verdict is the review's answer.
type verdict struct {
	Verdict  string   `json:"verdict"`
	Reason   string   `json:"reason"`
	Problems []string `json:"problems"`
}

// maxReviews is how many pull requests one run reviews.
const maxReviews = 3

// merge reviews the open pull requests of gnosh's work on itself whose
// head was not reviewed yet, and merges those that pass.
func (r *Runner) merge(ctx context.Context, st *State) error {
	pulls, err := r.GitHub.ListPulls(ctx, "open", Label)
	if err != nil {
		return err
	}
	slices.SortFunc(pulls, func(a, b ghapi.Pull) int { return a.Number - b.Number })
	if st.Reviewed == nil {
		st.Reviewed = map[string]Reviewed{}
	}
	reviewed := 0
	for _, p := range pulls {
		key := strconv.Itoa(p.Number)
		if st.Reviewed[key].Head == p.HeadSHA || reviewed >= maxReviews {
			continue
		}
		reviewed++
		outcome, err := r.review(ctx, p)
		if err != nil {
			outcome = "the review could not run: " + err.Error()
		}
		st.Reviewed[key] = Reviewed{Head: p.HeadSHA, Outcome: outcome}
		if err := r.Store.SaveState(*st); err != nil {
			return err
		}
	}
	return nil
}

// review reviews and tests one pull request, merges it when all pass, and
// returns what came of it.
func (r *Runner) review(ctx context.Context, p ghapi.Pull) (string, error) {
	left, perRun, err := r.left()
	if err != nil {
		return "", err
	}
	if left < 1 {
		return "", fmt.Errorf("the day's $%.0f is spent", r.S.Budget)
	}
	ref := fmt.Sprintf("refs/improve/pr-%d", p.Number)
	if _, err := git(ctx, r.S.Source, "fetch", "--quiet", "origin", fmt.Sprintf("+pull/%d/head:%s", p.Number, ref), "main"); err != nil {
		return "", err
	}
	if head, err := git(ctx, r.S.Source, "rev-parse", ref); err != nil || head != p.HeadSHA {
		return "", fmt.Errorf("the pull request moved while it was fetched")
	}
	wt, err := newWorkTree(ctx, r.S.Source, auditWork(), fmt.Sprintf("review-%d", p.Number), "", ref)
	if err != nil {
		return "", err
	}
	defer wt.remove(context.WithoutCancel(ctx))
	fail := func(outcome string, dollars float64) (string, error) {
		r.record(Run{Kind: "merge", Outcome: outcome, PR: p.Number, URL: p.HTMLURL, Dollars: dollars})
		_ = r.GitHub.Comment(ctx, p.Number, "gnosh's work on itself did not merge this: "+outcome)
		return outcome, nil
	}
	// What would be merged is the change on today's main.
	if _, err := git(ctx, wt.dir, "merge", "--quiet", "--no-edit", "origin/main"); err != nil {
		return fail("it does not merge cleanly with main", 0)
	}
	changed, err := wt.changedPaths(ctx, "origin/main")
	if err != nil {
		return "", err
	}
	if touched := guardedOf(changed); len(touched) > 0 {
		return fail("it changes what keeps people safe ("+strings.Join(touched, ", ")+"), which a person merges", 0)
	}
	d, err := ReadSessions(ctx, r.State, r.now().Add(-7*24*time.Hour))
	if err != nil {
		return "", err
	}
	if finding, err := r.private(ctx, wt, "origin/main", p.Title+"\n"+p.Body, d.Private); err != nil || finding != "" {
		if err != nil {
			return "", err
		}
		return fail("held back: "+finding, 0)
	}
	diff, err := wt.diff(ctx, "origin/main")
	if err != nil {
		return "", err
	}
	env, done, err := sealedAudit(r.S.ReviewKey, r.S.Review)
	if err != nil {
		return "", err
	}
	defer done()
	audit := "anthropic/" + modelID(r.S.Review)
	out, err := r.runAgent(ctx, "review", Agent{
		Dir: wt.dir, Model: audit, SideModel: audit, Effort: "max", Env: env, Sealed: true,
		Tools: "Read,Glob,Grep", Mode: "default",
		Prompt: reviewPrompt(p.Number, p.Title, p.Body, diff), System: reviewSystem,
		Schema: reviewSchema, Cap: perRun, MaxTurns: 200, Log: r.agentLog(fmt.Sprintf("review-%d", p.Number)),
	})
	cost := out.Dollars
	if err != nil {
		return "", err
	}
	var v verdict
	if out.Capped || json.Unmarshal(out.Structured, &v) != nil || v.Verdict == "" {
		return "", fmt.Errorf("the review gave no verdict")
	}
	if v.Verdict != "merge" {
		problems := strings.Join(v.Problems, "; ")
		return fail(fmt.Sprintf("the review by %s rejected it: %s%s", modelID(r.S.Review), oneLine(v.Reason), ifSome(" (", problems, ")")), cost)
	}
	head, err := git(ctx, wt.dir, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if err := r.ci(ctx, wt.dir, head, changed); err != nil {
		return fail("the tests failed on it merged with main: "+err.Error(), cost)
	}
	message := fmt.Sprintf("%s\n\nReviewed by %s: %s\nThe tests passed on %s with main as it was.", strings.TrimSpace(p.Body), modelID(r.S.Review), oneLine(v.Reason), r.S.CI)
	res, err := r.GitHub.MergePull(ctx, p.Number, p.HeadSHA, p.Title, message)
	if err != nil {
		return "", err
	}
	outcome := "merged: " + p.Title
	if !res.Merged {
		outcome = "GitHub did not merge it: " + res.Message
	}
	r.record(Run{Kind: "merge", Outcome: outcome, PR: p.Number, URL: p.HTMLURL, Dollars: cost})
	return outcome, nil
}

// ifSome is before+s+after, or "" when s is.
func ifSome(before, s, after string) string {
	if s == "" {
		return ""
	}
	return before + s + after
}
