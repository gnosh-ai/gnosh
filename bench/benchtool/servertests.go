package main

// Two measures of a model server itself: streams and cachetest.

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// postJSON sends body to url and gives the JSON object it answers with.
func postJSON(url string, body any, timeout time.Duration) (*obj, error) {
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader([]byte(pyDumps.dumps(body))))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("HTTP %d %s: %s", resp.StatusCode, http.StatusText(resp.StatusCode), textHead(data, 300))
	}
	return parseObj(data)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// runStreams measures the model server's total decode speed with N
// streams at once: each stream asks for 256 tokens (thinking off, a fixed
// prompt), all start together.
//
// Usage: URL=http://127.0.0.1:8000/v1/chat/completions MODEL=qwen3.8-27b benchtool streams
func runStreams(args []string) int {
	if len(args) != 0 {
		return usageOf("streams")
	}
	url := envOr("URL", "http://127.0.0.1:8000/v1/chat/completions")
	model := envOr("MODEL", "qwen3.8-27b")
	one := func(i int) (int64, bool) {
		body := kv("model", model, "max_tokens", 256, "min_tokens", 256, "temperature", 0.7,
			"messages", []any{kv("role", "user", "content", fmt.Sprintf("Write a long story about a lighthouse keeper, number %d.", i))},
			"chat_template_kwargs", kv("enable_thinking", false))
		r, err := postJSON(url, body, 600*time.Second)
		if err != nil {
			fmt.Fprintf(os.Stderr, "benchtool streams: stream %d: %v\n", i, err)
			return 0, false
		}
		n, ok := num(asObj(r.get("usage")).get("completion_tokens"))
		if !ok {
			fmt.Fprintf(os.Stderr, "benchtool streams: stream %d: no usage.completion_tokens in the answer\n", i)
			return 0, false
		}
		return n.whole(), true
	}
	for _, n := range []int{1, 2, 3, 4, 6, 8} {
		var mu sync.Mutex
		var wg sync.WaitGroup
		var toks int64
		t0 := now()
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				if t, ok := one(i); ok {
					mu.Lock()
					toks += t
					mu.Unlock()
				}
			}(i)
		}
		wg.Wait()
		wall := now() - t0
		rate := float64(toks) / wall
		fmt.Printf("%d stream(s): %4d tokens in %5.1f s -> %5.1f tok/s in all, %4.1f per stream\n", n, toks, wall, rate, rate/float64(n))
	}
	return 0
}

// runCacheTest asks whether appending a user message mid-turn breaks the
// server's prefix cache. It builds one turn (user task, then assistant
// steps with reasoning and tool calls, each followed by a tool result),
// sends it, then sends it again with (a) one more step appended, (b) a
// user-role reminder appended, (c) the same reminder appended to the last
// tool result instead, and prints the cached tokens.
//
// Usage: URL=http://127.0.0.1:8000/v1/chat/completions benchtool cachetest MODEL MARKER
func runCacheTest(args []string) int {
	if len(args) != 2 {
		return usageOf("cachetest")
	}
	url := envOr("URL", "http://127.0.0.1:8000/v1/chat/completions")
	model, marker := args[0], args[1]
	post := func(msgs []any) (any, any, error) {
		body := kv("model", model, "messages", msgs, "max_tokens", 1, "temperature", 0,
			"tools", []any{kv("type", "function", "function", kv("name", "view", "description", "view a file",
				"parameters", kv("type", "object", "properties", kv("path", kv("type", "string")))))})
		r, err := postJSON(url, body, 900*time.Second)
		if err != nil {
			return nil, nil, err
		}
		u, ok := r.get("usage").(*obj)
		if !ok {
			return nil, nil, fmt.Errorf("no usage in the answer")
		}
		cached := asObj(or(u.get("prompt_tokens_details"), newObj())).get("cached_tokens")
		if cached == nil { // llama-server reports its prefix cache in timings
			cached = or(asObj(or(r.get("timings"), newObj())).get("cache_n"), int64(0))
		}
		prompt, ok := u.lookup("prompt_tokens")
		if !ok {
			return nil, nil, fmt.Errorf("no usage.prompt_tokens in the answer")
		}
		return prompt, cached, nil
	}
	var lines []string
	for i := 0; i < 300; i++ {
		lines = append(lines, fmt.Sprintf("line %d of the file says nothing much", i))
	}
	filler := strings.Join(lines, " ")
	msgs := []any{
		kv("role", "system", "content", strings.Repeat("You are a coding agent. ", 50)),
		kv("role", "user", "content", "Fix the bug in main.go. Unique run marker: "+marker),
	}
	for i := 0; i < 6; i++ {
		msgs = append(msgs, kv("role", "assistant", "content", "",
			"reasoning_content", fmt.Sprintf("I should look at file %d next because %s", i, strings.Repeat("the reason is long ", 40)),
			"tool_calls", []any{kv("id", fmt.Sprintf("call_%d", i), "type", "function",
				"function", kv("name", "view", "arguments", pyDumps.dumps(kv("path", fmt.Sprintf("f%d.go", i)))))}))
		msgs = append(msgs, kv("role", "tool", "tool_call_id", fmt.Sprintf("call_%d", i), "content", filler))
	}
	join := func(parts ...[]any) []any {
		var out []any
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	step := []any{
		kv("role", "assistant", "content", "", "reasoning_content", strings.Repeat("Next file. ", 30),
			"tool_calls", []any{kv("id", "call_x", "type", "function", "function", kv("name", "view", "arguments", `{"path": "x.go"}`))}),
		kv("role", "tool", "tool_call_id", "call_x", "content", "package x"),
	}
	rem := "<gnosh>You have not used mem for a while. This is only a reminder: ignore it if it does not apply.</gnosh>"
	type answer struct{ prompt, cached any }
	var ans [4]answer
	var err error
	if ans[0].prompt, ans[0].cached, err = post(msgs); err != nil {
		return fail("cachetest: %v", err)
	}
	if ans[1].prompt, ans[1].cached, err = post(join(msgs, step)); err != nil {
		return fail("cachetest: %v", err)
	}
	if ans[2].prompt, ans[2].cached, err = post(join(msgs, step, []any{kv("role", "user", "content", rem)})); err != nil {
		return fail("cachetest: %v", err)
	}
	tool := kv("role", "tool", "tool_call_id", "call_x", "content", "package x"+"\n\n"+rem)
	if _, _, err = post(join(msgs, step)); err != nil { // re-warm
		return fail("cachetest: %v", err)
	}
	if ans[3].prompt, ans[3].cached, err = post(join(msgs, []any{step[0], tool})); err != nil {
		return fail("cachetest: %v", err)
	}
	fmt.Printf("model %s: base prompt %s (cached %s)\n", model, pyStr(ans[0].prompt), pyStr(ans[0].cached))
	for i, what := range []string{
		"(a) one more step appended:         ",
		"(b) + reminder as a new user message:",
		"(c) + reminder inside the tool result:",
	} {
		a := ans[i+1]
		p, c := numOr0(a.prompt), numOr0(a.cached)
		fmt.Printf("  %s prompt %6d cached %6d -> read %6d\n", what, p.whole(), c.whole(), p.sub(c).whole())
	}
	return 0
}
