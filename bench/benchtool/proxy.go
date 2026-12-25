package main

// The metering proxy. One proxy per run, between a harness and the model
// server (llama.cpp's llama-server or vLLM, say). It:
//
//   - pins the model: "model" in every POST body becomes --model;
//   - answers GET /models and /v1/models itself, with the pinned model only
//     and a llama.cpp-style meta block (n_ctx = --window), so every harness
//     that reads it is told the same context window;
//   - forwards only chat completions and responses (with or without /v1);
//     anything else gets a 404, so nothing can load, unload or reconfigure
//     models on the server;
//   - sends Codex's free-text and grouped tools on as functions, and turns the
//     calls of them back (codextools.go), for the servers that take no other;
//   - asks for usage on streams (stream_options.include_usage);
//   - writes one JSON line per request: what was sent and what it cost.
//
// Usage:
//
//	benchtool proxy serve --listen 127.0.0.1:0 --port-file run/port \
//	    --upstream http://127.0.0.1:8080 --model qwen3.8-27b --window 65536 \
//	    --log run/proxy.jsonl [--max-tokens-cap N] [--reasoning-effort E] [--dump DIR] \
//	    [--patch-text FILE]
//	benchtool proxy summarize run/proxy.jsonl   -> one JSON object
//
// Timings: llama-server reports prompt_ms and predicted_ms (its "timings"
// block), which is GPU time per request. vLLM reports none, so for vLLM the
// proxy's own clock stands in: prompt_ms = time to the first streamed token
// (queueing plus prefill), predicted_ms = the rest (decode). Each log line
// says which ("timing": "server" or "proxy").

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var forward = map[string]string{
	"/v1/chat/completions": "/v1/chat/completions",
	"/chat/completions":    "/v1/chat/completions",
	"/v1/responses":        "/v1/responses",
	"/responses":           "/v1/responses",
}

// upstreamTimeout is how long a single read from the server may take.
const upstreamTimeout = 3600 * time.Second

// The summary (compaction) request, as gnosh sends it as the newest user
// message: its text "summary" begins "At the user's request, this
// conversation is about to be replaced by a summary". Matching "summar" alone is wrong: once a summary
// stands in for a conversation, the notes gnosh puts around it speak of it
// in every request that follows. Another harness's request is told by words
// of its own, given as a regular expression in BENCH_SUMMARY_RE (serve and
// summarize both read it).
var (
	summaryRE = summaryPattern()
	titleRE   = regexp.MustCompile(`(?i)\btitle\b`)
)

func summaryPattern() *regexp.Regexp {
	p := os.Getenv("BENCH_SUMMARY_RE")
	if p == "" {
		p = `about to be replaced by a summary`
	}
	re, err := regexp.Compile("(?i)" + p)
	if err != nil {
		fmt.Fprintf(os.Stderr, "benchtool: BENCH_SUMMARY_RE: %v\n", err)
		os.Exit(2)
	}
	return re
}

func kindOf(system, lastUser string) string {
	if summaryRE.MatchString(head(lastUser, 600)) {
		return "summary"
	}
	if titleRE.MatchString(head(system, 300)) {
		return "title"
	}
	return ""
}

func runProxy(args []string) int {
	if len(args) < 1 {
		return usageOf("proxy")
	}
	switch args[0] {
	case "serve":
		return serveProxy(args[1:])
	case "summarize":
		if len(args) != 2 {
			return usageOf("proxy")
		}
		out, err := summarize(args[1])
		if err != nil {
			return fail("%v", err)
		}
		fmt.Println(pyDumps.dumps(out))
		return 0
	}
	return usageOf("proxy")
}

// textOf is the plain text of a message's content (a string or a list of
// parts).
func textOf(content any) string {
	switch c := content.(type) {
	case nil:
		return ""
	case string:
		return c
	case []any:
		var out []string
		for _, part := range c {
			switch p := part.(type) {
			case string:
				out = append(out, p)
			case *obj:
				for _, key := range []string{"text", "input_text", "output_text", "content"} {
					if s, ok := p.get(key).(string); ok {
						out = append(out, s)
						break
					}
				}
			}
		}
		return strings.Join(out, "\n")
	case *obj:
		return textOf(or(c.get("text"), c.get("content")))
	}
	return pyStr(content)
}

