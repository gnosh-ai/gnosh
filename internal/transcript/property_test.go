package transcript

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// maker writes a random transcript the way a session might: prompts,
// rounds of tool calls, frames entered and left, rewinds, summaries,
// slides, a branch now and then, and the odd thing gone wrong.
type maker struct {
	r *rand.Rand
	// asked chooses the asked frames, and last the slides that are last
	// resorts, apart from r, so that the transcripts r makes stay what they
	// were before there were any.
	asked    *rand.Rand
	last     *rand.Rand
	entries  []Entry
	stack    []string // the frames the session stands in
	old      []string // tool calls of earlier rounds
	n, calls int
	words    int
	session  string
	sessions int
	plain    bool   // its server moves what a slide keeps, so its slides are plain
	ends     bool   // the end of a turn is written down (endsSeed)
	turn     int    // the turn that is running, counted
	first    string // the first entry of that turn
	fit      bool   // the turn can be an exchange: nothing in it rules that out
	open     string // the entry at which an exchange that is open begins
}

func (m *maker) add(e Entry) string {
	m.n++
	e.UUID = fmt.Sprintf("e%d", m.n)
	e.SessionID = m.session
	e.V = Version
	if e.Type == TypeUser || e.Type == TypeAssistant {
		// Each names the turn it is of, as the program has it.
		e.Extra = map[string]json.RawMessage{"turn": json.RawMessage(strconv.Itoa(m.turn))}
		if m.first == "" {
			m.first = e.UUID
		}
	}
	m.entries = append(m.entries, e)
	return e.UUID
}

// begin ends the turn and begins another with a prompt, as the program
// does. The exchange that is open, or that the turn may have been, is cut
// before the prompt is stored, or the new turn goes on with it, or it is
// let go.
func (m *maker) begin() {
	if m.ends && m.turn > 0 && m.r.IntN(8) != 0 { // (a program that was killed wrote none)
		m.add(Entry{Type: TypeTurn})
	}
	from := m.open
	switch {
	case !m.fit:
		from = ""
	case from == "":
		from = m.first
	}
	p := m.r.IntN(4)
	if p < 2 && from != "" {
		e := AsideEntry(from, "a question")
		if p == 1 {
			e = AnsweredEntry(from, "a question")
		}
		if m.r.IntN(2) == 0 {
			e.Result = m.text()
		}
		m.add(e)
	}
	if p != 2 {
		from = ""
	}
	m.leave(from)
	m.turn, m.first, m.fit = m.turn+1, "", true
	m.add(PromptEntry(m.text()))
}

// leave notes that an exchange is open, begun at the entry from, or that
// none is, as the program keeps it in the session's file.
func (m *maker) leave(from string) {
	if from != m.open {
		m.open = from
		m.add(MetaEntry("open", from))
	}
}

// text is some words, no two alike.
func (m *maker) text() string {
	words := []string{"read", "the", "file", "then", "fix", "it", "please", "port", "8080", "tests"}
	n := 1 + m.r.IntN(30)
	out := make([]string, n)
	for i := range out {
		out[i] = words[m.r.IntN(len(words))]
	}
	m.words++
	return fmt.Sprintf("%d %s", m.words, strings.Join(out, " "))
}

// sync reads the stack back from the entries, after something that may
// have changed it.
func (m *maker) sync() {
	m.stack = m.stack[:0]
	for _, f := range Stack(m.entries, "") {
		m.stack = append(m.stack, f.ID)
	}
}

func (m *maker) earlier() string {
	if len(m.entries) == 0 || m.r.IntN(6) == 0 {
		return "nowhere"
	}
	return m.entries[m.r.IntN(len(m.entries))].UUID
}

