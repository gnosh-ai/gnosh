package main

// The commands held to what the Python scripts they replaced printed for
// the same input. testdata/golden.txt was made once, on 12 December 2026,
// by running those scripts (bench/*.py at commit 456423a) on testdata: the
// runs, rows and proxy logs under testdata, the requests of
// testdata/replay sent through proxy.py to a stand-in model server, and
// cachetest.py and serverfacts.py against stand-ins. Each test runs this
// program as a command (the test binary runs main when BENCHTOOL_MAIN is
// set) and compares what it prints.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("BENCHTOOL_MAIN") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// bt runs benchtool with args, stdin and extra environment, and gives what
// it printed and its exit status.
func bt(t *testing.T, stdin string, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(append(os.Environ(), "BENCHTOOL_MAIN=1"), env...)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("benchtool %v: %v", args, err)
		}
		code = ee.ExitCode()
	}
	if errb.Len() > 0 {
		t.Logf("benchtool %v said on stderr: %s", args, errb.String())
	}
	return out.String(), code
}

var (
	goldenOnce  sync.Once
	goldenFiles map[string]string
	goldenErr   error
)

// readArchive reads testdata/golden.txt: the files the scripts printed,
// one after another, each after a line "-- NAME SIZE --" and followed by a
// newline of the archive's own, so that every byte of a file is kept.
func readArchive(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for len(data) > 0 {
		nl := bytes.IndexByte(data, '\n')
		if nl < 0 {
			return nil, fmt.Errorf("%s: a header without its end", path)
		}
		f := strings.Fields(string(data[:nl]))
		if len(f) != 4 || f[0] != "--" || f[3] != "--" {
			return nil, fmt.Errorf("%s: not a header: %q", path, data[:nl])
		}
		n, err := strconv.Atoi(f[2])
		if err != nil || nl+1+n+1 > len(data) || data[nl+1+n] != '\n' {
			return nil, fmt.Errorf("%s: %s is not %s bytes and a newline", path, f[1], f[2])
		}
		files[f[1]] = string(data[nl+1 : nl+1+n])
		data = data[nl+1+n+1:]
	}
	return files, nil
}

// golden is a file of testdata/golden.txt.
func golden(t *testing.T, name string) string {
	t.Helper()
	goldenOnce.Do(func() { goldenFiles, goldenErr = readArchive(filepath.Join("testdata", "golden.txt")) })
	if goldenErr != nil {
		t.Fatal(goldenErr)
	}
	s, ok := goldenFiles[name]
	if !ok {
		t.Fatalf("testdata/golden.txt holds no %s", name)
	}
	return s
}

