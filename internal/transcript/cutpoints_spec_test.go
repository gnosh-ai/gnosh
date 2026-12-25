package transcript

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// What spec/gnosh/frames.md section 12.11 requires, checked at every step of
// the random sessions of TestSpecProperties: each cut begins at a message
// the request before it named, and a model server that keeps what those
// names ask for, and nothing else, never goes back further than that.

// unit is a message as the chat-completions format sends it: each tool
// result as one of its own, then all else a user message holds as one, and
// a reply as one.
type unit struct {
	msg  int // the message of the view it is of
	role string
	body string
	cut  bool // a cut point stands in it
}

// sent lays a view out as its units.
func sent(msgs []core.Message) []unit {
	var out []unit
	for i, m := range msgs {
		words := -1 // the unit of all but the tool results
		for _, b := range m.Blocks {
			at := words
			switch {
			case m.Role == core.RoleUser && b.Type == core.BlockToolResult:
				at = len(out)
				out = append(out, unit{msg: i, role: "tool"})
			case words < 0:
				words, at = len(out), len(out)
				out = append(out, unit{msg: i, role: string(m.Role)})
			}
			out[at].body += asBlock(m.Role, b) + "\n"
			out[at].cut = out[at].cut || b.CutPoint
		}
	}
	return out
}

// shared counts the units a and b begin with alike.
func shared(a, b []unit) int {
	n := 0
	for n < len(a) && n < len(b) && a[n].body == b[n].body {
		n++
	}
	return n
}

// answered reports whether the unit is an answer the conversation holds to a
// tool call, not one the view makes up for a call that has none.
func answered(u unit) bool {
	return u.role == "tool" && !strings.Contains(u.body, InterruptedResult)
}

// unanswered reports whether the last round before the unit at has only
// answers the view made up.
func unanswered(units []unit, at int) bool {
	for at > 0 && units[at-1].role != "tool" {
		at--
	}
	from := at
	for from > 0 && units[from-1].role == "tool" {
		from--
	}
	return from < at && !slices.ContainsFunc(units[from:at], answered)
}

// show writes the units around the unit at for a failure message, from the
// last cut point before it: a ^ in front of each at which a cut point
// stands, and > in front of the unit at.
func show(units []unit, at int) string {
	low := at - 1
	for low > 0 && !units[min(low, len(units)-1)].cut {
		low--
	}
	var b strings.Builder
	for i, u := range units {
		if i < low || i > at+3 {
			continue
		}
		sign := "  "
		if u.cut {
			sign = " ^"
		}
		if i == at {
			sign = ">" + sign[1:]
		}
		fmt.Fprintf(&b, "%s %d %s %.90q\n", sign, i, u.role, u.body)
	}
	return b.String()
}

