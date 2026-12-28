package memjoin

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	"github.com/gnosh-ai/gnosh/internal/tools/shelltool"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// Past chats (spec/DECISIONS.md item 515). mem keeps what the person asked for
// and what came of it. What was said, an answer or a command as it was, is in
// the session files alone. So mem.Find looks through those too, for its words
// as they are: the chats of every project of the person's on this machine,
// but this one, and where mem's search may look elsewhere at all (reach.go).
// It brings nothing up by itself, and nothing is kept for it: a chat that is
// deleted is found no more, and what tells of something erased from mem is
// passed over (erase.go).

const (
	// A find shows chatsFound exchanges, chatsEach of one chat: what the
	// person asked, about askedShown bytes of it, and up to two of the things
	// said or run about it, about saidShown bytes of each. A call that has
	// shown chatsMost bytes looks for no more.
	chatsFound = 4
	chatsEach  = 2
	chatsMost  = 12_000
	askedShown = 160
	saidShown  = 400
)

// chatsWait is how long a call looks through past chats, the newest first, and
// chatWait how long one that may hold the words is read. (Variables only so
// tests can change them.)
var (
	chatsWait = 2 * time.Second
	chatWait  = time.Second
)

// exchange is a prompt and what the model said and ran about it, up to the next
// one: the person's; one that a scheduled task, a /loop or an agent's start
// sent; or, with nothing asked, what a command of theirs had the model told.
type exchange struct {
	at     time.Time
	asked  string
	typed  bool
	said   []passage
	erased bool
}

// passage is a text of the model's, or a command it gave, in the call with the
// id call: ran is what the list calls it then.
type passage struct {
	text, ran, call string
}

// theirChats is the store of the person's sessions. (Session.Sessions is another
// for a sub-agent, and for a run of which nothing is kept.)
func (j *join) theirChats() *transcript.Store { return &transcript.Store{Dir: j.s.Dirs.State} }

// chats returns what past chats hold of each of finds, the words mem.Find was
// given, as the call's result shows it, and whether that shows any of them.
func (j *join) chats(ctx context.Context, _ string, finds []string) (text string, shows bool) {
	if !j.chatsSearched(ctx) {
		return "", false
	}
	store := j.theirChats()
	erased, err := store.PassedOver()
	if err != nil {
		return fmt.Sprintf("(Past chats were not looked through: %v.)\n", err), false
	}
	// What this conversation holds already is no news to it: a branch's
	// begins as another chat does.
	own := map[string]bool{}
	for _, e := range j.ts.Entries() {
		own[e.UUID] = true
	}
	ctx, cancel := context.WithTimeout(ctx, chatsWait)
	defer cancel()
	apart := map[string]bool{}
	keptApart := func(dir string) bool {
		if _, looked := apart[dir]; !looked {
			apart[dir] = j.vms.MemApart(ctx, dir)
		}
		return apart[dir]
	}
	var out strings.Builder
	var back time.Time
	var not, short []string
	had, long := map[string]bool{}, map[string]bool{}
	for _, find := range finds {
		words := findWords(find)
		if len(words) == 0 {
			short = append(short, strconv.Quote(find))
			continue
		}
		if out.Len() > chatsMost {
			not = append(not, strconv.Quote(find))
			continue
		}
		rows := 0
		left := store.Holding(ctx, words, func(path string) bool {
			id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
			if id == j.id {
				return true
			}
			one, cancel := context.WithTimeout(ctx, chatWait)
			defer cancel()
			entries, err := store.ReadSaid(one, path)
			if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				long[id] = true
			}
			if err != nil || slices.ContainsFunc(chatFolders(entries), keptApart) {
				return true
			}
			// (What a branch inherited was said in the chat it is from.)
			for i := range entries {
				if e := &entries[i]; copiedIn(e) || e.Type == transcript.TypeAssistant && (e.SessionID != id || own[e.UUID]) {
					e.Message = core.Message{}
				}
			}
			shown := exchangesWith(entries, words, min(chatsEach, chatsFound-rows), had, erased)
			if len(shown) == 0 || !j.s.TakesFrom(entries) {
				return true
			}
			for _, x := range shown {
				out.WriteString(x.row(j.chatName(id, entries, erased), words))
				for _, p := range x.said {
					had[p.text] = true
				}
			}
			rows += len(shown)
			return rows < chatsFound
		})
		if !left.IsZero() && (back.IsZero() || left.After(back)) {
			back = left
		}
	}
	if out.Len() > 0 {
		text = gnovm.FarHead + ", in past chats, word for word: it may be old, or hold only where it was said.\n" + out.String()
	}
	if len(not) > 0 {
		text += fmt.Sprintf("(Past chats were not looked through for %s: look for fewer things at once.)\n", strings.Join(not, ", "))
	}
	if len(short) > 0 {
		text += fmt.Sprintf("(Past chats were not looked through for %s: that takes a longer word.)\n", strings.Join(short, ", "))
	}
	if len(long) > 0 {
		text += fmt.Sprintf("(%d past chat(s) that may hold it are too long to be read in %v.)\n", len(long), chatWait)
	}
	if !back.IsZero() {
		text += fmt.Sprintf("(Past chats were looked through back to %s, and no further in %v.)\n", back.Local().Format(time.DateOnly), chatsWait)
	}
	return text, out.Len() > 0
}