// describe is what classifies a request: its messages, system and last
// user text.
func describe(body *obj) *obj {
	var system, lastUser string
	var n, size int
	roleIs := func(item any, roles ...string) bool {
		o, ok := item.(*obj)
		if !ok {
			return false
		}
		r, ok := o.get("role").(string)
		if !ok {
			return false
		}
		for _, x := range roles {
			if r == x {
				return true
			}
		}
		return false
	}
	lastUserOf := func(items []any) string {
		for i := len(items) - 1; i >= 0; i-- {
			if roleIs(items[i], "user") {
				return textOf(items[i].(*obj).get("content"))
			}
		}
		return ""
	}
	if body.has("messages") { // chat completions
		msgs := body.get("messages")
		if !truthy(msgs) {
			msgs = []any{}
		}
		list := asList(msgs)
		var parts []string
		for _, m := range list {
			if roleIs(m, "system", "developer") {
				parts = append(parts, textOf(m.(*obj).get("content")))
			}
		}
		system = strings.Join(parts, "\n")
		lastUser = lastUserOf(list)
		n = pyLen(msgs)
		size = chars(pyDumpsText.dumps(msgs))
	} else { // responses
		items := body.get("input")
		if s, ok := items.(string); ok {
			items = []any{kv("role", "user", "content", s)}
		}
		if !truthy(items) {
			items = []any{}
		}
		list := asList(items)
		var parts []string
		for _, i := range list {
			if roleIs(i, "system", "developer") {
				parts = append(parts, textOf(i.(*obj).get("content")))
			}
		}
		instructions := textOf(body.get("instructions"))
		system = instructions + strings.Join(parts, "\n")
		lastUser = lastUserOf(list)
		n = pyLen(items)
		size = chars(pyDumpsText.dumps(items)) + chars(instructions)
	}
	tools := body.get("tools")
	if !truthy(tools) {
		tools = []any{}
	}
	toolsChars := 0
	if truthy(tools) {
		toolsChars = chars(pyDumpsText.dumps(tools))
	}
	// A summary request is one whose newest user message asks for a summary
	// or a compaction (gnosh sends its text "summary" as the newest user
	// message, under the session's own system prompt). A system prompt may
	// mention summaries too, so the system message alone says nothing.
	kind := kindOf(system, lastUser)
	sum := sha1.Sum([]byte(system))
	return kv(
		"n_messages", n,
		"chars", size,
		"tools", pyLen(tools),
		"tools_chars", toolsChars,
		"sys_sha", hex.EncodeToString(sum[:])[:8],
		"sys_head", head(system, 100),
		"user_head", head(lastUser, 100),
		"summary", kind == "summary",
		"kind", kind,
		"stream", truthy(body.get("stream")),
		"max_tokens", or(body.get("max_tokens"), body.get("max_completion_tokens"), body.get("max_output_tokens")),
	)
}

// meter gathers what one response reports: usage, timings, tool calls.
type meter struct {
	usage, timings any
	finish         any
	toolIDs        map[string]bool
	firstToken     float64 // 0 until the first token
	err            string
}

func newMeter() *meter { return &meter{toolIDs: map[string]bool{}} }

func (m *meter) sawToken() {
	if m.firstToken == 0 {
		m.firstToken = now()
	}
}

func (m *meter) addTool(id any) { m.toolIDs[setKey(id)] = true }

