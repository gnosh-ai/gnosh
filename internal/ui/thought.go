package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/text"
)

// A click on a folded thought opens it ("i should be able to click on a
// thought to read it", "it's just screen UX"; spec/DECISIONS.md item 477).
//
// The chat is the terminal's scrollback, where gnosh never takes the mouse
// (UI-1), so the click is tmux's. In tmux the folded line is a link (OSC 8)
// to the thought's file, and a tmux binding on a click over such a link
// opens a popup running gnosh --thought: the thought in the session's
// colours, scrolled with keys and wheel, copied with a drag or c, closed
// with q. Scrolled back, only tmux 3.6+ tells the link under the mouse.
// Outside tmux, before 3.4, with tmux's mouse off, or where the person
// bound that click, the line is as before: Ctrl+O shows it.
//
// The files live in a 0700 temp folder, newest thoughtsKept, named on the
// pane (thoughtsOption): gnosh started again in the same process, or after
// one that is gone, takes it up; otherwise the session's end removes it.

// ThoughtFlag makes gnosh the program of a thought's popup: gnosh --thought
// shows the thought whose link was clicked last, as tmux keeps it.
const ThoughtFlag = "--thought"

// IsThought reports whether args, the program's words after its name, make
// gnosh a thought's popup, as main asks before anything else is read.
func IsThought(args []string) bool { return len(args) == 1 && args[0] == ThoughtFlag }

const (
	// thoughtScheme begins the address of a thought's link; the rest of it
	// is the thought's file.
	thoughtScheme = "gnosh-thought:"
	// clickedOption is the option of tmux's that a click on a thought's
	// link sets to the link, for the popup's program to read.
	clickedOption = "@gnosh-thought"
	// thoughtsOption is the option of gnosh's pane that names the folder
	// its thoughts are kept in, after the process that keeps it: "pid dir".
	thoughtsOption = "@gnosh-thoughts"
	// thoughtsPrefix begins the name of that folder.
	thoughtsPrefix = "gnosh-thoughts-"
	// thoughtsKept is how many thoughts the folder keeps: the newest.
	thoughtsKept = 1000
	// thoughtMost is the most of a file of a thought's that the popup
	// reads: the thought (a reply's reasoning is kept to a mebibyte) and
	// what comes with it.
	thoughtMost = 2 << 20
)

// thoughtUnder is tmux's test that a click was on a thought's link, and
// thoughtOnScreen the same where tmux reads that link right only on the
// screen as it stands, not scrolled back (before 3.6).
const (
	thoughtUnder    = "#{m:" + thoughtScheme + "*,#{mouse_hyperlink}}"
	thoughtOnScreen = "#{&&:#{==:#{pane_in_mode},0}," + thoughtUnder + "}"
)

// errNotPlain says a file is not a plain file of this user's (readPlain).
var errNotPlain = errors.New("not a plain file of this user's")

// thoughtFile is a thought as its file keeps it: the gnosh that kept it,
// the session's look, what its line says of it after the mark, when it
// was kept, and the thought.
type thoughtFile struct {
	Owner int `json:"owner"`
	savedLook
	Head string    `json:"head"`
	When time.Time `json:"when"`
	Text string    `json:"text"`
}

// thoughtStore is the folder a session keeps its folded thoughts in, and
// the number the next one is kept under.
type thoughtStore struct {
	dir  string
	next int
}

// startClicks has a click on a folded thought's line open the thought,
// where gnosh runs in tmux: it takes up the pane's folder of thoughts when
// this process kept it (/restart, /cd, /update start gnosh again in the
// same process) or that gnosh is gone, and has tmux bind the click, away
// from the loop. Until tmux has, a thought's line is no link.
func (s *session) startClicks() {
	mp := s.host.mux()
	if mp == nil || s.info.Executable == "" {
		return
	}
	if pid, dir, ok := thoughtsOwner(mp.marked(thoughtsOption)); ok && (pid == os.Getpid() || !alive(pid)) {
		if next, ok := ownThoughts(dir); ok {
			s.thoughts = &thoughtStore{dir: dir, next: next}
			_ = mp.mark(thoughtsOption, fmt.Sprintf("%d %s", os.Getpid(), dir))
		}
	}
	exe, border := s.info.Executable, tmuxColour(s.th.Palette.Purple)
	s.host.spawn(func() func() {
		on := mp.thoughtClicks(exe, border)
		return func() { s.clicks = on }
	})
}

// thoughtsOwner reads the pane's thoughtsOption: the process that keeps the
// folder, and the folder.
func thoughtsOwner(option string) (pid int, dir string, ok bool) {
	num, dir, found := strings.Cut(option, " ")
	pid, err := strconv.Atoi(num)
	return pid, dir, found && err == nil && pid > 0
}

