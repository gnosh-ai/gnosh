package improve

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// A model's part in gnosh's work on itself is a run of gnosh -p, in a work
// tree of gnosh's source, with the tools it is given and no others. Its
// output is stream-json: each of the model's replies says its model and its
// usage, so what the run spends is counted as it goes, and the run is
// stopped the moment it passes its cap.

// Agent is one run of gnosh -p, in minimal mode (--bare): no mem, no
// feature, hook, instruction file or MCP server of the machine's, and
// every request on the model named (--small-model and --fallback-model
// name it too), so that a config that sends side jobs or a fallback to a
// hosted model sends none of this run's.
type Agent struct {
	// Exe is the gnosh program, and Dir the folder the run works in.
	Exe, Dir string
	// Model is the model ref (-m); Tools the tools it has (--tools);
	// Mode its permission mode.
	Model, Tools, Mode string
	// Prompt is what it is asked, and System what is appended to its
	// system prompt.
	Prompt, System string
	// Schema, when not empty, is the JSON schema its answer must meet
	// (--json-schema).
	Schema string
	// Cap is the most it may spend, in dollars.
	Cap float64
	// MaxTurns bounds its requests.
	MaxTurns int
	// Timeout bounds its time.
	Timeout time.Duration
	// Log, when not nil, is given every line the run prints.
	Log io.Writer
	// SideModel is the model of its side requests and its fallback
	// (--small-model, --fallback-model), so that nothing of the run goes to
	// another model than the one named; Model when empty.
	SideModel string
	// Effort is its reasoning effort (--effort), when set.
	Effort string
	// Settings, when set, is laid over the config for the run alone
	// (--settings): the lane of the model server, say.
	Settings string
	// Env is added to its environment; with Sealed, it is the whole of it.
	Env    []string
	Sealed bool
}

// Outcome is how a run of gnosh -p ended.
type Outcome struct {
	// Text is the run's result, and Structured its answer when a schema
	// was given.
	Text       string
	Structured json.RawMessage
	// Dollars is what it spent; Capped says it was stopped at its cap.
	Dollars float64
	Capped  bool
}

// streamLine is the part of a stream-json line a run reads.
type streamLine struct {
	Type    string `json:"type"`
	IsError bool   `json:"is_error"`
	Message struct {
		Model string `json:"model"`
		Usage Usage  `json:"usage"`
	} `json:"message"`
	Result     *string                     `json:"result"`
	Errors     []string                    `json:"errors"`
	Structured json.RawMessage             `json:"structured_output"`
	ModelUsage map[string]modelUsageCounts `json:"modelUsage"`
}

// modelUsageCounts is one model's line of a result's modelUsage.
type modelUsageCounts struct {
	Input      int `json:"inputTokens"`
	Output     int `json:"outputTokens"`
	CacheRead  int `json:"cacheReadInputTokens"`
	CacheWrite int `json:"cacheCreationInputTokens"`
}

// args are the command line of the run.
func (a Agent) args(systemFile string) []string {
	side := firstNonEmpty(a.SideModel, a.Model)
	args := []string{"-p", "--model", a.Model, "--small-model", side, "--fallback-model", side,
		"--tools", a.Tools, "--bare",
		"--permission-mode", firstNonEmpty(a.Mode, "acceptEdits"), "--permission-prompts", "none",
		"--output-format", "stream-json", "--verbose", "--no-session-persistence",
		"--cwd", a.Dir}
	if a.Effort != "" {
		args = append(args, "--effort", a.Effort)
	}
	if a.Settings != "" {
		args = append(args, "--settings", a.Settings)
	}
	if a.MaxTurns > 0 {
		args = append(args, "--max-turns", strconv.Itoa(a.MaxTurns))
	}
	if a.Schema != "" {
		args = append(args, "--json-schema", a.Schema)
	}
	if systemFile != "" {
		args = append(args, "--append-system-prompt-file", systemFile)
	}
	return append(args, "--", a.Prompt)
}

// Run runs it and counts what it spends.
func (a Agent) Run(ctx context.Context) (Outcome, error) {
	if a.Cap <= 0 {
		return Outcome{}, fmt.Errorf("improve: no money is left for a model's run today")
	}
	systemFile := ""
	if a.System != "" {
		f, err := os.CreateTemp("", "gnosh-improve-system-*.md")
		if err != nil {
			return Outcome{}, err
		}
		systemFile = f.Name()
		defer os.Remove(systemFile)
		_, werr := f.WriteString(a.System)
		if cerr := f.Close(); werr != nil || cerr != nil {
			return Outcome{}, fmt.Errorf("improve: writing the run's instructions: %v %v", werr, cerr)
		}
	}
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = 90 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, a.Exe, a.args(systemFile)...)
	cmd.Dir = a.Dir
	cmd.Env = append(os.Environ(), a.Env...)
	if a.Sealed {
		cmd.Env = a.Env
	}
	setGroup(cmd)
	cmd.Cancel = func() error { return killGroup(cmd) }
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return Outcome{}, err
	}
	var stderr tail
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return Outcome{}, fmt.Errorf("improve: starting %s: %v", a.Exe, err)
	}
	var (
		mu      sync.Mutex
		res     Outcome
		final   *streamLine
		counted float64
	)
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 256*1024), 16<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if a.Log != nil {
			_, _ = a.Log.Write(append(append([]byte(nil), line...), '\n'))
		}
		var sl streamLine
		if json.Unmarshal(line, &sl) != nil {
			continue
		}
		switch sl.Type {
		case "assistant":
			mu.Lock()
			counted += Cost(firstNonEmpty(sl.Message.Model, a.Model), sl.Message.Usage)
			over := counted > a.Cap
			mu.Unlock()
			if over && !res.Capped {
				res.Capped = true
				_ = killGroup(cmd)
			}
		case "result":
			final = &sl
		}
	}
	waitErr := cmd.Wait()
	res.Dollars = counted
	if final != nil {
		// The result counts every request, side requests included: the
		// larger count stands.
		var all float64
		for model, u := range final.ModelUsage {
			all += Cost(model, Usage{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite})
		}
		res.Dollars = max(res.Dollars, all)
		if final.Result != nil {
			res.Text = *final.Result
		}
		res.Structured = final.Structured
		if final.IsError && !res.Capped {
			return res, fmt.Errorf("improve: the model's run failed: %s", strings.Join(final.Errors, "; "))
		}
	}
	if res.Capped {
		return res, nil
	}
	if waitErr != nil {
		return res, fmt.Errorf("improve: the model's run failed (%v): %s", waitErr, lastLines(string(stderr.b), 5))
	}
	if final == nil {
		return res, fmt.Errorf("improve: the model's run gave no result: %s", lastLines(string(stderr.b), 5))
	}
	return res, nil
}

// tail keeps the last tailKept bytes written to it, from a character's
// start.
type tail struct{ b []byte }

const tailKept = 64 << 10

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if over := len(t.b) - tailKept; over > 0 {
		for over < len(t.b) && !utf8.RuneStart(t.b[over]) {
			over++
		}
		t.b = append(t.b[:0], t.b[over:]...)
	}
	return len(p), nil
}

// lastLines is the last n lines of s, on one line.
func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}
