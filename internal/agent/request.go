package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// largeWindow is where a window stops being "small": above it room is made
// a fixed distance from the end, below it at four fifths.
const largeWindow = 200000

// limits are the sizes a request is measured against, in tokens.
type limits struct {
	window int  // what the model can read at once, as the loop believes it
	known  bool // false when the window was assumed, not learned
	point  int  // above this, room is made before the request goes out
	hard   int  // above this, the request is never sent
}

// defaultPoint is where room is made for a window when the person has not
// asked for it earlier: 20,000 tokens before the end of a large window,
// and four fifths of a smaller one.
func defaultPoint(window int) int {
	if window >= largeWindow {
		return window - 20000
	}
	return (window*4 + 2) / 5
}

// summaryRoom is how much of the window is kept free for a summary's own
// text: half of the gap between the default point and the window.
func summaryRoom(window int) int {
	if window >= largeWindow {
		return 10000
	}
	return window / 10
}

// limits works out the sizes for the model in su.
func (a *Agent) limits(su setup) limits {
	w := su.model.window()
	known := su.model.Info.ContextWindow > 0
	if a.learned > 0 && a.learnedFor == modelKey(su.model) && a.learned < w {
		w, known = a.learned, true
	}
	l := limits{window: w, known: known, point: defaultPoint(w)}
	if su.compactAt > 0 && su.compactAt < l.point {
		l.point = su.compactAt
	}
	reserve := min(max(w/16, 256), 8192)
	l.hard = max(w-reserve, l.point)
	return l
}

// modelKey names a model for the things the loop remembers about one.
func modelKey(m Model) string {
	name := ""
	if m.Provider != nil {
		name = m.Provider.Name()
	}
	return name + "\x00" + m.Info.ID
}

// learnWindow makes the loop believe that m's window is at most n tokens,
// because the server showed it, and says so.
func (a *Agent) learnWindow(m Model, n int, why string) {
	if n < 1 {
		n = 1
	}
	if a.learnedFor == modelKey(m) && a.learned > 0 && a.learned <= n {
		return
	}
	a.learned, a.learnedFor = n, modelKey(m)
	a.notice(LevelWarning, "context", fmt.Sprintf(
		"%s. gnosh now treats its window as %s tokens for this session; if that is wrong, set the model's context window in the config.", why, exact(n)))
}

// anchor ties the loop's estimates to the provider's own count: the
// estimate of a request that was sent, and what the provider said it came
// to. The next request is then the provider's count plus the scaled
// difference between the two estimates, so only what is new is guessed.
type anchor struct {
	ok    bool
	est   int
	real  int
	model string
	// thought is the estimate of the model's own thinking that the request sent
	// back, late that of the part after the last words said to the model, and
	// unread that of what the count does not hold, which est is without
	// (counted).
	thought, late, unread int
}

// predict says about how many tokens a request with estimate est is for
// model m.
func (a *Agent) predict(est int, m Model) int {
	if a.anchor.ok && a.anchor.model == modelKey(m) {
		return max(1, a.anchor.real+scale(est-a.anchor.est, a.calib))
	}
	return max(1, scale(est, a.calib))
}

// scale applies how far the estimates have run off the provider's counts.
func scale(n int, by float64) int {
	return int(float64(n)*by + 0.5)
}

// counted takes a provider's count for req, and returns the estimate that goes
// with it. No server says how much its count holds of the thinking it is sent
// back: a model's chat template may leave out all of it, or what came before
// the last words said to the model. The count tells: it is taken to run off the
// estimate as the last one did, and what it then lacks is thinking.
func (a *Agent) counted(req *core.Request, u core.Usage, m Model) int {
	thought, late, _, _ := a.estThinking(req, m)
	est := a.estWhole(req, m)
	unread := min(max(est-scale(u.PromptTokens(), 1/a.calib), 0), thought)
	a.tie(anchor{est: est - unread, thought: thought, late: late, unread: unread}, u, m)
	return est - unread
}

// tie ties the estimates to a provider's count for the request that n has the
// estimates of. A report without a prompt count is no report.
func (a *Agent) tie(n anchor, u core.Usage, m Model) {
	n.ok, n.real, n.model = true, u.PromptTokens(), modelKey(m)
	if n.real <= 0 || n.est <= 0 {
		return
	}
	a.setCalib(min(max(float64(n.real)/float64(n.est), 0.5), 3))
	a.anchor = n
	if a.heldFor != modelKey(m) {
		a.held, a.heldFor = 0, modelKey(m)
	}
	a.held = max(a.held, n.real)
	a.mu.Lock()
	a.holds, a.holdsFor = n.real+u.OutputTokens, modelKey(m)
	a.mu.Unlock()
}