// goldenUnder is the names of testdata/golden.txt's files in a folder.
func goldenUnder(t *testing.T, dir string) []string {
	golden(t, "table.md")
	var names []string
	for name := range goldenFiles {
		if strings.HasPrefix(name, dir+"/") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// goldenFile writes a file of testdata/golden.txt to a folder of the
// test's own, and gives its path.
func goldenFile(t *testing.T, name string) string {
	path := filepath.Join(t.TempDir(), filepath.Base(name))
	if err := os.WriteFile(path, []byte(golden(t, name)), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func same(t *testing.T, what, got, want string) {
	t.Helper()
	if got == want {
		return
	}
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var gl, wl string
		if i < len(g) {
			gl = g[i]
		}
		if i < len(w) {
			wl = w[i]
		}
		if gl != wl {
			t.Errorf("%s differs from the Python script's at line %d:\n got  %q\n want %q", what, i+1, gl, wl)
			return
		}
	}
}

func TestAsTheScriptsPrinted(t *testing.T) {
	for _, c := range []struct {
		golden string
		args   []string
		code   int
	}{
		{"summarize-gnosh.json", []string{"proxy", "summarize", "testdata/runs/gnosh/proxy.jsonl"}, 0},
		{"summarize-torn.json", []string{"proxy", "summarize", "testdata/proxy-torn.jsonl"}, 0},
		{"summarize-codex.json", []string{"proxy", "summarize", "testdata/runs/codex/proxy.jsonl"}, 0},
		{"sessions.jsonl", []string{"sessions", "testdata/runs/gnosh", "testdata/runs/codex/", "testdata/runs/none"}, 0},
		{"analyze.jsonl", []string{"analyze", "testdata/runs/gnosh", "testdata/runs/codex", "testdata/runs/none/", "testdata/runs/nothere"}, 0},
		{"rescore.jsonl", []string{"rescore", "testdata/rows.jsonl"}, 0},
		{"table.md", []string{"table", "testdata/rows.jsonl"}, 0},
		{"table-lanes.md", []string{"table", "testdata/rows.jsonl", "--lane=h100", "--lane=lane-x"}, 0},
		{"compare.md", []string{"compare", "testdata/rows.jsonl"}, 0},
		{"rounds.txt", []string{"rounds", "testdata/rows.jsonl"}, 0},
		{"reads.txt", []string{"reads", "testdata/runs/gnosh", "testdata/runs/codex", "testdata/runs/none"}, 0},
		{"memerrors.txt", []string{"memerrors", "testdata/runs/gnosh", "testdata/runs/codex"}, 0},
		{"prefixdiff.txt", []string{"prefixdiff", "testdata/runs/gnosh"}, 0},
		{"replay-opts/summary.json", []string{"proxy", "summarize", goldenFile(t, "replay-opts/proxy.jsonl")}, 0},
		{"replay-plain/summary.json", []string{"proxy", "summarize", goldenFile(t, "replay-plain/proxy.jsonl")}, 0},
	} {
		t.Run(c.golden, func(t *testing.T) {
			got, code := bt(t, "", nil, c.args...)
			if code != c.code {
				t.Errorf("exit %d, want %d", code, c.code)
			}
			same(t, c.golden, got, golden(t, c.golden))
		})
	}
}

func TestRow(t *testing.T) {
	summ := strings.TrimSpace(golden(t, "summarize-gnosh.json"))
	codex := strings.TrimSpace(golden(t, "summarize-codex.json"))
	for _, c := range []struct {
		golden string
		args   []string
	}{
		{"row-gnosh.json", []string{"testdata/runs/gnosh", "lane-a", "test-model", "65536", "gnosh", "gnosh dryrun-tree +variant v", "rename", "1", "1", "FAIL: the old name is still in", "1765500000.123456789", "1765500123.987654321", "false", summ, "0 0", "FAIL: 0/6 changes done", "v", "", "", "on", "lean", "on", "", "", "", "3600", "", "262144", "", "", "llamacpp"}},
		{"row-swarm.json", []string{"testdata/runs/gnosh", "lane-b", "test-model", "32768", "gnosh-swarm", "gnosh x +swarm 3", "algos", "2", "0", "PASS: 9/9", "100.05", "200.1", "true", summ, "124 0 137", "", "", "3", "12.3", "on", "full", "off", "2", "1", "5", "600", "7200", "", "low", "medium", "openai-compatible"}},
		{"row-codex.json", []string{"testdata/runs/codex", "lane-c", "qwen", "65536", "codex", "codex-cli 0.167.0", "bugs", "3", "1", "FAIL: 1/6 bugs fixed", "5", "6", "false", codex, "1", "", "", "", "", "", "", "", "", "", "", "3600", "", "", "", "", ""}},
	} {
		got, code := bt(t, "", nil, append([]string{"row"}, c.args...)...)
		if code != 0 {
			t.Errorf("%s: exit %d", c.golden, code)
		}
		same(t, c.golden, got, golden(t, c.golden))
	}
	if _, code := bt(t, "", nil, "row", "too", "few"); code != 2 {
		t.Errorf("row with too few arguments: exit %d, want 2", code)
	}
}

// standInUpstream is the stand-in model server the replay was made
// against: it answers a request with the reply the request carries in
// "bench_reply", or with usage worked out from the body (a quarter of its
// bytes; the bytes it shares with the request before, a quarter of them
// cached), and records every body and its headers in dir.
func standInUpstream(t *testing.T, dir string) *httptest.Server {
	type reply struct {
		Status int               `json:"status"`
		Type   string            `json:"type"`
		Events []json.RawMessage `json:"events"`
		JSON   json.RawMessage   `json:"json"`
		Text   *string           `json:"text"`
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	n := 0
	var prev []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		n++
		k := n
		common := 0
		for common < len(prev) && common < len(body) && prev[common] == body[common] {
			common++
		}
		prev = body
		mu.Unlock()
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("%03d.json", k)), body, 0o644)
		var hs []string
		for name, vs := range r.Header {
			if name == "Connection" {
				continue
			}
			hs = append(hs, name+": "+strings.Join(vs, ", "))
		}
		sort.Strings(hs)
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("%03d.headers", k)), []byte(r.Method+" "+r.URL.RequestURI()+"\n"+strings.Join(hs, "\n")+"\n"), 0o644)
		var req struct {
			Reply     *reply `json:"bench_reply"`
			MaxTokens any    `json:"max_tokens"`
		}
		_ = json.Unmarshal(body, &req)
		rep := req.Reply
		if rep == nil {
			out := 1
			if f, ok := req.MaxTokens.(float64); ok && f == float64(int(f)) {
				out = int(f)
			}
			usage := fmt.Sprintf(`{"choices": [{"index": 0, "message": {"role": "assistant", "content": "ok"}, "finish_reason": "stop"}], "usage": {"prompt_tokens": %d, "completion_tokens": %d, "prompt_tokens_details": {"cached_tokens": %d}}}`, len(body)/4, out, common/4)
			rep = &reply{Status: 200, Type: "application/json", JSON: json.RawMessage(usage)}
		}
		w.Header().Set("Content-Type", rep.Type)
		if rep.Events != nil {
			w.WriteHeader(rep.Status)
			f, _ := w.(http.Flusher)
			for _, e := range rep.Events {
				var s string
				if json.Unmarshal(e, &s) == nil {
					_, _ = io.WriteString(w, s)
				} else {
					fmt.Fprintf(w, "data: %s\n\n", e)
				}
				if f != nil {
					f.Flush()
				}
			}
			return
		}
		data := []byte(rep.JSON)
		if rep.Text != nil {
			data = []byte(*rep.Text)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(rep.Status)
		_, _ = w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// startProxy starts "benchtool proxy serve" against upstream and gives
// its address; it is stopped when the test ends.
func startProxy(t *testing.T, dir, upstream string, opts ...string) string {
	t.Helper()
	args := append([]string{"proxy", "serve", "--listen", "127.0.0.1:0", "--port-file", filepath.Join(dir, "port"),
		"--upstream", upstream, "--model", "test-model", "--window", "65536",
		"--dump", filepath.Join(dir, "requests"), "--log", filepath.Join(dir, "proxy.jsonl")}, opts...)
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "BENCHTOOL_MAIN=1", "BENCH_UPSTREAM_KEY=example-key")
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	for i := 0; i < 100; i++ {
		if port, err := os.ReadFile(filepath.Join(dir, "port")); err == nil && len(port) > 0 {
			return "http://127.0.0.1:" + string(port)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the proxy never wrote its port")
	return ""
}

// normalLog is a proxy log without what the clock decides: the times, and
// the timings the proxy took for itself.
func normalLog(t *testing.T, data string) []string {
	t.Helper()
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(data), "\n") {
		o, err := parseObj([]byte(line))
		if err != nil {
			t.Fatalf("a log line that is not JSON: %s", line)
		}
		n := newObj()
		for _, k := range o.keys {
			if k == "t0" || k == "t1" || o.get("timing") == "proxy" && (k == "prompt_ms" || k == "predicted_ms") {
				continue
			}
			n.set(k, o.get(k))
		}
		out = append(out, pyDumpsText.dumps(n))
	}
	return out
}

func TestProxyReplay(t *testing.T) {
	items, err := os.ReadFile("testdata/replay/items.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		opts []string
	}{
		{"replay-opts", []string{"--max-tokens-cap", "4096", "--reasoning-effort", "medium"}},
		{"replay-plain", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			up := standInUpstream(t, filepath.Join(dir, "upstream"))
			proxy := startProxy(t, dir, up.URL+"/v1", c.opts...)
			sc := bufio.NewScanner(bytes.NewReader(items))
			for sc.Scan() {
				f := strings.Fields(sc.Text())
				nn, method, path := f[0], f[1], f[2]
				var body io.Reader
				if data, err := os.ReadFile(filepath.Join("testdata", "replay", nn+".json")); err == nil {
					body = bytes.NewReader(data)
				}
				req, err := http.NewRequest(method, proxy+path, body)
				if err != nil {
					t.Fatal(err)
				}
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatalf("%s: %v", nn, err)
				}
				got, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if want := golden(t, c.name+"/responses/"+nn+".status"); strconv.Itoa(resp.StatusCode) != want {
					t.Errorf("%s %s %s: status %d, want %s", nn, method, path, resp.StatusCode, want)
				}
				same(t, nn+"'s answer", string(got), golden(t, c.name+"/responses/"+nn+".body"))
			}
			// What reached the server, and what the proxy saved of it.
			for _, sub := range []string{"upstream", "requests"} {
				want := goldenUnder(t, c.name+"/"+sub)
				got, _ := filepath.Glob(filepath.Join(dir, sub, "*"))
				if len(got) != len(want) || len(want) == 0 {
					t.Errorf("%s: %d files, want %d", sub, len(got), len(want))
					continue
				}
				for _, w := range want {
					g, err := os.ReadFile(filepath.Join(dir, sub, path.Base(w)))
					if err != nil {
						t.Error(err)
						continue
					}
					same(t, w, string(g), golden(t, w))
				}
			}
			// The log, but for the clock: the lines are written once each
			// answer is sent, so they are waited for.
			deadline := time.Now().Add(5 * time.Second)
			want := normalLog(t, golden(t, c.name+"/proxy.jsonl"))
			var got []string
			for {
				data, _ := os.ReadFile(filepath.Join(dir, "proxy.jsonl"))
				got = normalLog(t, string(data))
				if len(got) >= len(want) || time.Now().After(deadline) {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			same(t, "the proxy's log", strings.Join(got, "\n"), strings.Join(want, "\n"))
		})
	}
}

func TestProxyWithoutServer(t *testing.T) {
	dir := t.TempDir()
	proxy := startProxy(t, dir, "http://127.0.0.1:9")
	data, _ := os.ReadFile("testdata/replay/11.json")
	resp, err := http.Post(proxy+"/v1/chat/completions", "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 502 || !strings.HasPrefix(string(body), `{"error": {"message": "bench proxy: upstream failed: `) {
		t.Errorf("got %d %s", resp.StatusCode, body)
	}
	time.Sleep(100 * time.Millisecond)
	log, _ := os.ReadFile(filepath.Join(dir, "proxy.jsonl"))
	o, err := parseObj(bytes.TrimSpace(log))
	if err != nil {
		t.Fatalf("log %q: %v", log, err)
	}
	if o.get("status") != nil || !strings.HasPrefix(asString(o.get("error")), "upstream: ") || o.get("timing") != "proxy" || o.get("kind") != "summary" {
		t.Errorf("log line %s", pyDumps.dumps(o))
	}
}

func TestCacheTestAndStreams(t *testing.T) {
	up := standInUpstream(t, t.TempDir())
	got, code := bt(t, "", []string{"URL=" + up.URL + "/v1/chat/completions"}, "cachetest", "test-model", "marker-1")
	if code != 0 {
		t.Errorf("cachetest: exit %d", code)
	}
	same(t, "cachetest", got, golden(t, "cachetest.txt"))

	got, code = bt(t, "", []string{"URL=" + up.URL + "/v1/chat/completions", "MODEL=test-model"}, "streams")
	if code != 0 {
		t.Errorf("streams: exit %d", code)
	}
	re := regexp.MustCompile(`^(\d) stream\(s\): +(\d+) tokens in +\d+\.\d s -> +\d+\.\d tok/s in all, +\d+\.\d per stream$`)
	lines := strings.Split(strings.TrimSpace(got), "\n")
	want := []int{1, 2, 3, 4, 6, 8}
	if len(lines) != len(want) {
		t.Fatalf("streams printed %q", got)
	}
	for i, l := range lines {
		m := re.FindStringSubmatch(l)
		if m == nil || m[1] != strconv.Itoa(want[i]) || m[2] != strconv.Itoa(256*want[i]) {
			t.Errorf("streams line %q", l)
		}
	}
}

func TestServerFacts(t *testing.T) {
	si := &standIn{}
	srv := httptest.NewServer(si)
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	blocks := strings.Split(golden(t, "serverfacts.txt"), "## ")[1:]
	for _, b := range blocks {
		lines := strings.SplitN(strings.TrimSpace(b), "\n", 2)
		var n, rc int
		var args string
		if _, err := fmt.Sscanf(lines[0], "%d rc=%d", &n, &rc); err != nil {
			t.Fatal(err)
		}
		_, args, _ = strings.Cut(lines[0], "args: ")
		args = strings.ReplaceAll(args, "STANDIN", host)
		want, err := parseObj([]byte(strings.ReplaceAll(lines[1], "STANDIN", host)))
		if err != nil {
			t.Fatal(err)
		}
		out, code := bt(t, "", nil, append([]string{"serverfacts"}, strings.Fields(args)...)...)
		if code != rc {
			t.Errorf("case %d (%s): exit %d, want %d", n, args, code, rc)
		}
		got, err := parseObj([]byte(out))
		if err != nil {
			t.Fatalf("case %d: %q: %v", n, out, err)
		}
		// The error is said in Go's words, where Python's repr of an
		// exception was: only its beginning is the same.
		for _, k := range []string{"error", "not_ready"} {
			if w, ok := want.get(k).(string); ok && strings.Contains(w, "could not be read: ") {
				g := asString(got.get(k))
				if !strings.HasPrefix(g, "the list of models could not be read: ") {
					t.Errorf("case %d: %s %q", n, k, g)
				}
				got.set(k, w)
			}
		}
		if pyDumps.dumps(got) != pyDumps.dumps(want) {
			t.Errorf("case %d (%s):\n got  %s\n want %s", n, args, pyDumps.dumps(got), pyDumps.dumps(want))
		}
	}
	out, _ := bt(t, "", nil, "dryrun", "asked", srv.URL)
	want := strings.Join(func() []string {
		var l []string
		_ = json.Unmarshal([]byte(golden(t, "serverfacts-asked.json")), &l)
		return l
	}(), " ")
	same(t, "what the stand-in was asked", strings.TrimSpace(out), want)
}

func TestWaitPlan(t *testing.T) {
	if _, code := bt(t, "", nil, "waitplan", "testdata/runs/gnosh/home/.local/share/gnosh/projects", "2"); code != 0 {
		t.Errorf("a plan in mem: exit %d", code)
	}
	if _, code := bt(t, "", nil, "waitplan", "testdata/runs/codex", "1"); code != 1 {
		t.Errorf("no plan: exit %d", code)
	}
	if _, code := bt(t, "", nil, "waitplan", "testdata/runs/codex", "60", "999999999"); code != 1 {
		t.Errorf("no plan, and the planner gone: exit %d", code)
	}
}

func TestGetAndClock(t *testing.T) {
	in := `{"a": "x", "b": 1.0, "c": null, "lane": "m"}` + "\n" + `{"a": "y", "lane": "n"}` + "\n {\n \"a\": \"z\", \"lane\": \"m\"\n}\n"
	if got, _ := bt(t, in, nil, "get", "a", "b", "c"); got != "\"x\" 1.0 null\n\"y\" null null\n\"z\" null null\n" {
		t.Errorf("get: %q", got)
	}
	if got, _ := bt(t, in, nil, "get", "-raw", "-where", "lane=m", "a", "c"); got != "x \nz \n" {
		t.Errorf("get -raw -where: %q", got)
	}
	now := float64(time.Now().UnixNano()) / 1e9
	t0 := strconv.FormatFloat(now-10, 'f', 9, 64)
	if got, _ := bt(t, "", nil, "cap", t0, "100", "3600"); got != "90\n" && got != "89\n" {
		t.Errorf("cap with 90 s of the run left: %q", got)
	}
	if got, _ := bt(t, "", nil, "cap", t0, "5", "3600"); got != "1\n" {
		t.Errorf("cap with nothing left: %q", got)
	}
	if got, _ := bt(t, "", nil, "cap", t0, "100", "30"); got != "30\n" {
		t.Errorf("cap under the session's own: %q", got)
	}
	if _, code := bt(t, "", nil, "left", t0, "100"); code != 0 {
		t.Errorf("left with time left: exit %d", code)
	}
	if _, code := bt(t, "", nil, "left", t0, "5"); code != 1 {
		t.Errorf("left with none: exit %d", code)
	}
	if got, _ := bt(t, "", nil, "since", t0); !regexp.MustCompile(`^1\d\.\d\n$`).MatchString(got) {
		t.Errorf("since: %q", got)
	}
}

func TestCrushDatabase(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("no sqlite3 command")
	}
	run := t.TempDir()
	for _, db := range []struct{ dir, sql string }{
		{"data", `create table messages (id integer primary key, session_id text, parts text, is_summary_message integer, popped integer);
insert into messages (parts, is_summary_message, popped) values
 ('[{"type": "text", "data": {"text": "hi"}}, {"type": "tool_call", "data": {"name": "bash", "input": "{}"}}]', 0, 0),
 ('[{"type": "tool_call", "data": {"name": "gnovm_run", "input": "mem.Todo(\"a\").Push()\nmem.Pop(\"x\")"}}, {"type": "tool_call", "data": {"name": "gnovm_run", "input": "mem.Next()"}}]', 0, 1),
 ('not json', 1, 0),
 (NULL, 0, 1),
 ('[{"type": "tool_call", "data": {}}, {"type": "tool_call", "data": {"name": "bash"}}]', 0, 0);
create table sessions (id text primary key);
insert into sessions values ('s1'), ('s2');`},
		{"data2", `create table messages (id integer primary key, parts text, is_summary_message integer);
insert into messages (parts, is_summary_message) values
 ('[{"type": "tool_call", "data": {"name": "view"}}, {"type": "tool_call", "data": {"name": "bash"}}]', 1);
create table sessions (id text primary key);
insert into sessions values ('s3');`},
	} {
		if err := os.MkdirAll(filepath.Join(run, db.dir), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sqlite3", filepath.Join(run, db.dir, "crush.db"))
		cmd.Stdin = strings.NewReader(db.sql)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("sqlite3: %v: %s", err, out)
		}
	}
	got, _ := bt(t, "", nil, "analyze", run)
	// What analyze.py printed for the same two databases.
	want := `{"dir": "RUN", "popped": 2, "summary_messages": 2, "sessions": 3, "tools": {"bash": 3, "gnovm_run": 2, "?": 1, "view": 1}, "mem": {"Todo": 1, "Pop": 1, "Next": 1}}`
	same(t, "analyze of a crush run", strings.TrimSpace(got), strings.ReplaceAll(want, "RUN", run))
}
