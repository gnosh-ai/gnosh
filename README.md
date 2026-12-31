# gnosh

An AI harness that thinks in Gno, built on [gno.land](https://gno.land).

gnosh sits between a person, a language model and the machine. The model
reads, edits and runs things under the person's rules, and it keeps its plan
in `mem`, in Gno, on disk. Each step of a task is a frame: when the step is
done and popped, its work leaves what the model is sent and its result stays,
the way a function's locals go when it returns. A new session starts from
what is still open.

This is gnosh written from scratch in Go. It is not a fork of anything.

## Where it stands

It runs. Built from this tree, it has answered prompts, used tools, asked
permission, planned and finished a task in `mem`, and popped frames against
a real model (Qwen 3.8 27B on llama.cpp). `tools/dev/remote-ci.sh` builds,
vets and tests every package from a clean copy.

Built:

- **Print mode**, `gnosh -p`: text, JSON and streamed JSON output, streamed
  JSON input for a conversation over standard input, `--json-schema` for a
  result as JSON that conforms to a schema, `--bare` for minimal mode,
  `--no-session-persistence` to keep nothing, `--permission-prompts none`
  for a run nobody is there to answer, `--agents` for kinds of sub-agent of
  the run's own, and `--agent` to run the session as one. It waits for the
  background commands its turns start and lets the model answer how they
  ended.
- **A session** in the terminal's own scrollback. Opened again (`-r`,
  `-c`, `/resume`), it shows where it left off: its last prompt and the
  model's last answer. A picture goes with a prompt by Ctrl+V (the
  clipboard of the machine gnosh runs on; over ssh, through `gnosh ssh`,
  the one your terminal is on), by dragging its file into the terminal, or
  as `@` and its path.
- **Runs in the background**, as Claude Code's background sessions: a
  session goes on without the terminal (`/background`, `/fork`), or
  starts that way from a shell (`gnosh --bg "fix the flaky test"`, as
  `claude --bg`; `gnosh --bg -r <session> "go on"` sends one back to work).
  `/tasks` lists the folder's runs; `gnosh agents` lists those of every
  folder (`--json`, `--all`, `--cwd`), `gnosh logs <session>` shows (or
  follows) what one printed, `gnosh stop <session>` stops one, and `gnosh
  session list` marks the sessions open now.
- **The agent view**, as Claude Code's: `gnosh agents` on a terminal,
  `gnosh attach <session>` on one run, or ← twice in a session's empty
  prompt box, over the session (Esc comes back; the status line counts
  the runs that wait on you with a ←, or those done since you last
  looked). In it:
  - Space peeks at a run, Enter watches a working one's conversation or
    opens one that is over, Ctrl+X stops one, and Ctrl+S groups them by
    folder.
  - A run that waits on a permission question is under Needs input, and
    a number answers it, in the peek or while watching it; the view tells
    you by your preferredNotifChannel, and in the title.
  - Words typed while peeking or watching reach a working run between its
    steps, or send one that is over back to work on them.
  - A prompt typed at the bottom starts a run; `/model` and `/effort` set
    what those runs get, and `@name` first starts one as that kind of
    agent, or in that folder (a git repo below the view's, or one runs
    work in).
  - A run that ended with an error, or was killed, is marked failed (✗)
    and says how it ended.
