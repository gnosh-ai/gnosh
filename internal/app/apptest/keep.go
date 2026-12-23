package apptest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Keep is what a llama.cpp server keeps of the prompts it has read. A model
// whose layers look back only so far can be taken back to an earlier place
// of its prompt only where the server has a save point (a context
// checkpoint), and reads on from there; with none, from the start. A token
// is four bytes here, as in the counts the server gives.
type Keep struct {
	// Window is how many tokens back the model's layers look; 0 for a model
	// that looks back over all of it and needs no save points.
	Window int
	// Stock is how many save points a slot keeps of those the server makes by
	// itself, the newest: at the last user message, at the prompt's end, and
	// 512 tokens before that. (llama.cpp keeps 32 unless told otherwise. With
	// 8 a test's short session goes past them.)
	Stock int
	// Marks is how many it keeps besides, for the messages a request names in
	// cache_marks (spec/gnosh/frames.md section 12.11). A stock server knows
	// nothing of the field: 0.
	Marks int
	// Moves says that a request that asks for it (n_cache_reuse) has what its
	// slot holds past a cut moved to its new place, and with it the save
	// points that lie a window or more past the cut.
	Moves bool
	// Slots, when above zero, is how many slots the server has, and a
	// request is put in one as llama.cpp puts it when none is at work
	// (server_slot_sched::select, build b13494): in the one it names
	// (id_slot); or else in the one whose prompt begins as the request
	// does for more than a tenth of the request, the most alike; or else in
	// an empty one; or else in the one least recently used. With none,
	// every conversation has a slot of its own and the requests that carry
	// no tools share one, so that none is ever taken from another.
	Slots int
	// SystemFirst says the chat template writes the system prompt before
	// the tools, as Muse Glimmer's does, where by default it writes the
	// tools first: requests with other system prompts then begin alike
	// for no more than the first message's opening.
	SystemFirst bool
}

// Read is what a server did with one request.
type Read struct {
	// Lane is the slot: 0 for the first conversation, 1 for every request
	// that carries no tools, and 2 and on for further conversations, as a
	// sub-agent's; with Slots, the one llama.cpp puts it in. Side says the
	// request carries no tools.
	Lane int
	Side bool
	// New says that the slot held nothing of it.
	New bool
	// Held is how many of its messages, from the first, are as the slot held
	// them, and Cut that the prompt before it goes on otherwise there: it is
	// not that prompt, grown.
	Held int
	Cut  bool
	// Moved says that what the slot held past the cut was moved.
	Moved bool
	// From is the first message read anew.
	From int
	// Kept and Size are how many tokens were not read, and how many it has.
	Kept, Size int
}

// keeper is a server that keeps. clock counts the requests it has read.
type keeper struct {
	Keep
	lanes []*lane
	clock int
}

// lane is a slot of the server: the messages it holds as the model reads
// them, its own last reply with them; the save points, each as how many
// bytes come before it, in order; how many tokens the server says it
// holds; and when it was last used, by the keeper's clock.
type lane struct {
	text  []string
	saves []int
	count int
	used  int
}

// newKeeper is a server that keeps as k says, with its slots, when it has
// a number of them.
func newKeeper(k Keep) *keeper {
	kp := &keeper{Keep: k}
	for range k.Slots {
		kp.lanes = append(kp.lanes, &lane{})
	}
	return kp
}

// Reads works out what a server that keeps k does with requests, one after
// the other.
func (k Keep) Reads(reqs []Request) []Read {
	kp := newKeeper(k)
	out := make([]Read, len(reqs))
	for i, r := range reqs {
		out[i] = kp.take(r)
	}
	return out
}

// props is what the server's /props says of it under cache: nothing, when it
// is a stock one.
func (k Keep) props() map[string]any {
	if k.Marks == 0 && !k.Moves {
		return nil
	}
	out := map[string]any{"move": k.Moves, "carry": k.Moves && k.Marks > 0}
	if k.Marks > 0 {
		out["marks"] = k.Marks
	}
	return out
}

// kept is what the server's /slots says.
func (m *Model) kept() []Slot {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Slot
	for _, l := range m.keep.lanes {
		out = append(out, Slot{Prompt: l.count})
	}
	return out
}