// setCalib sets how far the estimates run off the provider's counts. It writes
// under mu, for a side question, whose request is made beside the loop.
func (a *Agent) setCalib(by float64) {
	a.mu.Lock()
	a.calib = by
	a.mu.Unlock()
}

// Holds returns how many tokens the server of model m holds of the
// conversation by its own count: the last main request and its reply. It
// is 0 before a main request to m was counted.
func (a *Agent) Holds(m Model) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.holdsFor != modelKey(m) {
		return 0
	}
	return a.holds
}

// estBlocks guesses the tokens of blocks. thinking says whether reasoning
// counts, which it does only when the provider sends it back.
func (a *Agent) estBlocks(blocks []core.Block, thinking bool) int {
	n := 0
	for _, b := range blocks {
		switch b.Type {
		case core.BlockText:
			n += a.est(b.Text)
		case core.BlockThinking:
			if thinking {
				n += a.est(b.Text) + a.est(b.Signature) + a.est(b.Opaque)
			}
		case core.BlockToolUse:
			n += 8 + a.est(b.Name) + a.est(string(b.Input))
		case core.BlockToolResult:
			n += 8 + a.estBlocks(b.Content, thinking)
		case core.BlockImage:
			n += 1500
		}
	}
	return n
}

// estMessages guesses the tokens of messages, with the wiring's own guess
// for a message when it gave one.
func (a *Agent) estMessages(msgs []core.Message, thinking bool) int {
	n := 0
	for _, m := range msgs {
		if f := a.opts.EstimateMessage; f != nil {
			n += f(m)
			continue
		}
		n += 4 + a.estBlocks(m.Blocks, thinking)
	}
	return n
}

// estFirst guesses the tokens of the conversation's first message: of what
// stays of it whatever leaves (View.Opening), and of the rest.
func (a *Agent) estFirst(v View) (opening, rest int) {
	if len(v.Messages) == 0 {
		return 0, 0
	}
	size := func(blocks []core.Block) int {
		if len(blocks) == 0 {
			return 0
		}
		return a.estMessages([]core.Message{{Role: core.RoleUser, Blocks: blocks}}, false)
	}
	opening = size(v.Opening)
	return opening, max(size(v.Messages[0].Blocks)-opening, 0)
}

// estFixed guesses the tokens of the part every request begins with: the
// system prompt and the tools.
func (a *Agent) estFixed(req *core.Request) int {
	n := 0
	for _, s := range req.System {
		n += a.est(s)
	}
	tools := req.Tools
	if req.PromptTools != nil {
		tools = req.PromptTools // what the prompt shows is what it holds
	}
	for _, t := range tools {
		n += 8 + a.est(t.Name) + a.est(t.Description) + a.est(string(t.InputSchema))
	}
	return n
}

// thinkingFrom returns where in req's messages m's own thinking begins that goes
// back to it with them, and so counts: their number, when none does. The
// provider is asked each time: a server may have refused it since.
func (m Model) thinkingFrom(req *core.Request) int {
	if r, ok := m.Provider.(core.ThinkingResender); ok {
		return r.ThinkingFrom(req)
	}
	return len(req.Messages)
}

// estWhole guesses the tokens of a whole request, with all of the model's own
// thinking that it sends back.
func (a *Agent) estWhole(req *core.Request, m Model) int {
	thought, _, _, _ := a.estThinking(req, m)
	return a.estFixed(req) + a.estMessages(req.Messages, false) + thought
}

// estimate guesses the tokens of a whole request, without the thinking that the
// last count did not hold. What has gone since is taken to have been of it; and
// where words have gone that some of it was left out for, all that is there
// counts, as the server may read it now.
func (a *Agent) estimate(req *core.Request, m Model) int {
	n := a.estWhole(req, m)
	if c := a.anchor; c.ok && c.model == modelKey(m) {
		if thought, late, newest, _ := a.estThinking(req, m); late-newest <= c.late {
			n -= max(c.unread-max(c.thought+newest-thought, 0), 0)
		}
	}
	return n
}