func (m *meter) chatObj(v any) {
	o, ok := v.(*obj)
	if !ok {
		return
	}
	if truthy(o.get("usage")) {
		m.usage = o.get("usage")
	}
	if truthy(o.get("timings")) {
		m.timings = o.get("timings")
	}
	if truthy(o.get("error")) {
		m.err = head(pyStr(o.get("error")), 300)
	}
	for _, c := range asList(o.get("choices")) {
		ch, ok := c.(*obj)
		if !ok {
			continue
		}
		if truthy(ch.get("finish_reason")) {
			m.finish = ch.get("finish_reason")
		}
		d := asObj(or(ch.get("delta"), ch.get("message"), newObj()))
		if truthy(d.get("content")) || truthy(d.get("reasoning_content")) || truthy(d.get("reasoning")) || truthy(d.get("tool_calls")) {
			m.sawToken()
		}
		_, isDelta := ch.lookup("delta")
		for i, t := range asList(d.get("tool_calls")) {
			var key any = int64(i)
			if tc, ok := t.(*obj); ok && isDelta {
				if v, ok := tc.lookup("index"); ok {
					key = v
				}
			}
			m.addTool(key)
		}
	}
}

func (m *meter) responsesObj(v any) {
	o, ok := v.(*obj)
	if !ok {
		return
	}
	typ := asString(o.get("type"))
	if strings.HasSuffix(typ, ".delta") {
		m.sawToken()
	}
	if typ == "error" || truthy(o.get("error")) {
		m.err = head(pyStr(or(o.get("error"), o.get("message"))), 300)
	}
	var resp any = o
	if strings.HasPrefix(typ, "response.") {
		resp = o.get("response")
	}
	if r, ok := resp.(*obj); ok {
		if truthy(r.get("usage")) {
			m.usage = r.get("usage")
		}
		switch typ {
		case "response.completed", "response.incomplete", "response.failed", "":
			if truthy(r.get("status")) {
				m.finish = r.get("status")
				if reason := asObj(or(r.get("incomplete_details"), newObj())).get("reason"); truthy(reason) {
					m.finish = reason
				}
			}
		}
		for _, item := range asList(r.get("output")) {
			if it, ok := item.(*obj); ok && it.get("type") == "function_call" {
				m.addTool(or(it.get("call_id"), it.get("id"), int64(len(m.toolIDs))))
			}
		}
	}
	if it, ok := o.get("item").(*obj); ok && typ == "response.output_item.done" && it.get("type") == "function_call" {
		m.addTool(or(it.get("call_id"), it.get("id"), int64(len(m.toolIDs))))
	}
}

// numbers is what the response said it cost.
func (m *meter) numbers() *obj {
	u := asObj(m.usage)
	t := asObj(m.timings)
	getOr := func(o *obj, k, other string) any {
		if v, ok := o.lookup(k); ok {
			return v
		}
		return o.get(other)
	}
	prompt := getOr(u, "prompt_tokens", "input_tokens")
	gen := getOr(u, "completion_tokens", "output_tokens")
	details := asObj(or(u.get("prompt_tokens_details"), u.get("input_tokens_details"), newObj()))
	cached := details.get("cached_tokens")
	if cached == nil && t.get("cache_n") != nil {
		cached = t.get("cache_n")
	}
	if prompt == nil && t.get("prompt_n") != nil {
		prompt = numOr0(t.get("prompt_n")).add(numOr0(t.get("cache_n"))).val()
	}
	if gen == nil && t.get("predicted_n") != nil {
		gen = t.get("predicted_n")
	}
	out := kv("prompt_tokens", prompt, "cached", cached, "generated", gen)
	if p, ok := num(prompt); ok {
		out.set("read", p.sub(numOr0(cached)).val())
	}
	if t.get("prompt_n") != nil {
		out.set("read", t.get("prompt_n"))
	}
	return out
}

type proxy struct {
	upstream        string // scheme://host:port and the base path
	model           string
	window          int64
	maxTokensCap    int64
	reasoningEffort string
	patchText       string // the words of Codex's patch tool, sent on as a function
	sent            sentArgs
	apiKey          string
	client          *http.Client

	mu     sync.Mutex
	log    *os.File
	dump   string
	dumped int
}