// departs checks what a cut, written as the entry e, did to what had been
// sent: "for every pop, exchange, slide and summary that could come next,
// the first message that changes is one a cut point stands in", in the view
// before it; or it begins past one by a stretch the section lists.
func departs(fail func(string, ...any), n *specCounts, e *Entry, plain bool, before []core.Message, info0 ViewInfo, after []core.Message, info1 ViewInfo) {
	kind := string(e.Op)
	switch {
	case e.Type == TypeSummary:
		kind = "summary"
	case e.Type != TypeFrame:
		return
	}
	was, is := sent(before), sent(after)
	d := shared(was, is)
	if d == len(was) {
		return // nothing that had been sent is changed
	}
	var cut Cut
	for _, c := range info1.Cuts {
		if c.UUID == e.UUID {
			cut = c
		}
	}
	from := func(uuid string) func(u unit) bool {
		return func(u unit) bool { return uuid != "" && slices.Contains(info0.Sources[u.msg], uuid) }
	}
	reply := slices.IndexFunc(was, func(u unit) bool { return u.role == "assistant" && from(cut.PushReply)(u) })
	if cut.Kind == OpSlide {
		switch {
		case reply < 0 && cut.PushCall == "":
			kind = "last resort"
		case cut.PopCall == "":
			kind = "slide of exchanges"
		}
	}
	n.departs[kind]++
	f := d
	for f >= 0 && !was[f].cut {
		f--
	}
	if f == d {
		return
	}
	n.past[kind]++
	between := was[max(f, 0):d]
	every := func(ok func(u unit) bool) bool {
		return f >= 0 && !slices.ContainsFunc(between, func(u unit) bool { return !ok(u) })
	}
	joined := was[d].role == "user" && d+1 < len(was) && was[d+1].cut
	noted := slices.ContainsFunc(info0.Cuts, func(c Cut) bool {
		return c.Kind == OpPop && c.Note != "" && c.PushReply == cut.PushReply && c.PushCall == cut.PushCall
	})
	switch {
	case cut.Kind == OpAnswered && f >= 0 && f >= slices.IndexFunc(was, from(e.Anchor)):
		// An answered exchange, named where it begins: its own words, which
		// stay, lie between.
	case cut.Kind == OpSlide && plain && f >= 0 && reply >= f && unanswered(was, f) && !slices.ContainsFunc(was[f:reply], answered):
		// A plain slide begun a round later: the round before the cut point has
		// no answer, so its reply and the one the slide ends at, of one role,
		// would come to stand side by side.
	case cut.Kind == OpSlide && reply >= 0 && (plain && cut.Frame != "" || !plain && noted) && every(func(u unit) bool { return u.msg == was[reply].msg+1 }):
		// A slide that puts no line on its anchor's answer, being plain in a
		// frame, or since a pop's line stands there: the rest of that round.
	case joined && (cut.Kind == OpPop && (reply < 0 || cut.Note == "") || e.Op.exchange() && !slices.ContainsFunc(was, from(e.Anchor))):
		// A cut that begins at a reply, its first message, or the answer a
		// pop's note goes on, not being in the view: what it leaves joins the
		// user's message in front.
	case kind == "slide of exchanges" && f >= 0 && (d == reply+1 || d == reply):
		// It begins after the first reply of its stretch that is words, or
		// within the message that reply made with the next, which goes.
	case kind == "last resort" && f >= 0 && was[d-1].role != "assistant":
		// It begins at the first reply after the prompt, which is named when
		// it began its turn.
	default:
		fail("the %s %s begins at message %d, which the request before it did not name:\n%s\n--- after it ---\n%s\ncut %+v", kind, e.UUID, d, show(was, d), show(is, d), cut)
	}
}

// reader is a model server that keeps what the cut points ask for and
// nothing else: the state before each message a request names, saved as it
// reads past it, or saved before at or below it; and the state at the end
// of the last request, where the reply to it begins.
type reader struct {
	holds []unit     // the last request and its reply
	src   [][]string // the entries each message of it is of
	early []bool     // for each unit: it was named when it was read
	saved []int      // the units before which it can go on
	// entered holds the replies that entered a frame, and reply is the
	// newest; asked the messages one was entered for. typed is the messages
	// the person typed, each with whether it began a turn, and turn the last of
	// those turns. broken says a frame entry was none the program writes: it
	// names no call of that reply, or a message that is not the latest or
	// joined a turn, or pops a frame with another above it.
	entered, asked map[string]bool
	reply          *Entry
	typed          []typed
	turn           string
	broken         bool
}

type typed struct {
	uuid  string
	began bool
}

