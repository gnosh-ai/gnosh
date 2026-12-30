package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// llamaCpp is a chat-completions provider that talks to llama.cpp's own
// server (llama-server). What it adds to the plain format is in
// llamaFields; besides that it can ask the server how big a model's
// context is and how many tokens a prompt takes.
type llamaCpp struct{ openAI }

var (
	_ core.Provider     = (*llamaCpp)(nil)
	_ core.ModelLister  = (*llamaCpp)(nil)
	_ core.TokenCounter = (*llamaCpp)(nil)
)

// llamaFields writes the request fields that are llama.cpp's own.
func (o *openAI) llamaFields(body obj, req *core.Request) {
	// The server keeps the last prompt's state and only reads what
	// changed since. It is the server's default; saying it costs nothing
	// and holds if a server was started with the default switched off.
	body["cache_prompt"] = true

	// Thinking is set through the chat template, which is where
	// llama.cpp's models take it from: an on/off thinker such as Qwen
	// reads enable_thinking, a model with levels such as gpt-oss reads
	// reasoning_effort, and each ignores the other's.
	kwargs := obj{}
	switch req.Thinking.Mode {
	case "on":
		kwargs["enable_thinking"] = true
	case "off":
		kwargs["enable_thinking"] = false
	}
	if req.Thinking.Effort != "" {
		kwargs["reasoning_effort"] = req.Thinking.Effort
		delete(body, "reasoning_effort")
	}
	if len(kwargs) > 0 {
		body["chat_template_kwargs"] = kwargs
	}
	// A budget for the thinking: the server ends the reasoning there, with
	// the note, and the model goes on to its answer. (A server too old to
	// know the fields thinks as long as it likes, as before.)
	if t := req.Thinking; t.BudgetTokens > 0 && t.Mode != "off" {
		body["reasoning_budget_tokens"] = t.BudgetTokens
		if t.BudgetNote != "" {
			body["reasoning_budget_message"] = t.BudgetNote
		}
	}

	// The server allows one tool call per answer unless asked for more.
	// The other two formats allow several by default, and a harness that
	// reads five files wants one turn for it, not five.
	if len(req.Tools) > 0 {
		body["parallel_tool_calls"] = true
	}
}

// Models lists the models the server has. For a server that runs one
// model, the model's ContextWindow is the context size the server runs it
// with, n_ctx in the server's /props.
//
// A server that holds several models (its "router mode") loads a model
// when a request names it, and puts the one in use out of memory to make
// room. So Models never names a model: such a server is asked for its
// list and nothing else, and the ContextWindow of its models is zero,
// which means unknown. The window of a model on such a server has to come
// from the configuration.
func (l *llamaCpp) Models(ctx context.Context) ([]core.ModelInfo, error) {
	list, err := l.modelList(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]core.ModelInfo, 0, len(list.Data))
	router := false
	for _, m := range list.Data {
		info := core.ModelInfo{ID: m.ID}
		// Only a router says whether a model is loaded, and the context
		// it is run with.
		if m.Status != nil {
			router, info.State = true, m.Status.Value
		}
		if m.ContextLength != nil {
			info.ContextWindow = m.ContextLength.count()
		}
		out = append(out, info)
	}
	// A server that runs one model lists exactly one. Anything else is
	// taken for a router: /props could only speak for one of its models.
	if router || len(out) != 1 {
		return out, nil
	}
	window, err := l.contextSize(ctx)
	if err != nil {
		return nil, err
	}
	out[0].ContextWindow = window
	return out, nil
}

