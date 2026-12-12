package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/cli"
	"github.com/gnosh-ai/gnosh/internal/filelock"
	"github.com/gnosh-ai/gnosh/internal/update"
)

// This file is how gnosh keeps itself up to date (Jae, 8 December 2026:
// "can you make gnosh auto update with confirmation, showing some
// details? whenever there is a new release ... it should look for
// releases on github and prompt when new releases happen").
//
// A release is a numbered version of gnosh, published at
// github.com/gnosh-ai/gnosh (internal/update). A session a person attends
// looks for one as it starts and from time to time after. What the
// releases' address said is kept for all of the person's sessions on the
// machine, so that it is asked once in a quarter of an hour and not once
// for every session: a release reaches a session within twenty minutes.
// When a release is newer than the gnosh that runs, the session says so
// once, in a line; and the next time the person is at this session (a turn
// their own prompt started has just ended) it asks them, with what the
// release changes, where it comes from and how it is checked. Nothing is
// fetched before a yes.
//
// The question is never left open on a person who is away: it closes by
// itself after a while, as "not now", so that a session that works on its
// own (the awayAfter option) is not held up by it. /update asks again
// whenever the person wants, and gnosh update does the same from a shell.
//
// Nor does it take the keys of a person who is writing their next prompt,
// which is what a person at the session does as their turn ends. Neither
// they nor the model asked for it, so it gives way to their writing
// (QuestionData.ByItself): the first key they type closes it unanswered,
// as had its time run out, and is the first key of their prompt, which
// goes out whole with their Enter. With words of theirs in the prompt box
// as it comes it is not put, and it is put as a later turn of theirs ends.
// It took their keys before (Jae, 12 December 2026, of his chat on a
// machine at home: "i told it to speed something up, it's not doing it",
// which led to it): the letters of a prompt were lost, a "k" in it moved
// the question's cursor, and the Enter that was to send it answered the
// question.
//
// After a yes the program for this machine is fetched, held against the
// SHA-256 the release names, tried (it must start), and put in the place
// of the program file by rename; the gnosh it replaces is kept beside it.
// From there on it is an install like any other: every session on the
// machine starts again in the new gnosh by itself, once nothing runs in it
// and nothing is typed (restartwait.go).

const (
	// updateLookEvery is how often a session looks whether a release is
	// newer than the gnosh that runs, and updateAskEvery how long what the
	// releases' address said stands before a session that looks asks it
	// again (Options.UpdateLook).
	updateLookEvery = 5 * time.Minute
	updateAskEvery  = 15 * time.Minute
	// updateFirstLook is how long after its start a session looks first.
	updateFirstLook = 2 * time.Second
	// updateLookWait is how long one asking of the address may take, and
	// updateFetchWait how long the fetching of a program.
	updateLookWait  = 20 * time.Second
	updateFetchWait = 30 * time.Minute
	// updateAskFor is how long the question about a release stays open
	// when nobody answers it (Options.UpdateAskFor).
	updateAskFor = 2 * time.Minute
	// updateChangesShown is how many of a release's changes the question
	// lists; the release's page lists them all.
	updateChangesShown = 12
	// updateKind is the kind of the question about a release.
	updateKind = "update"
)

// updateWatch is what a session knows of a newer release. It is guarded
// by its lock.
type updateWatch struct {
	mu sync.Mutex
	// found is the release that is newer than the gnosh that runs, or nil.
	found *update.Release
	// said is the number of the release the person was told of in this
	// session, and asked the number of the one they were asked about.
	said, asked update.Version
	// busy says the question about a release is open, or one is being
	// installed.
	busy bool
	// timer looks again while the session lives.
	timer *time.Timer
}

// releases is the place this gnosh's releases are published at.
func (p *program) releases() update.Source {
	return update.Source{Base: p.o.Releases}
}

// thisBuild is what this gnosh knows of itself, for a release to be held
// against.
func (p *program) thisBuild() update.Build {
	// (A build that is no release has no version, and one whose version
	// cannot be read is held to be none: its commit's time then says how
	// old it is.)
	v, _ := update.ParseVersion(p.o.Build.Release)
	return update.Build{Release: v, Time: p.o.Build.Time}
}