// chatsSearched reports whether mem.Find looks through past chats for the
// session: its own agent's, where the search may look outside the project's
// mem.
func (j *join) chatsSearched(ctx context.Context) bool {
	return j.main && j.run && j.wide() && !j.vms.MemApart(ctx, j.project)
}

// hasChats reports whether there is a chat besides this one.
func (j *join) hasChats() bool {
	for _, dir := range j.theirChats().ProjectDirs() {
		files, _ := os.ReadDir(dir)
		if slices.ContainsFunc(files, func(d os.DirEntry) bool {
			id, ok := strings.CutSuffix(d.Name(), ".jsonl")
			return ok && id != j.id
		}) {
			return true
		}
	}
	return false
}

// withChats is mem's block, for a session that is given one or, empty, none,
// with a line that says mem.Find looks through past chats, when it does.
func (j *join) withChats(ctx context.Context, block string) string {
	if !j.chatsSearched(ctx) || !j.hasChats() {
		return block
	}
	return strings.TrimSuffix(cmp.Or(block, "<mem>\n</mem>"), "</mem>") +
		"`mem.Find(\"words\")` also finds what was said or run in past chats, by its exact words.\n</mem>"
}

// findWords is the words a chat must hold to be found, in small letters: not
// those of a letter or two, which are in every chat. (Two signs of a script that
// has no small letters, as Chinese, are a word.)
func findWords(find string) []string {
	words := strings.Fields(strings.ToLower(find))
	return slices.DeleteFunc(words, func(w string) bool {
		return len(w) < 3 || utf8.RuneCountInString(w) < 3 && strings.ContainsFunc(w, unicode.IsLower)
	})
}

// holdsAll reports whether text holds every one of words, in any case.
func holdsAll(text string, words []string) bool {
	text = strings.ToLower(text)
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
}

// copiedIn reports whether an entry is a prompt or a reply that came in with a
// file from outside gnosh's folder, which was not said to this gnosh: it has no
// fields of the loop's (transcript.Store.Import).
func copiedIn(e *transcript.Entry) bool {
	said := e.Type == transcript.TypeAssistant || e.Type == transcript.TypeUser && e.Source == transcript.SourcePrompt
	return said && e.Extra[loopKey] == nil
}

// chatFolders is the folders a chat was in: of a work tree that gnosh made, and
// removes, its repository's.
func chatFolders(entries []transcript.Entry) []string {
	out := transcript.FoldersIn(entries)
	for i := range out {
		out[i], _, _ = strings.Cut(out[i], filepath.FromSlash("/.gnosh/worktrees/"))
	}
	return out
}