func serveProxy(args []string) int {
	f, err := parseFlags(args, []string{"listen", "port-file", "upstream", "model", "window", "log", "max-tokens-cap", "reasoning-effort", "dump", "patch-text"}, nil)
	if err != nil || len(f.rest) > 0 {
		if err != nil {
			fmt.Fprintln(os.Stderr, "benchtool proxy serve:", err)
		}
		return usageOf("proxy")
	}
	for _, need := range []string{"upstream", "model", "window", "log"} {
		if _, ok := f.values[need]; !ok {
			fmt.Fprintf(os.Stderr, "benchtool proxy serve: --%s is needed\n", need)
			return usageOf("proxy")
		}
	}
	window, err := f.int("window", 0)
	if err != nil {
		return fail("proxy serve: %v", err)
	}
	maxCap, err := f.int("max-tokens-cap", 0)
	if err != nil {
		return fail("proxy serve: %v", err)
	}
	up, err := url.Parse(f.str("upstream", ""))
	if err != nil {
		return fail("proxy serve: --upstream: %v", err)
	}
	scheme := up.Scheme
	if scheme == "" {
		scheme = "http"
	}
	host := up.Hostname()
	if host == "" {
		host = "127.0.0.1"
	}
	// The server's address as Python's http.client names it in Host: with
	// its port unless that is the scheme's own.
	hostport := strings.ToLower(host)
	if strings.Contains(hostport, ":") {
		hostport = "[" + hostport + "]"
	}
	if port := up.Port(); port != "" && !(scheme == "http" && port == "80") && !(scheme == "https" && port == "443") {
		hostport = net.JoinHostPort(strings.ToLower(host), port)
	}
	base := strings.TrimRight(up.EscapedPath(), "/")
	base = strings.TrimSuffix(base, "/v1")
	patchText := ""
	if file := f.str("patch-text", ""); file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return fail("proxy serve: --patch-text: %v", err)
		}
		patchText = string(data)
	}
	logf, err := os.OpenFile(f.str("log", ""), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fail("proxy serve: %v", err)
	}
	p := &proxy{
		upstream:        scheme + "://" + hostport + base,
		model:           f.str("model", ""),
		window:          window,
		maxTokensCap:    maxCap,
		reasoningEffort: f.str("reasoning-effort", ""),
		patchText:       patchText,
		apiKey:          os.Getenv("BENCH_UPSTREAM_KEY"),
		log:             logf,
		dump:            f.str("dump", ""),
		client: &http.Client{Transport: &http.Transport{
			// As Python's http.client: one connection a request, no
			// proxy of the environment's, nothing compressed.
			Proxy:                 nil,
			DialContext:           (&net.Dialer{Timeout: upstreamTimeout}).DialContext,
			DisableKeepAlives:     true,
			DisableCompression:    true,
			ResponseHeaderTimeout: upstreamTimeout,
		}},
	}
	listen := f.str("listen", "127.0.0.1:0")
	lhost, lport := "", listen
	if i := strings.LastIndex(listen, ":"); i >= 0 {
		lhost, lport = listen[:i], listen[i+1:]
	}
	if lhost == "" {
		lhost = "127.0.0.1"
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(strings.Trim(lhost, "[]"), lport))
	if err != nil {
		return fail("proxy serve: %v", err)
	}
	if pf := f.str("port-file", ""); pf != "" {
		tmp := pf + ".tmp"
		port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
		if err := os.WriteFile(tmp, []byte(port), 0o644); err != nil {
			return fail("proxy serve: %v", err)
		}
		if err := os.Rename(tmp, pf); err != nil {
			return fail("proxy serve: %v", err)
		}
	}
	srv := &http.Server{Handler: p}
	return fail("proxy serve: %v", srv.Serve(ln))
}

// now is the time as Python's time.time() gives it: seconds, a float.
func now() float64 { return float64(time.Now().UnixNano()) / 1e9 }

func (p *proxy) write(rec *obj) {
	line := pyDumpsText.dumps(rec) + "\n"
	p.mu.Lock()
	defer p.mu.Unlock()
	_, _ = p.log.WriteString(line)
}

func sendJSON(w http.ResponseWriter, code int, v any) {
	data := []byte(pyDumps.dumps(v))
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(code)
	_, _ = w.Write(data)
}