// take reads a request, and answers it.
func (k *keeper) take(r Request) Read {
	text := spoken(r, k.SystemFirst)
	at := offsets(text)
	end := at[len(text)]
	l, rd := k.laneOf(r, text)

	for rd.Held < min(len(text), len(l.text)) && text[rd.Held] == l.text[rd.Held] {
		rd.Held++
	}
	same := at[rd.Held] // how many bytes are as the slot holds them
	if rd.Held < min(len(text), len(l.text)) {
		a, b := text[rd.Held], l.text[rd.Held]
		for n := 0; n < min(len(a), len(b)) && a[n] == b[n]; n++ {
			same++
		}
	}
	rd.Cut = rd.Held < len(l.text)-1 // (the last it holds is its own reply)

	// Where it goes on from: where it stands, when it only goes on; past
	// what it moves; or the newest save point before the cut.
	marks := k.marks(r, at)
	var from int
	saves := slices.DeleteFunc(slices.Clone(l.saves), func(p int) bool { return p > same })
	if rd.Held == len(l.text) || k.Window == 0 {
		from = same
	} else if held, moved := k.move(r, rd, l, text); held > 0 {
		rd.Moved, from = true, at[held]
		all := slices.Concat(saves, moved)
		keep := protected(all, marks)
		saves = slices.DeleteFunc(all, func(p int) bool { return p > same && !keep[p] })
	} else if len(saves) > 0 {
		from = saves[len(saves)-1]
	}
	for rd.From < len(text) && at[rd.From+1] <= from {
		rd.From++
	}
	rd.Kept, rd.Size = from/4, end/4

	// What it saves as it reads on, and what it then drops. (The save point
	// at the end stands four tokens sooner on a real server.)
	user := 0
	for i := range text {
		if strings.HasPrefix(text[i], "<user>") {
			user = at[i]
		}
	}
	for _, p := range append([]int{user, end - 512*4, end}, marks...) {
		if p >= from && p > 0 && !slices.Contains(saves, p) {
			saves = append(saves, p)
		}
	}
	slices.Sort(saves)
	keep, own := protected(saves, marks), 0
	l.saves = nil
	for i := len(saves) - 1; i >= 0; i-- {
		if !keep[saves[i]] {
			if own++; own > k.Stock {
				continue
			}
		}
		l.saves = append(l.saves, saves[i])
	}
	slices.Reverse(l.saves)

	l.text = append(text, said(r.Reply.message()))
	l.count = r.In + r.Out
	k.clock++
	l.used = k.clock
	return rd
}

// sideLane is the slot of the requests that carry no tools.
const sideLane = 1

// laneOf is the slot a request is read in: the one whose prompt begins
// alike, with the same tools and system prompt, or a new one. (There is
// always a new one here: none is taken from another conversation.) With
// Slots, it is the one llama.cpp puts it in.
func (k *keeper) laneOf(r Request, text []string) (*lane, Read) {
	if k.Slots > 0 {
		no := k.place(r, text)
		l := k.lanes[no]
		return l, Read{Lane: no, Side: r.JSON["tools"] == nil, New: len(l.text) == 0}
	}
	for len(k.lanes) <= sideLane {
		k.lanes = append(k.lanes, &lane{})
	}
	no := sideLane
	if r.JSON["tools"] != nil {
		no = slices.IndexFunc(k.lanes, func(l *lane) bool {
			return l != k.lanes[sideLane] && (len(l.text) == 0 || l.text[0] == text[0])
		})
	}
	if no < 0 {
		no = len(k.lanes)
		k.lanes = append(k.lanes, &lane{})
	}
	l := k.lanes[no]
	return l, Read{Lane: no, Side: no == sideLane, New: len(l.text) == 0}
}

// place is the slot llama.cpp puts a request in, its slots all at rest, as
// Keep.Slots says. A slot's likeness is the part of the request its prompt
// begins with, by bytes (llama.cpp's, by tokens, is more than 0.1 by
// default: slot_prompt_similarity).
func (k *keeper) place(r Request, text []string) int {
	if v, ok := r.JSON["id_slot"].(float64); ok && v >= 0 {
		return int(v) % len(k.lanes)
	}
	all := strings.Join(text, "")
	best, most := -1, 0.1
	for i, l := range k.lanes {
		if len(l.text) == 0 || all == "" {
			continue
		}
		held, n := strings.Join(l.text, ""), 0
		for n < min(len(held), len(all)) && held[n] == all[n] {
			n++
		}
		if like := float64(n) / float64(len(all)); like > most {
			best, most = i, like
		}
	}
	if best >= 0 {
		return best
	}
	if i := slices.IndexFunc(k.lanes, func(l *lane) bool { return len(l.text) == 0 }); i >= 0 {
		return i
	}
	lru := 0
	for i, l := range k.lanes {
		if l.used < k.lanes[lru].used {
			lru = i
		}
	}
	return lru
}