// exchangesWith is the newest exchanges of a chat that hold all of words, at
// most n, each with what holds them alone in said: the last two of the things
// said and run in it that do, or the answer it ended with, where the question
// and that one do together. No text is in it twice, or is one of had, and an
// exchange with an entry of erased is passed over.
func exchangesWith(entries []transcript.Entry, words []string, n int, had, erased map[string]bool) []exchange {
	all := exchanges(transcript.Conversation(entries), erased)
	had = maps.Clone(had)
	var out []exchange
	for i := len(all) - 1; i >= 0 && len(out) < n; i-- {
		x := all[i]
		if x.erased {
			continue
		}
		var said, answer []passage
		for _, p := range slices.Backward(x.said) {
			if answer == nil && p.ran == "" {
				answer = []passage{p}
			}
			if len(said) < 2 && !had[p.text] && holdsAll(p.text, words) {
				said, had[p.text] = append(said, p), true
			}
		}
		slices.Reverse(said)
		if len(said) == 0 && answer != nil && !had[answer[0].text] && holdsAll(x.asked+"\n"+answer[0].text, words) {
			said, had[answer[0].text] = answer, true
		}
		if len(said) > 0 {
			x.said = said
			out = append(out, x)
		}
	}
	return out
}

// exchanges is a conversation as its exchanges, in order.
func exchanges(entries []transcript.Entry, erased map[string]bool) []exchange {
	var out []exchange
	for i := range entries {
		e := &entries[i]
		var loop struct {
			Kind        agent.EntryKind `json:"kind"`
			Own         bool            `json:"own"`
			Source      string          `json:"src"`
			Denied      bool            `json:"denied"`
			Interrupted bool            `json:"interrupted"`
		}
		if e.Type == transcript.TypeUser && len(e.Message.Blocks) > 0 {
			_ = json.Unmarshal(e.Extra[loopKey], &loop)
		}
		own := agent.Entry{Kind: loop.Kind, Hidden: true, Source: loop.Source}
		switch {
		case e.Type == transcript.TypeUser && e.Source == transcript.SourcePrompt:
			out = append(out, exchange{at: e.Timestamp, asked: strings.TrimSpace(e.Message.Text()), typed: agent.Prompt{Source: loop.Source}.Typed()})
		case own.Kind == agent.EntryPrompt && !own.Nudge() && !app.OwnWork(agent.Prompt{Hidden: true, Own: loop.Own, Source: loop.Source}):
			out = append(out, exchange{at: e.Timestamp})
		case len(out) == 0, e.Type == transcript.TypeTitle:
			// (A title is the chat's, and no part of what is said around it.)
			continue
		}
		x := &out[len(out)-1]
		x.erased = x.erased || erased[e.UUID]
		if e.Type == transcript.TypeAssistant {
			x.said = append(x.said, passagesOf(e)...)
		}
		became := ""
		switch {
		case loop.Denied:
			became = ", which was refused"
		case loop.Interrupted:
			became = ", which was stopped or never ran"
		default:
			continue
		}
		for _, b := range e.Message.Blocks {
			if i := slices.IndexFunc(x.said, func(p passage) bool { return p.ran != "" && p.call == b.ToolUseID }); i >= 0 {
				x.said[i].ran += became
			}
		}
	}
	return out
}

// passagesOf is what a search of past chats may show of an entry: a prompt, a
// title, or a reply and the commands it gave.
func passagesOf(e *transcript.Entry) []passage {
	var out []passage
	text := ""
	switch {
	case e.Type == transcript.TypeTitle:
		text = e.Title
	case e.Type == transcript.TypeAssistant, e.Type == transcript.TypeUser && e.Source == transcript.SourcePrompt:
		text = strings.TrimSpace(e.Message.Text())
	}
	if text != "" {
		out = append(out, passage{text: text})
	}
	for _, use := range e.Message.ToolUses() {
		var in struct {
			Command string `json:"command"`
			Host    string `json:"host"`
		}
		_ = json.Unmarshal(use.Input, &in)
		p := passage{text: strings.TrimSpace(in.Command), ran: "your command", call: use.ID}
		if use.Name == "Terminal" { // (internal/app/drivetool.go)
			p.ran += " on the user's own computer"
		} else if host := clipText(firstLine(in.Host), 60); host != "" && host != shelltool.LocalName {
			p.ran += " on " + host
		}
		if p.text != "" {
			out = append(out, p)
		}
	}
	return out
}