func notForwarded(w http.ResponseWriter) {
	sendJSON(w, http.StatusNotFound, kv("error", kv("message", "bench proxy: not forwarded", "type", "not_found")))
}

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimRight(r.URL.EscapedPath(), "/")
	if path == "" {
		path = "/"
	}
	switch r.Method {
	case http.MethodGet:
		models := path == "/models" || path == "/v1/models"
		status := 404
		if models {
			status = 200
		}
		p.write(kv("t0", now(), "method", "GET", "path", path, "status", status))
		if !models {
			notForwarded(w)
			return
		}
		meta := kv("n_ctx", p.window, "n_ctx_train", p.window)
		sendJSON(w, 200, kv("object", "list", "data", []any{kv(
			"id", p.model, "object", "model", "owned_by", "bench", "created", 0,
			"meta", meta, "context_length", p.window, "max_model_len", p.window)}))
	case http.MethodPost:
		p.post(w, r, path)
	case http.MethodDelete, http.MethodPut, http.MethodPatch:
		notForwarded(w)
	default:
		http.Error(w, "Unsupported method ("+r.Method+")", http.StatusNotImplemented)
	}
}

func (p *proxy) post(w http.ResponseWriter, r *http.Request, path string) {
	raw, _ := io.ReadAll(r.Body)
	upath, ok := forward[path]
	if !ok {
		notForwarded(w)
		return
	}
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	body, err := parseObj(raw)
	if err != nil {
		sendJSON(w, 400, kv("error", kv("message", "bench proxy: body is not JSON")))
		return
	}
	chat := strings.HasSuffix(upath, "/chat/completions")
	rec := kv("t0", now(), "path", path, "asked_model", body.get("model"))
	body.set("model", p.model)
	if truthy(body.get("stream")) && chat {
		so := asObj(or(body.get("stream_options"), newObj()))
		so.set("include_usage", true)
		body.set("stream_options", so)
	}
	if e := p.reasoningEffort; e != "" {
		// The same reasoning effort for every harness, as a local server's
		// default would be: on chat completions as reasoning_effort (and in
		// the chat template's kwargs, which Qwen's template reads), on
		// responses as reasoning.effort.
		if chat {
			body.set("reasoning_effort", e)
			kw := asObj(or(body.get("chat_template_kwargs"), newObj()))
			kw.set("reasoning_effort", e)
			body.set("chat_template_kwargs", kw)
		} else {
			re := asObj(or(body.get("reasoning"), newObj()))
			re.set("effort", e)
			body.set("reasoning", re)
		}
		rec.set("reasoning_effort", e)
	}
	if p.maxTokensCap != 0 {
		for _, k := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens"} {
			if v, ok := body.get(k).(int64); ok && v > p.maxTokensCap {
				rec.set("clamped_"+k, v)
				body.set(k, p.maxTokensCap)
			}
		}
	}
	var forms *toolForms
	if !chat {
		if forms = asFunctions(body, p.patchText, &p.sent); forms != nil {
			rec.set("as_functions", len(forms.free)+len(forms.spaced))
		}
	}
	rec.update(describe(body))
	p.dumpBody(body)
	m := newMeter()
	feed := m.responsesObj
	if chat {
		feed = m.chatObj
	}
	out := []byte(pyDumps.dumps(body))

	var status any // nil until the server has answered
	sent := false  // whether the harness has been sent a status
	broken := false
	upstreamFailed := func(err error) {
		m.err = head("upstream: "+err.Error(), 300+len("upstream: "))
		if !sent {
			sendJSON(w, 502, kv("error", kv("message", head("bench proxy: upstream failed: "+err.Error(), 200+len("bench proxy: upstream failed: ")))))
			sent = true
		} else {
			broken = true
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.upstream+upath, bytes.NewReader(out))
	if err != nil {
		upstreamFailed(err)
	} else {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept-Encoding", "identity")
		req.Header.Set("User-Agent", "") // none, as Python's http.client sends none
		if p.apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+p.apiKey)
		}
		resp, err := p.client.Do(req)
		if err != nil {
			upstreamFailed(err)
		} else {
			status = int64(resp.StatusCode)
			body := &idleReader{r: resp.Body, timer: time.AfterFunc(upstreamTimeout, cancel)}
			ctype := resp.Header.Get("Content-Type")
			if ctype == "" {
				ctype = "application/json"
			}
			if strings.Contains(ctype, "text/event-stream") {
				w.Header().Set("Content-Type", ctype)
				w.Header().Set("Cache-Control", "no-cache")
				w.WriteHeader(resp.StatusCode)
				sent = true
				rc := http.NewResponseController(w)
				br := bufio.NewReader(body)
				pass := func(line []byte) []byte { return line }
				if forms != nil {
					pass = (&eventLines{forms: forms}).next
				}
				for {
					line, err := br.ReadBytes('\n')
					if len(line) > 0 {
						_, werr := w.Write(pass(line))
						if werr == nil {
							werr = rc.Flush()
						}
						if werr != nil {
							rec.set("client_gone", head(werr.Error(), 100))
							break
						}
						s := pyStrip(line)
						if bytes.HasPrefix(s, []byte("data:")) {
							payload := pyStrip(s[5:])
							if len(payload) > 0 && string(payload) != "[DONE]" {
								if v, err := parseJSON(payload); err == nil {
									feed(v)
								}
							}
						}
					}
					if err != nil {
						if err != io.EOF {
							upstreamFailed(body.why(err))
						}
						break
					}
				}
			} else {
				data, err := io.ReadAll(body)
				if err != nil {
					upstreamFailed(body.why(err))
				} else {
					w.Header().Set("Content-Type", ctype)
					answer := data
					if v, err := parseJSON(data); err == nil && forms != nil && forms.back(v) {
						answer = []byte(pyDumps.dumps(v))
					}
					w.Header().Set("Content-Length", strconv.Itoa(len(answer)))
					w.WriteHeader(resp.StatusCode)
					sent = true
					if _, err := w.Write(answer); err != nil {
						rec.set("client_gone", head(err.Error(), 100))
					}
					if v, err := parseJSON(data); err == nil {
						feed(v)
						if m.usage != nil || m.timings != nil {
							m.sawToken()
						}
						if resp.StatusCode >= 400 && m.err == "" {
							m.err = textHead(data, 300)
						}
					} else if resp.StatusCode >= 400 {
						m.err = textHead(data, 300)
					}
				}
			}
			body.timer.Stop()
			resp.Body.Close()
		}
	}
	t1 := now()
	rec.set("t1", t1)
	rec.set("status", status)
	rec.update(m.numbers())
	rec.set("finish_reason", m.finish)
	rec.set("n_tool_calls", len(m.toolIDs))
	if m.err != "" {
		rec.set("error", m.err)
	}
	t := asObj(m.timings)
	if t.get("prompt_ms") != nil || t.get("predicted_ms") != nil {
		rec.set("prompt_ms", t.get("prompt_ms"))
		rec.set("predicted_ms", t.get("predicted_ms"))
		rec.set("timing", "server")
	} else {
		first := m.firstToken
		if first == 0 {
			first = t1
		}
		t0 := rec.get("t0").(float64)
		rec.set("prompt_ms", round1((first-t0)*1000))
		rec.set("predicted_ms", round1((t1-first)*1000))
		rec.set("timing", "proxy")
	}
	ctx2 := numOr0(rec.get("prompt_tokens")).add(numOr0(rec.get("generated")))
	rec.set("context", ctx2.val())
	if ctx2.cmp(intNum(p.window)) > 0 {
		rec.set("over_window", true)
	}
	p.write(rec)
	if broken {
		// The server broke off a stream the harness was being sent: it is
		// broken off for the harness too, not ended as if it were whole.
		panic(http.ErrAbortHandler)
	}
}