// estThinking guesses the tokens of the model's own thinking that req sends
// back: all of it, the part after the last words said to the model, and that of
// its newest reply, which no count was for. first is the place of the first
// reply that has any.
func (a *Agent) estThinking(req *core.Request, m Model) (thought, late, newest, first int) {
	words, end := false, len(req.Messages)-1
	for i, from := end, m.thinkingFrom(req); i >= from; i-- {
		msg := req.Messages[i : i+1]
		if msg[0].Role != core.RoleAssistant {
			// (To the model a picture in a call's result is words too: a
			// chat-completions request sends it as the user's.)
			words = words || slices.ContainsFunc(msg[0].Blocks, func(b core.Block) bool {
				return b.Type != core.BlockToolResult || slices.ContainsFunc(b.Content, func(c core.Block) bool { return c.Type == core.BlockImage })
			})
			continue
		}
		n := a.estMessages(msg, true) - a.estMessages(msg, false)
		if n == 0 {
			continue
		}
		thought, first = thought+n, i
		if !words {
			late += n
		}
		if i >= end-1 {
			newest = n
		}
	}
	return thought, late, newest, first
}

// assemble makes the request for msgs as the session stands.
func (a *Agent) assemble(su setup, msgs []core.Message) *core.Request {
	m := su.model
	req := &core.Request{
		Model:       m.Info.ID,
		System:      slices.Clone(su.system),
		Messages:    msgs,
		Tools:       slices.Clone(su.specs),
		MaxTokens:   m.MaxTokens,
		Temperature: m.Temperature,
		TopP:        m.TopP,
		Thinking:    m.mainThinking(),
		Extra:       maps.Clone(m.Extra),
	}
	if su.showing && !SameTools(su.shown, su.specs) {
		// The prompt keeps the tools it began with (ShowTools): beside the
		// session's own where the server lets the model call those, and else
		// in their place, if they are the same to call. (Asked of the model
		// the request goes to, which may stand in for another.)
		shown, now := append([]core.ToolSpec{}, su.shown...), req.Tools
		if su.waits {
			// (So the conversation was told, whichever model reads it.)
			now = Arrived(shown, now)
		}
		switch {
		case m.ShowsTools:
			req.PromptTools, req.Tools = shown, now
		case SameCalls(shown, now):
			req.Tools = shown
		}
	}
	a.dated(req, m)
	a.mu.Lock()
	for i, msg := range slices.Backward(msgs) {
		if a.spent[thoughtMark(msg)] {
			req.ThinkingFrom = i + 1
			break
		}
	}
	a.mu.Unlock()
	// (Settled here: the answer to another request, a sub-agent's say, may
	// change what the provider would send between now and then.)
	req.ThinkingFrom = m.thinkingFrom(req)
	return req
}

// spend has the model's own thinking in msgs go back to it no more, and reports
// whether there is a reply among them that this was not yet so for.
func (a *Agent) spend(msgs []core.Message) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	had := len(a.spent)
	for _, msg := range msgs {
		if mark := thoughtMark(msg); mark != "" {
			a.spent[mark] = true
		}
	}
	return len(a.spent) > had
}

// thoughtMark is what a reply with thinking in it is known by while others leave
// the conversation: the id of its first call, or where it calls no tool what it
// thought and said. It is "" for any other message.
func thoughtMark(msg core.Message) string {
	if !slices.ContainsFunc(msg.Blocks, func(b core.Block) bool { return b.Type == core.BlockThinking }) {
		return ""
	}
	mark := ""
	for _, b := range msg.Blocks {
		if b.Type == core.BlockToolUse {
			return b.ID
		}
		mark += b.Text
	}
	return mark
}

// SameTools reports whether two lists of tools are the same, in the same
// order: the same prompt.
func SameTools(x, y []core.ToolSpec) bool {
	return slices.EqualFunc(x, y, func(s, t core.ToolSpec) bool {
		return s.Name == t.Name && s.Description == t.Description && sameJSON(s.InputSchema, t.InputSchema)
	})
}

// SameCalls reports whether two lists hold the same tools to call, in any
// order: the same names, each taking the same arguments, whatever is said of
// them.
func SameCalls(x, y []core.ToolSpec) bool {
	return len(x) == len(y) && !slices.ContainsFunc(x, func(s core.ToolSpec) bool {
		return !slices.ContainsFunc(y, func(t core.ToolSpec) bool {
			return s.Name == t.Name && sameArguments(s.InputSchema, t.InputSchema)
		})
	})
}

// Waits reports whether a conversation whose prompt began with the tools shown
// goes on without t until its prompt is made anew (core.ToolSpec.CanWait).
func Waits(shown []core.ToolSpec, t core.ToolSpec) bool {
	return t.CanWait && !slices.ContainsFunc(shown, func(s core.ToolSpec) bool { return s.Name == t.Name })
}