// Load asks the server how busy it is: its /slots, each with whether a
// request is in it, how long that request's prompt is, how much of it has
// been read (from the cache, or worked through), and how much of its reply
// it has written (next_token's n_decoded). A server that holds
// several models answers for the one named; one that runs a single model
// takes no notice of the name. A server that keeps its slots to itself
// (--no-slots) answers with an error.
func (l *llamaCpp) Load(ctx context.Context, model string) (core.ServerLoad, error) {
	var query url.Values
	if model != "" {
		query = url.Values{"model": {model}}
	}
	body, err := l.call(ctx, http.MethodGet, l.rootEndpoint("/slots", query), nil)
	if err != nil {
		return core.ServerLoad{}, err
	}
	var slots []struct {
		Busy      bool            `json:"is_processing"`
		Prompt    *num            `json:"n_prompt_tokens"`
		Processed *num            `json:"n_prompt_tokens_processed"`
		Cached    *num            `json:"n_prompt_tokens_cache"`
		Next      json.RawMessage `json:"next_token"`
	}
	if err := json.Unmarshal(body, &slots); err != nil {
		return core.ServerLoad{}, l.fail(core.ErrBadResponse, "the server's slots cannot be read: %v", err)
	}
	var load core.ServerLoad
	for _, s := range slots {
		prompt := countOf(s.Prompt)
		load.Slots = append(load.Slots, core.SlotLoad{Busy: s.Busy, Prompt: prompt, Read: min(countOf(s.Processed)+countOf(s.Cached), prompt), Written: decoded(s.Next)})
	}
	return load, nil
}

// SaveSlot has the server write what the slot holds to the file name in
// its folder for slots (POST /slots/{slot}?action=save, with the name in
// the body), and LoadSlot has it read that file into the slot
// (action=restore). A server that was not started with --slot-save-path
// has no such folder (core.ErrNoSlotFiles).
//
// A server that holds several models takes the model from the body, and
// would load it to answer: autoload=false has it answer "model is not
// loaded" instead, so that asking never puts the model in use out
// (llama.cpp build 11714, tried on 10 December 2026; a server with one
// model takes no notice of either).
func (l *llamaCpp) SaveSlot(ctx context.Context, model string, slot int, name string) (core.SlotFile, error) {
	return l.slotFile(ctx, "save", model, slot, name)
}

// LoadSlot is SaveSlot's other half.
func (l *llamaCpp) LoadSlot(ctx context.Context, model string, slot int, name string) (core.SlotFile, error) {
	return l.slotFile(ctx, "restore", model, slot, name)
}