// marks are the places a request names in cache_marks, as far as the server
// takes them: the lowest and the highest, when they are too many.
func (k *keeper) marks(r Request, at []int) []int {
	var out []int
	list, _ := r.JSON["cache_marks"].([]any)
	for _, v := range list {
		if i, _ := v.(float64); i > 0 && int(i) < len(at)-1 {
			out = append(out, at[int(i)])
		}
	}
	slices.Sort(out)
	if n := len(out); n > k.Marks {
		out = append(out[:min(1, k.Marks)], out[n-max(k.Marks-1, 0):]...)
	}
	return out
}

// protected are the save points kept for marks: for each, the newest at it
// or before it.
func protected(saves, marks []int) map[int]bool {
	keep := map[int]bool{}
	for _, m := range marks {
		best := -1
		for _, p := range saves {
			if p <= m && p > best {
				best = p
			}
		}
		keep[best] = true
	}
	return keep
}

// move moves what the slot holds past a cut, when the request asks for it:
// the longest run of messages that goes on with the request, then the next.
// It returns how many of the request's messages the slot holds then, and
// where the save points stand that came along whole; or 0 when nothing can
// be moved, because what is kept does not reach the slot's end or is
// shorter than the window the next token looks at.
func (k *keeper) move(r Request, rd Read, l *lane, text []string) (held int, saves []int) {
	slot, named := r.JSON["id_slot"].(float64)
	if !k.Moves || r.JSON["n_cache_reuse"] == nil || !named || int(slot) != rd.Lane {
		return 0, nil
	}
	at, old := offsets(text), offsets(l.text)
	held = rd.Held
	from, size := rd.Held, 0
	for from < len(l.text) && held < len(text) {
		best, n := 0, 0
		for i := from; i < len(l.text); i++ {
			m := 0
			for i+m < len(l.text) && held+m < len(text) && l.text[i+m] == text[held+m] {
				m++
			}
			if m > 0 && old[i+m]-old[i] >= old[best+n]-old[best] {
				best, n = i, m
			}
		}
		if n == 0 {
			break
		}
		for _, p := range l.saves {
			if p-k.Window*4 >= old[best] && p <= old[best+n] {
				saves = append(saves, p-old[best]+at[held])
			}
		}
		size = old[best+n] - old[best]
		from, held = best+n, held+n
	}
	if from < len(l.text) || size < k.Window*4 {
		return 0, nil
	}
	return held, saves
}

// offsets is how many bytes come before each text, and in all.
func offsets(text []string) []int {
	at := make([]int, len(text)+1)
	for i, s := range text {
		at[i+1] = at[i] + len(s)
	}
	return at
}

// spoken is each message of a request as the model reads it, with the tools
// before the first, or with systemFirst after it.
func spoken(r Request, systemFirst bool) []string {
	var out []string
	for _, m := range r.Messages() {
		out = append(out, said(m))
	}
	tools, ok := r.JSON["prompt_tools"]
	if !ok {
		tools = r.JSON["tools"]
	}
	if raw, _ := json.Marshal(tools); tools != nil && len(out) > 0 {
		if systemFirst {
			out[0] += "<tools>" + string(raw)
		} else {
			out[0] = "<tools>" + string(raw) + out[0]
		}
	}
	return out
}

// said is a message as a chat template writes it: who speaks, the thought,
// the words, the pictures and the calls. The ids of calls are no part of it.
func said(m map[string]any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<%v>", m["role"])
	if s, _ := m["reasoning_content"].(string); s != "" {
		b.WriteString("<thinks>" + s)
	}
	b.WriteString(Text(m))
	parts, _ := m["content"].([]any)
	for _, p := range parts {
		if pm, _ := p.(map[string]any); pm["image_url"] != nil {
			raw, _ := json.Marshal(pm["image_url"])
			b.Write(raw)
		}
	}
	calls, _ := m["tool_calls"].([]any)
	for _, c := range calls {
		cm, _ := c.(map[string]any)
		fn, _ := cm["function"].(map[string]any)
		args, _ := fn["arguments"].(string)
		var small bytes.Buffer
		if json.Compact(&small, []byte(args)) == nil {
			args = small.String()
		}
		fmt.Fprintf(&b, "<calls %v>%s", fn["name"], args)
	}
	return b.String()
}

// message is the reply as a request holds it later.
func (rep Reply) message() map[string]any {
	m := map[string]any{"role": "assistant", "content": rep.Text, "reasoning_content": rep.Thinking}
	var calls []any
	for _, c := range rep.Calls {
		calls = append(calls, map[string]any{"function": map[string]any{"name": c.Name, "arguments": c.Args}})
	}
	m["tool_calls"] = calls
	return m
}