// Arrived is now, less the tools that wait.
func Arrived(shown, now []core.ToolSpec) []core.ToolSpec {
	return slices.DeleteFunc(slices.Clone(now), func(t core.ToolSpec) bool { return Waits(shown, t) })
}

// sameArguments reports whether two JSON schemas ask for the same arguments,
// whatever their descriptions say.
func sameArguments(x, y json.RawMessage) bool {
	if sameJSON(x, y) {
		return true
	}
	vx, errx := schemaOf(x)
	vy, erry := schemaOf(y)
	return errx == nil && erry == nil && reflect.DeepEqual(undescribed(vx), undescribed(vy))
}

// schemaOf reads a JSON schema, its numbers as they are written.
func schemaOf(text json.RawMessage) (v any, err error) {
	d := json.NewDecoder(bytes.NewReader(text))
	d.UseNumber()
	err = d.Decode(&v)
	return v, err
}

// undescribed is a JSON schema without its descriptions. An argument named
// description is a schema where the arguments are listed, not a text, and
// stays; so do the values an argument may have, whatever they hold.
func undescribed(v any) any {
	switch v := v.(type) {
	case map[string]any:
		if _, text := v["description"].(string); text {
			delete(v, "description")
		}
		for k := range v {
			if k != "enum" && k != "const" {
				v[k] = undescribed(v[k])
			}
		}
	case []any:
		for i := range v {
			v[i] = undescribed(v[i])
		}
	}
	return v
}

// sameJSON reports whether two JSON texts are the same once their spaces
// are left out, as a request carries them, and once <, > and & are written
// one way: a schema that was kept in a file has them escaped.
func sameJSON(x, y json.RawMessage) bool {
	if bytes.Equal(x, y) {
		return true
	}
	bx, errx := json.Marshal(x)
	by, erry := json.Marshal(y)
	return errx == nil && erry == nil && bytes.Equal(bx, by)
}

// The fields of a llama.cpp request that a server which moves what a slide
// keeps is sent (Model.CacheReuse).
const (
	// templateArgs are the chat template's own arguments, and currentDate
	// the one a template that writes the date reads it from.
	templateArgs = "chat_template_kwargs"
	currentDate  = "current_date"
	// reuseField asks the server to move what it holds of the request to
	// where the request has it, in runs of reuseChunk tokens at least, and
	// slotField names the slot the request is to be read in.
	reuseField = "n_cache_reuse"
	reuseChunk = 64
	slotField  = "id_slot"
)

// movesSlides reports whether the server of m moves what a slide keeps,
// and this session acts on it: a session's own, never a sub-agent's
// (Model.CacheReuse).
func (a *Agent) movesSlides(m Model) bool { return a.parent == nil && m.CacheReuse }

// dated tells the chat template of a model whose server moves what a slide
// keeps, or whose date is pinned (Model.PinDate), the day the session began
// (Options.Day), merged into the template arguments the request has; a date
// they hold already stands.
func (a *Agent) dated(req *core.Request, m Model) {
	if !(a.movesSlides(m) || (a.parent == nil && m.PinDate)) || a.opts.Day == nil {
		return
	}
	day := a.opts.Day()
	if day == "" {
		return
	}
	args := map[string]any{}
	if old, ok := req.Extra[templateArgs].(map[string]any); ok {
		if _, set := old[currentDate]; set {
			return
		}
		maps.Copy(args, old)
	}
	args[currentDate] = day
	if req.Extra == nil {
		req.Extra = map[string]any{}
	}
	req.Extra[templateArgs] = args
}

// mainThinking is the thinking a main request asks for: the model's level,
// and its budget when it thinks at all.
func (m Model) mainThinking() core.Thinking {
	t := thinkingFor(m.Level)
	if t.Mode != "off" && m.ThinkingBudget > 0 {
		t.BudgetTokens, t.BudgetNote = m.ThinkingBudget, m.BudgetNote
	}
	return t
}

// thinkAtMost lowers what req lets the model think to most tokens, for a
// reply whose answer came with the prompt (Part.ThinkAtMost). Nothing
// changes with most at zero, with thinking off, where the request's own
// budget is as low already, and for a model whose budget may not change
// between requests (BudgetFree).
func (m Model) thinkAtMost(req *core.Request, most int) {
	t := &req.Thinking
	if most <= 0 || !m.BudgetFree || t.Mode == "off" || t.BudgetTokens > 0 && t.BudgetTokens <= most {
		return
	}
	t.BudgetTokens, t.BudgetNote = most, m.BudgetNote
}

