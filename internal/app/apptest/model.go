// Package apptest is what the tests of the program are run against: a
// model server that answers from a script and remembers what it was sent,
// and a folder tree with a home directory of its own, so that a test never
// touches the real one and never reaches the network.
//
// It is used by the tests of internal/app, which run the program through
// app.Main, and by the tests at the root of the repository, which run the
// real binary as a subprocess.
package apptest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Call is a tool call in a scripted reply.
type Call struct {
	// ID is the call's id, Name the tool and Args its arguments, as the
	// JSON text a model would write.
	ID, Name, Args string
}

// Reply is one scripted answer of the model server: the reply to the chat
// request with the same number.
type Reply struct {
	// Text is the answer, Thinking the reasoning before it, and Calls the
	// tool calls after it.
	Text     string
	Thinking string
	Calls    []Call

	// Status, when not zero, makes the server answer with that HTTP
	// status and Body instead of a reply. Header is added to the answer.
	Status int
	Body   string
	Header map[string]string

	// In and Out are the token counts the server reports. With both zero
	// it reports a quarter of the bytes it was sent and of what it wrote.
	In, Out int
	// Cached is the part of In the server says came from its prompt cache
	// (usage.prompt_tokens_details.cached_tokens).
	Cached int

	// Arrived is called when the request has arrived, before anything is
	// answered.
	Arrived func()
	// Hold, when not nil, makes the server stop after the first piece of
	// the reply and wait until Hold is closed or the client goes away.
	// Gone is called when the client went away while the reply was held.
	Hold <-chan struct{}
	Gone func()
	// Cut makes the server drop the connection after the first piece.
	Cut bool
	// Finish is the finish reason: "stop" by default, or "tool_calls"
	// when the reply holds calls.
	Finish string
}

// Request is one chat request as the server received it.
type Request struct {
	// Body is the request body, byte for byte.
	Body []byte
	// JSON is the body, decoded.
	JSON map[string]any
	// Reply is what it was answered with, and In and Out the tokens the
	// server says the request and the answer are.
	Reply   Reply
	In, Out int
}

// Messages returns the request's messages.
func (r Request) Messages() []map[string]any {
	var out []map[string]any
	list, _ := r.JSON["messages"].([]any)
	for _, m := range list {
		if mm, ok := m.(map[string]any); ok {
			out = append(out, mm)
		}
	}
	return out
}

// Text returns the text of a message of the request: its content when
// that is a string, and the text parts of it joined otherwise.
func Text(msg map[string]any) string {
	switch c := msg["content"].(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, p := range c {
			if pm, ok := p.(map[string]any); ok {
				if s, ok := pm["text"].(string); ok {
					parts = append(parts, s)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// Model is a chat-completions server that answers from a script.
type Model struct {
	// URL is the server's address, without a path.
	URL string

	t   testing.TB
	srv *httptest.Server

	mu       sync.Mutex
	respond  func(n int, r Request) *Reply
	script   []Reply
	next     int
	reqs     []Request
	paths    []string
	overrun  int
	window   int
	template string
	// promptTools says the server takes prompt_tools (SetPromptTools).
	promptTools bool
	models      []string
	slots       func() []Slot
	states      map[string]string
	files       func(SlotCall) (int, map[string]any)
	fileOps     []SlotCall
	// loading says that it is still loading its model (SetLoading).
	loading bool
	// keep is what the server keeps of what it reads (SetKeep), or nil.
	keep *keeper
}

// Slot is one slot of the model server, as its /slots answers: whether a
// request is in it, how many tokens its prompt is, how many of them were
// read (Processed) or taken from what it had kept (Cached), and how many
// tokens of a reply it has written.
type Slot struct {
	Busy                               bool
	Prompt, Processed, Cached, Decoded int
}

// NewModel starts a model server that answers the chat requests it is
// sent with replies, in order. It lists one model, "test-model", and
// reports a context window of 100000 tokens. It is closed when the test
// ends.
func NewModel(t testing.TB, replies ...Reply) *Model {
	m := StartModel(replies...)
	m.t = t
	t.Cleanup(m.Close)
	return m
}

// StartModel starts a model server outside a test, for trying the program
// by hand (tools/dev/scriptmodel). The caller closes it.
func StartModel(replies ...Reply) *Model {
	m := &Model{script: replies, window: 100000, models: []string{"test-model"}}
	m.srv = httptest.NewServer(http.HandlerFunc(m.serve))
	m.URL = m.srv.URL
	return m
}

// Close stops the server.
func (m *Model) Close() { m.srv.Close() }

// Respond makes f answer the requests it returns a reply for, in place
// of the script: n counts the chat requests from zero. A request f
// returns nil for is answered by the next reply of the script.
func (m *Model) Respond(f func(n int, r Request) *Reply) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.respond = f
}

// Add appends replies to the script.
func (m *Model) Add(replies ...Reply) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.script = append(m.script, replies...)
}

// SetWindow sets the context window the server reports. Zero makes it
// report none.
func (m *Model) SetWindow(tokens int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.window = tokens
}

// SetTemplate sets the chat template the server says it runs its model
// with (chat_template in its /props), by which a client learns how the
// model's thinking is steered. Until it is set, /props shows none.
func (m *Model) SetTemplate(template string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.template = template
}

// SetPromptTools makes the server say in its /props that a request may
// show one list of tools and call another (prompt_tools, the llama.cpp
// change spec/DECISIONS.md item 482 uses).
func (m *Model) SetPromptTools(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.promptTools = on
}

// SetKeep makes the server keep save points of what it reads, as k says:
// its counts say what it did not read again, its /props what it keeps
// (cache), and its /slots what each slot holds, until SetSlots says
// otherwise.
func (m *Model) SetKeep(k Keep) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.keep = &keeper{Keep: k}
}

// SetLoading makes the server answer as a llama.cpp server does while it
// loads its model: 503, whatever it is asked.
func (m *Model) SetLoading(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loading = on
}

// SetModels sets the models the server lists.
func (m *Model) SetModels(ids ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.models = ids
}

// SetSlots makes the server answer /slots, as a llama.cpp server does, with
// what f returns at that moment. Until it is set, the server has no such
// thing to say (404).
func (m *Model) SetSlots(f func() []Slot) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.slots = f
}

// SlotCall is one writing of a slot to the server's disk, or one loading
// of a slot from it, that the server was asked for.
type SlotCall struct {
	// Action is "save" or "restore", and Slot the slot's number.
	Action string
	Slot   int
	// Name is the file's name and Model the model named, both from the
	// request's body; Autoload is the request's autoload parameter.
	Name, Model, Autoload string
}

// SetSlotFiles makes the server answer the writing and loading of slots
// (POST /slots/N?action=save or restore) with the HTTP status and the
// body f returns, as a llama.cpp server started with a folder for slots
// does. Until it is set, the server answers as one that was not started
// so (501). Every such request is kept for SlotCalls either way.
func (m *Model) SetSlotFiles(f func(SlotCall) (int, map[string]any)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files = f
}

// SlotCalls returns the writings and loadings of slots asked for so far,
// in order.
func (m *Model) SlotCalls() []SlotCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]SlotCall(nil), m.fileOps...)
}