// slotFile asks the server to save a slot or to restore one.
func (l *llamaCpp) slotFile(ctx context.Context, action, model string, slot int, name string) (core.SlotFile, error) {
	in := map[string]any{"filename": name}
	if model != "" {
		in["model"] = model
	}
	body, err := json.Marshal(in)
	if err != nil {
		return core.SlotFile{}, err
	}
	query := url.Values{"action": {action}, "autoload": {"false"}}
	out, err := l.call(ctx, http.MethodPost, l.rootEndpoint("/slots/"+strconv.Itoa(slot), query), body)
	if err != nil {
		var pe *core.ProviderError
		if errors.As(err, &pe) && pe.Status == http.StatusNotImplemented {
			return core.SlotFile{}, core.ErrNoSlotFiles
		}
		return core.SlotFile{}, err
	}
	var res struct {
		Saved    *num `json:"n_saved"`
		Written  *num `json:"n_written"`
		Restored *num `json:"n_restored"`
		Read     *num `json:"n_read"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return core.SlotFile{}, l.fail(core.ErrBadResponse, "the server's answer about the slot cannot be read: %v", err)
	}
	if action == "save" {
		return core.SlotFile{Tokens: countOf(res.Saved), Bytes: bytesOf(res.Written)}, nil
	}
	return core.SlotFile{Tokens: countOf(res.Restored), Bytes: bytesOf(res.Read)}, nil
}

// bytesOf is a count of bytes, which may be more than a count of tokens
// can be (num.count stops at two billion).
func bytesOf(n *num) int64 {
	if n == nil || *n <= 0 {
		return 0
	}
	return int64(*n)
}

// decoded is how many tokens of its reply a slot has written, from its
// next_token: one object in older llama.cpp builds, a list of one in later
// ones. Anything else counts as none.
func decoded(next json.RawMessage) int {
	type token struct {
		Decoded *num `json:"n_decoded"`
	}
	var one token
	if json.Unmarshal(next, &one) == nil {
		return countOf(one.Decoded)
	}
	var list []token
	if json.Unmarshal(next, &list) == nil && len(list) > 0 {
		return countOf(list[0].Decoded)
	}
	return 0
}

// contextSize asks the server's /props for the context size it runs its
// model with. The question names no model. A server that has no such
// thing to say gives zero.
func (l *llamaCpp) contextSize(ctx context.Context) (int, error) {
	body, err := l.call(ctx, http.MethodGet, l.rootEndpoint("/props", nil), nil)
	if err != nil {
		var pe *core.ProviderError
		if errors.As(err, &pe) && (pe.Kind == core.ErrInvalidRequest || pe.Kind == core.ErrBadResponse) {
			return 0, nil // The server has no /props.
		}
		return 0, err
	}
	var props struct {
		Settings struct {
			NCtx *num `json:"n_ctx"`
		} `json:"default_generation_settings"`
	}
	if json.Unmarshal(body, &props) != nil {
		return 0, nil
	}
	return countOf(props.Settings.NCtx), nil
}

// ThinkingSteer asks the server how its model's thinking is steered
// (core.ThinkingTeller): it reads the chat template the server runs the
// model with, chat_template in its /props, for the names a request can set
// through chat_template_kwargs. gnosh took every model it did not know by
// name for one with an on/off switch; a model whose template has none
// (GLM-5: it opens a thought before every answer, and reads only
// reasoning_effort) then thought at its server's own effort inside the few
// tokens a side request leaves for its answer, and was cut off
// (spec/DECISIONS.md item 453). A server that holds several models is not
// asked: its /props could only speak for one of them.
func (l *llamaCpp) ThinkingSteer(ctx context.Context) (core.ThinkingSteer, bool, error) {
	list, err := l.modelList(ctx)
	if err != nil {
		return core.ThinkingSteer{}, false, err
	}
	if len(list.Data) != 1 || list.Data[0].Status != nil {
		return core.ThinkingSteer{}, false, nil
	}
	body, err := l.call(ctx, http.MethodGet, l.rootEndpoint("/props", nil), nil)
	if err != nil {
		var pe *core.ProviderError
		if errors.As(err, &pe) && (pe.Kind == core.ErrInvalidRequest || pe.Kind == core.ErrBadResponse) {
			return core.ThinkingSteer{}, false, nil // The server has no /props.
		}
		return core.ThinkingSteer{}, false, err
	}
	var props struct {
		Template string `json:"chat_template"`
	}
	if json.Unmarshal(body, &props) != nil || strings.TrimSpace(props.Template) == "" {
		return core.ThinkingSteer{}, false, nil
	}
	return steerOfTemplate(props.Template), true, nil
}

// ServerTraits asks the server what it says in its /props that bears on
// keeping a conversation's prompt the same (core.TraitTeller): whether it
// can show the model one list of tools and take calls from another
// ("prompt_tools": true, llama.cpp with the prompt_tools change), so that
// a conversation keeps the tools its prompt began with and a tool added
// since is called all the same; and whether its chat template writes a
// date it can be told (current_date, as Muse Glimmer's does at the top of
// every prompt), so that the session can tell it the day it began
// (spec/DECISIONS.md item 482); and what it does when a cut takes it back
// ("cache", item 483). A server without /props says none of it.
func (l *llamaCpp) ServerTraits(ctx context.Context) (core.ServerTraits, error) {
	body, err := l.call(ctx, http.MethodGet, l.rootEndpoint("/props", nil), nil)
	if err != nil {
		var pe *core.ProviderError
		if errors.As(err, &pe) && (pe.Kind == core.ErrInvalidRequest || pe.Kind == core.ErrBadResponse) {
			return core.ServerTraits{}, nil // The server has no /props.
		}
		return core.ServerTraits{}, err
	}
	var props struct {
		PromptTools bool            `json:"prompt_tools"`
		Template    string          `json:"chat_template"`
		Cache       json.RawMessage `json:"cache"`
	}
	if json.Unmarshal(body, &props) != nil {
		return core.ServerTraits{}, nil
	}
	return core.ServerTraits{
		PromptTools: props.PromptTools,
		CurrentDate: strings.Contains(props.Template, "current_date"),
		Cache:       cacheTraits(props.Cache),
	}, nil
}

// cacheTraits reads the cache of a /props: {"marks": how many, "move": true
// or false, "carry": true or false}, without marks when the model needs no
// save points. Anything else says nothing.
func cacheTraits(raw json.RawMessage) *core.CacheTraits {
	var said *struct {
		Marks *num  `json:"marks"`
		Move  *bool `json:"move"`
		Carry bool  `json:"carry"`
	}
	if json.Unmarshal(raw, &said) != nil || said == nil || said.Move == nil {
		return nil
	}
	out := &core.CacheTraits{Marks: -1, Move: *said.Move, Carry: said.Carry}
	if said.Marks != nil {
		out.Marks = countOf(said.Marks)
	}
	return out
}

// steerOfTemplate reads a chat template for how it steers thinking: whether
// it reads enable_thinking, which of the levels low, medium and high it
// holds reasoning_effort against (as words in quotes), and whether it
// writes or reads a thought at all.
func steerOfTemplate(template string) core.ThinkingSteer {
	s := core.ThinkingSteer{Off: strings.Contains(template, "enable_thinking")}
	if strings.Contains(template, "reasoning_effort") {
		for _, level := range []string{"low", "medium", "high"} {
			if strings.Contains(template, "'"+level+"'") || strings.Contains(template, `"`+level+`"`) {
				s.Efforts = append(s.Efforts, level)
			}
		}
	}
	s.Thinks = s.Off || strings.Contains(template, "reasoning_effort") ||
		strings.Contains(template, "<think>") || strings.Contains(template, "reasoning_content")
	return s
}

// CountTokens asks the server how many tokens req's prompt takes, without
// running it.
//
// The server has an endpoint for exactly that, which takes the same body
// as a chat completion: /v1/chat/completions/input_tokens. A server built
// before that endpoint existed answers 404; then the count is made from
// two older endpoints instead, /apply-template, which renders the prompt
// the chat template would build, and /tokenize, which splits it into
// tokens. That count leaves out what the template does not render as
// text, images above all.
func (l *llamaCpp) CountTokens(ctx context.Context, req *core.Request) (int, error) {
	if req == nil {
		return 0, l.fail(core.ErrInvalidRequest, "there is no request to count")
	}
	send := l.prepared(req)
	for {
		n, err := l.countTokens(ctx, send)
		if err == nil {
			return n, nil
		}
		// A server that takes no images, or could not read one, has the
		// request counted, and from now on sent, without them (images.go).
		next, again := l.afterImageError(req, send, err)
		if !again {
			return n, err
		}
		send = next
	}
}

// countTokens is CountTokens for the request as it is.
func (l *llamaCpp) countTokens(ctx context.Context, req *core.Request) (int, error) {
	chat, err := l.chatBody(req, l.thinkingField(req.Model), false)
	if err != nil {
		return 0, err
	}
	body, err := l.encodeBody(chat, req)
	if err != nil {
		return 0, err
	}

	answer, err := l.call(ctx, http.MethodPost, l.endpoint("/chat/completions/input_tokens", nil), body)
	if err == nil {
		var counted struct {
			InputTokens *num `json:"input_tokens"`
		}
		if json.Unmarshal(answer, &counted) != nil || counted.InputTokens == nil {
			e := l.fail(core.ErrBadResponse, "the server's token count cannot be read")
			e.Body = string(clip(answer, bodyStart))
			return 0, e
		}
		return counted.InputTokens.count(), nil
	}
	var pe *core.ProviderError
	if !errors.As(err, &pe) || pe.Status != http.StatusNotFound {
		return 0, err
	}

	answer, err = l.call(ctx, http.MethodPost, l.rootEndpoint("/apply-template", nil), body)
	if err != nil {
		return 0, err
	}
	var rendered struct {
		Prompt *string `json:"prompt"`
	}
	if json.Unmarshal(answer, &rendered) != nil || rendered.Prompt == nil {
		e := l.fail(core.ErrBadResponse, "the prompt the server rendered cannot be read")
		e.Body = string(clip(answer, bodyStart))
		return 0, e
	}
	ask := obj{"content": *rendered.Prompt}
	if req.Model != "" {
		ask["model"] = req.Model // A server with several models needs to know whose tokens.
	}
	body, err = encodeJSON(ask)
	if err != nil {
		return 0, l.fail(core.ErrInvalidRequest, "the request cannot be written as JSON: %v", err)
	}
	answer, err = l.call(ctx, http.MethodPost, l.rootEndpoint("/tokenize", nil), body)
	if err != nil {
		return 0, err
	}
	var tokens struct {
		Tokens []json.RawMessage `json:"tokens"`
	}
	if json.Unmarshal(answer, &tokens) != nil {
		e := l.fail(core.ErrBadResponse, "the server's token list cannot be read")
		e.Body = string(clip(answer, bodyStart))
		return 0, e
	}
	return len(tokens.Tokens), nil
}

// breakControlIn makes harmless the control text in everything of body
// that the server puts into the prompt: every message's content, thinking
// and tool calls' arguments, and the tools' descriptions and parameters,
// every string of their schemas, keys included (an MCP server writes
// those). A llama.cpp server reads control text wherever it stands in a
// prompt, quoted text included: a special token (ChatML's <|im_end|>,
// Qwen's <|vision_start|>, a template's <tool_call>, <think> or
// <｜User｜>), and on a server with a projector (--mmproj), the marker it
// puts where an image goes, <__media with a suffix it makes up as it
// starts. Quoted in a message (a file a tool read, a page it fetched) the
// first ends the message or starts another, and the second makes the
// server refuse the whole request ("number of media markers in text
// exceeds number of bitmaps"). What makes it harmless is prompt.Defuse,
// the one the loop puts on what tools return: a zero-width space after the
// "<", which the server then reads as plain text and a model reads past.
// Arguments the model writes back with one are cleaned of it before any
// tool runs. What gnosh puts in the system prompt (the person's
// instruction files among it) and in tools' specs reaches the server only
// this way.
func breakControlIn(body obj) {
	msgs, _ := body["messages"].([]obj)
	for _, m := range msgs {
		for _, k := range []string{"content", "reasoning_content"} {
			switch c := m[k].(type) {
			case string:
				m[k] = prompt.Defuse(c)
			case []obj:
				for _, part := range c {
					if t, ok := part["text"].(string); ok {
						part["text"] = prompt.Defuse(t)
					}
				}
			}
		}
		calls, _ := m["tool_calls"].([]obj)
		for _, call := range calls {
			if fn, ok := call["function"].(obj); ok {
				if a, ok := fn["arguments"].(string); ok {
					fn["arguments"] = defuseJSONText(a)
				}
			}
		}
	}
	for _, key := range []string{"tools", "prompt_tools"} {
		tools, _ := body[key].([]obj)
		for _, t := range tools {
			fn, ok := t["function"].(obj)
			if !ok {
				continue
			}
			if d, ok := fn["description"].(string); ok {
				fn["description"] = prompt.Defuse(d)
			}
			if s, ok := fn["parameters"].(json.RawMessage); ok {
				fn["parameters"] = json.RawMessage(defuseJSONText(string(s)))
			}
		}
	}
}

// defuseJSONText is prompt.Defuse for JSON text: every string in it, keys
// included, read with its escapes, so that a "<" written as \u003c is
// seen too. Text that is not JSON is defused as it stands.
func defuseJSONText(s string) string {
	if out, ok := prompt.RewriteJSONStrings(json.RawMessage(s), prompt.Defuse, prompt.MayHoldControl); ok {
		return string(out)
	}
	return prompt.Defuse(s)
}