// thisIs names the gnosh that runs, as a person reads it beside a
// release's number.
func thisIs(b cli.Build) string {
	switch {
	case b.Release != "":
		return "gnosh " + b.Release
	case !b.Time.IsZero():
		return "a gnosh built from the source of " + dayOf(b.Time) + ", which is no release"
	}
	return "a gnosh that does not say what it was built from"
}

// dayOf writes a day as a person reads it: 8 December 2026.
func dayOf(t time.Time) string {
	return t.UTC().Format("2 January 2006")
}

// megabytes writes a number of bytes in megabytes, to one place.
func megabytes(n int64) string {
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

// latestRelease asks the releases' address for its newest release. With
// nothing released yet it returns nil and no error.
func (p *program) latestRelease(ctx context.Context) (*update.Release, error) {
	ctx, cancel := context.WithTimeout(ctx, updateLookWait)
	defer cancel()
	r, err := p.releases().Latest(ctx)
	if errors.Is(err, update.ErrNone) {
		return nil, nil
	}
	return r, err
}

// releaseFacts says what a release is, for the person who is asked
// whether to install it: when it was made and what the gnosh that runs is,
// what changed, where it is fetched from, how large it is and how it is
// checked. What the release wrote itself (its changes) is shown as plain
// text, a line each.
func (p *program) releaseFacts(r *update.Release) string {
	var b strings.Builder
	fmt.Fprintf(&b, "gnosh %s", r.Number)
	if !r.Released.IsZero() {
		fmt.Fprintf(&b, " was released on %s", dayOf(r.Released))
	} else {
		fmt.Fprintf(&b, " was built from the source of %s", dayOf(r.Time))
	}
	fmt.Fprintf(&b, ". This is %s.\n", thisIs(p.o.Build))
	src := p.releases()
	if len(r.Changes) > 0 {
		fmt.Fprintf(&b, "\nWhat it changes (%s, the newest first):\n", countWords(len(r.Changes), "change", "changes"))
		for i, c := range r.Changes {
			if i == updateChangesShown {
				fmt.Fprintf(&b, "  … and %d more: %s lists them all.\n", len(r.Changes)-updateChangesShown, src.Page(r))
				break
			}
			fmt.Fprintf(&b, "  %s\n", plainText(oneLine(c, 110)))
		}
	}
	commit := r.Commit
	if len(commit) > 12 {
		commit = commit[:12]
	}
	platform := update.Platform()
	fmt.Fprintf(&b, "\nIt comes from %s (release %s, commit %s)", src.Page(r), r.Tag(), commit)
	if f, ok := r.Files[platform]; ok {
		size := f.Packed
		if size == 0 {
			size = f.Size
		}
		fmt.Fprintf(&b, ": %s to fetch for %s, held against the SHA-256 the release names (%s…) before anything is replaced.", megabytes(size), platform, f.SHA256[:12])
	} else {
		fmt.Fprintf(&b, ". It has no gnosh for this kind of machine, %s (it has one for: %s), so there is nothing to install here.", platform, strings.Join(r.Platforms(), ", "))
	}
	b.WriteString("\nThe gnosh that runs now is kept beside the new one, and every session on this machine starts again in the new one by itself, once nothing runs in it.")
	return b.String()
}

// fetching is the line that says a release's program is being fetched:
// on a slow line that takes a while, and the person has just said yes.
func (p *program) fetching(r *update.Release) string {
	platform := update.Platform()
	f := r.Files[platform]
	size := f.Packed
	if size == 0 {
		size = f.Size
	}
	return fmt.Sprintf("Fetching gnosh %s for %s (%s) from %s …", r.Number, platform, megabytes(size), p.releases().Address())
}

// starts tries a program file: nil when it runs (Options.Starts).
func (p *program) starts(program string) error {
	if p.o.Starts != nil {
		return p.o.Starts(program)
	}
	return programStarts(program)
}

// installRelease fetches the release's program for this machine and puts
// it in the place of the program file gnosh runs from. already says the
// program in place is the release's as it is (another session installed
// it meanwhile) and nothing was fetched; kept is where the gnosh that was
// replaced is kept. lock, when not empty, is a file that one install at a
// time holds, so that two sessions told yes at once fetch the program
// once. On an error nothing has changed.
func (p *program) installRelease(ctx context.Context, r *update.Release, lock string, progress func(got, of int64)) (kept string, already bool, err error) {
	exe := p.o.Executable
	if exe == "" {
		return "", false, errors.New("this gnosh does not know the program file it runs from, so it cannot put another in its place")
	}
	platform := update.Platform()
	f, ok := r.Files[platform]
	if !ok {
		return "", false, fmt.Errorf("release %s has no gnosh for this kind of machine, %s (it has one for: %s)", r.Number, platform, strings.Join(r.Platforms(), ", "))
	}
	if lock != "" {
		if release, lerr := filelock.File(ctx, lock); lerr == nil {
			defer release()
		}
	}
	if update.Installed(exe, f) {
		return "", true, nil
	}
	dir, err := update.Dir(exe)
	if err != nil {
		return "", false, err
	}
	ctx, cancel := context.WithTimeout(ctx, updateFetchWait)
	defer cancel()
	fetched, err := p.releases().Fetch(ctx, r, platform, dir, progress)
	if err != nil {
		return "", false, err
	}
	// The program is tried before it takes the place of one that works.
	if err = os.Chmod(fetched, 0o700); err == nil {
		err = p.starts(fetched)
	}
	if err != nil {
		os.Remove(fetched)
		return "", false, fmt.Errorf("the program of release %s does not start on this machine (%v)", r.Number, err)
	}
	kept, err = update.Install(fetched, exe, p.now().UTC().Format("20060102T150405Z"))
	if err != nil {
		os.Remove(fetched)
		return "", false, err
	}
	return kept, false, nil
}

// updatesOn reports whether this session looks for releases by itself: a
// person attends it, the program was told where its releases are and
// which file it runs from, and the autoUpdates option is on.
func (l *live) updatesOn() bool {
	return l.interactive && l.p.o.Releases != "" && l.p.o.Executable != "" && l.cfg != nil && l.cfg.Options.AutoUpdates.V
}

// updateFile is the file what the machine last heard of gnosh's releases
// is kept in, and updateLock the file one install at a time holds. (The
// gnosh of the first release keeps the same in update.json, with a
// release written down by its count alone: the two do not share a file.)
func (l *live) updateFile() string {
	return filepath.Join(l.cfg.Paths.StateDir, "releases.json")
}

func (l *live) updateLock() string {
	return filepath.Join(l.cfg.Paths.StateDir, "update.lock")
}

// updateEvery is updateLookEvery, or what the program was given.
func (l *live) updateEvery() time.Duration {
	if d := l.p.o.UpdateLook; d > 0 {
		return d
	}
	return updateLookEvery
}

// watchUpdates has the session look for a newer release, a moment after
// its start and from time to time while it lives.
func (l *live) watchUpdates() {
	if !l.updatesOn() {
		return
	}
	u := &l.updates
	var look func()
	look = func() {
		if l.closing.Load() {
			return
		}
		l.background(func(ctx context.Context) {
			if _, err := l.lookForRelease(ctx, false); err != nil {
				// (A machine with no way out, or an address that is
				// down: said in the log, and looked for again later.)
				l.flog.logf("update", "no word of gnosh's releases: %v", err)
			}
		})
		u.mu.Lock()
		if !l.closing.Load() {
			u.timer = time.AfterFunc(l.updateEvery(), look)
		}
		u.mu.Unlock()
	}
	u.mu.Lock()
	u.timer = time.AfterFunc(min(updateFirstLook, l.updateEvery()), look)
	u.mu.Unlock()
}

// unwatchUpdates ends watchUpdates's looking, as the session closes.
func (l *live) unwatchUpdates() {
	u := &l.updates
	u.mu.Lock()
	if u.timer != nil {
		u.timer.Stop()
		u.timer = nil
	}
	u.mu.Unlock()
}

// lookForRelease finds the newest release and holds it against the gnosh
// that runs. What the machine last heard is taken while it is fresh;
// otherwise, and always with ask, the releases' address is asked and its
// answer kept for every session. It returns the release when it is newer,
// and nil when none is. A newer release the session had not known of is
// said to the person, once; one they said to pass over is not, unless ask
// says they are asking now.
func (l *live) lookForRelease(ctx context.Context, ask bool) (*update.Release, error) {
	p := l.p
	path := l.updateFile()
	st := update.ReadState(path)
	now := p.now()
	latest := st.Latest
	if ask || st.Checked.IsZero() || now.Before(st.Checked) || now.Sub(st.Checked) >= updateAskEvery {
		got, err := p.latestRelease(ctx)
		if err != nil {
			return nil, err
		}
		latest = got
		// (What the person passed over meanwhile, in another session, is
		// read again and kept.)
		st = update.State{Checked: now, Latest: got, Skipped: update.ReadState(path).Skipped}
		if err := st.Write(path); err != nil {
			l.flog.logf("update", "%v", err)
		}
	}
	u := &l.updates
	if latest == nil || !latest.Newer(p.thisBuild()) || !ask && latest.Number.String() == st.Skipped {
		u.mu.Lock()
		u.found = nil
		u.mu.Unlock()
		return nil, nil
	}
	u.mu.Lock()
	u.found = latest
	// (With a gnosh installed since this one started, the session is about
	// to start again in it, and it may be this very release: the gnosh
	// that starts looks for itself.)
	say := u.said != latest.Number && !ask && !p.newBuild()
	if say {
		u.said = latest.Number
	}
	u.mu.Unlock()
	if say {
		l.notice(agent.LevelInfo, "update", fmt.Sprintf("gnosh %s is out, and this is %s. /update shows what it changes and installs it; nothing is fetched before you say yes.", latest.Number, thisIs(p.o.Build)))
	}
	return latest, nil
}

// updateQuestion is the question about a release, as the person is put
// it: no comes first, and a question that closes by itself starts there.
func (l *live) updateQuestion(r *update.Release) agent.Question {
	return agent.Question{
		Kind:  updateKind,
		Title: fmt.Sprintf("Install gnosh %s?", r.Number),
		Text:  l.p.releaseFacts(r),
		Choices: []agent.Choice{
			{Key: "no", Label: "Not now"},
			{Key: "yes", Label: fmt.Sprintf("Yes: fetch gnosh %s and install it", r.Number)},
			{Key: "skip", Label: fmt.Sprintf("Skip gnosh %s: do not offer it again", r.Number)},
		},
	}
}

// updateTurnEnded is told as a turn ends whether a prompt of the person's
// own started it. Then they are at this session, and a release it knows
// to be newer is put to them, once in the session for each release.
func (l *live) updateTurnEnded(person bool) {
	if !person || !l.updatesOn() || l.p.newBuild() {
		// (A gnosh installed since this one started is gone over to first:
		// it may be the release, put there from another session.)
		return
	}
	if a := l.agentReady.Load(); a == nil || a.State().Queued > 0 {
		// (More of theirs waits: the question comes after it.)
		return
	}
	u := &l.updates
	u.mu.Lock()
	r := u.found
	if r == nil || u.asked == r.Number || u.busy {
		u.mu.Unlock()
		return
	}
	u.asked, u.busy = r.Number, true
	u.mu.Unlock()
	l.background(func(ctx context.Context) {
		defer l.updateIdle()
		l.askUpdate(ctx, r)
	})
}

// personSpoke reports whether the turn that ends held a prompt the person
// sent themselves (away.go keeps the word of it, until the turn's end).
func (l *live) personSpoke() bool {
	l.away.mu.Lock()
	defer l.away.mu.Unlock()
	return l.away.spoke
}

// updateIdle says no question about a release is open and none is being
// installed.
func (l *live) updateIdle() {
	l.updates.mu.Lock()
	l.updates.busy = false
	l.updates.mu.Unlock()
}

// askUpdate puts the question about r to the person and does what they
// say. Unanswered, it is taken back after a while and nothing happens:
// the line that said the release is out still stands, and /update asks
// again. It is the same when the person types while it is open, which
// closes it (GaveWay). One that was not put, because words of theirs were
// in the prompt box (NotPut), is put as a later turn of theirs ends.
func (l *live) askUpdate(ctx context.Context, r *update.Release) {
	a := l.agentReady.Load()
	if a == nil {
		return
	}
	wait := updateAskFor
	if d := l.p.o.UpdateAskFor; d > 0 {
		wait = d
	}
	actx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	q := l.updateQuestion(r)
	q.Data = QuestionData{Until: l.p.now().Add(wait), PersonOnly: true, ByItself: true}
	ans, err := a.Ask(actx, q)
	if err != nil {
		return
	}
	switch ans.Choice {
	case "yes":
		l.notice(agent.LevelInfo, "update", l.p.fetching(r))
		l.notice(agent.LevelInfo, "update", l.installUpdate(ctx, r))
	case "skip":
		l.notice(agent.LevelInfo, "update", l.skipRelease(r))
	case NotPut:
		u := &l.updates
		u.mu.Lock()
		u.asked = update.Version{}
		u.mu.Unlock()
	}
}

// installUpdate installs r for the session and returns what there is to
// say of it, in a line.
func (l *live) installUpdate(ctx context.Context, r *update.Release) string {
	kept, already, err := l.p.installRelease(ctx, r, l.updateLock(), nil)
	switch {
	case err != nil:
		return fmt.Sprintf("gnosh %s was not installed: %v. The gnosh that runs is as it was; /update tries again.", r.Number, err)
	case already:
		return fmt.Sprintf("gnosh %s is installed here already.", r.Number)
	}
	return fmt.Sprintf("gnosh %s is installed. The gnosh it replaced is kept as %s.", r.Number, kept)
}

// skipRelease keeps the person's word that r is to be passed over, for
// every session on the machine, and returns what there is to say of it.
func (l *live) skipRelease(r *update.Release) string {
	path := l.updateFile()
	st := update.ReadState(path)
	st.Skipped = r.Number.String()
	l.updates.mu.Lock()
	l.updates.found = nil
	l.updates.mu.Unlock()
	if err := st.Write(path); err != nil {
		return fmt.Sprintf("gnosh %s is passed over in this session, and that could not be kept for the others (%v).", r.Number, err)
	}
	return fmt.Sprintf("gnosh %s is passed over: it is not offered again on this machine, and the release after it is. /update installs it all the same.", r.Number)
}

// slashUpdate is /update: look for a newer release now, show it, ask, and
// after a yes install it and start again in it. With a gnosh installed
// since this one started it is /restart, as it was before gnosh had
// releases: that gnosh is the one that runs.
func (l *live) slashUpdate(ctx context.Context, c *SlashContext) error {
	p := l.p
	if p.o.Releases == "" || p.o.Executable == "" || l.cfg == nil || p.newBuild() {
		// This program was not told where its releases are; or a gnosh was
		// installed since this one started, which is gone over to first:
		// the gnosh that starts looks for itself.
		return l.slashRestart(ctx, c)
	}
	r, err := l.lookForRelease(ctx, true)
	if err != nil {
		return fmt.Errorf("gnosh's releases could not be looked at (%w). This is %s", err, thisIs(p.o.Build))
	}
	if r == nil {
		c.Say("This is %s, and no release is newer.", thisIs(p.o.Build))
		return nil
	}
	u := &l.updates
	u.mu.Lock()
	if u.busy {
		u.mu.Unlock()
		return fmt.Errorf("gnosh %s is being asked about or installed in this session already", r.Number)
	}
	u.asked, u.busy = r.Number, true
	u.mu.Unlock()
	defer l.updateIdle()
	if _, ok := r.Files[update.Platform()]; !ok {
		c.Say("%s", p.releaseFacts(r))
		return nil
	}
	ans, err := c.Agent.Ask(ctx, l.updateQuestion(r))
	if err != nil {
		if errors.Is(err, agent.ErrNobodyToAsk) {
			c.Say("%s", p.releaseFacts(r))
			return fmt.Errorf("nobody is here to say yes, so gnosh %s was not installed. From a shell, gnosh update --yes installs it", r.Number)
		}
		return fmt.Errorf("gnosh %s was not installed: the question was not answered", r.Number)
	}
	switch ans.Choice {
	case "skip":
		c.Say("%s", l.skipRelease(r))
		return nil
	case "yes":
	default:
		c.Say("gnosh %s was not installed.", r.Number)
		return nil
	}
	// (Said at once, as a notice: what a command says is shown when it
	// has ended.)
	l.notice(agent.LevelInfo, "update", p.fetching(r))
	kept, already, err := p.installRelease(ctx, r, l.updateLock(), nil)
	switch {
	case err != nil:
		return fmt.Errorf("gnosh %s was not installed: %w. The gnosh that runs is as it was", r.Number, err)
	case already:
		c.Say("gnosh %s is installed here already.", r.Number)
	default:
		c.Say("gnosh %s is installed. The gnosh it replaced is kept as %s.", r.Number, kept)
	}
	if !p.newBuild() {
		// (The program in place is the one this gnosh started from: it is
		// that release, behind another name. There is nothing to go over to.)
		return nil
	}
	return l.slashRestart(ctx, c)
}
