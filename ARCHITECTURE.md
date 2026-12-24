# gnosh architecture

gnosh is an AI coding harness for the terminal: it sits between a person, a
language model and the machine, lets the model read, edit and run things under
the person's rules, and keeps the model's plan and findings in `mem`, in Gno,
on disk. It is written in Go, from scratch (see PROVENANCE.md).

## The four decisions everything else follows from

1. **Standard library first.** One Go module (`github.com/gnosh-ai/gnosh`,
   Go 1.27). The harness uses the standard library, `golang.org/x/term` and
   `golang.org/x/sys`, and nothing else. The carried GnoVM subsystem uses
   gno's own module and a pure-Go SQLite, pinned at the versions it was
   tested with (PROVENANCE.md lists them). Nothing is added without Jae's
   say: every dependency is something that can be compromised in a commit.
   No Charm code of any kind, application or library.
2. **Claude Code's public conventions.** Flag names, tool names and argument
   shapes, permission modes and rule syntax, hook events and their JSON
   protocol, memory files, slash commands, skills: where Claude Code has a
   documented way and gnosh has no reason to differ, gnosh does it that way,
   because that is what Jae knows. `spec/cc/` holds the details. gnosh has
   its own look and its own words; it borrows interfaces, never text or art.
3. **An inline interface.** gnosh draws in the terminal's own scrollback: no
   alternate screen, no mouse capture. Finished output is written once and
   left alone, so selecting, copying and scrolling are the terminal's own.
   Only a small live region at the bottom (the answer being written, the
   input box, a status line) is redrawn.
4. **The context is a call stack.** What the model is sent is a *view*
   computed from the full transcript, not the transcript itself. A finished
   frame (a todo in `mem`) leaves the view and its result stays. Nothing is
   ever deleted from the transcript. `spec/gnosh/` holds the rules.

## Packages

`main.go` dispatches the GnoVM worker and hands everything else to
`internal/app`. `features.go` is the one place a feature is registered.