// checkView reports what is wrong with msgs as a conversation to send, or
// nil. The rules are core.Request's: it starts with a user message, the
// roles take turns, no message and no text block is empty, and every tool
// call is answered by exactly one result in the user message that follows,
// where the results come before anything else.
func checkView(msgs []core.Message) error {
	if len(msgs) == 0 {
		return errors.New("it is empty")
	}
	if msgs[0].Role != core.RoleUser {
		return errors.New("it does not start with a user message")
	}
	var calls map[string]string // the calls of the message before, by id
	for i, m := range msgs {
		if i > 0 && m.Role == msgs[i-1].Role {
			return fmt.Errorf("messages %d and %d are both from the %s", i-1, i, m.Role)
		}
		if len(m.Blocks) == 0 {
			return fmt.Errorf("message %d is empty", i)
		}
		for _, b := range m.Blocks {
			if b.Type == core.BlockText && b.Text == "" {
				return fmt.Errorf("message %d holds an empty text block", i)
			}
		}
		if m.Role == core.RoleAssistant {
			calls = map[string]string{}
			for _, u := range m.ToolUses() {
				calls[u.ID] = u.Name
			}
			if len(calls) > 0 && i+1 >= len(msgs) {
				return fmt.Errorf("the tool calls of message %d have no results", i)
			}
			continue
		}
		answered := map[string]bool{}
		other := false
		for _, b := range m.Blocks {
			if b.Type != core.BlockToolResult {
				other = true
				continue
			}
			switch _, asked := calls[b.ToolUseID]; {
			case other:
				return fmt.Errorf("message %d holds a tool result after other blocks", i)
			case !asked:
				return fmt.Errorf("message %d holds a result for %q, which the message before did not call", i, b.ToolUseID)
			case answered[b.ToolUseID]:
				return fmt.Errorf("message %d holds two results for the tool call %q", i, b.ToolUseID)
			}
			answered[b.ToolUseID] = true
		}
		for id, name := range calls {
			if !answered[id] {
				return fmt.Errorf("the tool call %q (%s) of message %d has no result", id, name, i-1)
			}
		}
		calls = nil
	}
	return nil
}

// fitted is a request that may be sent, with what was worked out about it.
type fitted struct {
	req       *core.Request
	est       int // the loop's estimate of the request
	predicted int // about how many tokens the provider will count
	su        setup
	lim       limits
	// opening and first are the estimates of the conversation's first message:
	// of what stays of it whatever leaves, and of the rest (estFirst).
	opening, first int
}

// fitError says the conversation could not be made to fit the model.
type fitError struct{ msg string }

func (e *fitError) Error() string { return e.msg }

// measure is the size of the conversation as the next request would send
// it, counted as fit counts it, and the point at which room is made, both
// in tokens. It makes no room and tells no one.
func (a *Agent) measure() (used, point int, err error) {
	su := a.setup()
	v, err := a.view()
	if err != nil {
		return 0, 0, err
	}
	req := a.assemble(su, v.Messages)
	return a.predict(a.estimate(req, su.model), su.model), a.limits(su).point, nil
}

// Size is about how many tokens the conversation is as the next request
// would send it. Context().Used says so once a request has been made. A
// session that was opened again has made none: for it Size is the loop's
// own estimate, which no provider's count has corrected yet, and nothing
// for a session without a conversation.
func (a *Agent) Size() int {
	if used := a.Context().Used; used > 0 {
		return used
	}
	su := a.setup()
	v, err := a.view()
	if err != nil || len(v.Messages) == 0 {
		return 0
	}
	return a.estWhole(a.assemble(su, v.Messages), su.model)
}

