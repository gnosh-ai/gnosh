package shelltool

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// This file holds what the model is told about the tools: gnosh's own
// words, built from the manager's real limits so that they stay true when
// the limits change.

// bashSpec describes the Bash tool to the model.
func (m *Manager) bashSpec() core.ToolSpec {
	o := &m.opt
	var b strings.Builder
	fmt.Fprintf(&b, `Runs a shell command and returns its output.

- A fresh %s runs it in the working directory, with no terminal and an empty stdin: pass the flags that answer prompts (-y, --yes, --no-edit), and never start an editor or a pager.
- Only the working directory carries over to your next command, and only inside the project: put steps that share variables, functions or options in one command.
- Output over %d characters (%d when the command failed) is cut in the middle.
- %s: %d (%s) by default, at most %d (%s).
`, filepath.Base(m.shell), o.MaxOutputChars, o.MaxFailedOutputChars, argTimeout,
		o.DefaultTimeout.Milliseconds(), seconds(o.DefaultTimeout), o.MaxTimeout.Milliseconds(), seconds(o.MaxTimeout))
	if o.TimeoutToBackground && !o.NoBackground {
		fmt.Fprintf(&b, "- A command still running at its timeout goes on in the background.\n")
	} else {
		fmt.Fprintf(&b, "- At its timeout, the command and everything it started are stopped.\n")
	}
	if o.NoBackground {
		fmt.Fprintf(&b, "- Background commands are off in this session: every command must end within its %s; never end one with & to keep a process alive.", argTimeout)
	} else {
		fmt.Fprintf(&b, "- For a server, a watcher or anything long, set %s. Never fucking end a command with & to keep a process alive.", argBackground)
	}

	if sb := o.Sandbox; sb != nil {
		if sb.Writes == "" {
			fmt.Fprintf(&b, "\n\nIn the sandbox:\n- Commands on this machine run in a sandbox: they read and write files as usual, and %s.", sb.network())
		} else {
			fmt.Fprintf(&b, "\n\nIn the sandbox:\n- Commands on this machine run in a sandbox: they write only in %s, %s, and read everything else as usual.", sb.Writes, sb.network())
		}
		if !sb.Unsandboxed {
			b.WriteString("\n- It cannot be left in this session: when a command must write elsewhere or reach the network, tell the person.")
		}
	}

	// What is said of other machines is the same whether or not any is
	// declared, so that the tools a model is sent are the same bytes in
	// every session. Which machines there are goes with the first prompt.
	fmt.Fprintf(&b, `

On another machine:
- %[1]s names a declared machine (listed with your first prompt): ssh runs the command there, in its login shell and home directory, with nothing carried over, not even the directory (put cd and the work in one command), and no %[2]s; at its timeout it is stopped, but a program there that prints nothing may outlive the stop.
- A path belongs to the machine it was seen on, which each result names first: <host>name (account@address)</host><cwd>directory</cwd>.
- With machines declared, never type ssh or scp in a command.`, argHost, argBackground)

	params := []param{
		{argCommand, "string", "The command, as you would type it at a shell prompt."},
		{argDescription, "string", "What it does, in a few plain words, for the person watching."},
		{argTimeout, "number", "How long it may run, in milliseconds."},
		{argBackground, "boolean", "Start it in the background and return at once."},
		{argHost, "string", "A declared machine to run it on. Leave it out to run on this machine."},
	}
	if o.Sandbox != nil && o.Sandbox.Unsandboxed {
		params = append(params, param{argNoSandbox, "boolean", "Run it outside the sandbox: only to retry a command the sandbox stopped."})
	}
	return core.ToolSpec{
		Name:        BashName,
		Description: b.String(),
		InputSchema: schema([]string{argCommand}, params...),
	}
}

// outputSpec describes the TaskOutput tool to the model.
func (m *Manager) outputSpec() core.ToolSpec {
	text := fmt.Sprintf(`Returns what a background command has printed since you last asked, and whether it is still running.

- %[1]s is the id %[2]s gave when it started the command with %[3]s.
- Each call returns only output you have not been given yet, so ask again later for more. The whole output stays in the command's output file.
- %[4]s, if you give one, is a regular expression: only the new lines that match it are returned, and the other new lines are passed over for good. The syntax is RE2's, which has no look-around and no back-references.
- At most %[5]d characters are returned; longer output is shown as its start and its end.
- When the command has ended, the result says how: its exit code, or the signal that killed it.`,
		argTaskID, BashName, argBackground, argFilter, m.opt.MaxOutputChars)
	return core.ToolSpec{
		Name:        OutputName,
		Description: text,
		InputSchema: schema([]string{argTaskID},
			param{argTaskID, "string", "The id of the background command."},
			param{argFilter, "string", "A regular expression; only matching lines are returned."},
		),
	}
}

// stopSpec describes the TaskStop tool to the model.
func (m *Manager) stopSpec() core.ToolSpec {
	started := fmt.Sprintf("that %s started with %s", BashName, argBackground)
	if m.opt.OnMonitor != nil && !m.opt.NoBackground {
		started += fmt.Sprintf(", or the command a %s call watches", MonitorName)
	}
	text := fmt.Sprintf(`Stops a background command %s, and everything it started.`, started)
	return core.ToolSpec{
		Name:        StopName,
		Description: text,
		InputSchema: schema([]string{argTaskID},
			param{argTaskID, "string", "The id of what to stop."},
		),
	}
}

// param is one argument in a tool's schema.
type param struct {
	name, kind, about string
}

// schema writes the JSON Schema of a tool's arguments: an object with the
// given properties, in the order given, of which required must be there.
func schema(required []string, params ...param) json.RawMessage {
	var b bytes.Buffer
	b.WriteString(`{"type":"object","properties":{`)
	for i, p := range params {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(jsonText(p.name))
		b.WriteString(`:{"type":`)
		b.Write(jsonText(p.kind))
		b.WriteString(`,"description":`)
		b.Write(jsonText(p.about))
		b.WriteByte('}')
	}
	b.WriteString(`},"required":`)
	b.Write(jsonText(required))
	b.WriteString(`,"additionalProperties":false}`)
	return b.Bytes()
}

// jsonText encodes v as JSON, leaving <, > and & as they are.
func jsonText(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		// It is only ever given strings and lists of strings, which always
		// encode.
		return []byte(`""`)
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}