func (m *maker) round() {
	tools := []string{"Read", "Edit", "Bash", "Grep", "gnovm_run"}
	var msg core.Message
	if m.r.IntN(4) == 0 {
		msg.Blocks = append(msg.Blocks, core.Text(m.text()))
	}
	var ids []string
	for range 1 + m.r.IntN(3) {
		m.calls++
		id := fmt.Sprintf("t%d", m.calls)
		ids = append(ids, id)
		tool := tools[m.r.IntN(len(tools))]
		var input json.RawMessage
		if tool == "Read" || tool == "Edit" {
			input = json.RawMessage(fmt.Sprintf(`{"file_path":"/work/app/f%d.go"}`, m.r.IntN(5)))
		}
		msg.Blocks = append(msg.Blocks, core.ToolUse(id, tool, input))
	}
	stop := core.StopToolUse
	switch m.r.IntN(30) {
	case 0:
		stop = core.StopCancelled
	case 1:
		stop = core.StopError
	}
	m.add(AssistantEntry(msg, stop))

	answered := ids
	switch m.r.IntN(20) {
	case 0:
		m.old = append(m.old, ids...)
		return // gnosh died before any result came back
	case 1:
		answered = ids[:m.r.IntN(len(ids))]
	}
	result := func(id string) core.Block {
		res := core.TextResult(id + strings.Repeat("x", m.r.IntN(300)))
		res.IsError = m.r.IntN(8) == 0
		return core.ToolResultBlock(id, res)
	}
	switch {
	case len(answered) == 0:
	case m.r.IntN(2) == 0:
		// One entry for each result, as a loop that stores a result when
		// its call ends writes them, with a note of the harness between
		// them now and then.
		for _, id := range answered {
			m.add(UserEntry(core.Message{Blocks: []core.Block{result(id)}}, SourceToolResults))
			if m.r.IntN(12) == 0 {
				m.add(UserEntry(core.UserText(m.text()), SourceHook))
			}
		}
	default:
		var res core.Message
		for _, id := range answered {
			res.Blocks = append(res.Blocks, result(id))
		}
		src := SourceToolResults
		if m.r.IntN(10) == 0 {
			// Results and words in one message: hidden words, or a prompt
			// the person typed.
			res.Blocks = append(res.Blocks, core.Text(m.text()))
			if m.r.IntN(2) == 0 {
				src = SourcePrompt
			}
		}
		m.add(UserEntry(res, src))
	}

	// The frame entries the round's calls made: a pop, a push, or the
	// trampoline's pop and push by one call. Now and then an entry names
	// no call, and a pop one of an earlier round.
	pick := func(stale bool) string {
		switch m.r.IntN(25) {
		case 0:
			return ""
		case 1:
			if stale && len(m.old) > 0 {
				return m.old[m.r.IntN(len(m.old))]
			}
		}
		return ids[m.r.IntN(len(ids))]
	}
	popped := false
	if len(m.stack) > 0 && m.r.IntN(4) == 0 {
		id := m.stack[len(m.stack)-1]
		switch m.r.IntN(10) {
		case 0:
			id = "nobody"
		case 1:
			id = m.stack[m.r.IntN(len(m.stack))]
		}
		call := pick(true)
		m.add(PopEntry(id, "", "result of "+id, call))
		m.fit = false
		popped = true
		if m.r.IntN(2) == 0 {
			if !slices.Contains(ids, call) {
				call = ids[0]
			}
			m.add(PushEntry(fmt.Sprintf("f%d", m.r.IntN(6)), "a label", call))
		}
	}
	if !popped && m.r.IntN(5) == 0 {
		call := pick(false)
		push := PushEntry(fmt.Sprintf("f%d", m.r.IntN(6)), "a label", call)
		if m.asked.IntN(3) == 0 {
			// An asked frame: entered for the person's last message, or
			// naming some other entry, or one that is not there.
			push.Anchor = fmt.Sprintf("e%d", 1+m.asked.IntN(m.n+2))
			for i := len(m.entries) - 1; i >= 0 && m.asked.IntN(2) == 0; i-- {
				if e := &m.entries[i]; e.Type == TypeUser && e.Source == SourcePrompt {
					push.Anchor = e.UUID
					break
				}
			}
		}
		m.add(push)
		m.fit = false
		if m.r.IntN(6) == 0 {
			// Entered on the way: two frames by one call.
			m.add(PushEntry(fmt.Sprintf("f%d", m.r.IntN(6)), "a label", call))
		}
	}
	m.old = append(m.old, ids...)
	if m.entries[len(m.entries)-1].Type == TypeFrame {
		m.sync()
	}
}