// fit builds the next request and makes sure the model can hold it. Above
// the point the model's own thinking leaves the request, and when that makes
// too little room, or little for all that a server then has to read again, it
// asks the log to slide: the oldest part of the conversation leaves the view,
// and no model is asked for anything. It never makes a summary (DECISIONS 497).
// A request above the hard limit is never returned: where what a slide may take
// does not bring the request under it, the slide goes on as a last resort,
// until the prompt being answered and the newest reply with its results are
// all there is; and when those do not fit either, fit ends with a *fitError.
//
// midTurn says fit runs between two rounds of a running turn: only there
// does the last resort follow the slide, and the turn's prompt stay
// (RoomRequest.Protect). Before a prompt goes out, extra is the estimate of
// what is about to be added to the conversation and is not in the log yet:
// the prompt. The request returned then lacks it and must not be sent. One
// that is still above the hard limit is no error yet: the fit that comes
// after it has the prompt in the log, and can let go of all before it.
func (a *Agent) fit(ctx context.Context, t *turn, midTurn bool, extra int) (fitted, error) {
	var (
		anew   int           // what a server reads again since the thinking left at this point
		slid   bool          // room was made at this point
		last   bool          // what a slide may take is gone: the last resort
		before = math.MaxInt // the size before the last slide
		told   string        // what the model was last told of a slide made here
	)
	for {
		if ctx.Err() != nil {
			return fitted{}, errStopped
		}
		su := a.setup()
		v, err := a.view()
		if err != nil {
			return fitted{}, err
		}
		req := a.assemble(su, v.Messages)
		est := a.estimate(req, su.model)
		lim := a.limits(su)
		predicted := a.predict(est+extra, su.model)
		fr := fitted{req: req, est: est, predicted: predicted, su: su, lim: lim}
		fr.opening, fr.first = a.estFirst(v)
		a.noteContext(su, lim, predicted)

		if extra == 0 {
			if err := checkView(v.Messages); err != nil {
				return fitted{}, fmt.Errorf("the session's log does not read as a conversation a model can be sent: %w", err)
			}
		}

		// A window smaller than what every request begins with can hold
		// no conversation at all.
		fixed := scale(a.estFixed(req)+fr.opening, a.calib)
		if fixed > lim.hard {
			return fitted{}, &fitError{fmt.Sprintf(
				"%s can read %s tokens at once, and gnosh sends about %s tokens of instructions and tool descriptions before the first word of a conversation, so no request can fit. "+
					"Give the model a larger context window (for a local server, its context size setting), or switch to a model that has one.",
				su.model.label(), tokens(lim.window), tokens(fixed))}
		}

		// Room is made for the rounds that follow too: a tenth of the
		// window, or less where the person's point leaves less.
		need := predicted - lim.point + min(lim.window/10, lim.point/8)
		if need <= 0 || predicted+anew <= lim.point || (last || su.noAuto) && predicted <= lim.hard {
			return fr, nil
		}
		// The model's own thinking goes before anything that was said or done:
		// it can think again, and what leaves the conversation it cannot get
		// back. What it thinks from here on goes back to it again. A server that
		// keeps what it has read reads all that follows the first of it again;
		// where that is more than the room it makes, and the room less than this,
		// the oldest rounds leave with it: all is read anew once, and not again a
		// few rounds on. (A provider may send all of it whatever is asked.)
		thought, _, _, first := a.estThinking(req, su.model)
		if thought > 0 && a.spend(v.Messages) {
			// (The newest reply and its results it has not read yet.)
			anew = scale(a.estMessages(v.Messages[first:max(first, len(v.Messages)-2)], false), a.calib)
			continue
		}
		grown := fmt.Sprintf("The conversation has grown to about %s tokens, and %s can read %s at once. ",
			tokens(predicted), su.model.label(), tokens(lim.window))
		if su.noAuto {
			return fitted{}, &fitError{grown + "Making room automatically is turned off. " +
				"Start a new session, switch to a model with a larger window (/model), or run /compact."}
		}

		// Nothing that leaves the conversation makes the prompt shorter.
		if alone := scale(a.estFixed(req)+fr.opening+extra, a.calib); extra > 0 && alone > lim.hard {
			return fitted{}, &fitError{fmt.Sprintf(
				"The prompt is about %s tokens with what goes out with it, and %s can read %s at once, of which the instructions and tools take %s. "+
					"Put the long part in a file and ask about that, or switch to a model with a larger window (/model).",
				tokens(alone-fixed), su.model.label(), tokens(lim.window), tokens(fixed))}
		}
		if len(v.Messages) == 0 {
			return fr, nil // nothing to take out of it
		}

		// The person's earlier point is of no use when what every request
		// begins with all but fills it: every request would be over it, and
		// slide what the model has only just read.
		if def := defaultPoint(lim.window); lim.point < def && fixed > lim.point-lim.point/8 {
			a.mu.Lock()
			a.compactAt = 0
			a.mu.Unlock()
			a.notice(LevelWarning, "context", fmt.Sprintf(
				"The instructions and tools take about %s tokens, which all but fills the point you set for making room (%s). gnosh goes back to its own point (%s) for this session.",
				tokens(fixed), tokens(lim.point), tokens(def)))
			continue
		}

		// A server that moves what a slide keeps (Model.CacheReuse) is sent
		// the request after each slide, while it fits: one cut at a time,
		// which the server moves, where a second would leave a short piece
		// between the two that it reads again. A slide made before the
		// prompt went out is its request's. The next request slides again
		// while the conversation is still over the point.
		if a.movesSlides(su.model) && (slid || a.slideWaits(su.model)) && predicted <= lim.hard {
			return fr, nil
		}

		// (A slide that did not make the request smaller will not do so the
		// next time either.)
		if predicted < before {
			if last {
				need = predicted - lim.hard
			}
			a.setPhase(PhaseRoom, "making room in the model's context")
			freed := a.slide(ctx, t, midTurn, need, last, thought > 0, &told)
			if ctx.Err() != nil {
				return fitted{}, errStopped
			}
			if freed > 0 {
				anew, slid, before = 0, true, predicted
				continue
			}
		}

		// Nothing more can go by the slide's own rules.
		switch {
		case predicted <= lim.hard || !midTurn:
			return fr, nil
		case !last:
			last, before = true, math.MaxInt
		default:
			return fitted{}, &fitError{grown + "Everything that could leave it has left it: what remains is the prompt, and the newest reply with its results. " +
				"Send a shorter prompt, or switch to a model with a larger window (/model)."}
		}
	}
}