// keepThought keeps a thought the chat folds, words, under head, what its
// line says of it after the mark, and returns the address the line links
// to: "" where a click does not reach gnosh, or the thought could not be
// kept.
func (s *session) keepThought(head, words string) string {
	if !s.clicks || strings.TrimSpace(words) == "" {
		return ""
	}
	data, err := json.Marshal(thoughtFile{Owner: os.Getpid(), savedLook: s.lookNow(), Head: head, When: s.now(), Text: words})
	if err != nil {
		return ""
	}
	// (A second try where the folder went: a cleaner of the temp folder.)
	for range 2 {
		st := s.thoughtFolder()
		if st == nil {
			return ""
		}
		n := st.next
		path := filepath.Join(st.dir, strconv.Itoa(n)+".json")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			if _, gone := os.Stat(st.dir); os.IsNotExist(gone) {
				s.thoughts = nil
				continue
			}
			return ""
		}
		st.next++
		if old := n - thoughtsKept; old >= 0 {
			_ = os.Remove(filepath.Join(st.dir, strconv.Itoa(old)+".json"))
		}
		// (text.Hyperlink keeps a "%" as it is, and the popup reads percent
		// escapes.)
		return thoughtScheme + strings.ReplaceAll(path, "%", "%25")
	}
	return ""
}

// thoughtFolder is the session's folder of thoughts, made at the first, and
// named on gnosh's pane; nil when it cannot be made.
func (s *session) thoughtFolder() *thoughtStore {
	if s.thoughts != nil {
		return s.thoughts
	}
	dir, err := os.MkdirTemp("", thoughtsPrefix)
	if err != nil {
		return nil
	}
	s.thoughts = &thoughtStore{dir: dir}
	if mp := s.host.mux(); mp != nil {
		_ = mp.mark(thoughtsOption, fmt.Sprintf("%d %s", os.Getpid(), dir))
	}
	return s.thoughts
}

// thoughtHint is what a thought's line says after it when a click opens it.
func (s *session) thoughtHint() string {
	if k := s.keyHint("app:toggleTranscript", "Ctrl+O"); k != "" {
		return s.th.Sep + "click or " + k + " shows it"
	}
	return s.th.Sep + "a click shows it"
}

// relauncher is what a session's controls may also be: able to say whether
// gnosh starts again in this process as it ends (app's controls are).
type relauncher interface{ RelaunchesHere() bool }

// dropThoughts takes the folder of thoughts away as the session ends,
// unless gnosh starts again in this process, which takes it up.
func (s *session) dropThoughts() {
	st := s.thoughts
	if st == nil {
		return
	}
	if r, ok := s.c.(relauncher); ok && r.RelaunchesHere() {
		// (Marked anew: another gnosh in the pane may have marked its own.)
		if mp := s.host.mux(); mp != nil {
			_ = mp.mark(thoughtsOption, fmt.Sprintf("%d %s", os.Getpid(), st.dir))
		}
		return
	}
	s.thoughts = nil
	_ = os.RemoveAll(st.dir)
	if mp := s.host.mux(); mp != nil {
		if pid, dir, _ := thoughtsOwner(mp.marked(thoughtsOption)); pid == os.Getpid() && dir == st.dir {
			_ = mp.mark(thoughtsOption, "")
		}
	}
}

// ownThoughts reports whether dir is a folder of thoughts as gnosh makes
// one (a folder of that name, no link to one, this user's, which only they
// may enter), and the number after the highest of the thoughts in it.
func ownThoughts(dir string) (next int, ok bool) {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || !strings.HasPrefix(filepath.Base(dir), thoughtsPrefix) {
		return 0, false
	}
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 || !mine(fi) {
		return 0, false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, false
	}
	for _, e := range entries {
		num, isJSON := strings.CutSuffix(e.Name(), ".json")
		if n, err := strconv.Atoi(num); isJSON && err == nil && n >= next {
			next = n + 1
		}
	}
	return next, true
}

// thoughtAt is the file a thought's link names, as gnosh names one: a
// numbered file in a folder named as a folder of thoughts is. It is "" for
// a link that is no thought's.
func thoughtAt(link string) string {
	rest, ok := strings.CutPrefix(strings.TrimSpace(link), thoughtScheme)
	if !ok {
		return ""
	}
	// (Bytes outside printable ASCII, and spaces, were written as percent
	// escapes: text.Hyperlink.)
	path, err := unescapeLink(rest)
	if err != nil || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return ""
	}
	num, isJSON := strings.CutSuffix(filepath.Base(path), ".json")
	if _, err := strconv.Atoi(num); !isJSON || err != nil || !strings.HasPrefix(filepath.Base(filepath.Dir(path)), thoughtsPrefix) {
		return ""
	}
	return path
}

// unescapeLink undoes the percent escapes text.Hyperlink writes in an
// address.
func unescapeLink(s string) (string, error) {
	if !strings.Contains(s, "%") {
		return s, nil
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b.WriteByte(s[i])
			continue
		}
		if i+2 >= len(s) {
			return "", fmt.Errorf("a percent escape is cut short in %q", s)
		}
		n, err := strconv.ParseUint(s[i+1:i+3], 16, 8)
		if err != nil {
			return "", fmt.Errorf("a percent escape is no number in %q", s)
		}
		b.WriteByte(byte(n))
		i += 2
	}
	return b.String(), nil
}