// Cut is a request that is not the one before it in its slot, grown.
type Cut struct {
	// Why is what cut that one back: "pop", "exchange", "slide", "summary" or
	// "other".
	Why string
	// Below is how many messages before the first that changed the cut point
	// stands, where spec/gnosh/frames.md section 12.11 names an exception.
	Below int
	// Dead names the last of them: a slide moved the cut point too near its
	// own cut for the save point there to come along, and a server that moves
	// reads from where that slide began.
	Dead bool
}

// CheckCuts holds the requests of a session, so far, against servers that
// keep save points at the cut points gnosh names: a request is the one before
// it in its slot, grown, but for cuts, in that order, and it is read anew
// from the first message that changed on, or from the cut point below it
// where a cut says so.
//
// With GNOSH_CUTPOINT_BODIES set to a folder it also writes the requests
// there, for a real server to be sent: session-0001.json and so on, byte for
// byte, and beside each session-0001.expect.json, which says what a server
// that keeps and moves does with it.
func (m *Model) CheckCuts(t testing.TB, session string, cuts ...Cut) {
	t.Helper()
	reqs := m.Requests()
	patched := Keep{Window: 2048, Stock: 8, Marks: 16, Moves: true}
	for _, k := range []Keep{
		patched,
		{Window: 2048, Stock: 8, Marks: 16},
		// (With only the newest request's own save points, the cut points
		// have to do.)
		{Window: 2048, Stock: 3, Marks: 16, Moves: true},
		{Window: 2048, Stock: 3, Marks: 16},
	} {
		left, read := cuts, 0
		slid := map[int]int{} // by slot: where the last slide began
		for i, rd := range k.Reads(reqs) {
			if rd.Side {
				continue
			}
			read += rd.Size - rd.Kept
			want, exact := rd.Held, false
			if rd.Cut {
				if len(left) == 0 {
					t.Errorf("%s: request %d departs from the one before it at message %d, and no cut was to come", session, i, rd.Held)
					continue
				}
				c := left[0]
				left = left[1:]
				if want, exact = rd.Held-c.Below, c.Below > 0 && k.Stock == 3; c.Dead && k.Moves {
					want, exact = slid[rd.Lane], true
				}
				if c.Why == "slide" {
					slid[rd.Lane] = rd.Held
				}
			}
			if rd.From < want || exact && !rd.Moved && rd.From > want {
				t.Errorf("%s: request %d departs from the one before it at message %d and is read anew from message %d, want %d (%+v)", session, i, rd.Held, rd.From, want, k)
			}
			if asks := reqs[i].JSON["n_cache_reuse"] != nil; rd.Moved != (asks && k.Moves) {
				t.Errorf("%s: request %d asks for a move: %v; made: %v (%+v)", session, i, asks, rd.Moved, k)
			}
		}
		if len(left) > 0 {
			t.Errorf("%s: %d of the cuts did not come, the first of them a %s", session, len(left), left[0].Why)
		}
		if k == patched {
			stock := 0
			for _, rd := range (Keep{Window: k.Window, Stock: k.Stock, Moves: k.Moves}).Reads(reqs) {
				if !rd.Side {
					stock += rd.Size - rd.Kept
				}
			}
			t.Logf("%s: %d requests, %d tokens read, and %d by a server that knows no cut points", session, len(reqs), read, stock)
		}
	}
	if dir := os.Getenv("GNOSH_CUTPOINT_BODIES"); dir != "" {
		if err := writeBodies(dir, session, reqs, patched.Reads(reqs), cuts); err != nil {
			t.Errorf("%s: the requests could not be written: %v", session, err)
		}
	}
}

// writeBodies writes the requests of a session for a real server, and what
// is to be expected of it.
func writeBodies(dir, session string, reqs []Request, reads []Read, cuts []Cut) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for i, r := range reqs {
		rd := reads[i]
		why := "turn"
		switch {
		case rd.Side:
			why = "side"
		case rd.New:
			why = "other"
		case rd.Cut && len(cuts) > 0:
			why, cuts = cuts[0].Why, cuts[1:]
		}
		marks := r.JSON["cache_marks"]
		if marks == nil {
			marks = []any{}
		}
		expect, err := json.Marshal(map[string]any{"marks": marks, "resume_message": rd.From, "why": why, "lane": rd.Lane})
		if err != nil {
			return err
		}
		name := filepath.Join(dir, fmt.Sprintf("%s-%04d", session, i+1))
		if err := os.WriteFile(name+".json", r.Body, 0o644); err != nil {
			return err
		}
		if err := os.WriteFile(name+".expect.json", append(expect, '\n'), 0o644); err != nil {
			return err
		}
	}
	return nil
}