func (m *maker) step() {
	switch p := m.r.IntN(100); {
	case p < 16:
		if m.r.IntN(3) == 0 {
			m.add(PromptEntry(m.text())) // typed into the turn that runs
		} else {
			m.begin()
		}
	case p < 60:
		m.round()
	case p < 66:
		stop := core.StopEndTurn
		switch m.r.IntN(12) {
		case 0:
			stop = core.StopError
		case 1:
			stop = core.StopCancelled
		}
		m.add(AssistantEntry(core.AssistantText(m.text()), stop))
	case p < 68:
		// A reply that holds nothing: the model said nothing, or it was
		// stopped or failed before anything arrived.
		stop := []core.StopReason{core.StopEndTurn, core.StopCancelled, core.StopError}[m.r.IntN(3)]
		m.add(AssistantEntry(core.Message{}, stop))
	case p < 73:
		src := SourceHook
		if m.r.IntN(2) == 0 {
			src = SourceNotice
		}
		m.add(UserEntry(core.UserText(m.text()), src))
	case p < 77:
		m.add(RewindEntry(m.earlier()))
		m.sync()
		m.fit, m.open = false, ""
		m.add(MetaEntry("open", ""))
		m.begin()
	case p < 79:
		covers := ""
		if m.r.IntN(3) == 0 {
			covers = m.earlier()
		}
		m.add(SummaryEntry(m.text(), covers))
		m.fit = false
		m.leave("")
		if m.r.IntN(2) == 0 {
			m.add(UserEntry(core.UserText(m.text()), SourceNotice))
		}
	case p < 82:
		switch m.r.IntN(4) {
		case 0:
			m.add(TitleEntry(m.text(), SourceAuto))
		case 1:
			m.add(MetaEntry("model", "qwen"))
		case 2:
			m.add(UsageEntry(core.Usage{InputTokens: 1000 + 37*m.n, OutputTokens: m.r.IntN(400)}, "qwen", 0))
		default:
			m.add(Entry{Type: "mystery"})
		}
	case p < 86:
		// The view is over a budget, and its slides are recorded.
		opts := ViewOptions{Budget: 50 + m.r.IntN(600), PlainSlides: m.plain}
		if m.r.IntN(2) == 0 {
			// In the middle of a turn: its prompt is kept.
			opts.Prompt = joined(m.entries, m.plain).Prompt
			opts.LastResort = m.last.IntN(3) == 0
		}
		_, info := View(m.entries, opts)
		for _, s := range info.NewSlides {
			m.add(s)
		}
	case p < 87 && len(m.entries) > 0:
		// A branch: the entries so far, then a new session.
		from, at := m.session, m.entries[len(m.entries)-1].UUID
		m.sessions++
		m.session = fmt.Sprintf("s%d", m.sessions)
		m.add(Entry{Type: TypeBranch, FromSession: from, FromUUID: at})
		m.sync()
		m.fit = false
		m.leave("")
	default:
		m.round()
	}
}

// randomTranscript makes a transcript from a seed, sometimes cut short or
// with entries missing, as after a crash or a corrupt line.
func randomTranscript(seed uint64) ([]Entry, *rand.Rand) {
	r := rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15))
	m := &maker{r: r, asked: rand.New(rand.NewPCG(seed, 486)), last: rand.New(rand.NewPCG(seed, 497)), session: "s0", plain: plainSeed(seed), ends: seed&endsSeed != 0}
	m.begin()
	for range 5 + r.IntN(120) {
		m.step()
	}
	entries := m.entries
	if r.IntN(3) == 0 {
		entries = entries[:r.IntN(len(entries)+1)]
	}
	if r.IntN(3) == 0 {
		kept := make([]Entry, 0, len(entries))
		for _, e := range entries {
			if r.IntN(30) != 0 {
				kept = append(kept, e)
			}
		}
		entries = kept
	}
	return entries, r
}