// answer has it read the request that e, when it is a reply, answers: the
// view as it was before e. It goes on no earlier than at the last message
// named before the request departs from what it holds.
func (s *reader) answer(fail func(string, ...any), n *specCounts, e *Entry, view []core.Message, info ViewInfo) {
	if e.Type != TypeAssistant || len(e.Message.Blocks) == 0 || len(view) == 0 || s.broken {
		return
	}
	req := sent(view)
	d := shared(s.holds, req)
	from := d
	if d < len(s.holds) {
		from = s.before(d)
		named := 0
		for k := range s.holds[:d+1] {
			if s.holds[k].cut {
				named = k
			}
		}
		n.resumed++
		if from < named && (s.early[named] || !s.entering(named, from) && !s.looked(named, from)) {
			fail("the request for %s departs from the one before it at message %d and is read from message %d on, though that one named message %d:\n%s\n--- now ---\n%s", e.UUID, d, from, named, show(s.holds, d), show(req, d))
		}
	}
	saved, early := []int{len(req)}, make([]bool, len(req))
	for k, u := range req {
		switch {
		case k >= from:
			early[k] = u.cut
			if u.cut {
				saved = append(saved, k)
			}
		default:
			early[k] = s.early[k]
			if u.cut {
				saved = append(saved, s.before(k))
			}
		}
	}
	s.holds, s.src, s.saved, s.early = req, info.Sources, saved, early
}

// before returns the last unit up to k before which it can go on.
func (s *reader) before(k int) int {
	at := 0
	for _, u := range s.saved {
		if u <= k {
			at = max(at, u)
		}
	}
	return at
}

// entering reports whether the unit k, which came to be named only once it
// was read, follows the round that entered a frame, and from is among that
// round's answers. A plain slide of the rounds outside the frames begins at k
// once that frame is popped, and goes by what was kept at the push's answer
// while it was open (cutPoints).
func (s *reader) entering(k, from int) bool {
	first := k
	for first > 0 && s.holds[first-1].role == "tool" {
		first--
	}
	return first > 0 && from >= first && slices.ContainsFunc(s.src[s.holds[first-1].msg], func(uuid string) bool { return s.entered[uuid] })
}

// looked reports whether from is a message a frame was entered for once the
// model had looked around, and the unit k the first reply to it, at which that
// frame's pop begins: it was read before the frame named it (section 12.11).
func (s *reader) looked(k, from int) bool {
	return from == k-1 && slices.ContainsFunc(s.src[s.holds[from].msg], func(uuid string) bool { return s.asked[uuid] })
}

// wrote notes the entry e, after which the view is the one given. A reply
// is added to what it holds. After a rewind or in a branch it begins with
// nothing: what the last request named is no measure of where those
// depart.
func (s *reader) wrote(e *Entry, view []core.Message, info ViewInfo) {
	switch {
	case e.Type == TypeRewind, e.Type == TypeBranch:
		*s = reader{entered: s.entered, asked: s.asked, reply: s.reply, typed: s.typed, turn: s.turn, broken: s.broken}
	case e.Type == TypeUser && e.Source == SourcePrompt:
		turn := string(e.Extra["turn"])
		s.typed = append(s.typed, typed{e.UUID, turn != s.turn})
		s.turn = turn
	case e.Type == TypeFrame && (e.Op == OpPush || e.Op == OpPop):
		var above []string
		for _, c := range info.Cuts {
			if c.UUID == e.UUID {
				above = c.Above
			}
		}
		if s.reply == nil || len(above) > 0 || !slices.ContainsFunc(s.reply.Message.ToolUses(), func(b core.Block) bool { return b.ID == e.ToolUseID }) {
			s.broken = true
			return
		}
		if e.Op == OpPush {
			if s.entered == nil {
				s.entered, s.asked = map[string]bool{}, map[string]bool{}
			}
			s.entered[s.reply.UUID] = true
			if at := slices.IndexFunc(s.typed, func(t typed) bool { return t.uuid == e.Anchor }); at >= 0 {
				s.asked[e.Anchor] = true
				s.broken = at < len(s.typed)-1 || !s.typed[at].began
			}
		}
	case e.Type == TypeAssistant && len(e.Message.Blocks) > 0:
		s.reply = e
		if units, k := sent(view), len(s.holds); k > 0 && k < len(units) && units[k].role == "assistant" {
			units[k].cut = false
			s.holds, s.early = append(s.holds, units[k]), append(s.early, false)
			s.src = info.Sources
		}
	}
}