| package | what it is |
|---|---|
| `internal/core` | The shared vocabulary: messages and blocks, provider and tool interfaces, stream events, errors. Standard library only. |
| `internal/llm` | Model services: the OpenAI-compatible chat-completions wire format, llama.cpp's extras, Anthropic's messages format. HTTP and server-sent events on `net/http`. Time limits. No retries (the loop decides those). |
| `internal/agent` | The loop: send, stream, ask the gate, run tools, feed results back, repeat. It imports only `internal/core`; the model, the tools, the log, the gate, the moments and the turn-end drivers are ports. |
| `internal/transcript` | Sessions as append-only JSONL files, and the view the model is sent: rewinds, summaries, the frame rule, the slide, asides, repair. `CONFORMANCE.md` ties it to `spec/gnosh/frames.md`. |
| `internal/permission` | The decision engine: modes, rules, its own reader of shell command lines, path rules, the read-only command table, protected paths. |
| `internal/hooks` | Hook events and their protocol, strict configuration, failing closed. |
| `internal/config`, `internal/trust` | `gnosh.json` (JSON with comments: Claude Code's `permissions`, `hooks` and `env`, and gnosh's own `providers`, `models`, `hosts` and `options` beside them), the state file, `doctor`; the folder-trust record and what an untrusted folder may still do. |
| `internal/cli` | The argument parser and the table of commands and flags. |
| `internal/instructions` | The instruction files a project and a person keep for the model. |
| `internal/prompt` | Every word gnosh says to a model, one text per file, and the defusing of control tokens. |
| `internal/tools/fstools` | Read, Write, Edit, Glob, Grep, and the gitignore matching they share. |
| `internal/tools/shelltool` | Bash, background commands, stopping them, and the one road to a declared host: commands there, and copying a file back. |
| `internal/text` | Text for terminals: grapheme clusters, display width, ANSI-aware wrapping and truncation, styles, colour profiles, gradients. Pure functions. |
| `internal/term` | The terminal itself: raw mode, key decoding, resize, capabilities, the live-region renderer. `internal/term/vtest` is a screen emulator for tests. |
| `internal/markdown` | Streaming Markdown to styled lines, with a rule for which lines are final. |
| `internal/diff` | Line and word differences, the unified format, a terminal rendering. |
| `internal/ui`, `internal/ui/editor`, `internal/ui/menu` | The interactive session: committed scrollback above, a small live region below; the prompt box; the questions put to a person. |
| `internal/app` | The program: startup and shutdown, the session, the adapters that attach the loop's ports to the packages above, print mode, the plain session, sub-agents, the feature seam. |
| `internal/memjoin` | A feature: the GnoVM machines, `mem` and frames joined to the program, as `spec/gnosh/integration-contract.md` lists it. |
| `internal/pushlook` | The look at what a `git push` of the model's sends, as git makes it: a `git` that goes first on its command's PATH, the hooks that one gives a push, and gnosh as they start it. |
| `internal/deliver` | A feature: deliverables. The `Deliver` tool by which the model names the thing a person asked for, the list of them (built from the session's file), and the small server that hands a delivered file over as an address, on this machine only. |
| `internal/inbox` | A feature: messages between a person's machines. `gnosh inbox`: the inbox in gnosh's data folder, a message taken in by the forced command of a sender's key line (no port of its own), sent with ssh and a key of its own, the line that lets a key in, two machines paired over the person's own ssh (`gnosh inbox pair`); and in a session, a message told to the model before its next reply as another machine's words, never a turn of its own. |
| `internal/gnovm`, `internal/gnovm/tools`, `internal/gnochain`, `internal/swarm`, `gno/` | Carried from the earlier gnosh (see `CARRIED.md`): the GnoVM machines, `mem`, the four tools a model calls, the chain client, the swarm demo, the shared realm. |
| `internal/relay`, `internal/clipboard`, `internal/picture` | `gnosh ssh`, which runs on the person's own machine: the far side's copies put on its clipboard, the picture on that clipboard sent back when gnosh there asks for it, and the pictures gnosh there sends opened with its own program. `internal/picture` is what both ends share: the form pictures travel in, what counts as one, and the viewer. |
| `internal/filelock`, `internal/buildinfo` | Small helpers the carried code needs, written fresh. |
| `internal/update` | gnosh's releases: reading what a release says of itself, telling whether it is newer than a build, fetching the program for a machine and holding it against the release's SHA-256, and the swap by rename. It asks nobody: `internal/app` (update.go) decides when to look and puts the question. `tools/release/` makes a release. |

## Rules for every package

- **Imports.** A package imports the standard library, `internal/core`, and
  only those other `internal/` packages its brief names. `internal/core`
  changes only through the orchestrating session; if it lacks something,
  define what you need inside your own package and say so in your report.
  Never edit `go.mod` or `go.sum`; if you need a module, say so in your report.
- **No globals, no `init` side effects.** State lives in values that are
  passed in. Anything that reads the clock, the environment, the home
  directory or the network takes it as a parameter or an option with a
  default, so tests can replace it.
- **Errors say what happened in plain words**: what was being done, to what,
  and what was left out. Wrap with `%w`. Failures the model can act on are
  tool results, not Go errors (see `core.Tool`).
- **No give-up counters.** Nothing ends work because a count ran out. Where
  a loop needs a guard, it reports and lets the caller (or the model) judge.
- **Contexts.** Everything that can block takes a `context.Context` and stops
  promptly when it is cancelled, without leaking goroutines or processes.
- **Tests.** Every behaviour in the brief has a test. Table-driven where it
  fits, `t.TempDir()` for files, `net/http/httptest` for servers, no real
  network, no sleeps longer than 50 ms, no dependence on the machine's own
  config (set `HOME` and the `XDG_*` variables to temp dirs when code reads
  them). Tests must pass with `-race` on Linux (the devbox) and be written to
  pass on macOS too. Fuzz the parsers.
- **Hosts and addresses in tests** are made-up: `203.0.113.x`, `example.com`.
- **Comments** are full plain-English sentences that say what a thing is for.
  Every exported name has one.
- **Style.** `gofmt`. Go 1.27 features are welcome (`iter`, `slices`,
  `maps`, `log/slog`, `min`/`max`, range-over-func).

## Building and testing

Go builds and tests never run on the Mac. `tools/dev/remote-ci.sh` sends
the committed tree to a clean directory on the devbox and builds, vets and
tests all of it with the Go a release is built with; that is the check a
commit is held to. While working on one package, from the repo root:

    tools/dev/remote-test.sh [-race] [-v] [-run REGEX] internal/yourpkg [more dirs]

copies `go.mod`, `go.sum`, `internal/core` and the named directories to the
devbox and runs `gofmt -l`, `go vet` and `go test` there. Inside the named
directories the devbox copy mirrors the Mac's (files deleted here are deleted
there), so anything generated on the devbox must be written to stdout or to
`/tmp` and copied back, never left in the tree. Running `gofmt -w` on the Mac
is fine. Do not run `go build`, `go vet` or `go test` on the Mac.

The scripts reach the devbox as GNOSH_DEV_HOST names it (user@address),
with the ssh key GNOSH_DEV_KEY names when one is needed; neither has a
default. To run something else on the devbox:

    ssh ${GNOSH_DEV_KEY:+-i $GNOSH_DEV_KEY} "$GNOSH_DEV_HOST" 'cd /root/src/gnosh && export PATH=/usr/local/go/bin:$PATH && <command>'

On the devbox, work only inside `/root/src/gnosh` and `/tmp`. Never use
`pgrep -f` or `pkill -f` there.