// noteContext records the size of the conversation for whoever asks, and
// tells the consumer of events when it has changed. It also says, once
// per model, that a window had to be assumed.
func (a *Agent) noteContext(su setup, lim limits, used int) {
	c := ContextStatus{Window: lim.window, Known: lim.known, Point: lim.point, Limit: lim.hard, Used: used}
	a.mu.Lock()
	changed := a.context != c
	a.context = c
	a.mu.Unlock()
	if changed {
		a.emit(&ContextEvent{Context: c})
	}
	if !lim.known && a.warnedWindow != modelKey(su.model) {
		a.warnedWindow = modelKey(su.model)
		a.notice(LevelWarning, "context", fmt.Sprintf(
			"gnosh could not learn the context window of %s, so it treats it as %s tokens and makes room early. Set the model's context window in the config to use all of it.",
			su.model.label(), exact(UnknownWindow)))
	}
}

// slide asks the log's owner to take the oldest part of the conversation
// out of the view, and returns about how many tokens went. last says the
// request cannot be sent as it is (RoomRequest.LastResort), and thinking that
// it holds the model's own. told is what the model was last told of a slide
// before this request, and is not told twice.
func (a *Agent) slide(ctx context.Context, t *turn, midTurn bool, need int, last, thinking bool, told *string) int {
	r, ok := a.opts.Log.(Roomer)
	if !ok {
		return 0
	}
	m := a.setup().model
	req := RoomRequest{
		Need: need, LastResort: last, Estimate: a.est,
		EstimateMessage: func(msg core.Message) int { return a.estMessages([]core.Message{msg}, thinking) },
	}
	if t != nil && midTurn {
		// The prompt the person sent, and all after it: after a nudge or
		// a driver's objection the newest prompt is gnosh's own, and a
		// slide that kept only that one took the person's words with the
		// rest (the compaction review of 2026-11-19).
		req.Protect = firstNonEmpty(t.sent, t.newest)
	}
	// On a server that moves what a slide keeps, the request after the
	// slide names the slot the conversation is in: one look at the server,
	// before the slide is recorded.
	move := t != nil && a.movesSlides(m)
	slot, why := -1, ""
	if move {
		slot, why = a.slotOf(ctx, m)
	}
	room, err, done := await(ctx, a, "making room in the log", func(ctx context.Context) (Room, error) {
		a.logMu.Lock()
		defer a.unlockLog()
		return r.MakeRoom(ctx, req)
	})
	if !done || ctx.Err() != nil {
		return 0
	}
	if err != nil {
		a.notice(LevelWarning, "context", fmt.Sprintf("The oldest part of the conversation could not be taken out of the model's context (%v).", err))
		return 0
	}
	if room.Freed <= 0 {
		return 0
	}
	if move {
		a.afterSlide = &slideMove{model: modelKey(m), slot: slot}
	}
	a.emit(&RoomEvent{Freed: room.Freed, Notice: room.Notice, Looked: move, Slot: slot, Why: why})
	if room.Notice != "" {
		a.notice(LevelInfo, "context", room.Notice)
	}
	turn := ""
	if t != nil {
		turn = t.id
	}
	// The slide's line is told once; where the log's owner reads what it
	// gives back once the log is let go (spec/DECISIONS.md item 526), Later
	// gives the line first and what follows it after, every part a note
	// that tells the model of the slide. It is asked for every slide
	// recorded, whether or not its line was told already.
	notes := []string{room.Reminder}
	if room.Later != nil {
		notes = nil
		for _, p := range room.Later(ctx) {
			notes = append(notes, p.Text)
		}
	}
	for i, text := range notes {
		if strings.TrimSpace(text) == "" || i == 0 && text == *told {
			continue
		}
		if i == 0 {
			*told = text
		}
		if err := a.appendLog(Entry{Kind: EntryNote, Turn: turn, Source: "room", Blocks: []core.Block{core.Text(text)}}); err != nil {
			a.notice(LevelWarning, "context", err.Error())
		}
	}
	return room.Freed
}

