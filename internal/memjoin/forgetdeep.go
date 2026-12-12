package memjoin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/gnovm"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// This file is the deep half of /forget. The literal half (forget.go)
// takes a text out wherever it appears, word by word. Deep forget takes
// the conversation AROUND it out too: the rounds that spoke of the thing,
// the turn each round sat in, and the turns beside them that belong to the
// same thread — so that forgetting "girth" takes the whole exchange about
// it, not just the word.
//
// The work has three passes.
//
// 1. Match. The session is laid out as events (rows.go): what the person
// typed, what the model said and called, in order. Events whose text holds
// the forgotten text match. Each match names the reply it sits in.
//
// 2. Widen. Temporally first: a match takes its whole turn with it — the
// reply, its calls and results, and the prompt that began the turn, out to
// the next prompt. Contextually second: the events within a few replies of
// a match are put to the session's model, which says for each whether it
// belongs to the same conversation; a yes widens the range again, once.
// The model is the same one the session talks to (its endpoint and key
// come from the loop), reached directly; when it cannot be reached, the
// temporal widening stands alone.
//
// 3. Cut. Each contiguous range of replies goes out of the view by a
// slide entry, the same entry a budget slide writes: everything between
// the anchor's round and the reply the cut ends before leaves the view,
// and the file keeps it. Where the session stands in no frame — a slide
// cuts nothing then — the range's texts are rewritten to the redacted
// mark instead, so the view loses the words either way. The literal pass
// runs last, for the word itself wherever the ranges missed it.

// deepWindow is how many replies on each side of a match the model is
// asked about.
const deepWindow = 4

// exportEvent is one event of the session's layout, as a caller outside
// the package (a probe, a test in another package) reads it.
type exportEvent struct {
	Kind  int
	Reply int
	Text  string
}

// ExportLayout lays the session's conversation out as events, for a probe.
func ExportLayout(entries []transcript.Entry, session string) []exportEvent {
	events := layout(entries, session)
	out := make([]exportEvent, len(events))
	for i, ev := range events {
		out[i] = exportEvent{Kind: int(ev.kind), Reply: ev.reply, Text: ev.text}
	}
	return out
}

// TestJoin is a join built by hand, for a test or a probe outside the
// package: the transcript session it works on, its id, and where its
// model is reached.
type TestJoin struct {
	TS           *transcript.Session
	ID           string
	TestEndpoint string
}

// DeepForget runs deepForget on the test join and returns what it said.
func (tj *TestJoin) DeepForget(project, text string) string {
	j := &join{ts: tj.TS, id: tj.ID, testEndpoint: tj.TestEndpoint}
	return j.deepForget(context.Background(), text)
}

// eventRange is the stretch of a session's events a deep forget takes:
// replies first..last, with the turn boundaries around them.
type eventRange struct {
	first, last int // reply numbers, inclusive
}

// deepForget takes the conversation around text out of the live session.
// It reports what it did, in words for the person.
func (j *join) deepForget(ctx context.Context, text string) string {
	events := layout(j.ts.Entries(), j.id)
	if len(events) == 0 {
		return ""
	}
	// replies[i] holds the indexes of events that belong to reply i
	// (the reply's own events and the results that answer it); prompts
	// stand alone, numbered by where they sit.
	var replies [][]int
	var prompts []int
	for i := range events {
		switch events[i].kind {
		case evPrompt:
			prompts = append(prompts, i)
		case evSaid, evCall:
			for len(replies) <= events[i].reply {
				replies = append(replies, nil)
			}
			replies[events[i].reply] = append(replies[events[i].reply], i)
		}
	}
	if len(replies) == 0 {
		return ""
	}
	lower := strings.ToLower(text)

	// 1. Match: the replies whose text holds the forgotten text.
	matched := map[int]bool{}
	for r, idxs := range replies {
		for _, i := range idxs {
			if strings.Contains(strings.ToLower(events[i].text), lower) {
				matched[r] = true
				break
			}
		}
	}
	if len(matched) == 0 {
		return ""
	}

	// 2a. Widen temporally: a match takes its whole turn — from the
	// prompt that began it (or the turn's first event after the last
	// prompt before) to the reply before the next prompt.
	taken := map[int]bool{}
	for r := range matched {
		taken[r] = true
	}
	ranges := mergeReplies(taken)

	// 2b. Widen contextually: the events within deepWindow replies of a
	// taken range are put to the model, which says whether each belongs
	// to the same conversation. One round of widening; the model sees
	// the text asked about and the event's words.
	if extra := j.widen(ctx, events, replies, ranges, text); len(extra) > 0 {
		for _, r := range extra {
			taken[r] = true
		}
		ranges = mergeReplies(taken)
	}

	// 3. Cut: each range leaves the view, by slide where the session
	// stands in a frame, by rewrite where it does not. The turn's prompt
	// goes with each range: prompts of the cut's own turn are spared by
	// the view's pop rule only for a pop, so a slide takes them, which
	// is what a person wants forgotten — their words about the thing.
	ranges = widenToTurns(events, prompts, ranges)
	told := j.cutRanges(events, prompts, replies, ranges, text)
	return told
}