// plainSeed says whether the session of a seed has plain slides.
func plainSeed(seed uint64) bool { return seed%2 == 1 }

// endsSeed in a seed makes a session that writes down where its turns end, as
// the program does. (The seeds without it make the sessions they made before
// there was such a record.)
const endsSeed = 1 << 32

// count lists n seeds from 0 up, and after them half as many with endsSeed.
func count(n uint64) []uint64 {
	var out []uint64
	for i := range n {
		out = append(out, i)
	}
	for i := range n / 2 {
		out = append(out, endsSeed|i)
	}
	return out
}

// joined is what the program gives View for a session that holds entries
// (sessionLog, internal/app): the prompt a slide would keep, and the
// entries at which it may yet cut, which are the first of the newest turn
// and of an exchange that is open.
func joined(entries []Entry, plain bool) ViewOptions {
	var prompt, turn, first, open string
	for _, e := range Conversation(entries) {
		switch {
		case e.Type == TypeMeta && e.Key == "open":
			open = e.Value
		case e.Type == TypeUser || e.Type == TypeAssistant:
			if n := string(e.Extra["turn"]); n != turn {
				turn, first = n, e.UUID
			}
			if e.Type == TypeUser && e.Source == SourcePrompt {
				prompt = e.UUID
			}
		}
	}
	return ViewOptions{Trace: true, PlainSlides: plain, Prompt: prompt, CutFrom: []string{first, open}}
}

// set gathers the UUIDs of a view's sources.
func set(sources [][]string) map[string]bool {
	out := map[string]bool{}
	for _, src := range sources {
		for _, uuid := range src {
			out[uuid] = true
		}
	}
	return out
}

// goneOnFrom reports whether an exchange begins after the reply at p of a
// conversation's entries: something was said to the model after a reply
// that is words, or that was cancelled or failed, or after a turn's end. A
// slide of whole exchanges may then take the reply.
func goneOnFrom(alive []Entry, p int) bool {
	over, stopped := false, false // the nearest reply so far ends an exchange; its turn stopped there
	for i := p; i < len(alive); i++ {
		switch e := &alive[i]; {
		case e.Type == TypeAssistant:
			ended := e.Stop == core.StopCancelled || e.Stop == core.StopError
			if len(e.Message.Blocks) > 0 || ended {
				over, stopped = ended || len(e.Message.ToolUses()) == 0, ended
			}
		case e.Type == TypeTurn:
			over, stopped = true, true
		case !stopped && e.Type == TypeUser && slices.ContainsFunc(e.Message.Blocks, func(b core.Block) bool { return b.Type == core.BlockToolResult }):
			over = false // (a result whose call is lost: a prompt after it is of that turn)
		case over && (promptOf(e) || e.Type == TypeFrame && e.Op.exchange() && e.Result != ""):
			return true
		}
	}
	return false
}

// answersAny reports whether the user entry e holds a result for one of ids.
func answersAny(e *Entry, ids []string) bool {
	for _, b := range e.Message.Blocks {
		if b.Type == core.BlockToolResult && slices.Contains(ids, b.ToolUseID) {
			return true
		}
	}
	return false
}