// slideMove is a slide on a server that moves what a slide keeps, waiting
// for the request after it: the model it is for, and the slot the look
// found the conversation in, or -1.
type slideMove struct {
	model string
	slot  int
}

// slotLook is how long the look at the server's slots before a slide may
// take: a server answers between two chunks of a prompt it reads for
// someone else, and one that has not answered by then is asked to move
// nothing.
const slotLook = 10 * time.Second

// slotOf looks at m's server once and returns the slot that holds the
// conversation: the slot the session's own work gives way in
// (Options.Stopped), whatever the look says; else the one slot at rest
// whose count is near what the last request and its reply came to by the
// server's own count (core.ServerLoad.Holding); either among the slots the
// provider gives the model, when it gives it any. With no such slot it
// returns -1 and why; with the first, how it was found.
func (a *Agent) slotOf(ctx context.Context, m Model) (int, string) {
	lr, ok := m.Provider.(core.LoadReporter)
	if !ok {
		return -1, "the server cannot say what its slots hold"
	}
	if a.holds <= 0 || a.holdsFor != modelKey(m) {
		return -1, "the server has not yet counted a request of this session's"
	}
	lctx, cancel := context.WithTimeout(ctx, slotLook)
	defer cancel()
	load, err := lr.Load(lctx, m.Info.ID)
	// The slot the session's own work gives way in may be at work still,
	// count what was read and written there, or keep the server from
	// answering until it is free: it is the conversation's all the same.
	// (Asked after the look, which gives the stop's note, kept from the
	// session's events, time to come.)
	if f := a.opts.Stopped; f != nil {
		if s := f(m); s >= 0 && (err != nil || s < len(load.Slots)) && (len(m.Slots) == 0 || slices.Contains(m.Slots, s)) {
			why := "the slot the session's own work gives way in"
			switch {
			case err != nil:
				why += fmt.Sprintf(", though its slots could not be read (%v)", err)
			case load.Slots[s].Busy:
				why += ", at work still"
			}
			return s, why
		}
	}
	if err != nil {
		return -1, fmt.Sprintf("its slots could not be read (%v)", err)
	}
	if slot := load.Holding(a.holds, m.Slots...); slot >= 0 {
		return slot, ""
	}
	near := 0
	for i, s := range load.Slots {
		if !s.Busy && core.Near(s.Prompt, a.holds) && (len(m.Slots) == 0 || slices.Contains(m.Slots, i)) {
			near++
		}
	}
	return -1, fmt.Sprintf("%d of its slots at rest hold about the conversation's %s tokens, not one", near, exact(a.holds))
}

// slideWaits reports whether a slide waits for the request to m after it.
func (a *Agent) slideWaits(m Model) bool {
	return a.afterSlide != nil && a.afterSlide.model == modelKey(m)
}

// takeSlide gives fr the slide that waits for it: the request after a
// slide on a server that moves what a slide keeps names the slot the
// conversation is in and asks the server to move what it holds of the
// request (n_cache_reuse), when the look found that slot. It is the one
// request that does, whatever comes of it. It returns the slide, or nil.
func (a *Agent) takeSlide(fr fitted) *slideMove {
	s := a.afterSlide
	a.afterSlide = nil
	if s == nil || s.model != modelKey(fr.su.model) || !a.movesSlides(fr.su.model) {
		return nil
	}
	if s.slot >= 0 {
		if fr.req.Extra == nil {
			fr.req.Extra = map[string]any{}
		}
		fr.req.Extra[reuseField] = reuseChunk
		fr.req.Extra[slotField] = s.slot
	}
	return s
}
