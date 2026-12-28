package core

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"slices"
)

// ToolSpec is what a model is told about a tool: its name, what it is for,
// and the JSON Schema of the arguments it takes.
type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`

	// CanWait says that a conversation whose prompt began without the tool
	// can go on without it until its prompt is made anew, where a tool more
	// would have the model's server read all of it again (Agent.ShowTools).
	CanWait bool `json:"-"`
}

// Thinking says how much a model should reason before it answers. The zero
// value leaves it to the model.
type Thinking struct {
	// Mode is "" (the model's default), "off" or "on".
	Mode string
	// BudgetTokens caps the reasoning, for providers that take a budget.
	// Zero means the provider's default.
	BudgetTokens int
	// BudgetNote is what a provider that can (llama.cpp's server) puts at
	// the end of the reasoning when BudgetTokens runs out, so the model
	// knows why its thinking ended. Empty means nothing is put there.
	BudgetNote string
	// Effort is "low", "medium" or "high", for providers that take a level.
	// Empty means the provider's default.
	Effort string
}

// Request is one call to a model.
type Request struct {
	// Model is the provider's name for the model.
	Model string

	// System is the system prompt, in parts ordered from the part that
	// changes least to the part that changes most. A provider with prompt
	// caching may cache up to a part boundary; others join the parts with
	// blank lines.
	System []string

	// Messages is the conversation so far. It starts with a user message,
	// roles alternate, no message or text block is empty, and every
	// tool_use block in an assistant message is answered by exactly one
	// tool_result block in the user message that follows, where the
	// tool_result blocks come before any other block.
	Messages []Message

	// Tools is what the model may call.
	Tools []ToolSpec

	// PromptTools, when not nil, is what the prompt shows of the tools in
	// place of Tools: a conversation that keeps its prompt the same from
	// one gnosh to the next shows the tools it began with, while Tools
	// says what may be called now. Empty shows none. It is set only for a
	// provider whose server takes it (TraitTeller, PromptTools).
	PromptTools []ToolSpec

	// MaxTokens caps the answer. Zero means the provider's default.
	MaxTokens int

	// Temperature and TopP are left to the provider when nil.
	Temperature *float64
	TopP        *float64

	// Stop lists strings that end the answer when the model writes one.
	Stop []string

	Thinking Thinking

	// ThinkingFrom asks a ThinkingResender to leave out the thinking of the
	// messages before this one, by its place in Messages: there is no room for it.
	ThinkingFrom int

	// Extra holds provider-specific fields, merged into the request body as
	// they are. Fields set here win over the ones the provider would write.
	Extra map[string]any
}

// EventType says what a stream Event carries.
type EventType string

const (
	// EventTextDelta carries the next piece of the answer in Text.
	EventTextDelta EventType = "text_delta"
	// EventThinkingDelta carries the next piece of reasoning in Text.
	EventThinkingDelta EventType = "thinking_delta"
	// EventThinkingSignature closes the reasoning that came before it and
	// carries its Signature, its Opaque payload, or both.
	EventThinkingSignature EventType = "thinking_signature"
	// EventToolUseStart opens a tool call: ID and Name are set.
	EventToolUseStart EventType = "tool_use_start"
	// EventToolUseDelta carries, in Text, the next piece of the JSON
	// arguments of the call named by ID.
	EventToolUseDelta EventType = "tool_use_delta"
	// EventToolUseStop says the arguments of the call named by ID are
	// complete. A provider may leave it out; the end of the stream closes
	// every open call.
	EventToolUseStop EventType = "tool_use_stop"
	// EventUsage carries the request's token counts so far in Usage. Each
	// one replaces the one before.
	EventUsage EventType = "usage"
	// EventStop is the last event of a stream that ended well. StopReason
	// says why the model stopped.
	EventStop EventType = "stop"
)

// Event is one step of a streamed answer.
type Event struct {
	Type       EventType
	Text       string
	ID         string
	Name       string
	Signature  string
	Opaque     string
	Usage      Usage
	StopReason StopReason
}

// StopReason says why a model stopped writing.
type StopReason string

const (
	// StopEndTurn: the model finished what it had to say.
	StopEndTurn StopReason = "end_turn"
	// StopToolUse: the model asked for tools and waits for their results.
	StopToolUse StopReason = "tool_use"
	// StopMaxTokens: the answer hit the token cap and is cut short.
	StopMaxTokens StopReason = "max_tokens"
	// StopSequence: the model wrote one of the request's stop strings.
	StopSequence StopReason = "stop_sequence"
	// StopRefusal: the provider withheld the answer.
	StopRefusal StopReason = "refusal"
	// StopCancelled: the reply was cut off by the person or by gnosh being
	// stopped. No provider sends this; the harness records it for a reply
	// it did not let finish.
	StopCancelled StopReason = "cancelled"
	// StopError: the provider failed while the reply was being written. No
	// provider sends this either; the harness records it beside what had
	// arrived.
	StopError StopReason = "error"
)

// Usage counts the tokens of one request. The whole prompt is
// InputTokens + CacheReadTokens + CacheWriteTokens.
type Usage struct {
	// InputTokens is the part of the prompt the provider read fresh.
	InputTokens int `json:"input_tokens"`
	// OutputTokens is what the model wrote, reasoning included.
	OutputTokens int `json:"output_tokens"`
	// CacheReadTokens is the part of the prompt served from the provider's
	// cache.
	CacheReadTokens int `json:"cache_read_tokens,omitempty"`
	// CacheWriteTokens is the part of the prompt newly written to the cache.
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
}

// PromptTokens is the size of the whole prompt.
func (u Usage) PromptTokens() int {
	return u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// Provider is a model service: something that takes a Request and streams
// back an answer.
type Provider interface {
	// Name is the name the provider was configured under.
	Name() string

	// Stream sends req and yields the answer's events in order. The
	// sequence ends after an EventStop, or by yielding a non-nil error (a
	// *ProviderError where the provider is at fault) as its last pair.
	// Cancelling ctx stops the request and ends the sequence with ctx's
	// error. Stream does not retry; the caller decides that.
	Stream(ctx context.Context, req *Request) iter.Seq2[Event, error]
}

// ModelInfo describes one model a provider serves.
type ModelInfo struct {
	// ID is the provider's name for the model.
	ID string
	// ContextWindow is how many tokens the model can read at once. Zero
	// means unknown.
	ContextWindow int
	// MaxOutput is the most tokens the model writes in one answer. Zero
	// means unknown.
	MaxOutput int
	// State is whether the server has the model loaded, as a server that
	// loads and unloads models says it ("loaded", "unloaded"; llama.cpp's
	// router): a switch to one not loaded waits while it is loaded. Empty
	// means the server does not say.
	State string
}

// ModelLister is a Provider that can say which models it serves.
type ModelLister interface {
	Models(ctx context.Context) ([]ModelInfo, error)
}

// ServerLoad is what a model server says of its work at a moment: each of
// its slots (the requests it can work on side by side), and what is in it.
type ServerLoad struct {
	Slots []SlotLoad
}

// SlotLoad is one slot of a model server.
type SlotLoad struct {
	// Busy says a request is in it.
	Busy bool
	// Prompt is how many tokens the prompt of that request is, and Read
	// how many of them the server has read so far, a cache's included.
	// Some servers count a prompt only as far as they have read it, while
	// they read (llama.cpp's builds of late 2026: Prompt is then Read and
	// the batch in hand), and the reply's tokens with it after.
	Prompt, Read int
	// Replying says the request has begun its reply: the server is done
	// reading its prompt and writes. A server that does not say leaves it
	// false.
	Replying bool
}

// Holding returns the slot that holds a conversation of about n tokens:
// the one slot at rest whose count is Near n, among the slots only names
// when it names any. It returns -1 when no slot is, or more than one,
// since a server does not say whose conversation a slot holds.
func (l ServerLoad) Holding(n int, only ...int) int {
	found := -1
	for i, s := range l.Slots {
		if s.Busy || !Near(s.Prompt, n) || len(only) > 0 && !slices.Contains(only, i) {
			continue
		}
		if found >= 0 {
			return -1
		}
		found = i
	}
	return found
}

// Near reports whether a model server's count of a conversation is a
// client's count n of it, as near as two counts of one thing are: they
// tokenize differently, and a slot holds the last reply too (Slack).
func Near(count, n int) bool {
	d := count - n
	if d < 0 {
		d = -d
	}
	return d <= Slack(n)
}

// Slack is how far a model server's count of a conversation may stand from
// a client's count n of it and still be taken for it: a quarter, and 500
// tokens at least.
func Slack(n int) int {
	return max(n/4, 500)
}

// LoadReporter is a Provider whose server can say how busy it is, for the
// person waiting on it: a model server on a machine of one's own may be
// reading a long prompt, or answering someone else.
type LoadReporter interface {
	Load(ctx context.Context, model string) (ServerLoad, error)
}

// SlotKeeper is a Provider whose server can write what one of its slots
// holds to its own disk, and read it back into a slot: a model server on a
// machine of one's own that was started for it (llama.cpp's
// --slot-save-path). What the server has read of a conversation then
// outlives the server: one that is started again reads the file in
// seconds, where reading the conversation anew takes minutes.
//
// name is a plain file name, which the server puts in its own folder. A
// server that holds several models is asked for the one named, and is not
// made to load it: one that does not hold it answers with an error. A
// server writes a slot only when the slot is idle, and one that reads a
// file it cannot use empties the slot it was to read it into.
type SlotKeeper interface {
	SaveSlot(ctx context.Context, model string, slot int, name string) (SlotFile, error)
	LoadSlot(ctx context.Context, model string, slot int, name string) (SlotFile, error)
}

// SlotFile is what a server says of a slot it wrote to its disk or read
// from it: how many tokens the slot holds, and how many bytes the file is.
type SlotFile struct {
	Tokens int
	Bytes  int64
}

// ErrNoSlotFiles is what a SlotKeeper returns for a server that was not
// started to keep slots on its disk.
var ErrNoSlotFiles = errors.New("the model server was not started to keep its slots on disk")

// ImageDropper is a Provider that may leave a request's images out,
// because its server said it cannot take them: it then sends each as a
// line saying it was left out.
type ImageDropper interface {
	// LeavesOutImages reports whether it does so now for model.
	LeavesOutImages(model string) bool
}

// ThinkingResender is a Provider that may send the model its own thinking back.
type ThinkingResender interface {
	// ThinkingFrom returns where in req's messages the thinking begins that
	// goes back to the model with them: their number, when none does.
	ThinkingFrom(req *Request) int
}

// ThinkingSteer says how a model's thinking is steered, as its server can
// tell from the chat template it runs the model with.
type ThinkingSteer struct {
	// Off says the template has a switch that turns thinking off: it reads
	// enable_thinking.
	Off bool
	// Efforts are the levels of effort the template names, the least first:
	// those of low, medium and high that it holds reasoning_effort against.
	Efforts []string
	// Thinks says the template writes or reads a thought at all. With no
	// switch that turns it off, such a model thinks before every answer.
	Thinks bool
}

// ThinkingTeller is a Provider that can say how its model's thinking is
// steered (spec/DECISIONS.md item 453). A model that has no switch for it
// thinks whatever a request says, inside whatever room the request leaves
// for the answer.
type ThinkingTeller interface {
	// ThinkingSteer asks. ok is false when the server cannot say: one that
	// holds several models, or one that shows no template.
	ThinkingSteer(ctx context.Context) (steer ThinkingSteer, ok bool, err error)
}

// ServerTraits is what a model server says of itself that bears on keeping
// a conversation's prompt the same from one request to the next.
type ServerTraits struct {
	// PromptTools says the server can show the model one list of tools
	// (Request.PromptTools) and take calls from another (Request.Tools).
	PromptTools bool
	// CurrentDate says the server's chat template writes a date it can be
	// told (the current_date template argument), today's when it is not.
	CurrentDate bool
	// Cache is what the server says of going back into a prompt it has read,
	// or nil when it says nothing of it.
	Cache *CacheTraits
}

// CacheTraits is what a model server says it does when a request cuts back
// the prompt of the one before it (spec/DECISIONS.md item 483).
type CacheTraits struct {
	// Marks is how many cut points of a conversation (Block.CutPoint) it
	// keeps a save point at: 0 when that is turned off, and -1 when its model
	// needs none, because it can go back to any place.
	Marks int
	// Move says that the server can move what follows a cut to its new place
	// (cacheReuse), and Carry that the save points in it come along.
	Move, Carry bool
}

// TraitTeller is a Provider whose server can say its ServerTraits.
type TraitTeller interface {
	// ServerTraits asks; the zero traits with no error when the server
	// cannot say.
	ServerTraits(ctx context.Context) (ServerTraits, error)
}

// TokenCounter is a Provider that can count a request's prompt tokens
// without running it.
type TokenCounter interface {
	CountTokens(ctx context.Context, req *Request) (int, error)
}