func TestViewProperties(t *testing.T) {
	seeds := uint64(200)
	if testing.Short() || raceDetector {
		seeds = 60
	}
	slid, popped := 0, 0
	for _, seed := range count(seeds) {
		entries, r := randomTranscript(seed)
		fail := func(format string, args ...any) {
			t.Helper()
			t.Fatalf("seed %d: %s", seed, fmt.Sprintf(format, args...))
		}

		// The view with no budget, and with one it cannot meet without
		// sliding. mustView checks that each is a valid conversation, is
		// the same when computed again, and leaves the entries alone.
		msgs0, info0 := mustView(t, entries, ViewOptions{Trace: true})
		opts := ViewOptions{Budget: 1 + r.IntN(max(info0.Tokens, 1)), KeepRounds: r.IntN(3), Trace: true}
		alive := Conversation(entries)
		if r.IntN(2) == 0 {
			for i := len(alive) - 1; i >= 0; i-- {
				if alive[i].Type == TypeUser && alive[i].Source == SourcePrompt {
					opts.Prompt = alive[i].UUID
					break
				}
			}
		}
		msgs1, info1 := mustView(t, entries, opts)
		for _, c := range info0.Cuts {
			if c.Kind == OpPop && c.Messages > 0 {
				popped++
			}
		}
		slid += len(info1.NewSlides)

		// Every message comes from entries that are part of the
		// conversation, in the conversation's order.
		pos := map[string]int{}
		for i, e := range alive {
			pos[e.UUID] = i
		}
		for name, v := range map[string]struct {
			msgs []core.Message
			info ViewInfo
		}{"plain": {msgs0, info0}, "slid": {msgs1, info1}} {
			if len(v.info.Sources) != len(v.msgs) {
				fail("%s view: %d messages but %d source lists", name, len(v.msgs), len(v.info.Sources))
			}
			last := -1
			for i, src := range v.info.Sources {
				for _, uuid := range src {
					p, ok := pos[uuid]
					if !ok {
						fail("%s view: message %d comes from %q, which is not in the conversation", name, i, uuid)
					}
					if uuid == v.info.Summary {
						// The summary comes first in the view wherever its
						// entry is in the file: it may cover less than all
						// that was written before it.
						continue
					}
					if p < last {
						fail("%s view: message %d comes from %q, out of order", name, i, uuid)
					}
					last = p
				}
			}
		}

		// A slide only ever takes messages out.
		in0, in1 := set(info0.Sources), set(info1.Sources)
		for uuid := range in1 {
			if !in0[uuid] {
				fail("the slid view shows %q, which the plain view does not", uuid)
			}
		}
		if info1.OverBudget != (info1.Tokens > opts.Budget) {
			fail("OverBudget = %v with %d tokens against %d", info1.OverBudget, info1.Tokens, opts.Budget)
		}
		for _, c := range info1.Cuts {
			if c.Planned && (c.Tokens <= 0 || c.Messages <= 0 || c.Kind != OpSlide) {
				fail("a planned slide that frees nothing: %+v", c)
			}
		}

		// The stack is the same either way, and with no frame only the root
		// slides: the root is a frame too (DECISIONS 402).
		if len(info0.Stack) != len(info1.Stack) {
			fail("the stack is %+v plain and %+v slid", info0.Stack, info1.Stack)
		}
		if len(info0.Stack) == 0 {
			for _, c := range info1.Cuts {
				if c.Planned && (c.Frame != "" || c.Before != "") {
					fail("with no frame on the stack a slide named one: %+v", c)
				}
			}
		}

		// The first message of the conversation stays.
		if len(info0.Sources) > 0 && len(info0.Sources[0]) > 0 && !in1[info0.Sources[0][0]] {
			fail("the slide cut the first message, %q", info0.Sources[0][0])
		}

		// Nothing in an open frame's most recent round is ever dropped:
		// the last reply with a tool call between the frame's push and the
		// next frame's push (or the end), and the results that answer it;
		// unless a talk came after it, of which the newest exchange stays.
		// (A frame whose push the model does not have bounds nothing.)
		open := slices.DeleteFunc(slices.Clone(info0.Stack), func(f Frame) bool {
			return !slices.ContainsFunc(alive[:pos[f.UUID]], func(e Entry) bool {
				return e.Type == TypeAssistant && in0[e.UUID] && slices.ContainsFunc(e.Message.ToolUses(), func(b core.Block) bool { return b.ID == f.ToolUseID })
			})
		})
		for i, f := range open {
			lo, hi := pos[f.UUID], len(alive)
			if i+1 < len(open) {
				hi = pos[open[i+1].UUID]
			}
			for p := hi - 1; p > lo; p-- {
				e := &alive[p]
				if e.Type != TypeAssistant || len(e.Message.ToolUses()) == 0 || !in0[e.UUID] {
					continue
				}
				if goneOnFrom(alive[:hi], p) {
					break
				}
				if !in1[e.UUID] {
					fail("the slide cut %q, the newest round of the open frame %q", e.UUID, f.ID)
				}
				var ids []string
				for _, b := range e.Message.ToolUses() {
					ids = append(ids, b.ID)
				}
				for q := p + 1; q < hi && alive[q].Type != TypeAssistant; q++ {
					if u := &alive[q]; u.Type == TypeUser && in0[u.UUID] && answersAny(u, ids) && !in1[u.UUID] {
						fail("the slide cut %q, a result of the newest round of the open frame %q", u.UUID, f.ID)
					}
				}
				break
			}
		}

		// With the planned slides recorded, a view with no budget is the
		// same view: a recorded slide cuts where the planned one did.
		if len(entries) > 0 {
			recorded := record(entries, info1.NewSlides)
			again, _ := mustView(t, recorded, ViewOptions{Prompt: opts.Prompt})
			if !reflect.DeepEqual(msgs1, again) {
				fail("with its slides recorded the view is\n%s\n--- it was ---\n%s", render(again), render(msgs1))
			}
		}
	}
	// The generator must reach what the properties are about.
	if slid < 10 || popped < 20 {
		t.Errorf("the random transcripts gave only %d slides and %d pops that cut something", slid, popped)
	}
}