// dumpBody saves the first 40 request bodies as sent upstream (--dump DIR).
func (p *proxy) dumpBody(body *obj) {
	if p.dump == "" {
		return
	}
	p.mu.Lock()
	if p.dumped >= 40 {
		p.mu.Unlock()
		return
	}
	p.dumped++
	n := p.dumped
	p.mu.Unlock()
	if err := os.MkdirAll(p.dump, 0o755); err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(p.dump, fmt.Sprintf("req-%03d.json", n)), []byte(pyIndentText.dumps(body)), 0o644)
}

// idleReader reads a response body, and gives up when one read has waited
// upstreamTimeout: its timer cancels the request.
type idleReader struct {
	r     io.Reader
	timer *time.Timer
	idle  bool
}

func (ir *idleReader) Read(b []byte) (int, error) {
	n, err := ir.r.Read(b)
	if n > 0 && !ir.timer.Reset(upstreamTimeout) {
		ir.idle = true
	}
	return n, err
}

func (ir *idleReader) why(err error) error {
	if ir.idle || errors.Is(err, context.Canceled) {
		return fmt.Errorf("timed out: no answer from the server in %d s", int(upstreamTimeout/time.Second))
	}
	return err
}

// pyStrip is Python's bytes.strip(): ASCII space off both ends.
func pyStrip(b []byte) []byte {
	return bytes.Trim(b, " \t\n\r\x0b\x0c")
}

