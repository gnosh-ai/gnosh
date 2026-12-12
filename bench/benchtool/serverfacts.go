package main

// What a model server says of itself, asked without disturbing it.
//
// Usage:
//
//	benchtool serverfacts <base url> <model>
//	    -> one JSON object, exit 0 (also when the server cannot be reached:
//	       the object then says why)
//	benchtool serverfacts --gate [--idle-slots N] <base url> <model>
//	    -> the same object, and exit 0 only when a run may start: the server
//	       answers, it lists the model, and, where the server says so, that
//	       model is the one loaded. With --idle-slots, at least N of its
//	       slots must be idle too.
//
// A bench run wants to know two things before it starts: that the server
// holds the model the run names, and how large a context the server really
// gives that model, which need not be the window the harness is told.
//
// The server is asked for its list of models (GET /v1/models) and, with one
// exception, nothing else. A llama.cpp server that holds several models
// loads a model as soon as a request names it and puts out the one in use,
// so such a server (a router: its list says which models are loaded) is
// never asked about a model. The exception is a llama.cpp server that runs
// one model: its /props names no model and gives the context of a slot.
//
// The window is taken from the first of these that is there:
//
//	the list's entry for the model: meta.n_ctx (llama.cpp), max_model_len
//	    (vLLM), context_length (others)
//	/props: default_generation_settings.n_ctx (llama.cpp, one model)
//
// A router's window is in neither: it is what the server was started with,
// and run.sh takes it from SERVER_WINDOW.
//
// --idle-slots asks /slots, which a llama.cpp server answers with one entry
// per slot ("is_processing"). A router is asked only for a model its own
// list calls loaded, and with autoload=false, so the question cannot load
// one. This part has been tried against a stand-in only, never against a
// real router.

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// getJSON is the JSON a GET of base + path answers with.
func getJSON(base, path string, timeout time.Duration) (any, error) {
	base = strings.TrimRight(base, "/")
	base = strings.TrimSuffix(base, "/v1")
	req, err := http.NewRequest(http.MethodGet, base+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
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
		return nil, fmt.Errorf("HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return parseJSON([]byte(strings.ToValidUTF8(string(data), "�")))
}

// statusOf is a listed model's state, as a router gives it ("loaded",
// "unloaded", "loading"), or nil when the list says nothing of it.
func statusOf(entry *obj) any {
	st := entry.get("status")
	if o, ok := st.(*obj); ok {
		st = o.get("value")
	}
	if s, ok := st.(string); ok {
		return s
	}
	return nil
}

// whole is v as a positive whole number, or nil.
func whole(v any) any {
	if i, ok := v.(int64); ok && i > 0 {
		return i
	}
	if b, ok := v.(bigInt); ok && !strings.HasPrefix(string(b), "-") {
		return b
	}
	return nil
}

func serverFacts(base, model string) *obj {
	out := kv("upstream", base, "model", model, "listed", []any{}, "model_listed", false, "router", false,
		"status", nil, "loaded", []any{}, "window_server", nil, "window_source", nil)
	listing, err := getJSON(base, "/v1/models", 10*time.Second)
	if err != nil {
		out.set("error", head("the list of models could not be read: "+err.Error(), 200+len("the list of models could not be read: ")))
		return out
	}
	var data []*obj
	if l, ok := listing.(*obj); ok {
		for _, m := range asList(l.get("data")) {
			if o, ok := m.(*obj); ok {
				data = append(data, o)
			}
		}
	}
	listed, loaded := []any{}, []any{}
	router := false
	for _, m := range data {
		listed = append(listed, m.get("id"))
		if m.has("status") {
			router = true
		}
		if statusOf(m) == "loaded" {
			loaded = append(loaded, m.get("id"))
		}
	}
	out.set("listed", listed)
	out.set("router", router)
	out.set("loaded", loaded)
	for _, m := range data {
		if m.get("id") != model {
			continue
		}
		out.set("model_listed", true)
		out.set("status", statusOf(m))
		meta := asObj(m.get("meta"))
		for _, s := range []struct {
			source string
			v      any
		}{
			{"models.meta.n_ctx", meta.get("n_ctx")},
			{"models.max_model_len", m.get("max_model_len")},
			{"models.context_length", m.get("context_length")},
		} {
			if w := whole(s.v); w != nil {
				out.set("window_server", w)
				out.set("window_source", s.source)
				break
			}
		}
	}
	// /props speaks for the one model of a server that runs one model. A
	// router is never asked: the question could only be about one of its
	// models, and asking about a model loads it.
	if out.get("window_server") == nil && out.get("model_listed") == true && !router && len(data) == 1 {
		props, err := getJSON(base, "/props", 10*time.Second)
		if p, ok := props.(*obj); ok && err == nil {
			if settings, ok := p.get("default_generation_settings").(*obj); ok {
				if n := whole(settings.get("n_ctx")); n != nil {
					out.set("window_server", n)
					out.set("window_source", "props.n_ctx")
				}
			}
			if whole(p.get("total_slots")) != nil {
				out.set("slots", p.get("total_slots"))
			}
		}
	}
	return out
}

// idleSlots is how many of the model's slots are idle, or nil when the
// server cannot be asked without risk, or does not say.
func idleSlots(base, model string, f *obj) any {
	var path string
	switch {
	case f.get("router") == true:
		if f.get("status") != "loaded" {
			return nil
		}
		path = "/slots?model=" + url.QueryEscape(model) + "&autoload=false"
	case len(asList(f.get("listed"))) == 1:
		path = "/slots"
	default:
		return nil
	}
	slots, err := getJSON(base, path, 10*time.Second)
	if err != nil {
		return nil
	}
	l, ok := slots.([]any)
	if !ok {
		return nil
	}
	n := int64(0)
	for _, s := range l {
		if o, ok := s.(*obj); ok && o.get("is_processing") == false {
			n++
		}
	}
	return n
}

func runServerFacts(args []string) int {
	fl, err := parseFlags(args, []string{"idle-slots"}, []string{"gate"})
	if err != nil || len(fl.rest) != 2 {
		if err != nil {
			fmt.Fprintln(os.Stderr, "benchtool serverfacts:", err)
		}
		return usageOf("serverfacts")
	}
	want, err := fl.int("idle-slots", 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, "benchtool serverfacts:", err)
		return usageOf("serverfacts")
	}
	base, model := fl.rest[0], fl.rest[1]
	f := serverFacts(base, model)
	ready, why := true, []string{}
	joined := func(l any) string {
		var s []string
		for _, x := range asList(l) {
			s = append(s, pyStr(x))
		}
		if len(s) == 0 {
			return "nothing"
		}
		return strings.Join(s, ", ")
	}
	switch {
	case f.has("error"):
		ready, why = false, []string{f.get("error").(string)}
	case f.get("model_listed") != true:
		ready, why = false, []string{fmt.Sprintf("the server does not list %s; it lists: %s", model, joined(f.get("listed")))}
	case f.get("router") == true && f.get("status") != "loaded":
		state := "in no known state"
		if s, ok := f.get("status").(string); ok && s != "" {
			state = s
		}
		ready, why = false, []string{fmt.Sprintf("%s is %s on the server, not loaded; loaded: %s", model, state, joined(f.get("loaded")))}
	}
	if want != 0 {
		var idle any
		if ready {
			idle = idleSlots(base, model, f)
		}
		f.set("idle_slots", idle)
		if ready {
			n, known := idle.(int64)
			if !known || n < want {
				ready = false
				count := "it is not known how many"
				if known {
					count = fmt.Sprint(n)
				}
				why = append(why, fmt.Sprintf("%s slots are idle, and %d are wanted", count, want))
			}
		}
	}
	gate := fl.on("gate")
	if gate {
		f.set("ready", ready)
		if len(why) > 0 {
			f.set("not_ready", strings.Join(why, "; "))
		}
	}
	fmt.Println(pyDumps.dumps(f))
	if ready || !gate {
		return 0
	}
	return 1
}