// jsonl writes entries as the lines of a session file.
func jsonl(t testing.TB, entries []Entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	for i := range entries {
		line, err := entries[i].line()
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

// FuzzView loads whatever bytes it is given as a session file and checks
// that the view of it is a valid conversation, with and without a budget.
func FuzzView(f *testing.F) {
	for seed := range uint64(8) {
		entries, _ := randomTranscript(seed)
		f.Add(jsonl(f, entries), 200)
	}
	f.Add([]byte(`{"type":"assistant","message":{"role":"user","content":[{"type":"tool_use","id":"a"},{"type":"tool_use","id":"a"}]}}`+"\n"+
		`{"type":"frame","op":"pop","frame":"x","toolUseId":"a"}`+"\n"+
		`{"type":"frame","op":"slide","anchor":"","until":""}`+"\n"+
		`{"type":"rewind","to":""}`+"\n"), 1)
	f.Fuzz(func(t *testing.T, data []byte, budget int) {
		ld, err := load(context.Background(), bytes.NewReader(data), "")
		if err != nil {
			t.Fatalf("loading from memory failed: %v", err)
		}
		for _, opts := range []ViewOptions{{}, {Budget: budget, Trace: true}, {Budget: 1, KeepRounds: 2}} {
			msgs, info := View(ld.entries, opts)
			if err := Check(msgs); err != nil {
				t.Fatalf("the view is not a valid conversation: %v\n%s", err, render(msgs))
			}
			again, info2 := View(ld.entries, opts)
			if !reflect.DeepEqual(msgs, again) || !reflect.DeepEqual(info, info2) {
				t.Fatalf("the view is not the same when computed again")
			}
			for _, s := range info.NewSlides {
				if s.Anchor == "" || s.Until == "" {
					t.Fatalf("a planned slide that cannot be recorded: %+v", s)
				}
			}
			Stack(ld.entries, "")
			Conversation(ld.entries)
		}
		// Whatever the file holds, the view of it is the one the spec's
		// words give (oracle_spec_test.go).
		if diff := againstSpec(ld.entries, ""); diff != "" {
			t.Fatal(diff)
		}
		// And a pop of each frame the session stands in can be previewed.
		for _, f := range Stack(ld.entries, "") {
			cuts, _ := Preview(ld.entries, []Entry{PopEntry(f.ID, "", "", f.ToolUseID)}, ViewOptions{})
			if len(cuts) != 1 || cuts[0].Kind != OpPop || cuts[0].Frame != f.ID {
				t.Fatalf("previewing a pop of %q gave %+v", f.ID, cuts)
			}
		}
	})
}