// textHead is data[:n].decode("utf-8", "replace").
func textHead(data []byte, n int) string {
	if len(data) > n {
		data = data[:n]
	}
	return strings.ToValidUTF8(string(data), "�")
}

// summarize counts a proxy log: one object for the row.
func summarize(path string) (*obj, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rows, gets []*obj
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		r, err := parseObj([]byte(line))
		if err != nil {
			continue
		}
		if r.get("method") == "GET" {
			gets = append(gets, r)
		} else {
			rows = append(rows, r)
		}
	}
	total := func(key string) pnum {
		var t pnum
		for _, r := range rows {
			t = t.add(numOr0(r.get(key)))
		}
		return t
	}
	var errs []any
	summaries, titles, overWindow := 0, 0, 0
	var summaryTokens, peak pnum
	timing, systems := map[string]bool{}, map[string]bool{}
	for i, r := range rows {
		kind := kindOf(asString(or(r.get("sys_head"), "")), asString(or(r.get("user_head"), "")))
		if kind == "summary" {
			summaries++
			summaryTokens = summaryTokens.add(numOr0(r.get("generated")))
		}
		if kind == "title" {
			titles++
		}
		if truthy(r.get("error")) {
			errs = append(errs, r.get("error"))
		}
		if truthy(r.get("over_window")) {
			overWindow++
		}
		if c := numOr0(r.get("context")); i == 0 || c.cmp(peak) > 0 {
			peak = c
		}
		if truthy(r.get("timing")) {
			timing[pyStr(r.get("timing"))] = true
		}
		if truthy(r.get("sys_sha")) {
			systems[pyStr(r.get("sys_sha"))] = true
		}
	}
	getSet := map[string]bool{}
	for _, g := range gets {
		getSet[pyStr(g.get("path"))+" "+pyStr(g.get("status"))] = true
	}
	first := errs
	if len(first) > 3 {
		first = first[:3]
	}
	if first == nil {
		first = []any{}
	}
	promptMS, predictedMS := total("prompt_ms"), total("predicted_ms")
	return kv(
		"requests", len(rows),
		"prompt_tokens", total("prompt_tokens"),
		"cached_tokens", total("cached"),
		"read_tokens", total("read"),
		"generated", total("generated"),
		"gpu_ms", roundInt(promptMS.add(predictedMS)),
		"prompt_ms", roundInt(promptMS),
		"predicted_ms", roundInt(predictedMS),
		"timing", sortedKeys(timing),
		"peak_context", peak,
		"summaries", summaries,
		"titles", titles,
		"summary_tokens", summaryTokens,
		"over_window", overWindow,
		"tool_calls", total("n_tool_calls"),
		"systems", sortedKeys(systems),
		"errors", len(errs),
		"first_errors", first,
		"gets", sortedKeys(getSet),
	), nil
}

func sortedKeys(m map[string]bool) []any {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]any, len(keys))
	for i, k := range keys {
		out[i] = k
	}
	return out
}