// SetStates makes the server list its models as one that holds several
// does: each with whether it is loaded ("loaded", "unloaded"), by id.
func (m *Model) SetStates(states map[string]string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.states = states
}

// Requests returns the chat requests received so far, in order.
func (m *Model) Requests() []Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Request(nil), m.reqs...)
}

// Paths returns every path the server was asked for, in order, each with
// its method: "GET /v1/models".
func (m *Model) Paths() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.paths...)
}

// Done fails the test unless the script was used to its end and no
// request came after it.
func (m *Model) Done() {
	m.t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.next < len(m.script) {
		m.t.Errorf("the model gave %d of the %d replies of its script (it was sent %d requests)", m.next, len(m.script), len(m.reqs))
	}
	if m.overrun > 0 {
		m.t.Errorf("the model was sent %d requests more than the script has replies for", m.overrun)
	}
}

func (m *Model) serve(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	m.paths = append(m.paths, r.Method+" "+r.URL.Path)
	window, models := m.window, append([]string(nil), m.models...)
	template := m.template
	promptTools := m.promptTools
	slots, states := m.slots, m.states
	loading := m.loading
	var cache map[string]any
	if k := m.keep; k != nil {
		cache = k.props()
		if slots == nil {
			slots = m.kept
		}
	}
	m.mu.Unlock()
	switch {
	case loading:
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": map[string]any{"message": "Loading model", "type": "unavailable_error", "code": 503}})
	case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
		var data []map[string]any
		for _, id := range models {
			entry := map[string]any{"id": id, "object": "model"}
			if state, ok := states[id]; ok {
				entry["status"] = map[string]any{"value": state}
			}
			data = append(data, entry)
		}
		writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data})
	case r.Method == http.MethodGet && r.URL.Path == "/slots" && slots != nil:
		list := []map[string]any{}
		for i, s := range slots() {
			list = append(list, map[string]any{
				"id": i, "is_processing": s.Busy, "n_prompt_tokens": s.Prompt,
				"n_prompt_tokens_processed": s.Processed, "n_prompt_tokens_cache": s.Cached,
				"next_token": []any{map[string]any{"n_decoded": s.Decoded}},
			})
		}
		writeJSON(w, http.StatusOK, list)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/slots/"):
		var in struct {
			Filename string `json:"filename"`
			Model    string `json:"model"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &in)
		n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/slots/"))
		call := SlotCall{Action: r.URL.Query().Get("action"), Slot: n, Name: in.Filename, Model: in.Model, Autoload: r.URL.Query().Get("autoload")}
		m.mu.Lock()
		m.fileOps = append(m.fileOps, call)
		files := m.files
		m.mu.Unlock()
		if files == nil {
			writeJSON(w, http.StatusNotImplemented, map[string]any{"error": map[string]any{
				"code": 501, "message": "This server does not support slots action. Start it with `--slot-save-path`", "type": "not_supported_error"}})
			return
		}
		status, body := files(call)
		writeJSON(w, status, body)
	case r.Method == http.MethodGet && r.URL.Path == "/props":
		if window == 0 {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]any{"message": "not found", "code": 404}})
			return
		}
		props := map[string]any{"default_generation_settings": map[string]any{"n_ctx": window}}
		if template != "" {
			props["chat_template"] = template
		}
		if promptTools {
			props["prompt_tools"] = true
		}
		if cache != nil {
			props["cache"] = cache
		}
		writeJSON(w, http.StatusOK, props)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
		m.chat(w, r)
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]any{"message": "not found", "code": 404}})
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (m *Model) chat(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	req := Request{Body: body}
	_ = json.Unmarshal(body, &req.JSON)

	m.mu.Lock()
	n := len(m.reqs)
	m.reqs = append(m.reqs, req)
	var rep Reply
	var own *Reply
	if m.respond != nil {
		own = m.respond(n, req)
	}
	switch {
	case own != nil:
		rep = *own
	case m.next < len(m.script):
		rep = m.script[m.next]
		m.next++
	default:
		m.overrun++
		rep = Reply{Text: "(the scripted model has no more replies)"}
	}
	size := len(rep.Text) + len(rep.Thinking)
	for _, c := range rep.Calls {
		size += len(c.Args) + len(c.Name)
	}
	in, out, cached := rep.In, rep.Out, rep.Cached
	if in == 0 && out == 0 {
		in, out = len(body)/4, size/4+1
	}
	req.Reply, req.In, req.Out = rep, in, out
	m.reqs[n] = req
	if m.keep != nil {
		cached = m.keep.take(req).Kept
	}
	m.mu.Unlock()

	if rep.Arrived != nil {
		rep.Arrived()
	}
	for k, v := range rep.Header {
		w.Header().Set(k, v)
	}
	if rep.Status != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(rep.Status)
		text := rep.Body
		if text == "" {
			text = fmt.Sprintf(`{"error":{"message":"scripted failure","code":%d}}`, rep.Status)
		}
		_, _ = io.WriteString(w, text)
		return
	}

	model, _ := req.JSON["model"].(string)
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	send := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "data: %s\n\n", b)
		if flusher != nil {
			flusher.Flush()
		}
	}
	chunk := func(delta map[string]any, finish any) map[string]any {
		return map[string]any{
			"id": "chatcmpl-test", "object": "chat.completion.chunk", "created": 1, "model": model,
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}},
		}
	}
	held := false
	hold := func() bool {
		if held {
			return true
		}
		held = true
		if rep.Cut {
			panic(http.ErrAbortHandler)
		}
		if rep.Hold == nil {
			return true
		}
		select {
		case <-rep.Hold:
			return true
		case <-r.Context().Done():
			if rep.Gone != nil {
				rep.Gone()
			}
			return false
		}
	}

	send(chunk(map[string]any{"role": "assistant", "content": ""}, nil))
	if rep.Thinking != "" {
		send(chunk(map[string]any{"reasoning_content": rep.Thinking}, nil))
	}
	// The answer goes out in two pieces, as a stream would bring it.
	text := rep.Text
	if cut := len(text) / 2; cut > 0 {
		for cut < len(text) && text[cut]&0xC0 == 0x80 {
			cut++
		}
		send(chunk(map[string]any{"content": text[:cut]}, nil))
		if !hold() {
			return
		}
		text = text[cut:]
	}
	if text != "" {
		send(chunk(map[string]any{"content": text}, nil))
	}
	if !hold() {
		return
	}
	for i, c := range rep.Calls {
		send(chunk(map[string]any{"tool_calls": []any{map[string]any{
			"index": i, "id": c.ID, "type": "function",
			"function": map[string]any{"name": c.Name, "arguments": c.Args},
		}}}, nil))
	}
	finish := rep.Finish
	if finish == "" {
		finish = "stop"
		if len(rep.Calls) > 0 {
			finish = "tool_calls"
		}
	}
	send(chunk(map[string]any{}, finish))
	usage := map[string]any{"prompt_tokens": in, "completion_tokens": out, "total_tokens": in + out}
	if cached > 0 {
		usage["prompt_tokens_details"] = map[string]any{"cached_tokens": cached}
	}
	send(map[string]any{
		"id": "chatcmpl-test", "object": "chat.completion.chunk", "created": 1, "model": model,
		"choices": []any{},
		"usage":   usage,
	})
	fmt.Fprint(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}