// chatName is how a chat is named to the model: its title, the start of its
// id, which gnosh --resume takes, and its folder where it is another project's.
// One in which something tells of what was erased has no title, which may be the
// start of just that, and neither has one that began with a file from outside.
func (j *join) chatName(id string, entries []transcript.Entry, erased map[string]bool) string {
	name, byPerson, tells := "", false, false
	for i := range entries {
		e := &entries[i]
		tells = tells || erased[e.UUID] || copiedIn(e)
		if e.Type != transcript.TypeTitle || e.Title == "" || byPerson && e.Source != transcript.SourceUser {
			continue
		}
		name, byPerson = e.Title, e.Source == transcript.SourceUser
	}
	id = "chat " + app.RunShort(id)
	folders := chatFolders(entries)
	if at := folders[len(folders)-1]; j.vms.MemStatusPath(at) != j.vms.MemStatusPath(j.project) {
		id += ", in " + at
	}
	if name == "" || tells || gnovm.HoldsSecret(name) {
		return id
	}
	return fmt.Sprintf("%q (%s)", clipText(firstLine(name), 80), id)
}

// row is an exchange in the list of what was found, with the chat it is from.
func (x exchange) row(chat string, words []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "- %s, %s\n", x.at.Local().Format(time.DateOnly), chat)
	if x.asked != "" {
		who := "gnosh"
		if x.typed {
			who = "the user"
		}
		b.WriteString("  " + who + ": " + around(x.asked, words, askedShown) + "\n")
	}
	for _, p := range x.said {
		b.WriteString("  " + cmp.Or(p.ran, "you") + ": " + around(p.text, words, saidShown) + "\n")
	}
	return b.String()
}

// around is the part of text that holds the most of words, about size bytes
// of it with whole words at its ends, its further lines set in under a row's.
// One that seems to hold a secret, as mem would refuse it, is not shown.
func around(text string, words []string, size int) string {
	from, to := 0, len(text)
	if len(text) > size {
		from, to = partWith(text, words, size)
	}
	// (A little more is looked at: a password's name may stand before it.)
	if gnovm.HoldsSecret(text[max(0, from-200):min(len(text), to+200)]) {
		return "(left out: it seems to hold a secret; the chat itself has it)"
	}
	part := strings.ReplaceAll(strings.TrimSpace(text[from:to]), "\n", "\n    ")
	if from > 0 {
		part = "…" + part
	}
	if to < len(text) {
		part += "…"
	}
	return part
}

// partWith is where the part of text that around shows begins and ends.
func partWith(text string, words []string, size int) (from, to int) {
	// (Small letters that leave every byte where it was.)
	small := strings.Map(func(r rune) rune {
		if s := unicode.ToLower(r); utf8.RuneLen(s) == utf8.RuneLen(r) {
			return s
		}
		return r
	}, text)
	best := 0
	for _, first := range words {
		for at, n := 0, 0; n < 200; n++ {
			i := strings.Index(small[at:], first)
			if i < 0 {
				break
			}
			at += i
			start := max(0, at-size/4)
			part := small[start:min(len(small), start+size)]
			held := 0
			for _, w := range words {
				if strings.Contains(part, w) {
					held++
				}
			}
			if held > best {
				best, from = held, start
			}
			at += len(first)
		}
	}
	to = min(len(text), from+size)
	from = max(0, to-size)
	// A word at an end is taken in whole, or, a very long one, cut at a
	// character.
	const long, space = 40, " \n\t"
	if i := strings.LastIndexAny(text[max(0, from-long):from], space); i >= 0 {
		from = max(0, from-long) + i + 1
	}
	if i := strings.IndexAny(text[to:min(len(text), to+long)], space); i >= 0 {
		to += i
	}
	for from > 0 && !utf8.RuneStart(text[from]) {
		from--
	}
	for to < len(text) && !utf8.RuneStart(text[to]) {
		to++
	}
	return from, to
}