// readThought reads the thought a link names, or says why there is none to
// show.
func readThought(link string) (thoughtFile, string) {
	var f thoughtFile
	const gone = "That thought is not kept any more: the gnosh that kept it has ended. Ctrl+O shows the session's thoughts, in a gnosh that resumes it."
	path := thoughtAt(link)
	if path == "" {
		return f, "That link is not to a thought gnosh kept."
	}
	// (A folder that is not one gnosh made, which others may write in or
	// which is a link to another, is not read from.)
	if _, err := os.Lstat(filepath.Dir(path)); os.IsNotExist(err) {
		return f, gone
	}
	if _, ok := ownThoughts(filepath.Dir(path)); !ok {
		return f, "That link is not to a thought gnosh kept."
	}
	data, err := readPlain(path, thoughtMost)
	switch {
	case os.IsNotExist(err):
		return f, gone
	case errors.Is(err, errNotPlain):
		return f, "That thought's file is not one gnosh wrote."
	case err != nil:
		return f, "That thought could not be read: " + err.Error()
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return f, "That thought's file is not one gnosh wrote."
	}
	return f, ""
}

// thoughtClicks binds, in tmux's root table, a click that lets go of the
// button: on a thought's link it sets clickedOption to the link and opens
// a popup over the chat, framed in border's colour, which runs exe
// --thought; any other release goes on to the pane as before (send-keys
// -M), so programs that take the mouse still get their clicks. tmux falls
// back to the root table in copy mode too; before 3.6 it reads the wrong
// row's link there, so the binding acts only on the screen as it stands.
// Nothing is bound before tmux 3.4 (no mouse_hyperlink), over a binding
// of the person's own, or where exe cannot be written in tmux's words. It
// reports whether a click reaches the popup: gnosh's binding is there and
// tmux's mouse is on. The binding outlives gnosh, for the other gnoshes on
// the server; a link whose thought is gone opens a popup that says so.
func (p tmuxPane) thoughtClicks(exe, border string) bool {
	if !filepath.IsAbs(exe) || strings.ContainsFunc(exe, func(r rune) bool { return r < ' ' || r == 0x7f || r == '\'' }) {
		return false
	}
	out, err := p.run("display-message", "-p", "-t", p.pane, "#{version}\t#{mouse}")
	if err != nil {
		return false
	}
	version, mouse, _ := strings.Cut(strings.TrimSpace(out), "\t")
	major, minor, ok := tmuxRelease(version)
	if !ok || major < 3 || major == 3 && minor < 4 {
		return false
	}
	under := thoughtUnder
	if major == 3 && minor < 6 {
		under = thoughtOnScreen
	}
	if had, _ := p.run("list-keys", "-T", "root", "MouseUp1Pane"); strings.TrimSpace(had) != "" && !strings.Contains(had, clickedOption) {
		return false
	}
	popup := fmt.Sprintf("set-option -g -F %s '#{mouse_hyperlink}' ; display-popup -E -w 80%% -h 80%% -b rounded -S 'fg=%s' -T ' thought ' '%s' %s",
		clickedOption, border, exe, ThoughtFlag)
	if _, err := p.run("bind-key", "-T", "root", "MouseUp1Pane", "if-shell", "-F", under, popup, "send-keys -M"); err != nil {
		return false
	}
	return mouse == "1" || mouse == "on"
}

// tmuxRelease is the release a tmux version names: "3.4", "3.5a", "next-3.6"
// (a build of what comes after 3.5), "master" (taken to be at least 3.6)
// or "openbsd-7.5" (OpenBSD's own, which is 3.4 or later from 7.5 on).
func tmuxRelease(version string) (major, minor int, ok bool) {
	v := strings.TrimSpace(version)
	switch {
	case v == "master":
		return 3, 6, true
	case strings.HasPrefix(v, "openbsd-"):
		y, n, ok := majorMinor(strings.TrimPrefix(v, "openbsd-"))
		if !ok || y < 7 || y == 7 && n < 5 {
			return 0, 0, false
		}
		return 3, 4, true
	}
	return majorMinor(strings.TrimPrefix(v, "next-"))
}

// majorMinor reads "3.5a" as 3 and 5.
func majorMinor(v string) (major, minor int, ok bool) {
	a, b, found := strings.Cut(v, ".")
	if !found {
		return 0, 0, false
	}
	major, err := strconv.Atoi(a)
	if err != nil {
		return 0, 0, false
	}
	i := 0
	for i < len(b) && b[i] >= '0' && b[i] <= '9' {
		i++
	}
	minor, err = strconv.Atoi(b[:i])
	if err != nil {
		return 0, 0, false
	}
	return major, minor, true
}

// tmuxColour writes a colour as tmux's styles name it: "#9d5cff",
// "colour5", or "default".
func tmuxColour(c text.Color) string {
	name := c.String()
	switch {
	case strings.HasPrefix(name, "#"):
		return name
	case strings.HasPrefix(name, "ansi:"):
		return "colour" + strings.TrimPrefix(name, "ansi:")
	case strings.HasPrefix(name, "indexed:"):
		return "colour" + strings.TrimPrefix(name, "indexed:")
	}
	return "default"
}