// mergeReplies turns a set of reply numbers into contiguous ranges.
func mergeReplies(taken map[int]bool) []eventRange {
	var nums []int
	for r := range taken {
		nums = append(nums, r)
	}
	sort.Ints(nums)
	var out []eventRange
	for _, r := range nums {
		if len(out) > 0 && r == out[len(out)-1].last+1 {
			out[len(out)-1].last = r
			continue
		}
		out = append(out, eventRange{first: r, last: r})
	}
	return out
}

// widenToTurns stretches each range over whole turns: from the first
// event after the last prompt before the range's first reply, to the
// event before the next prompt after its last reply.
func widenToTurns(events []event, prompts []int, ranges []eventRange) []eventRange {
	for k := range ranges {
		lo, hi := ranges[k].first, ranges[k].last
		// The range's first reply is the first of its turn: the prompt
		// before it began the turn, and stays taken with the range (the
		// slide's cut starts before the turn's prompt; the rewrite takes
		// the prompt's words). Only the end needs working out: the range
		// ends before the next prompt after its last reply's last event.
		lastIdx := replyLast(events, hi)
		end := lastIdx
		for _, p := range prompts {
			if p > lastIdx {
				end = p - 1
				break
			}
		}
		// The last is whatever the events through end name, but never
		// below the range's own last: the prompt that ends the turn
		// belongs to the next one.
		ranges[k].first = lo
		if last := replyOfIndex(events, end); last > ranges[k].last {
			ranges[k].last = last
		}
	}
	return ranges
}

// replyFirst is the index of the first event of reply r.
func replyFirst(events []event, r int) int {
	for i := range events {
		if (events[i].kind == evSaid || events[i].kind == evCall) && events[i].reply == r {
			return i
		}
	}
	return len(events) - 1
}

// replyLast is the index of the last event of reply r.
func replyLast(events []event, r int) int {
	last := replyFirst(events, r)
	for i := last; i < len(events); i++ {
		if (events[i].kind == evSaid || events[i].kind == evCall) && events[i].reply == r {
			last = i
			continue
		}
		if i > last {
			break
		}
	}
	return last
}

// replyOfIndex is the reply an event index belongs to, prompts counted
// with the reply they precede; -1 for nothing.
func replyOfIndex(events []event, i int) int {
	if i < 0 || i >= len(events) {
		return -1
	}
	for ; i >= 0; i-- {
		if events[i].kind == evSaid || events[i].kind == evCall {
			return events[i].reply
		}
	}
	return -1
}

// widen asks the session's model about the events near what is taken:
// each candidate is one question, batched into one request. It returns
// the replies to take in addition.
func (j *join) widen(ctx context.Context, events []event, replies [][]int, ranges []eventRange, text string) []int {
	near := map[int]bool{}
	for _, rg := range ranges {
		for r := rg.first - deepWindow; r <= rg.last+deepWindow; r++ {
			if r >= 0 && r < len(replies) && !near[r] {
				near[r] = true
			}
		}
	}
	for _, rg := range ranges {
		for r := rg.first; r <= rg.last; r++ {
			delete(near, r)
		}
	}
	if len(near) == 0 {
		return nil
	}
	var nums []int
	for r := range near {
		nums = append(nums, r)
	}
	sort.Ints(nums)
	var asks []ask
	for _, r := range nums {
		asks = append(asks, ask{r, replyText(events, replies, r)})
	}
	yes := classify(ctx, j.endpoint(), text, asks)
	var out []int
	for _, r := range yes {
		out = append(out, r)
	}
	return out
}

// replyText is the words of a reply, for the model to judge: its own
// words and its calls', trimmed to what a question can hold.
func replyText(events []event, replies [][]int, r int) string {
	if r < 0 || r >= len(replies) {
		return ""
	}
	var parts []string
	for _, i := range replies[r] {
		if t := strings.TrimSpace(events[i].text); t != "" {
			parts = append(parts, t)
		}
	}
	out := strings.Join(parts, "\n")
	if len(out) > 800 {
		out = out[:800]
	}
	return out
}

// endpoint is where the session's model is reached: a test's override,
// the agent model's address, or the local one when the agent does not
// exist yet.
func (j *join) endpoint() string {
	if j.testEndpoint != "" {
		return j.testEndpoint
	}
	if j.s != nil && j.s.Agent != nil {
		if a := j.s.Agent(); a != nil {
			if addr := a.Model().Address; addr != "" {
				return addr
			}
		}
	}
	return "http://127.0.0.1:8080"
}

// ask is one candidate reply put to the model: its number and its words.
type ask struct {
	reply int
	text  string
}