- **Tools:** the file and shell tools (Read gives a PDF's text page by
  page where poppler is installed, a Jupyter notebook's cells, which
  NotebookEdit changes one at a time, in a project that holds a notebook,
  and a large picture shrunk to fit; a failure that a pipe hides, as in
  `go test | tail`, is named),
  WebFetch (a page read by the small model with the model's request, from
  the open web only; a PDF, a picture or an archive is saved to a file
  instead), WebSearch on a
  SearXNG server of your own (`"options": {"webSearchUrl": "http://..."}`,
  with SearXNG's JSON format on; no tool without it), commands on
  declared hosts over ssh, and MCP servers, those gnosh starts itself and
  those at a URL (from `~/.config/gnosh/mcp.json`, a trusted project's
  `.mcp.json`, and `--mcp-config` for one run, in Claude Code's shape; one
  gnosh starts runs in the folder, so your own wait for its trust; their
  tools are `mcp__<server>__<tool>`, and a server may ask you for a few
  values in the middle of a call, Claude Code's elicitation). Language
  servers named in `lspServers` (`{"gopls": {"command": "gopls", "args":
  ["serve"], "extensionToLanguage": {".go": "go"}}}`, Claude Code's
  `.lsp.json` entries) give the model the errors and warnings each edit
  brings, and the LSP tool: where a symbol is defined, what refers to it,
  its type, a file's or the workspace's symbols, implementations, calls.
- **Permissions:** modes, plan mode included (the model presents its plan
  with ExitPlanMode and you approve it), and rules. What you save in gnosh
  for a folder (an approval, `/permissions`, `/sandbox`, `/output-style`,
  `/skills`) is kept in `~/.local/share/gnosh`, for that very folder and
  never in the project: a copy does not have it, another folder put in its
  place has only what forbids something, until gnosh has asked you, and in
  a container that directory needs a volume. Claude Code's
  `blockReadsOutsideWorkingDirectories` and
  `blockWritesOutsideWorkingDirectories` keep the file tools inside the
  working directories in every mode, `-y` too. A path below `/net`, where
  an automounter looks the name up on the network, or bash's `/dev/tcp`
  and `/dev/udp` (`cat </dev/tcp/host/80` opens a connection) is reaching
  the network, never a read: a command or a file tool that names one asks
  in every mode but bypassPermissions, whatever rule or working directory,
  and gnosh does not look at the path to decide. A command that erases a
  record of what was done on the machine (shell history, the system's
  logs) asks in every mode, `-y` too. A `git push` of the model's that
  would show everyone your home folder, or the name or address of one of
  your machines, is stopped before it sends anything, and goes on your yes
  alone (`GNOSH_PUSH_LOOK=off` before `gnosh` turns the look off). The
  model's own questions (AskUserQuestion) can close by themselves after a
  while without a key, so that a session you left goes on
  (`"options": {"askUserQuestionTimeout": "5m"}`, or 60s or 10m).
- **Sandbox:** Claude Code's `"sandbox": {"enabled": true}` runs the
  shell's commands inside the operating system's own sandbox (bubblewrap
  on Linux, Seatbelt on macOS): they write only in the session's folders
  and a /tmp of their own, and reach no network. With
  `"autoAllowBashIfSandboxed": true` such a command runs without asking
  (the deny and ask rules and gnosh's own checks still hold); one that
  fails because of the sandbox can be run again outside it, after asking
  (`dangerouslyDisableSandbox`), and `excludedCommands`,
  `allowUnsandboxedCommands`, `failIfUnavailable` and
  `filesystem.allowWrite`/`denyWrite`/`allowRead`/`denyRead` are read as
  Claude Code's; `network.allowedDomains` (and `deniedDomains`) let a
  sandboxed command reach those hosts through gnosh's own proxy, and no
  other (no socat needed: gnosh relays itself). `/sandbox` says how it
  stands and chooses its mode. A host no setting lets through is asked
  about, as Claude Code asks (Yes for the session, or kept as a
  `WebFetch(domain:…)` allow rule, which lets a host through too);
  `network.strictAllowlist` refuses instead. `credentials.files` and
  `credentials.envVars` hide credential files and take variables away
  from sandboxed commands (Claude Code's `"mask"`, which needs its
  TLS-terminating proxy, is hidden as `"deny"`). Its loosenings are read
  as Claude Code's too: `ignoreViolations`, `enableWeakerNestedSandbox`,
  `enableWeakerNetworkIsolation`, `allowAppleEvents`,
  `allowNestedUserNamespaces`, `bwrapPath`, `filesystem.disabled` and
  `network.allowUnixSockets`/`allowAllUnixSockets`/`allowLocalBinding`/
  `allowMachLookup`; as in Claude Code, sandboxed commands may make no
  user namespace and open no new Unix socket on Linux (gnosh puts a
  seccomp filter on them itself), and cannot reach macOS's certificate
  trust service, unless those say so. A repository's loosening waits for
  the folder's trust. Paths the sandbox hides stay hidden: a credential
  is hidden last, whatever else opens it, and on macOS no folder holding
  a hidden path can be renamed away, no link on the way to a kept path
  replaced, no volume mounted over one, no application's preferences
  written, and no signal sent to a process outside the sandbox.
- **Credentials kept from what gnosh starts:** Claude Code's
  `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=1` starts the shell's commands,
  hooks, MCP and LSP servers and the rest without the API keys, tokens
  and passwords gnosh was started with (by their names or the shape of
  their values; GitHub tokens, proxies and `GIT_CONFIG_*` stay, a
  package index keeps its URL without the password), keeps the sandbox
  from being loosened, and on Linux runs every command with a /proc of
  its own; `CLAUDE_CODE_SCRIPT_CAPS` caps how often a script may run in
  a session, and `CLAUDE_CODE_MCP_ALLOWLIST_ENV` starts MCP servers from
  a bare environment.
- **Hooks:** command hooks in the shell and exec forms, in the background
  too, http hooks (kept to the URLs `allowedHttpHookUrls` lets them post
  to, and their headers to the variables `httpHookAllowedEnvVars` names,
  when those are set), mcp_tool hooks, prompt hooks (a rule or a condition
  the model judges, `{"ok": false, "reason": ...}` blocking as a command
  hook's answer would) and agent hooks (the same question put to a
  sub-agent that may read, search and run commands first), with Claude
  Code's `if` filters (one
  permission rule each) and their status messages, on 25 of Claude Code's
  events: the tool and prompt events, Stop and SubagentStop, the session
  and summary events, PreModelSwitch and PostModelSwitch, ConfigChange,
  PostToolBatch, CwdChanged, DirectoryAdded, FileChanged, Elicitation and
  ElicitationResult among them. Not yet: WorktreeCreate, WorktreeRemove
  and MessageDisplay; Setup, PermissionDenied, TaskCreated, TaskCompleted
  and TeammateIdle belong to things gnosh does not have.
- **What the model is given:** instruction files, skills (with
  allowed-tools and disallowed-tools, effort, `context: fork` in a
  sub-agent, paths, hooks of their own, and commands run before the model
  sees them; up to six typed at the start of one line, `/write-tests
  /fix-issue 123`, go together with the same arguments, as Claude Code's
  prompt has it), and a status line command (Claude Code's `statusLine`).
- **Sub-agents** in the foreground and, in a session, in the background:
  general-purpose, Explore, Plan and your own, given more to do once they
  end with SendMessage. Your own may name MCP servers (`mcpServers`): the
  session's, or servers of their own, connected only while they run. And
  they may keep a memory (`memory: user`, `project` or `local`): a folder
  of notes that outlasts their sessions, whose `MEMORY.md` each starts
  with, as Claude Code's do (one shared with Claude Code for a kind
  defined in a `.claude` folder).
- **`mem`** and frames, with the close check, `/goal`, the slide, peers'
  turn locks, and `gnosh mem`. Its search reads your other projects' mem and
  your past chats as well, and shows them to models on your own machines only;
  `"options": {"memReads": "none"}` keeps a project apart (GNOMEM.md).
- **Commands:** `gnosh doctor`, `gnosh trust`, `gnosh mcp` (add, add-json,
  get, list and remove, with Claude Code's local, project and user scopes),
  `gnosh ssh` (ssh that puts what the far side copies on this machine's
  clipboard: see below), and `--worktree` (a session in a git work tree of
  its own, as Claude Code's).
- **Work trees that keep apart**, as Claude Code's: a sub-agent given
  `isolation: worktree`, or a `--worktree` session, works in a git work
  tree of its own. Its edits and commands are refused in your checkout,
  and its git may not change what the two share: your branches, tags and
  git settings. A new work tree gets copies of the ignored files your
  `.worktreeinclude` names (a `.env`, say). Asked to work in a worktree,
  the model moves a running session into one with `EnterWorktree`, and
  back with `ExitWorktree` (keep or remove).
- **Scheduled prompts**, as Claude Code's: `/loop 5m <prompt>` sends a
  prompt every five minutes between turns, and the model schedules,
  lists and cancels prompts with `CronCreate`, `CronList` and
  `CronDelete` ("remind me at 3pm", "check the build every 20 minutes").
  `/loop <prompt>` with no interval lets the model choose when to come
  back (`ScheduleWakeup`); tasks come back with `-c` and `-r`.
- **Work while you're away**: five minutes after your last turn, gnosh goes
  on with your work by itself, a turn at a time, until your next prompt.
  Tell it to keep working and not stop, and each turn starts as the last one
  ends, until you tell it to stop. Ask it something meanwhile and it
  answers, leaves you three minutes for the next word, then goes on; a
  command it was running runs on. `/away` turns it on and off; the first run
  asks. On hardware you own it's time not lost; on a server you pay per use
  for, it costs.
- **Channels**, as Claude Code's: `--channels server:<name>` lets an MCP
  server of yours push events into the running session (a CI webhook, a
  chat bridge), which the model reads and acts on as they come; one that
  relays permission questions lets you answer them from another device
  (`yes abcde`), while the question stays open at the terminal too.
- **PushNotification**, as Claude Code's: the model calls you back when
  you have walked away (a desktop note through your terminal, and your
  Notification hooks with the type `push_notification`).
- **Deliverables:** the `Deliver` tool, by which the model names what was
  asked for, `/deliverables`, and each delivered file served at an address
  on this machine. Pictures open on your own screen, over ssh too, and
  files of text in TextEdit on a Mac ("Pictures and text over ssh"
  below); `/show` opens them again.
- **Browser and Terminal:** over ssh, the model drives a browser of its own
  and Terminal windows on your own machine, where you list the far machine
  in `driveFrom` there ("Driving your own machine" below).
- **`/review` (also `/code-review`) and `/security-review`**, as Claude
  Code's: the model reviews the changes since the branch left the default
  branch, committed or not, for bugs or for ways in, and changes no file
  (`/review --fix` fixes the bugs it is sure of; `low` to `max` first says
  how thorough to be). Both run in `gnosh -p` too; in a Gno project the
  security review holds Gno code against the Gno guides.
- **Two skills of gnosh's own, `/simplify` and `/verify`:** the one makes
  what changed on the branch, or what you name after it, simpler (reuse of
  what is there, fewer parts, less work, the right place, true words), doing
  what it did; the other runs the real thing as its user would, and sees
  that a test fails where it breaks. The model loads them by itself too,
  when you ask for such work in your own words or told it to keep working.
  A skill of yours of the same name is used instead, and `/skills simplify
  off` turns one off.
- **gnokey, with a password the model never sees:** in a Gno project,
  where gno.land's `gnokey` is installed, the model runs it as a tool (queries, unsigned
  transactions, broadcasts, `maketx` and `sign`), and before anything is
  signed gnosh asks you for the key's password at a masked prompt that
  names the key and shows the exact command, saying so when the chain is
  gno.land's main network. The password goes to gnokey alone, never to the
  model, the session's file or its log; making, changing or handing out
  keys stays in your own terminal, and the shell refuses gnokey's password
  flag, so nothing else can sign.
- **gnosh's own words to the model, yours to read and change:** `gnosh
  prompt show` lists every text gnosh sends (where it goes and about how
  many tokens), `gnosh prompt show <name>` prints one as it is sent, and
  `gnosh prompt export <name>` writes it into `~/.config/gnosh/prompts/`
  (`gnosh prompt path`), where your edited copy stands in for it in every
  new session. What fills the window, tool by tool, is `/context all`.
- **Output styles**, as Claude Code's: `/output-style Concise` (or
  Proactive, Explanatory, Learning) changes how the model replies from the
  next message on, saved for the project. A style of your own is a Markdown
  file in `~/.config/gnosh/output-styles/` (or a trusted project's
  `.gnosh/output-styles/`) with `name`, `description` and
  `keep-coding-instructions` in its frontmatter.
- **Vim's keys** in the box, as Claude Code's editor mode: `"options":
  {"editorMode": "vim"}` in your gnosh.json, or `/config editorMode=vim`
  at once. NORMAL, INSERT and VISUAL modes, motions, operators with counts,
  text objects, `.` and undo by changes; the mode is on the status line,
  and `"vimInsertModeRemaps": ["jj"]` makes a pair stand for Esc.
- **Being told it waits**, as Claude Code's `preferredNotifChannel`: a
  desktop note in a terminal known to take one, or, with `"options":
  {"preferredNotifChannel": "terminal_bell"}` (or `/config
  preferredNotifChannel=terminal_bell`), the terminal's bell, which reaches
  a terminal on the other side of ssh or tmux too. Your prompts are white
  and the model's answers green; on a terminal that says its background is
  light, both take colours that read there.
- **What changed**, as Claude Code's `/release-notes`: a build made for
  installing carries the subjects of the commits it was made from;
  `/release-notes` lists them, and a session that has started again in a
  newer build, by `/restart` or by itself, says what changed since the one
  it replaced.
- **Releases, and keeping up with them**, as Claude Code's `update`: gnosh
  is released in versions numbered as semantic versioning numbers them
  (1.0.0, 1.1.0, 1.1.1) at
  <https://github.com/gnosh-ai/gnosh/releases>. A session you attend looks
  there every quarter of an hour (once for all your sessions on a machine), says
  in a line when a release is newer than the gnosh that runs, and asks you
  the next time you are at it, with what the release changes, where it
  comes from, how much there is to fetch and the SHA-256 it is held
  against. Nothing is fetched before your yes. The question closes by
  itself after two minutes, as "not now", so a session that works while
  you are away is never held up by it. It closes the same way as soon as
  you type, and what you type goes into the box as your next prompt, so it
  never takes your keys; while your box holds words it is not put, and
  waits for a later turn of yours. "skip" passes a release over on the
  whole machine. After a yes the program for your machine is fetched over
  HTTPS, checked against the SHA-256 the release names, tried, and put in
  the place of the one that runs by rename; that one is kept beside it
  (`gnosh.before-<time>`), and every session starts again in the new gnosh
  by itself. `/update` and, from a shell, `gnosh update` (`--check` only
  says, `--yes` does not ask) look whenever you say. `"options":
  {"autoUpdates": false}` stops a session from looking by itself. A release
  is trusted on HTTPS to GitHub and its checksum; nothing is signed, which
  is one reason it waits for your yes.
- **A model server that was started again**: a model server on your own
  machine keeps what it has read of a conversation in memory, and a prompt
  is answered soon because only its own words are new. After the server is
  started again (a reboot, an update of the machine, a server that holds
  one model at a time and was asked for another) the next prompt would
  wait while the whole conversation is read anew: minutes, for a long one.
  gnosh does two things about it, for a llama.cpp server on your machine.
  A session that has rested for five minutes has the server write what it
  has read of the conversation to the server's own disk, where the server
  was started with a folder for that (`--slot-save-path`). And a session
  that sits idle looks at its server every two minutes: when the server
  does not hold the conversation, it has the server load that file, in
  seconds, and where there is none it reads the conversation to the
  server. It says so in one line when that is done. It does this only
  while nothing else is read or answered on the server and a slot stands
  empty, and a reading stops for a prompt you send or for anybody else's
  request: your prompt then goes on from what was read so far. So does a
  prompt you send after you stopped a turn while the server was reading:
  it names the slot the server was reading in, and is held for it. The
  file is
  as large as the model's memory of the conversation (gigabytes, for a
  long one and a large model); it is written again only when the
  conversation has grown by 2,000 tokens, and it stays in the server's
  folder, which is yours to prune. `"options": {"saveWhenIdle": false}`
  stops the files, and `{"rereadWhenIdle": false}` the looking. And when
  you do wait for a reading, the line under your prompt says what it is:
  "reading the conversation, which the model server did not have in
  memory: 56.6k of about 97.6k tokens, about 3 min left".
- **Save points where gnosh may cut**, gnosh's own: a model with a sliding
  window or recurrent layers can go back to an earlier place of a
  conversation only where its server kept a save point; without one,
  popping a todo or a side question of many replies can have the whole
  conversation read again. gnosh tells a llama.cpp server in every request
  at which messages a later cut can begin (`cache_marks`). A server that
  knows the field keeps a save point at each, and `/status` says so; a
  stock llama.cpp ignores it. There, `--ctx-checkpoints 32
  --checkpoint-min-step 65536` lets it go back 16 replies or 65,536
  tokens, whichever comes first, for the memory of 32 save points a
  slot (3.7 GiB with Muse Glimmer).
- **A slide the server moves**, gnosh's own: after a slide a model server
  reads everything after the cut again. A llama.cpp server can move what
  it kept instead (its cache reuse; a model with a sliding window or a
  vision file needs a build that can). With `"cacheReuse": true` on such a
  provider, a slide is one plain cut with no note at it, the request after
  it names the conversation's slot and asks the server to move, and every
  request tells the chat template the day the session began, so that a
  template that writes the date does not change the prompt at midnight.
  Turned on, the conversation is read once more. gnosh.log says how much
  the request after each slide read anew. Leave it off for a model with
  recurrent layers on a stock llama.cpp, which can then go on from a
  state that has read what was cut.
- **A slot of its own for a sub-agent**, gnosh's own: a llama.cpp server
  puts a request that names no slot where a prompt begins as it does, or
  else in the slot least recently used, and while a session waits for its
  sub-agent the conversation's slot stands idle. A sub-agent read there
  would have your next prompt wait for the whole conversation to be read
  again. So on a llama.cpp server on your machine each request of a
  sub-agent looks at the slots and names one (`id_slot`) at rest that holds
  neither the conversation nor the side requests (`sideExtraBody`): the
  same one while it holds the sub-agent's work, and one each for sub-agents
  side by side where there are enough. That takes a slot more than those
  two (`--parallel 3` or more); with none free, a request names none, as
  before. gnosh.log says which slot each takes, and why.
- **Themes**, as Claude Code's `/theme`: `auto` (for the background the
  terminal says it has), `dark`, `light`, or `ansi` (the terminal's own
  sixteen colours). Bare `/theme` opens a picker; `/theme light` or
  `/config theme=light` sets it, at once and for every project.
- **A budget for thinking**: a model on a llama.cpp server thinks at most
  4,096 tokens before a reply, and is then told to go on with what it has
  (the server's reasoning_budget_tokens). `"models": {"<provider>/<id>":
  {"thinkingBudget": N}}` sets a model's own (0 for no cap), and Claude
  Code's `MAX_THINKING_TOKENS` sets it for every model (0 turns thinking
  off).
- **A guide to itself**, gnosh's own: ask gnosh how it works ("how do rules
  work in gnosh?", "why is gnosh slow to answer?") and the page of its guide
  that says so goes to the model with your question, so that it answers at
  once instead of working the answer out; on a llama.cpp server that reply
  is thought about for 512 tokens at most. There are thirteen pages (rules,
  permissions, mem, frames, sessions, speed, hooks and more); `gnosh prompt
  show about-rules` prints one with no model asked, and `gnosh prompt show`
  lists them.
- **Fallback models**, as Claude Code's `fallbackModel`: `"fallbackModel":
  ["box2/qwen3.8-27b"]` (up to three; `--fallback-model` for one run).
  When the model's server cannot be reached, is not ready or too busy,
  does not have the model, or keeps failing until the wait for it runs
  out, the turn goes on with the first fallback that answers, at once and
  with a line that says so; the next turn asks the model first again. A
  limit on your requests is waited out as always. A fallback that cannot
  hold the conversation as it stands, or that is on a model server of
  your own that failed in the turn, is passed over; when every fallback
  fails too, the turn waits for the model as it would without them.
- **No invisible characters in a prompt**, as in Claude Code: Enter takes
  out what a terminal draws as nothing (tag characters, the controls of
  the drawing order, zero-width spaces), keeping what Persian, the
  scripts of India and emoji need. When they could have hidden text,
  nothing is sent: the cleaned prompt is back in the box to read.
- **Your likely next prompt**, as Claude Code's prompt suggestions: with
  `"options": {"promptSuggestionEnabled": true}` (or `/config
  promptSuggestionEnabled=true`), after a turn the model is asked, beside
  the session, what you would most likely send next, and the empty box
  shows it; Tab or the right arrow takes it, typing drops it. Off unless
  set, as Claude Code has it for other providers' models: each one is a
  short request to the model.
- **A pace check**, gnosh's own: once a turn has run a minute (the
  `paceCheck` option), a short request beside the work asks whether this
  is the time-efficient way and guesses the time left. The looks come on
  a clock: the k-th at about k² minutes (1, 4, 9, 16, 25…) while they find the
  work on pace, held where it is while they find trouble. A command that
  prints nothing for three seconds is looked at at once, nine seconds
  after a look on pace, fifteen after two. "on pace" shows for a moment
  under the status line; a faster way, or work found stuck, stays in the
  conversation and is told to the model, and the silent command the look
  was taken for goes to the background, so that a session never sits out
  a wait while other work could go on. Work that looks to take more than
  seven minutes is planned for time first, your time before your money:
  the model weighs running pieces at once, more machines, a small run
  first, and takes the plan with the fewest hours of waiting plus dollars
  over the `hourValue` option (50 dollars an hour unless set). It runs
  only where side
  requests have a place of their own on the model server (a provider's
  `sideExtraBody`, such as `{"id_slot": 1}` for llama.cpp, which keeps
  every side request off the conversation's slot), so that it never
  pushes the conversation out of the server's cache.
- **No waiting in the foreground**, gnosh's own: in a session, a command
  of the model's that sleeps a minute or more in all (`sleep 590; tail
  log`) is refused, with the way to wait instead: start the job in the
  background, be told when it ends, and take other work or end the turn
  meanwhile.
- **A machine that builds nothing**, gnosh's own: with `"options":
  {"noLocalBuilds": true}`, a command of the model's that builds, tests
  or runs a project's code on this machine (go, cargo, make, npm, pytest
  and the like) is refused, and the same command through ssh or a
  declared host passes. For a machine that runs the model itself, or one
  whose owner keeps development elsewhere; your own `!` commands are not
  held to it.
- **Heard while it works**, gnosh's own: a message you send while a
  command of the model's runs is not left waiting for that command. After
  three seconds the command goes to the background, where it runs on, and
  the model reads you with its next request. And while a model server
  reads a long prompt, the line under the working mark says how long that
  has left ("reading the prompt: 84k of about 210k tokens, about 5 min
  left"), and while it writes a reply none of which has come yet, how much
  of it is written ("writing its reply: 1k tokens so far, none received
  yet").

In a session, Claude Code's commands work as there: `/help`, `/clear`,
`/update` (look for a newer release, show what it changes and, after your
yes, install it and start again in it),
`/restart` (gnosh starts again in the same session, and a command that runs
in the background runs on through it, with its output and its id; asked for
while a turn, a sub-agent or a Monitor runs, it waits and happens by itself
when they have ended, and nothing is stopped for it; a session also starts
again by itself in a newer build once one is installed, when no turn runs
and nothing is typed, which it says), `/background` (the session goes
on without the terminal, as a run of its own on the prompt given), `/fork` (a
copy of the conversation works on the prompt in the background while this
session goes on), `/subtask` (as `/fork`, and what the copy answers comes
back to this conversation when it is done), `/compact`, `/resume` (by number, id, name, or words from
a session's name or first prompt), `/branch`, `/rewind` (the
conversation, the files Write and Edit changed, or both, the files as they
were when the prompt went out, whatever changed them since; what a file
holds is kept before it is put back, and the copies of your 100 most recent
prompts are kept; or a summary of what followed a prompt, going back to
before it, or of what came before it), `/model`, `/effort`,
`/config`, `/plan`, `/permissions`, `/add-dir`, `/cd` (the session moves to
another folder and goes on there, with that folder's settings, instructions
and skills; Cd rules say where it may go), `/status`, `/context`, `/btw`
(a side question, also while the model works; nothing of it is kept),
`/recap`, `/color` (this session's prompt mark in a colour of its own, kept
with the session), `/keybindings` (Claude Code's keybindings.json: a key bound
to an action, null to take one away, command:<name> to run one), `/cost`,
`/tasks`, `/diff`, `/export`, `/copy`, `/init`, `/memory`, `/agents`, `/mcp`
(with reconnect, enable and disable), `/skills`, `/reload-skills`, `/hooks`,
`/statusline`, `/debug` (debug logging on, and the model finds out from
gnosh's log what went wrong) and `/doctor`, with gnosh's own `/mem`, `/goal`,
`/loop`, `/deliverables` and `/show` beside them; a `/` partway through a prompt
offers the commands and skills whose names begin with what follows it, as
Claude Code's does (`run the tests, then /rev`). Shift+Tab goes through the permission
modes, Esc stops a turn and Esc twice goes back to an earlier prompt, Up
while a turn works on your prompt takes it back to change it in place (Enter
puts the change in its place, and a model server on your own machine goes on
from what it had read, not from the start), Ctrl+O
shows the whole transcript (every thought, call and result) on the whole
screen, in tmux a click on a folded thought opens it in a popup over the
chat, Ctrl+Q shows the answer to your last prompt with nothing else in the
way (the mouse selects and copies in it, `c` copies it whole, and Enter, or a
click on the line over a prompt, goes to that place in the thread), Ctrl+F
finds words anywhere in the conversation (a bar at the bottom with previous
and next, and ticks for case, whole word, regex, thoughts and tools), Ctrl+B moves a running command to the background, `@path` in a prompt
brings that file (or a directory's listing) along with it (`@focus` offers
the project's files whose paths hold the word, as Claude Code's `@` does),
and a line that
begins with `!` is a command of your own: the model answers what it printed
(with `"options": {"respondToBashCommands": false}` it waits for your next
prompt instead), Up brings it back in its session and Ctrl+R in the folder's
other sessions too (Up walks the session's own prompts only, the ones you
typed: a scheduled task's or a /loop's runs are not among them), and Tab
offers the commands you ran before that begin with what you typed, the
programs on the PATH where a command goes (also after `&&`, `;` or `|`), and
files anywhere else. With nothing after them, `/model`,
`/effort`, `/config`, `/export`, `/memory`, `/mcp`, `/permissions` and
`/skills` open pickers, `/hooks` a browser of the hooks in force and
`/agents` one of the kinds of sub-agent, as Claude Code's do (`/permissions allow`, `ask`,
`deny` or `remove` and a rule changes the rules at once, and `/skills <name>
off` and the like set Claude Code's `skillOverrides`). `/fewer-permission-prompts`
lists the allow rules that would have spared this folder's sessions the most
questions, as gnosh's engine judges their calls today, and `add 1 3` keeps
the ones you pick (only those that read); `/skill-doctor` says what each
skill costs and how often it ran, the ones never run first. Alt+T turns thinking on
or off, Alt+P switches the model, and Ctrl+X Ctrl+K twice stops the sub-agents
in the background. In tmux, gnosh's bar is a strip of one row above gnosh's
pane: the GNOSH wordmark at its left, over which a glint runs now and then, and
at its right the session's newest artifact (its deliverables), how many there
are, and the day and the time where gnosh runs. A click on the count, the time
or the wordmark drops it down into a card at the top right with the day in
full, the Hebrew date (and the year counted with the 165 missing years of
gno's REPL), the last login on the machine, and the artifacts, newest first,
each with where it is and its size. It opens by itself as the session starts
(the `autoSidePanel` option); a click on an artifact copies its address, and
where the terminal takes links
(Ghostty, iTerm2, kitty, WezTerm, through a tmux with `terminal-features`
`hyperlinks`) a Command click opens it; a click on its head folds the card
up, and `/panel` opens and closes the strip. With tmux's `mouse` option off,
which is its default, no click reaches the bar while the keys are in gnosh's
pane: tmux's prefix and ↑ take them to the bar, where Enter drops the card
down, ↑ and ↓ scroll it, q folds it up, and a click works too, after which the
keys are back in gnosh's pane. Outside tmux, `/panel` (or the
`sidePanel` option) draws the session on the whole screen beside a panel of
its artifacts and the files it changed; `/panel` again gives the screen back,
with all that was said in the scrollback. Ctrl+Q shows the answers to your prompts; the turns gnosh
began on its own between them are one line there, which Ctrl+E opens. `/focus` (or the `viewMode` option,
`"focus"`) folds each run of tool calls into one line that sums it up (files
read, files edited with the lines added and taken out, commands run, how many
failed), as Claude Code's focus view does; `/focus` again turns it off.

gnosh can work on itself (the `improve` options, off unless set): every
four hours while you are away, the machine's own model (`improvePropose`,
which must be on the `improveModels` allowlist, on a lane of its own of the
model server) reads that machine's gnosh sessions for one fault of gnosh's
own and writes the fix with a test that fails without it, with the file
tools of a work tree of gnosh's source and no shell. The sessions never
leave the machine: a hosted model may not propose. gnosh then holds the
change and its words to a privacy check (the repository is public;
nothing a person typed, nor what they were working on, nor a name, host,
address or secret, may be published), runs the tests on the declared
host `improveCI`, and opens a pull request labelled `improve`. A machine
with `improveMerge` has each such pull request audited by Claude Opus 5.5
at its highest effort (`improveReview`), in a gnosh of its own that is
shown the change and gnosh's code and nothing of the machine's sessions,
memory, settings, user or name; tests it again on today's main; and
merges it when all pass. One that touches what keeps people safe
(permissions, sandboxes, the updater, releases, this work itself) is left
to a person. The audits spend at most `improveBudget` dollars a day (100
unless set), at the list prices. `gnosh improve` says how it stands,
`gnosh improve run` runs it now, and `/improve` lists what it did.
Nothing is released by it.

An MCP server at a URL that wants a sign-in is signed in to by OAuth, as
Claude Code does it: `/mcp login <name>` gives the address to sign in at,
and over ssh the address the browser tried to come back to is pasted after
it (`oauth.clientId`, `callbackPort`, `scopes` and `authServerMetadataUrl`
in the server's entry, as Claude Code's). WebSearch asks a SearXNG server
you name (the `webSearchUrl` option); without one there is no WebSearch
tool, and a search engine's MCP server can give the model one. The
interface is in use over ssh, in tmux. Its wording to the model has not yet been compared run
against run. What is released is at
<https://github.com/gnosh-ai/gnosh/releases>, as gnosh 1.0.0, 1.1.0 and so
on (see "Releases" below); main between two releases is work in progress.

## Licence

The GNO Network General Public License, version 6, with Additional Terms
(Strong Attribution): see [LICENSE.md](LICENSE.md). The GnoVM subsystem has
its own copy in `internal/gnovm/LICENSE.md`. A user interface built on gnosh
shows "built on gnosh" with a link to <https://gnosh.ai>. gnosh includes
gno.land's GnoVM, whose licence asks the same with "built on gno.land" and
<https://gno.land>: every session's header shows both, and `/license` the
legal notices. The libraries gnosh is built with keep their own licences
(BSD, MIT, ISC, Apache-2.0, MPL-2.0), and none conflicts with gnosh's.

## Install

A release of gnosh is one program for each kind of machine. For Linux on
amd64:

    f=gnosh-linux-amd64
    curl -fLO https://github.com/gnosh-ai/gnosh/releases/latest/download/$f.gz
    mkdir -p ~/.local/bin
    gunzip $f.gz && chmod 755 $f && mv $f ~/.local/bin/gnosh

On a Mac with Apple silicon, `f=gnosh-darwin-arm64`. The
[newest release's page](https://github.com/gnosh-ai/gnosh/releases/latest)
has every file and its SHA-256. Later releases gnosh finds by itself, and
installs when you say yes.

## Build

    go build -o gnosh .

Go 1.27 or newer. The harness uses the standard library and the Go team's
`x/term` and `x/sys`; the GnoVM part uses gno and a pure-Go SQLite.

## Releases

A release is a version, a tag and a set of programs. The versions are
semantic versions, X.Y.Z: a release that only mends is the next patch
(1.0.1), one that adds something the next minor (1.1.0), and the first
number moves when a release is called a major one. The first release was
tagged `v1`, and is 1.0.0. `tools/release/release.sh` makes the next
release of main as it stands on GitHub (the next minor one, or `patch`,
`major` or a version written out): it pushes the tag `v<X.Y.Z>`, with what
changed since the release before as its message. GitHub
then builds gnosh from that tag for Linux and macOS, on amd64 and arm64
(`.github/workflows/release.yml`, which runs `tools/release/build.sh` and
nobody else's action), and publishes the programs with `release.json`, the
small file every gnosh reads: the version, the commit, the changes, and each
program's size and SHA-256. A change that is no release is pushed to main
as ever, and no gnosh is told of it.

A build is the same bytes wherever it is made, so a release can be held
against a build of your own: `tools/release/build.sh <X.Y.Z> v<X.Y.Z> <folder>`
prints the checksums that `release.json` should give.

## A model

In `~/.config/gnosh/gnosh.json`, for a llama.cpp server on this machine:

    {
      // a model server on this machine
      "providers": {
        "local": { "type": "llamacpp", "baseUrl": "http://127.0.0.1:8080" }
      }
    }

The file is JSON in which comments and a comma after the last item are
allowed. It holds `permissions`, `hooks`, `env` and `model` with Claude
Code's names and meaning, and gnosh's own `providers`, `models`,
`smallModel`, `hosts` and `options` beside them; a project may keep a
`gnosh.json` of its own, which counts once the folder is trusted. The
package documentation of `internal/config` lists every key.

Then `gnosh doctor` says whether a turn can run, and `gnosh` starts a
session. Nothing leaves the machine except what is sent to the model server
you name, and, from a session you attend, a look at GitHub every quarter of
an hour for a newer gnosh (`"options": {"autoUpdates": false}` stops it).

## Copying over ssh

A program on the far side of ssh copies to your clipboard through the
terminal (OSC 52): gnosh's `/copy` does, and so does tmux's copy mode.
Apple's Terminal drops such copies. `gnosh ssh` runs ssh and puts them on
this machine's clipboard itself. In zsh, this sends every interactive ssh
typed in Apple's Terminal through it, and leaves scripts' ssh alone:

```sh
if [[ $TERM_PROGRAM == Apple_Terminal ]]; then
  ssh() {
    if [[ -t 0 && -t 1 ]] && (( $+commands[gnosh] )); then
      gnosh ssh "$@"
    else
      command ssh "$@"
    fi
  }
fi
```

ssh keeps your terminal: it reads what you type, asks for passwords, and
stops with Ctrl+Z or `~^Z` as it does alone, and its exit status is
gnosh's. Only what it writes passes through gnosh. Anything shown on the
far side can write the clipboard, as in terminals that take OSC 52
themselves; it is read only for a picture gnosh there asks for (below).

## Pictures and text over ssh

Pictures go both ways between gnosh on a far machine and your own, through
the ssh you are in and `gnosh ssh` (above) on your side of it, and files of
text come to you the same way.

**To you.** A terminal may draw no pictures (Apple's Terminal does not), and
you cannot open a file of the far machine. So when a turn of yours ends that
delivered pictures (the `Deliver` tool), gnosh there sends the pictures
themselves through the terminal, and `gnosh ssh` opens them together with
your machine's own program (Preview on macOS): nothing is put on a server,
no port is forwarded, and no key is asked for. An animation plays: Preview
would show its frames as stills, so on macOS it opens in your browser, on a
page with the turn's other pictures. All of them open in front of your
windows when you pressed a key in that session within the last minute and
have nothing half typed there, and otherwise behind them, with a desktop
notice. `/show` sends them again, or at
once while a turn still runs; where none was delivered, it sends those the
model looked at last (an animation as it moves, where the model was shown
stills of it). `/show all` sends the newest twenty, and `/show` with a
name or a path that one. Turns that a schedule, a `/loop` or something in the
background began send nothing by themselves, and with
`"options": {"showPictures": false}` only `/show` does. A picture of more
than 2560 pixels on a side or 2 MB is made smaller first. A WebP and an
animation go as they are, up to 8 MB; a larger GIF goes as its first frame,
and gnosh says so, with the address that plays it. Inside tmux pictures come
through only while gnosh's pane is on your screen; gnosh says so when it is
not, and `/show` sends them once you are back.

`gnosh ssh` keeps what comes for a day, in a folder of its own that only you
can read (`~/Library/Caches/gnosh/pictures`, or `~/.cache/gnosh/pictures`).
It opens only what is a PNG, JPEG, GIF or WebP by its contents, of 268
million pixels at most, under a name and an ending it gives the file itself,
and no more than sixty in a minute. The page an animation plays on is its own
too: there is no script on it, and it loads nothing but those files.
What runs on the far side can put pictures on your screen this way, as it can
put words in your terminal, and nothing else; it is not told whether they
were opened. Where you do not want that of a machine, reach it with plain ssh
(`command ssh`), which leaves the clipboard alone too.

**Text to you.** A file of text that a turn of yours delivered, a script or a
note, comes the same way, whole, and opens in TextEdit on macOS, to be read
and copied: its address on the far machine wants a forwarded port, which may
be taken. It is text when it is UTF-8 of at most 1 MiB, with no control
characters but tabs and line and page ends, and none that turn the order
text is shown in (so what you copy is what you read); a larger file, or one
that is not text, stays at its address. `gnosh ssh` keeps it in
`~/Library/Caches/gnosh/text` under the name it was delivered with and
`.txt`, and opens it in TextEdit whatever else you have for text, so that it
opens as text and as nothing else: a script is not run, a page not shown as
one, and no editor reads its lines as commands. Twenty open in a minute at
most. On other systems a file of text is not opened: the program that opens
files there may choose by what a file holds. `/show` sends it again, by its
label or its path, and `"options": {"showText": false}` leaves it to `/show`.

**From you.** Ctrl+V in gnosh pastes the picture on the clipboard. Over ssh that
clipboard is on your own machine, so gnosh asks for it through the
terminal, and `gnosh ssh` there answers: it takes the picture off the
clipboard and sends it back over a login of its own, with the same ssh
arguments, into `~/.gnosh/incoming` on the far side, where gnosh takes it
into the prompt as `@image-N`. Inside tmux gnosh turns tmux's passthrough
(`allow-passthrough`, tmux 3.3 and later) on for its own pane, so that the
request reaches the terminal.

The login is the consent: your key logs it in, so a key that asks for a
touch (Touch ID) asks for one for each picture, and what runs on the far
side can ask for a picture but never take one unseen. A touch you did not
expect is a request you did not make: refuse it. With a key that asks
nothing, the picture goes without asking. The login runs only the command
that writes the picture: no terminal, no forwarding, no shared connection.
Nothing it says reaches the screen; when the picture does not go, or the
clipboard holds none, a desktop notice says so. gnosh waits for the
picture for a minute, and Esc stops the wait.

## Driving your own machine

gnosh on a far machine can drive a browser and Terminal windows on your
own, the one your terminal is on, through the ssh you are in and `gnosh
ssh` on your side of it: open the program you work on there, run it, watch
it, look at its page, and so debug it. The model has two tools for that.
**Terminal** runs a command in a new window of Apple's Terminal, in your own
shell, where you can watch and type, reads what the window shows, types a
line into it, presses Ctrl+C, Ctrl+Z or Ctrl+\ there, and closes it.
**Browser** drives a browser of the far machine's own: Brave, or Chrome,
Chromium or Edge, started in a profile of its own (in gnosh's state folder,
`browser/<machine>`), signed in to nothing you did not sign it in to; your
own browser, its tabs and its logins are out of its reach. It opens pages,
reads them with their links, buttons and fields numbered, clicks, types,
presses keys, scrolls, takes screenshots, runs JavaScript in a page, and
reads what the pages logged. Asked to, it starts the browser with its
DevTools port open (`port`, from 1024 to 65535) for your own tools, once
you allow it in a dialog on your computer each time: while it is open, any
program on your computer can drive that browser, and the far machine can
have it read your files through it. It takes switches of the browser's own
(`flags`) from a short list: none that runs a program, writes files outside
its profile, hides the browser, sends its requests elsewhere, or lets a page
read your files. It does nothing in a tab that shows a `file:` address, a
page of the browser's own, a page of a file's origin, or any page on a
DevTools port, its own or another browser's on your computer, however that
tab came to be, and takes nothing of such a page (a file you open in one of
its tabs yourself: not what it logs, nor its title, nor the page again, sent
back to); it runs each script in the very page it checked, never in one that
came after it; with the port closed, it reads none of your files (serve a
folder, with Terminal, and open its address). The pages your computer
serves it opens and reads, as debugging your program needs. What it
downloads stays in its own profile, out of your Downloads. It presses no
clipboard key, so a page gets nothing off your clipboard (a page, clicked,
can still put text on it, as its copy button does).

A machine drives yours only once you say so, on your machine, in your own
`gnosh.json` (a project's file cannot): the machines, as you name them to
ssh,

```json
{"options": {"driveFrom": ["ai", "ai2", "studio"]}}
```

The first call of a session asks your machine for a link: gnosh there writes
a request to the terminal, and `gnosh ssh` asks you, in a dialog on your
machine, whether to let that machine drive it now. The dialog shows the
request's code, and gnosh there shows the same code under its call: allow
only when they match (a request that comes while you are asked is let go,
and you are told its code). With your Allow, it makes
a login of its own with your key, as for a picture, so a key that asks for
Touch ID asks for it then. With Don't Allow, or no answer in a minute, no
link is made, and that machine's requests are let go for two minutes. The
login runs the
gnosh installed on that machine (in `~/.local/bin`, or on its PATH), never a
program anything shown in your terminal names; the link it opens takes only
the process that asked; and what goes over it is sealed end to end between
gnosh there and `gnosh ssh` here, so the login between them carries what it
can neither read nor change. A
machine not listed gets nothing: you are told once that it asked, and its
call says, after a minute, that no link came. The link lasts as long as that
session, ends with your ssh, and after half an hour without a request; the
browser closes with your ssh, and the Terminal windows stay, yours to
close. A conversation begun without the two tools, before gnosh had them or
not over ssh, goes without them where they would have the model's server
read it all again, until you type `/compact`; a new one has them at once.
Terminal reaches only the windows it opened, each known by Terminal's own id
of it, so a window of yours that later gets the same device is never touched;
closing one ends what runs in it, and closes the window unless you put a tab
of yours in it.

The calls are judged as any of gnosh's own tools are: asked about unless a
rule of yours or the mode lets them (`"allow": ["Browser", "Terminal"]` in
your own settings, or bypassPermissions); neither a project's allow rule nor
any hook's approval counts for them, a call a hook changed is put to you,
and in plan mode each one is put to you. The question shows a command, or a
script for the page, whole. What
your machine shows goes to the session's model, so it goes to models on
your own machines alone, unless the list holds the word `"hosted"`: a call
under a hosted model is refused, and what came earlier is never sent to one
that takes the conversation over, its side questions included (you are
asked once before it does). A machine you list can run what it likes on
yours through Terminal, as you could at its keyboard. Those rules hold for
gnosh's own calls there; any other process of yours there can write the
request too, the session's own model among them where it may run commands,
and so can a gnosh started in bypassPermissions, and that is what the
dialog and its code are for: allow a link only when you just asked gnosh
there to use your browser or Terminal and the codes match, and list only
machines you trust as you trust this one. A channel that relays gnosh's
questions to you answers as you do. On Linux the dialog is zenity's.

Inside tmux the request goes out only while gnosh's pane is on your screen.
Terminal windows want Apple's Terminal, on a Mac; on another system the
browser alone is driven. Both ends need a gnosh with this.

## Messages between machines

Every machine that runs gnosh has an inbox. Another of your machines leaves a
short message in it over ssh; a gnosh session that runs there shows you a
line as it comes, and tells the model at once, as a message from that
machine: information, and not your instruction. A turn at work is told it
before its next request, whatever started the turn (you, the session's own
work while you are away, a scheduled task, `/loop`); an idle session is
woken by it, a turn of its own that says nobody typed it. A session that
sends a message to its own machine, for another session there, is not told
it back; what comes while it sends one is shown once the send is done.

What keeps that safe is what a message can make the session do, not
holding it back: **the inbox hold**. From the moment the model is told a
message until you type a prompt (one typed after the message came; a
prompt you queued before it does not count), every change the session
makes asks you first, whatever the permission mode, bypassPermissions and
acceptEdits included, and no hook or rule answers for you; where nobody can
answer (a `-p` run, or you are away), it is refused. What only looks runs
as before, in the session's folders (its working folders, and gnosh's own
folder of the session, where a long message's copy is): Read, Grep, Glob,
LSP, a command that only reads (in the foreground, and reaching no
network), and a few lookups (the tool search, the list of scheduled
prompts, a question to you). Everything else asks: a read anywhere else, a
sub-agent, a scheduled prompt, a Monitor, a notification, an MCP tool, mem
(which is not changed while the session is held, as in plan mode), and,
for a session in your home folder, a read of a file where a credential is
kept (`~/.ssh`'s keys, `~/.aws`, `~/.config/doctl` and `gcloud`,
`~/.netrc`, shell histories, gnosh's own `gnosh.json`, `.env` files and
the like, in any letter case), or of a folder holding one all the way
down (`grep -r` of your home). Work begun under the hold carries it: a
prompt scheduled then, a sub-agent started then, and the turn a background
command started then wakes ask you about every change when they run, the
hold over or not, a restart that carries the command over too. The hold is no
permission mode: it stands above them, as the question about a dangerous
removal does. gnosh shows a line as it begins, the status line names it
while it holds, and a restart does not lift it. As your prompt ends it,
gnosh shows you what happened while it held (what was read, what asked you
and what was refused), and the model is told with your prompt that the
message is still the other machine's words, not yours. Messages wake a
session at most once in three minutes, and one machine at most six times
an hour; what comes meanwhile is told with the next turn. A machine you trust
(`gnosh inbox trust <name>`) holds nothing: its messages, those told already
too, and the work begun under them act here in the session's own mode.
`gnosh inbox untrust <name>` takes it back, and both ask you again: the
session for what the machine said since you last typed, the work to its end.
Trust a machine only if you control it fully and want the two to drive each
other unattended: a prompt injection on that machine can then act here as
this session may.

What your machines say to each other stays on your machines: a session is
told no message while its model, a fallback model or the small model is
hosted rather than on your own machine or network (it shows you that
messages came, and `/inbox` lists them, and it is not woken), unless the
option `inboxToHostedModels`, in your own settings, says otherwise. And a
conversation that was told messages goes on with a hosted
model (`/model`, a session resumed or forked with another model, a hosted
fallback or small model, `-p --resume`) only on your yes: gnosh asks once a
session, with No where the cursor starts, and refuses a run nobody can
answer (`-p`), unless `inboxToHostedModels` says otherwise. What a yes lets
go: each message's block goes with a line in place of the words, gnosh's session
files, its logs and the long messages' copies are closed to a hosted model, and
the copies leave the session's folder; but what the conversation already holds
of the messages otherwise goes as it is: the model's own replies, any part of a
long message or a session file it read before, and a summary of the
conversation. A sub-agent on a hosted model is given a task by such a
conversation only on your yes too, once a session. "On your own machine or
network" is the model's address: a server here that hands requests on to a
hosted model counts as yours.

The model does not run what changes the inbox: `gnosh inbox take` (a message
as another machine's), `allow … --write` and `pair` (another machine let in
for good), `drop`, `clear`, `read`, `trust` and `untrust`. Run by gnosh's
shell tool, they refuse and tell the model to ask you to run them in your
own terminal (a `!` line you type in a session runs in that tool too, so
run them outside gnosh); and the permission engine asks you about them in
every mode, permissions skipped too, whether gnosh is named as gnosh, by a
link to its file or by a name only known when the command runs, and no rule
approves them. So does a change to `~/.ssh/authorized_keys`, or a command
that takes away the marks the shell tool sets (`GNOSH`, `AGENT`,
`AI_AGENT`). The inbox's folder, its private key in it, is closed to the
model: Read, Edit and Write, a command that names a
file in it (`ssh -i` with the key too), and one that reads a folder above
it whole, through a link too (`grep -r`, `rg`, `find -exec`, `tar`,
`cp -r`), are refused in every mode; one that lists all that is in a folder
holding it, down into it (`find ~`, `ls -Ra ~`, `du -a ~`: the messages'
names say who sent them and when), asks, and one that stops short of it
(`find`'s `-maxdepth` or `-prune`, `ls -R` without `-a`) runs as before.
Run by the shell tool, `gnosh inbox` lists what came, from whom and when,
and not the words. A long message's whole text is
copied into the session's own folder, as its block, which the model may
read, and nowhere when its model is hosted. All this holds the usual ways
of doing such things. Skipping permissions gives the
model what your account may do: a command that hides what it runs (a script
it wrote, a copy of gnosh under another name, a path built at run time, a
file it reads by its number) gets past these checks, as it gets past every
other. They slow it down; they are
not a wall.

To set two of your machines (call them `desk` and `box2`) up to send each
other messages, run one command on one of them, with the other as your ssh
config names it:

```sh
gnosh inbox pair box2                                # on desk: both ways
gnosh inbox send box2 "the nightly backup is done"   # on desk
gnosh inbox send desk "the restore test passed"      # on box2
```

From a third machine that reaches both, `gnosh inbox pair desk box2` pairs
the two and leaves the third out. Each machine's inbox key is let in on the
other under a name made of its own: this machine's name and the host's
(`desk.local` makes `desk`, `jae@box2` makes `box2`), or what `--as` gives the
first machine and `--name` the second. pair logs in to each host with your
own ssh, by key alone and with no password, three times a host: a key that
asks for a touch asks at each login. A host whose key your ssh does not
know yet is not logged in to: ssh to it once by hand first, to see and
accept its key. It first asks the gnosh there for its
version, and goes no further with one older than 1.11.0, the first with the
inbox: to an older gnosh, `gnosh inbox ...` is not a command but a prompt for
its model. Each key travels on ssh's standard input, never inside a command,
and must be exactly one inbox key, as `gnosh inbox key` prints it, before it
goes anywhere. pair says what it added on each machine, by the key's
fingerprint; it stops at the first step that fails, saying what was done and
what was not; and run again it says "already" and changes nothing. Every
machine it reaches, and the one it runs on, needs gnosh 1.11.0 or later.

By hand, each direction is two steps, which pair takes for you:

```sh
gnosh inbox key                         # on box2: its inbox key, made the first time
gnosh inbox allow box2 '<that key>' --write   # on desk: let it in, as box2
```

Only gnosh 1.11.0 and later have the inbox. On an older gnosh, `gnosh inbox`,
`gnosh inbox key`, `send`, `senders`, and `allow` without `--write` are not
commands but a prompt for its model, which answers it, and may run things to
do it. So by hand, ask each machine `gnosh --version` first, and never
anything with `inbox` in it before that says 1.11.0 or later; `gnosh inbox
pair` asks itself, and goes no further with an older gnosh. A pipe such as
`ssh box2 gnosh inbox key | gnosh inbox allow box2 - --write` is safe only
once box2 is known to be new enough: the key travels on standard input, and
`allow` takes nothing but one key. Never put what one machine printed into a
command another machine's shell reads (`ssh desk "gnosh inbox allow box2
'$(ssh box2 gnosh inbox key)'"`): the text would be read as shell there.

`gnosh inbox allow`, and pair through it, adds one line to
`~/.ssh/authorized_keys`:

```
restrict,command="/home/you/.local/bin/gnosh inbox take --from box2" ssh-ed25519 AAAA... gnosh-inbox-from-box2
```

sshd runs that command whatever box2 asks to run, and `restrict` takes away
the terminal and every forwarding: the key can do nothing on desk but leave a
message, and the name it comes under is the line's, never the message's. No
port is opened. Take the line out to let box2 in no more; `gnosh inbox
senders` lists the lines, read as sshd reads them, and says what is wrong
with any line that is not as gnosh writes it: an option that gives the key
more (a terminal, a forward, `user-rc`, an environment), a command that runs
more than `gnosh inbox take`, or an earlier line of the same key, which sshd
uses instead; a line whose command names gnosh or `inbox take` and no machine
gnosh can read is listed too, as `?`, with its command; and a machine you
trust is marked as trusted. pair says the lines
`--replace` took out, on each machine. It reads `~/.ssh/authorized_keys`
alone: a key sshd finds in `authorized_keys2`, in another file
`AuthorizedKeysFile` names, or through an `AuthorizedKeysCommand` is not
listed. A name is one machine's: `allow`
refuses a second key for it unless `--replace` (also `pair --replace`, after a
machine was set up again with a new key) puts the new line in the old one's
place, and `--addresses 10.0.0.0/8,...` holds a key to the addresses it may
come from (sshd's `from=`). `gnosh inbox send` logs in with the inbox key
alone: of your ssh config it takes only the way to the host, as `ssh -G` says
it, and never your keys, your agent or a connection you share. It takes the
address, port and user; every setting of how the host's key is checked (known
hosts files, none included, `HostKeyAlias`, `RevokedHostKeys`,
`KnownHostsCommand`, `VerifyHostKeyDNS`, `CheckHostIP`, the host key and CA
algorithms); the key exchange, cipher and MAC lists, `AddressFamily`,
`BindAddress`, `BindInterface` and `ProxyUseFdpass`; and a jump through other
machines. Any other setting of your config is not read, so a host that needs
one fails closed: the send is refused, and nothing goes another way. A jump
(`ProxyJump`, or a `ProxyCommand` of yours) logs in to the jump host with your
own ssh, keys and agent, at every send: a key there that asks for a touch asks
at every send. It asks nothing: a host key your ssh does not know stops it.
It asks the far side to run nothing at all (`exit 97`), so a key let in as an
ordinary login runs
nothing there and the message is not delivered, and it counts a message as
sent only when the far side's `gnosh inbox take` says it kept it. What the far
side says on its standard error is shown as its words, with whatever would act
on a terminal written as escapes. When a send fails, exit 255 is ssh's own (the
host was not reached, its key is not known, or the inbox key was not let in),
97 a login that was no inbox line's, and 127 a line whose gnosh is not there.

What the key line does not stop, so that you can judge it for your machines:

- sshd runs the line's command through your login shell, so what that shell
  reads first runs first: `~/.zshenv`, `~/.bashrc` (bash on Debian and Ubuntu
  reads it for commands over ssh), fish's `config.fish`. Keep them quiet, and
  keep them from reading standard input, where the message waits. The sender
  may set `LANG` and the `LC_*` variables (sshd's `AcceptEnv`, on by default on
  Ubuntu and macOS).
- `restrict` stops `~/.ssh/rc`, not `/etc/ssh/sshrc`, which runs for every
  login. A `ForceCommand` in `sshd_config`, in a `Match` block too, runs in
  place of the line's command: an `internal-sftp` there gives the inbox key
  your files.
- Every message is a whole login: PAM's session, the login records, the
  shell's startup. On a Mac, turning on Remote Login for this also turns on
  logins by password, unless you turn those off in `sshd_config`.
- sshd may read keys from more than `~/.ssh/authorized_keys` (see above), and
  `gnosh inbox senders` lists only that file.

The safest way, not built: a user of its own, say `gnosh-inbox`, that only
takes messages (an sshd `Match User gnosh-inbox` block with its own
`ForceCommand` and `AuthorizedKeysFile`, no shell startup files), and hands
them on to your gnosh. Each machine then lets only that user in for messages,
and a key that leaks can do nothing as you.

A message is UTF-8 text of 16 KiB at most, with no control characters but
line ends and tabs, and none a terminal draws as nothing (zero-width
characters, Unicode tag characters and the like, which could spell words you
never see but the model reads). A machine may send 10 a minute, and 60 and
256 KiB an hour, and have 32 messages and 256 KiB waiting that no session was
told yet, so that one machine cannot fill the room every machine shares. The
inbox takes one message at a time from each machine and four at once in all,
and refuses one past these limits before it reads a byte of it; it keeps 500
messages and 4 MiB, and makes room by dropping the oldest a session was told.
Each message is a file only you can read, in the `inbox` folder of gnosh's
data folder (`~/.local/share/gnosh/inbox`). `gnosh inbox`, and `/inbox` in a
session, list them; `gnosh inbox drop <id>` takes one out, `gnosh inbox clear`
takes out every one (or with `--from <name>` every one from a machine), and
`gnosh inbox read` marks them all as told: a session that starts later is not
told them, while one that runs now may still tell those it found (`clear`
takes them out for every session).

## Reading on

- [ARCHITECTURE.md](ARCHITECTURE.md): how it is put together.
- [PROVENANCE.md](PROVENANCE.md): how it was written and what it is built from.
- [CARRIED.md](CARRIED.md): the files brought over from the earlier gnosh.
- [AUTHORSHIP.md](AUTHORSHIP.md): who asked for what.
- [GNOMEM.md](GNOMEM.md): `mem`, from the model's side.
- `spec/`: what it does, in words.