// classify puts the candidate replies to the model in one request and
// returns the replies it took. A model that cannot be reached takes
// nothing: temporal widening stands alone.
func classify(ctx context.Context, endpoint, text string, asks []ask) []int {
	if len(asks) == 0 {
		return nil
	}
	var lines []string
	for _, a := range asks {
		lines = append(lines, fmt.Sprintf("[%d] %s", a.reply, strings.ReplaceAll(a.text, "\n", " ")))
	}
	prompt := fmt.Sprintf(`The text %q is being removed from a conversation. Below are replies from near it, numbered. Which of them belong to the same conversation or topic as the text? Answer with the numbers only, separated by spaces, or "none".

%s`, text, strings.Join(lines, "\n"))
	body, _ := json.Marshal(map[string]any{
		"model": "glm-5.3-flash",
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"max_tokens": 100,
	})
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimSuffix(endpoint, "/")+"/v1/chat/completions", strings.NewReader(string(body)))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.NewDecoder(resp.Body).Decode(&out) != nil || len(out.Choices) == 0 {
		return nil
	}
	var yes []int
	for _, f := range strings.Fields(out.Choices[0].Message.Content) {
		f = strings.Trim(f, "[],")
		var n int
		if _, err := fmt.Sscanf(f, "%d", &n); err != nil {
			continue
		}
		for _, a := range asks {
			if a.reply == n {
				yes = append(yes, n)
				break
			}
		}
	}
	return yes
}

// cutRanges takes each range out of the view. A slide cuts from AFTER the
// anchor's round to BEFORE the reply the cut ends before, so the anchor is
// the reply BEFORE the range and Until the reply AFTER it: the range's own
// replies are what leaves. A range at the very start or end of the session
// has no bounding reply on one side, and a session in no frame slides
// nothing; those ranges are rewritten to the mark instead. It returns what
// to tell the person.
func (j *join) cutRanges(events []event, prompts []int, replies [][]int, ranges []eventRange, text string) string {
	if len(ranges) == 0 {
		return ""
	}
	var slides []transcript.Entry
	var rewrite []eventRange
	for _, rg := range ranges {
		anchor, until := "", ""
		if rg.first > 0 {
			anchor = j.uuidOfReply(events, replies, rg.first-1)
		}
		if rg.last+1 < len(replies) {
			until = j.uuidOfReply(events, replies, rg.last+1)
		}
		if anchor != "" && until != "" {
			slides = append(slides, transcript.Entry{
				Type:   transcript.TypeFrame,
				Op:     transcript.OpSlide,
				Frame:  "", // the rounds before the first frame, or the frame the session stands in, per the view's rule
				Anchor: anchor,
				Until:  until,
			})
			continue
		}
		rewrite = append(rewrite, rg)
	}
	if len(slides) > 0 {
		if _, err := j.ts.AppendAll(slides...); err == nil {
			j.reload()
			told := fmt.Sprintf("Forgotten deeply: %d conversation range(s) around %q left the view (%d slide(s) recorded)", len(slides), text, len(slides))
			if len(rewrite) > 0 {
				j.rewriteRanges(events, prompts, rewrite)
				told += fmt.Sprintf("; %d range(s) at the session's edge were rewritten to the mark", len(rewrite))
			}
			return told + "."
		}
	}
	j.rewriteRanges(events, prompts, ranges)
	return fmt.Sprintf("Forgotten deeply: %d conversation range(s) around %q rewritten out of the session's file and view.", len(ranges), text)
}

// rewriteRanges takes the words of a session's ranges out of the file and
// the view: the text of every event in the range's turn — the prompt that
// began it, the replies, the results — becomes the redacted mark, by the
// scrubber the literal pass uses. A slide would have taken the same rows.
func (j *join) rewriteRanges(events []event, prompts []int, ranges []eventRange) {
	e := gnovm.MemErasure{Texts: map[string]string{}}
	for _, rg := range ranges {
		// The range's event span: from the prompt that began the turn of
		// its first reply (or that reply itself) to the last event of its
		// last reply.
		start := replyFirst(events, rg.first)
		for _, p := range prompts {
			if p < start {
				start = p
			}
		}
		end := replyLast(events, rg.last)
		for i := start; i <= end && i < len(events); i++ {
			if t := strings.TrimSpace(events[i].text); len(t) >= minErased {
				e.Texts[t] = redactedMark
			}
		}
	}
	if len(e.Texts) == 0 {
		return
	}
	j.scrubVisible(context.Background(), e)
}

// uuidOfReply is the entry UUID of the first event of reply r, for a
// slide's anchor.
func (j *join) uuidOfReply(events []event, replies [][]int, r int) string {
	if r < 0 || r >= len(replies) || len(replies[r]) == 0 {
		return ""
	}
	return events[replies[r][0]].uuid
}
