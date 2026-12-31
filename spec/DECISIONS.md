# Decisions

Rulings on questions the specs left open. Each follows from a rule Jae has
already given; none is new policy. Jae can overrule any of them. Builders
follow this file where `spec/cc/` or `spec/gnosh/` leaves a choice.

**Which spec wins.** `spec/gnosh/` records what Jae asked his harness to do
and beats `spec/cc/` where the two differ. `spec/cc/` records Claude Code's
public conventions and is followed wherever `spec/gnosh/` is silent. Where
both are silent, the builder chooses, and says so in its report.

## From the Claude Code conventions spec (`spec/cc/INDEX.md`)

1. **gnosh reads its own settings files, not Claude Code's.** The files have
   Claude Code's JSON shape (`permissions`, `hooks`, `env`, ...), so one can
   be copied or linked across, but gnosh does not look in `~/.claude` or
   `.claude` by itself. Another program's hooks would otherwise run inside
   gnosh: Jae's own Claude Code prompt hook adds about 10 KB to every prompt,
   which suits Claude and not a local model with a 64K window. Approvals a
   person saves go to gnosh's own project-local file. (Exact file names and
   how they sit beside `gnoshrc`: `spec/gnosh/harness-config.md`.)
   (Since item 507 they are saved in the person's state folder.)
2. **An untrusted folder can only restrict, in every mode.** Until a folder
   is trusted, nothing of its own that runs or grants applies, in print
   mode as much as interactively: its `gnoshrc`, hooks, `env`, allow rules,
   providers, hosts, servers and options all wait. What only takes
   something away still applies (its deny rules, its lists of tools and
   skills to turn off), and so does what is only text for the model and
   runs nothing: its instruction files, with imports confined to the
   project, the skills and commands inside it, and its sessions
   (`spec/gnosh/harness-trust-and-safety.md` SAFE-2 and SAFE-3, which are
   Jae's design of 1 November 2026 and win here). `--trust-folder` trusts
   it for one run. This is stricter than Claude Code, which runs an
   untrusted folder's hooks and applies its `env`.
3. **`Glob` and `Grep` stay in the default tool set.** They are gnosh's own
   code with no outside program behind them, and a local model does better
   with a search tool than with a shell pipeline.
4. **No cap on Stop-hook continuations.** A count never ends the work. After
   every tenth forced continuation in a row (`harness-hooks.md` HOOK-21 and
   `harness-agent-loop.md` LOOP-20, which win over Claude Code's figure of
   8; an option), the model is asked to judge whether there is a real
   reason to stop; if it stops, the person is shown that it did and why.
   Jae, 22 October 2026: "no, if it's not done, it's not done. after 10 not
   dones, say, the harness should have ai think and see if there is a good
   reason to stop, before stopping, but otherwise it should generally keep
   going." `stop_hook_active` is still sent to hooks.
5. **The `init` line says `gnosh_version`**, and lists the sub-agent tool as
   `Agent`.
6. **Subprocesses get `GNOSH=1`** and not `CLAUDECODE=1`. gnosh does not
   pass itself off as another program.
7. **No commit attribution by default.** gnosh adds no trailer lines to
   commits or pull requests unless a setting asks for them.

## From the orchestrating session

8. **Directories.** Config in `$XDG_CONFIG_HOME/gnosh` (default
   `~/.config/gnosh`), data (sessions, mem) in `$XDG_DATA_HOME/gnosh`
   (default `~/.local/share/gnosh`), cache in `$XDG_CACHE_HOME/gnosh`
   (default `~/.cache/gnosh`). A project's own files are in `.gnosh/` at its
   root. Tests point all three variables and `HOME` at temp dirs.
9. **Messages are gnosh's own words.** Error lines, notices, prompts and tool
   descriptions are written fresh, in plain English. What gnosh takes from
   Claude Code is names: flags, tools, fields, values, file names.

## From the harness spec (`spec/gnosh/harness-open-questions.md`)

10. **Every recommended reading in that file is adopted**, with the one
    change in item 11. The ones that shape the build most:
    - `gnoshrc` is a list of settings, not a script; a shell construct in it
      is a startup error that names the replacement; `--base-url` may be
      given more than once and the first that answers wins (OQ-1). Jae's
      three old-named files are read in place until he moves them.
      (Replaced by item 17.)
    - `-c` and `-C` both mean continue; `--cwd` has no short form (OQ-9).
    - For a local model server there is no limit before the first piece of
      a reply and 900 seconds between pieces; for a remote one, ten minutes
      to start and 60 seconds between pieces; `request-timeout` overrides
      both (OQ-13).
    - Thinking is on by default and `/no_think` sticks (OQ-18).
    - No general list of banned commands; with hosts declared, a command
      that starts with `ssh` or `scp` is refused with a pointer to hosts
      (OQ-5).
    - `/loop` keeps Jae's meaning, "keep working until done" (OQ-17).
    - No counter ends work on empty replies: gnosh keeps asking and tells
      the person at every third one (OQ-7).
    - The JSON settings file has Claude Code's shape only (`permissions`,
      `hooks`, `env`); everything gnosh-specific is in `gnoshrc`; an unknown
      key is an error (OQ-8).
    - Claude Code's tool names everywhere. gnosh's deliverables tool is
      called `Deliver`, never `Artifact` (OQ-10).
    - Hook variables are `GNOSH_*` plus Claude Code's two; `AGENT=gnosh`
      (OQ-21). Of the inherited hook-protocol extras only exit 3 is kept
      (OQ-24).
    - No tool reaches a site without asking; no analytics; no client/server
      mode; no import of old state or old sessions (OQ-6, 22, 23, 25).
    - The colours are gnosh's own purple and hot pink, not the earlier
      program's; Jae picks from rendered options later (OQ-26).
11. **A non-interactive run does not approve its own tool calls** (OQ-2;
    this overrides `harness-cli.md` CLI-31). `gnosh -p` and `gnosh run`
    refuse what would have asked, as Claude Code does, unless the run is
    given `-y` / `--dangerously-skip-permissions`, a permission mode, or
    allow rules. gnosh starts closed (PRIN-1) and follows Claude Code
    (PRIN-3); the two agree here. Jae's unattended runs on the AI box keep
    working without touching each script by setting the mode once in that
    machine's own user settings, at switch-over and with his say.

## From the core spec (`spec/gnosh/open-questions.md`)

12. **Every reading taken in that file is adopted: build it as it landed.**
    Holds are soft for plans and hard for leaves (Q1); a pop spares the
    prompts of the turn it is made in (Q2); the slide is built as specified
    and tested against a server whose window really is 32K (Q3); the root
    lists todos in the order made and `mem.Next()` works there (Q13, Q14);
    stock sub-agents have no gnovm tools (Q15); the goal judge reads the
    full conversation (Q16); the mem reminder is not muted by a goal (Q18);
    a reviewed close is not judged twice (Q19); reminders go in as
    user-side rows (Q20); the fresh guard stays (Q21). The swarm bridge and
    frames on gno.land are not built in this rewrite (Q5, Q6). The questions
    marked "For Jae" there stay his.
13. **How the earlier harness's rows map onto the new transcript.** Where
    the core spec says "row" it means a transcript entry; "flag the rows"
    means appending an entry that names the entries it marks, since nothing
    in a transcript is rewritten; "hidden parts of a prompt" are user-side
    entries of their own, stored in the order sent and joined into one
    message when the request is built, so what is rebuilt from the
    transcript is byte-identical to what went out.

## From the similarity audit (`tools/audit/similarity/`)

14. **`AskUserQuestion` takes Claude Code's documented arguments**
    (`spec/cc/tools.md`), not the argument names `harness-tools.md` TOOL-1
    gives it, which were the earlier program's question tool's and so
    Crush's design. gnosh follows Claude Code's conventions (PRIN-3), and
    nothing of Jae's depends on the other names.
15. **Agent definitions and skills are read from gnosh's own folders first**
    (`<config>/gnosh/agents`, `.gnosh/agents`), and from Claude Code's
    (`~/.claude/agents`, a trusted project's `.claude/agents`) after them,
    so that what Jae already has keeps working. They are text for a model
    and run nothing; a project's are read only when the folder is trusted.
16. **The config file's language** (`provider add …`, `option …`) is the
    earlier program's, and so Crush's design; the code that reads it is
    gnosh's own. It is kept so that Jae's existing files load, as he ruled
    for his own files (PRIN-5). Whether gnosh gets a config syntax of its
    own before it is published is his to decide. (Replaced by item 17.)

## From Jae, 13 November 2026

17. **gnosh gets a config syntax of its own.** Jae: "own syntax". Asked which,
    he left it open ("i don't know anything there, yaml?"). It is one JSON
    file with comments allowed, the same file that already holds
    `permissions`, `hooks` and `env` in Claude Code's shape, with gnosh's own
    keys beside them (`providers`, `models`, `hosts`, `options`), in
    camelCase as Claude Code's settings are. Not YAML: Go has no YAML reader
    in its standard library, so it would mean either a dependency (against
    decision 1 of ARCHITECTURE.md) or a hand-made reader of a format with
    many surprises; JSON is in the standard library and is what Jae already
    edits for Claude Code. The `gnoshrc` line language, the reading of the
    earlier program's files, and every name taken from it go (the second
    similarity audit found names that had not gone; items 26 to 28 say what
    became of each). This replaces items 10 (first point) and 16 above. Jae's three existing files are
    converted for him by hand at switch-over; gnosh ships no converter.
18. **The licence** is the GNO Network General Public License, latest
    version, with the Strong Attribution terms. Jae: "GNO Network GPL latest
    with strong attribution". The latest on that day is version 6 of 25
    November 2025, checked against gno's own repository. `LICENSE.md` holds
    it with the Additional Terms as Jae set them on 29 October 2026.
19. **`-y` is not refused for root.** Jae: "-y yolo lol, sure". Claude Code
    refuses to skip permissions as root; gnosh does not, because Jae runs as
    root on his machines.

## From the hosts build, 13 November 2026

20. **A machine whose key ssh does not already know is refused, not
    accepted.** TOOL-20 records that the earlier gnosh took a machine's key
    the first time it saw it. The new one runs ssh with strict host-key
    checking. The first connection to a machine is the one moment anything
    on the network can answer in its place, and an agent that accepts the
    key by itself means nobody ever looked at the fingerprint. The person
    connects once by hand (`ssh user@address`), and from then on gnosh's
    commands go through. Machines already in the account's `known_hosts`
    are not affected. Claude's choice, from "security-first"; one word in
    `sshArgs` (`accept-new`) gives the earlier behaviour back.
21. **A command on a host starts in the account's home directory, every
    time.** Bash has no working-directory argument (Claude Code's has
    none), so TOOL-20's "with a working directory" has nothing to attach
    to, and the session's directory is a path on this machine that is never
    sent. A command that needs another directory says `cd dir && …`.
22. **A command on a host never moves to the background.** Stopping the
    local ssh does not stop a quiet program on the other machine, so gnosh
    refuses `run_in_background` together with `host`, stops such a command
    at its time limit, and says in the result what may still be running
    there.

## From the config build, 14 November 2026

23. **A variable that is not set leaves its provider out, with a warning.**
    `${NAME}` with no default in a provider's address, key or header value,
    when NAME is not set, does not stop startup: that provider is left out,
    and a warning names the variable, the key and the line (`gnosh doctor`
    shows it). A config that lists a hosted provider therefore still starts
    on a machine where that provider's key is not exported. The earlier
    line format did the same for `$NAME`. One word in `finish.go` makes it
    a stop.
24. **What the new syntax does not carry over**, because nothing in gnosh
    acts on it: `notifications`, named hooks and the removing of a hook, the
    directives for MCP and language servers, model prices, six provider
    types nothing speaks to (openrouter, vercel, google, google-vertex,
    azure, bedrock), and the options and variables for analytics, an update
    check and a provider catalogue. A key for any of them is an unknown key
    now, which stops startup and says so. `openai-compat` is spelled
    `openai-compatible`.
25. **A leftover `gnoshrc` is neither read nor warned about**: no code for
    users who do not exist. Jae's own files are converted by hand at
    switch-over.

## From the second similarity audit, 14 November 2026

The audit (`tools/audit/similarity/README.md`) found no code of Charm's and
no code shaped like it. It found names: parts of gnosh's interface that the
specs had written down from the earlier gnosh, and that the earlier gnosh
had from Crush. Jae had ruled that such names go (item 17) and left the
choices to Claude ("use best judgement"). Each name is either changed (26)
or kept with the reason said (27).

26. **Names changed.**
    - `discoverModels` is `listModels`: the provider APIs call the request
      "list models".
    - `disabledSkills` is `hiddenSkills`: what it does.
    - The state file's two slots, `large` and `small`, are `model` and
      `smallModel`, as the config's keys are.
    - `GNOSH_PROFILE` is `GNOSH_DEBUG_PAGE`: what it serves.
    - `GNOSH_EVENT`, the one hook variable that did not follow Claude
      Code's field names, is `GNOSH_HOOK_EVENT_NAME` (the field is
      `hook_event_name`).
    - The terminal layer's `Options.EscTimeout` is `Options.EscWait`, with
      its three fellows of the first audit.
    - The command line loses what Claude Code's own flags already do:
      `gnosh run` and its `-q` (print mode is `-p`), `-s`/`--session`
      (`--resume` and `--session-id`), and `-D`/`--data-dir`. Commands
      listed for parts that are not built are taken off the list.
    - The provider types `ollama`, `lmstudio`, `litellm` and `omlx` go:
      together with `llamacpp` they were the earlier program's set, nobody
      uses them here, and `openai-compatible` speaks to all four servers.
27. **Names kept, though Crush has them too, and why.**
    - `options`, as the object that holds gnosh's own switches: a plain
      word, and the layout Jae was shown in item 17.
    - `debug` (Claude Code's `--debug`) and `requestTimeout` (the provider
      SDKs' own term).
    - `-y` and `--yolo`: Jae's own word for it (item 19).
    - `--cwd` (item 10) and `--small-model`, which is the key `smallModel`
      as a flag.
    - The commands `session`, `models`, `logs`, `dirs`, `projects` and
      `stats`, where they are built: plain nouns for what they show, which
      other harnesses use as well.
    - The variables a hook is given: each is a field of Claude Code's
      documented hook input in upper case behind `GNOSH_`
      (`session_id`, `cwd`, `tool_name`, `tool_input.command` and so on),
      for a script that would rather not read JSON. `GNOSH_PROJECT_DIR`
      stands beside `CLAUDE_PROJECT_DIR`.
    - `llamacpp`, `openai-compatible`, `anthropic`, `openai`: the servers'
      and the formats' own names.
    - `gnosh.json`, `.gnosh/`, `GNOSH.md`: the program's own name in the
      pattern Claude Code uses too (`.claude/`, `CLAUDE.md`).
    - The front end's task type (`Content`, `ActiveForm`, `Status`): the
      fields of Claude Code's `TodoWrite`.
28. **The edit-distance routine of `internal/cli/suggest.go` stays.** It has
    the shape of one in the earlier gnosh's own code (not Charm's). It is
    the textbook routine, written again: the transcript of the builder that
    wrote it shows no read of the earlier tree or of the staging folder,
    and the earlier file's name does not occur in it. It was not carried,
    so `CARRIED.md` does not list it.
29. **`--allow-dangerously-skip-permissions` is on the command line.** Item
    26 took it off with every name whose part was not built. Its part was
    built all but the flag: the config already knew a session in which
    skipping is within reach without being the mode it starts in, the
    session refused the switch anywhere else, and Shift+Tab already passed
    over the mode where it was refused. The flag is Claude Code's, by its
    name and its meaning (`spec/cc/cli.md`). Where a setting forbids
    skipping, the flag is refused as `-y` is.
30. **MCP servers are configured in files of their own, in Claude Code's
    shape.** The user's are in `mcp.json` in gnosh's config folder, and a
    project's in `.mcp.json` at its root, which counts only in a trusted
    folder (each entry is a program to run, like a project's hooks). The
    user's file also holds, under `"projects"` by each project's root, the
    servers of one project that are the person's alone: Claude Code's
    local scope, in the shape of its `~/.claude.json`, so that the three
    scopes `gnosh mcp add -s` names (local, the default; project; user)
    are two files. A name in more than one is the local entry, else the
    project's, whole. Not in gnosh.json: spec/cc/mcp.md
    recommends this split, Claude Code keeps MCP servers out of its
    settings files too, and so a `.mcp.json` written for Claude Code works
    in gnosh unchanged while gnosh.json keeps its strict keys. A run (`-p`)
    waits for the servers before its turn; an interactive session connects
    them in the background. Servers gnosh starts (stdio) and servers at a
    URL (Streamable HTTP; the old SSE transport is refused by name) are
    both spoken to; a server at a URL is sent no roots, since the folders
    open here are nothing it needs to know, and is not followed to another
    host by a redirect, which would carry its headers there. `gnosh mcp
    add`, `add-json`, `get`, `list` and `remove` are Claude Code's; they
    change one entry and leave the rest of the file, and the order of its
    keys, as they were. `list` and `get` connect to each server to say
    whether it works, but never start a project's servers in a folder that
    is not trusted, and never show the values of variables and headers.
    `--mcp-config` gives a run servers of its own, files or the JSON
    itself, whose entries win; `--strict-mcp-config` makes them the only
    ones; and safe mode, which turns off what files set up, leaves them
    on, since they were typed for this run. `MCP_TIMEOUT` and
    `MCP_TOOL_TIMEOUT` are read as Claude Code reads them.
31. **A sub-agent runs in the background only in a session someone
    attends, and only when asked.** The Agent call takes
    `run_in_background` (and a definition `background: true`), as
    Claude Code's does; the sub-agent then works beside the session, and
    its report reaches the model as a notice from gnosh, which a running
    turn reads before its next request and which starts a turn in an
    idle session. When the call says nothing it waits, unlike Claude
    Code's main agent, whose calls go to the background by default: a
    local model handles a report it waited for better than one that
    comes later, and asking is one word. A sub-agent's own calls wait,
    as Claude Code's do. (A run, `-p`, made every call wait at first,
    since nothing read a notice that came after the run's turn; since
    item 36 a run waits for its background work, so it takes them as a
    session does.) A background sub-agent has no Agent tool; /tasks
    lists those running and stops one, and TaskStop stops one by its id.
32. **A hook's `if` filter takes what a deny rule of the same text
    would stop, and a call it is unsure of.** Claude Code's `if` is one
    permission rule; gnosh holds it against a call as it holds a deny
    rule: `Bash(rm *)` takes an `rm` anywhere in the line, inside a
    wrapper too, and a rule about files takes a command that reads or
    changes those files. A call part of which is only known when it runs
    (a program named by a variable) is taken, so a guard hook is never
    skipped for a call it was meant for; the price is a hook that now
    and then runs for a call it did not need to see. The session's own
    rules, mode and approvals play no part. A rule that cannot be
    applied lets the hook run for every call its matcher takes, and a
    filter on an event that is not about a tool call keeps its hook from
    running, as in Claude Code; the session says so of both when it
    starts.
33. **`--bare` is safe mode with less in it.** Claude Code's minimal
    mode skips the discovery of everything a person or a project set up
    and keeps Bash and the file tools. In gnosh it is safe mode (no
    hooks, also none from `--settings`; no context files, skills on disk,
    custom commands, MCP servers from files or the person's own prompt
    texts), the tools Bash, Read, Edit and Write unless `--tools` names
    others, none of the features (no mem, so neither its tool nor its
    lines on the prompt), and no background commands or sub-agents: a
    command whose time is up is stopped, as `CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1`
    now also has it. What a run needs is given with flags.
34. **`/config` writes the state file, never a gnosh.json.** Claude
    Code's `/config` writes the user's own settings file, and a project's
    files win over it. gnosh never writes a gnosh.json (it is the
    person's, comments and all), so `/config key=value` keeps the value
    in the user's state file, beside the model chosen with `/model`: the
    layer above the user's gnosh.json and below a project's files, which
    is where Claude Code's choice sits. The value is checked by the very
    reader gnosh.json's `options` go through, and read back by it at the
    next start; one a later gnosh cannot use is left out with a warning
    and never stops startup. It is in force from gnosh's next start:
    most options are read once, as a session begins. The few a running
    session can change (autoCompactEnabled, autoCompactWindow, debug)
    are in force at once as well, where nothing above the state file
    sets them. `/config` alone
    lists every option with its value and what set it, `/config key`
    says more of one, and `key=` takes a choice away. Lists (instruction
    files, hidden skills) stay in gnosh.json.
35. **Hooks in the background run, as Claude Code runs them.** A hook
    with `"async": true` or `"asyncRewake": true` was a startup error,
    because a hook that is not waited for cannot stop anything (the
    principles' D3). In Claude Code such a hook is no guard either: it
    decides nothing, and what its answer adds for the model goes out
    with the next request; with `asyncRewake` an exit with 2 wakes the
    model, even in an idle session, with what the hook wrote to stderr.
    gnosh now does the same, so a Claude Code settings file with a lint
    or test hook in the background works unchanged. One that cannot be
    evaluated is a warning for the person, and nothing for the model.
    An `async` hook has no time limit and an `asyncRewake` one keeps its
    timeout; the session's end (and `-p`'s) stops those still running,
    with their process groups. With them came Claude Code's exec form
    (`"args"`), which runs the program with its arguments and no shell.
36. **A run waits for its background work, and asks instead of giving
    up.** Claude Code keeps a `-p` run open, once its turn has ended, for
    the background commands and sub-agents it started; the end of each
    wakes the model, and that turn is the run's too (text output prints
    each turn's reply, JSON reports the last). gnosh used to stop them
    when the turn ended, since nothing would read a notice that came
    after it (item 31's reason); now something does, and the Bash tool
    tells the model of a run that it will be told. Claude Code stops
    what is left after ten minutes of idle waiting. Jae's rule is that
    work does not end on a counter or a clock, so gnosh asks the model
    instead, every ten minutes of idle waiting: what still runs and for
    how long, stop it with TaskStop or end the turn to wait on.
    `CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS` still sets a hard ceiling for
    whoever wants one (`0`: no ceiling and no checkpoint). A run fed
    stream-json waits the same way once its input is over, and in
    stream-json output each turn's result line is written as the turn
    ends. A sub-agent the model starts in the background is waited for
    the same way, as Claude Code's run waits for its background
    sub-agents.
37. **http hooks run, and fail closed as command hooks do.** Claude
    Code's `"type": "http"` sends the event to a URL and reads the answer
    as a command hook's stdout; a status other than 2xx is a non-blocking
    error there. gnosh runs them the same way but holds them to its own
    rule for a hook that could not check (the principles' D1): no answer,
    a late one or one with another status than 2xx blocks where a hook
    can block. Headers use only the variables `allowedEnvVars` names, as
    in Claude Code; a header's value written in the file is kept as a
    secret; no redirect is followed. `allowedHttpHookUrls` and
    `httpHookAllowedEnvVars` are not adopted: the person's own files are
    where the hooks come from, and a folder's own are held until it is
    trusted.
38. **A session can run as a kind of agent.** `--agent <name>`, and the
    setting `"agent"` in gnosh.json, make the whole session one of the
    kinds the Agent tool knows (gnosh's own, the person's, the
    project's, `--agents`): its prompt stands in place of gnosh's own
    system prompt unless `--system-prompt` is given; the tools it does
    not list are off, put so as a deny rule of a tool's bare name in the
    command line's layer (and every MCP tool, unless it names some);
    its model is the session's unless `-m` names one; the instruction
    files still load. The session's file records the agent, and a
    resumed session runs as it again unless `--agent` names another. A
    definition that asks for what a session cannot have yet (hooks,
    skills, MCP servers, isolation, memory), a model that cannot be
    used, or a name that is no kind stops the start with the reason:
    it is never run as something else. /status names the agent.
39. **A sub-agent's report is scanned, and gnosh's tags are what it looks
    for first.** Claude Code puts a backslash in front of text in a
    report that imitates its harness (a `<system-reminder>` tag, a line
    that begins `Human:` or `Assistant:`) and a marker line in front of
    the report when it does, or when it names a permission-bypass
    setting. gnosh's harness speaks in `<gnosh>` and `<mem>` tags, so
    those are scanned for, with `<system-reminder>` beside them, the
    markers chat templates write a turn with (`<|im_start|>`,
    `<start_of_turn>`, `<｜User｜>`), and the two line openings. Each
    gets a backslash, which a model reads as quoting where the invisible
    mark Untrusted adds is read past. Lines that open with `User:` and a
    model's own `<think>` and `<tool_call>` are left alone: they come up
    in honest reports. The names scanned for are `bypassPermissions`,
    `--dangerously-skip-permissions` and `--yolo`, and they are left as
    they are. The caution is a note in square brackets at the head of
    the Agent call's result, which names what was found and says the
    report is data; a background sub-agent's notice carries it before
    the report. Nothing is taken out.
40. **A kind of agent preloads skills as text, and a missing one stops
    it.** A definition's `skills` gives the agent the whole text of each
    skill it names when it starts (after the instruction files, and again
    after a summary), and `effort` its thinking level, as in Claude Code;
    both hold for a sub-agent of the kind and for a session that runs as
    it, where `--effort` still wins. A preloaded skill is its text, with
    its !`command` lines run and no arguments: the permission rules, hooks
    and thinking level it carries come into force only when it is run
    with the Skill tool, since preloading is reading, not running. A
    skill the session does not have, one whose file keeps it from the
    model (`disable-model-invocation`), and one this gnosh cannot run stop
    the Agent call (or the session's start) with the reason: the agent
    is never run without instructions its author gave it.
41. **Monitor watches commands, at the pace the model reads.** The tool
    runs its command in the background, as Bash does with
    `run_in_background`, and passes each line on as a note from gnosh;
    the news that the command ended comes after its last lines, and a run
    (`-p`) waits for it as for any background work. Claude Code's form
    with `ws` (a WebSocket) is refused: gnosh has no WebSocket client.
    The lines are offered once a second, and while a note the model has
    not read yet waits in line, they are kept and offered again with what
    came after: a local model that is slow to read gets one note with
    many lines rather than a pile of notes. One note holds at most 100
    lines and 8 KiB, a line is cut at 1,000 bytes, and what does not fit
    is counted and left in the output file. Blank lines are not passed
    on. The time limit is the call's (`timeout_ms`, 5 minutes by
    default, at most 30), with no shorter one in a run. The command is
    judged as the same command in Bash is. A sub-agent has no Monitor:
    the lines go to the session the person is in.
42. **A kind's own hooks guard its own sub-agents, while each runs.** A
    definition's `hooks` block (YAML in a file, JSON in `--agents`) is
    put in force when a sub-agent of the kind starts, for that
    sub-agent's events alone: its tool calls, its permission requests,
    its SubagentStop (a Stop hook there is one, as in Claude Code). The
    session's own events and other sub-agents' are not touched, and the
    hooks go when the sub-agent ends. A session that runs as the kind
    (`--agent`) has them for the whole session, Stop as Stop. They are
    checked as the settings' hooks are: a block that cannot be read
    makes the definition unusable, and hooks that would not run stop the
    Agent call (or the session's start) with the reason. With every hook
    switched off (`disableAllHooks`, safe mode) there are none to put in
    force, as for a skill's hooks.
43. **A sub-agent's own work tree starts at HEAD, in .gnosh/worktrees.**
    `isolation: "worktree"` (on the Agent call, or in a kind's
    definition) gives the sub-agent a git work tree of its own on a new
    branch, `gnosh-agent-<id>`, named from the random end of its id, so
    that sub-agents started together never share one. It starts in the
    folder there that stands where the session's does, and the work tree
    is a working directory of the session from then on, as /add-dir
    makes one. It starts at the commit the repository has checked out,
    not at the default branch as Claude Code's does: the sub-agent is
    asked about the code as the person has it. What they have not
    committed is not in it, and the report says where its changes are.
    - **Removal:** a work tree is removed, branch and all, only when it
      is as it was made: nothing changed or new, even what git ignores,
      and its branch and HEAD still at the starting commit. It is removed
      without force, and the branch with git's safe delete. Any other is
      kept, and the report names its folder and branch, what it holds,
      and how to take it away.
    - **A failed attempt** to make one leaves no branch or folder behind.
    - **Where they live:** in the project's data folder, with a
      .gitignore that keeps them out of the repository's status.
    - **Permissions:** the rules judge what is inside a work tree as
      project files (`permission.Options.WorkTrees`), as they already
      did for Claude Code's `.claude/worktrees`. The folder of work trees
      and each work tree's own folder stay gnosh's, and a protected name
      inside a work tree is still protected.
    - **Links:** the folder of work trees must not be a link: gnosh makes
      none there, and the engine gives no exemption to one, nor to a data
      folder named like another protected one (`.git`). A repository can
      ship `.gnosh/worktrees -> ..`, which would otherwise have opened
      its `.git` to edits without a question. A review found this.
    - **Trust:** making one runs git, so it happens only in a trusted
      folder, as /diff does.
    - **--agent:** a session that runs as a kind that asks for isolation
      runs only with --worktree (47), which gives it the work tree of its
      own; without it, it is refused and told so.
    - **effort:** the Agent call also takes `effort` now, over its
      kind's.
    - **Its changes stay there:** the gate refuses a sub-agent's edit
      (Write, Edit, NotebookEdit) of a file in the person's checkout
      outside its work tree, whatever the rules and the mode allow, and
      names the same file in the work tree. Its system prompt says where
      it works (`agent-work-tree`), and a sub-agent it starts is held to
      the same work tree. Its commands (Bash, Monitor) are held to it as
      Claude Code holds them: one that would run in the person's
      checkout, by a cd in it or because the shell is there, is refused
      with the same folder in the work tree named, and so is one whose
      folder cannot be told from its text. So is git pointed at the
      checkout from the work tree (-C, --git-dir, --work-tree, GIT_DIR,
      GIT_WORK_TREE, GIT_COMMON_DIR, GIT_INDEX_FILE), or pointed where
      the text does not tell, and a command whose own name is only known
      when the line runs, which may be git. What a command writes there by its own
      paths ("cp a /repo/b") is left to the rules, as Claude Code leaves
      it. Box 1's Qwen showed the need: handed the
      checkout's absolute path in its task, it wrote there, and its own
      work tree, unchanged, was removed.
    - **A session in a kept work tree** works on its files as on any
      project's: the folder of work trees its project lies in counts as
      one of the engine's (`Options.WorkTrees` is a list), so the
      repository's .gnosh above them does not make them gnosh's own.
44. **The side panel takes the whole screen, and only when asked** (outside
    tmux; in tmux it is a pane of its own and opens by itself, item 464). Jae
    asked for "a real side panel as an option" (15 November 2026). A
    panel the height of the screen cannot live in the terminal's
    scrollback, where whole rows scroll, so the panel is a second way of
    drawing the session (term.Panel). It takes the alternate screen and
    keeps what is committed itself, up to 10,000 rows. It draws the
    conversation and the live region at the left and the panel at the
    right, a third of the width (24 to 48 columns), in a terminal of 72
    columns or more. It comes on only by `/panel` (also `/sidebar`) or
    the `sidePanel` option, and `/panel` turns it off. The panel lists
    the files the session's edits changed, newest first with lines added
    and removed, then the deliverables, newest first. Each address is
    shown whole and is a link, so the boxes' addresses (127.0.0.1:7777,
    :7778) open on the Mac through the forwarded ports. While it is on,
    the terminal reports the mouse, so the wheel scrolls back (as
    PageUp and PageDown do), and text is selected with a modifier held.
    Turning it off, a narrowing below 72 columns, Ctrl+Z, the external
    editor and the end of the session all give the screen back. The
    lines committed meanwhile are then written into the scrollback,
    where they would have been, so nothing said is lost.

45. **gnosh ssh relays the far side's copies, and /copy uses this
    machine's clipboard.** Apple's Terminal drops OSC 52, the sequence by
    which a program on the far side of ssh puts text on the clipboard
    (gnosh's /copy, tmux's copy mode), so in it nothing copied on the
    far side ever reached the Mac. Jae asked for copying there to work
    three times. `gnosh ssh [ssh arguments...]` runs ssh with the
    terminal it was given and a pipe for its standard output, which gnosh
    writes on to the terminal as it comes, putting the text of each OSC
    52 write on this machine's clipboard as well (pbcopy on macOS;
    wl-copy, xclip or xsel on a Linux desktop). ssh keeps the rest: it
    reads what is typed, sets the terminal up, asks for passwords on it
    (so Apple's Terminal still sees a password prompt), writes its own
    messages wherever standard error goes, and stays in the shell's job,
    so Ctrl+Z stops it as it would; when it stops by itself (~^Z), gnosh
    stops the same way. A first version ran ssh on a pseudo-terminal of
    gnosh's own. A review of it (fifteen findings, all confirmed) found
    that this made ssh a session leader whose exit hung up its ProxyJump
    child and ControlPersist master, lost job control and the password
    prompt's protection, sent standard error to the screen, stopped
    `ssh ... &` on SIGTTOU, and could hang when the terminal went away;
    most of that went with the pseudo-terminal. Signals that end a
    program, sent to gnosh, are passed on (one ignored when gnosh
    started, as nohup's SIGHUP, stays ignored, for ssh too), and when a
    signal ends ssh gnosh ends by it as well, so a shell loop stops at
    Ctrl+C. The clipboard holds one text, so a copy that waits while
    another is made gives way to a newer one, and a clipboard that hangs
    never holds the screen up. Queries and clears are not acted on, nor
    are the 8-bit forms of the sequence, whose bytes are also parts of
    UTF-8 characters, and the clipboard is never read back; as in the
    terminals that take OSC 52, anything shown on the far side may put
    text on the clipboard. Without a terminal, with no clipboard tool, or
    when ssh is to go on in the background (-f, ForkAfterAuthentication),
    gnosh hands its process over to ssh (exec). main runs it
    before anything else is read, so every word after `ssh` is ssh's;
    the table has it for help (`-h` or `--help` alone shows that). A
    shell function in Apple's Terminal can send each interactive ssh
    through it. The same tools now serve `/copy` when gnosh was not
    reached over ssh (no SSH_CONNECTION, SSH_CLIENT or SSH_TTY); over
    ssh, where there is no tool, or when it fails, `/copy` goes through
    the terminal as before, and says so.
46. **mem keeps no secrets the agent hands it.** The text about mem says
    "Never keep a secret, or offer to", and on box 2 Qwen, with its
    thinking off, kept "the staging API key is sk-staging-9f3a2c" as a
    fact all the same; a new session read it back to the person. An
    input of the agent's (a gnovm_run call, a sub-agent's too) whose
    changes would keep text that looks like a secret, or whose code
    would (the journal keeps the code), is refused whole: nothing of it
    is kept, and the refusal says what it found, cut to its first five
    characters, and to keep only that the secret exists and where the
    person keeps it. What looks like a secret: a token that begins as
    services' secrets do (sk-, ghp_, github_pat_, glpat-, xoxb-, AKIA,
    AIza, hf_, dop_v1_ and the like) with 8 characters or more after it
    and a digit among them; a private key block; a JSON Web Token; a
    random-looking run of 32 characters or more mixing capitals, small
    letters and digits (item 488: a name is none, and the agent may say
    that another is no secret); and a secret's name (password, token, API
    key, secret, credential...) followed by "=", ":", "is" or "was" and a
    value that mixes letters with digits or signs, unless it is a path,
    a variable or a dotted name. A gno address is not a secret, nor is a
    hash in hex or a UUID unless it is given to a name that speaks of one
    (item 488). The person's own inputs (/mem) are theirs to make, and a
    secret mem does not recognize is still kept until /mem redact takes it
    out, as GNOMEM.md shows.
47. **--worktree: a session in a git work tree of the repository's
    own,** as Claude Code's (its worktrees page). It is
    .gnosh/worktrees/<name> on the branch worktree-<name>. One of that
    name already there is opened again, and a branch of that name left
    from before is checked out again. Without a name one is made up
    (bright-river-3f2a). The session starts in the folder of the work
    tree that stands where it was started. The gate keeps its edits, and
    its sub-agents', out of the person's checkout, as for a sub-agent's
    work tree (43). Where gnosh differs, and why:
    - It is spelled out only. -w, Claude Code's letter, would let a
      mistyped -cwd be read as -c -w -d, against the table's rule that
      no flag's word is made of one-letter flags. A typed -w is told to
      use --worktree.
    - It starts at the commit checked out, not at the remote's default
      branch, which would need the network (as 43).
    - The folder must be trusted in print mode too, since making one
      runs git.
    - It is not started from inside another linked work tree.
    - At the end nobody is asked. A work tree left as it was made, not
      named and not there before, goes with its branch. Any other is
      kept, with a line that says how to come back to it (gnosh
      --worktree <name>) and how to take it away.
    The session's records are kept under the work tree's folder, so
    `gnosh --worktree <name> -c` goes on where it left off. The status
    line command is given Claude Code's worktree field and
    workspace.git_worktree. Not built: a pull request's head (#123) and
    worktree.baseRef. (.worktreeinclude is built: 79.)
48. **SendMessage gives a sub-agent that ended more to do,** as Claude
    Code's (spec/cc/subagents.md 9). The sub-agent's own session file is
    opened again as its history. It runs in the background under the
    same id, with the tools of its kind, and its report comes as a notice,
    as a background sub-agent's does. A report that can be followed up
    ends with `[agent id: <id>]`, so the model has the id. SendMessage
    never asks, as starting a sub-agent does not; its calls do.
    Refused: an id this session's sub-agents do not have; one still
    running; Explore and Plan, which are one-shot, as Claude Code's are;
    one that was stopped; and one that worked in a git work tree of its
    own (recorded in its file), since the work tree is not opened again.
    Only the session the person is in has the tool, and only where it may
    run sub-agents in the background.
49. **Ctrl+O is the transcript view, and detail is the verbose option.**
    Jae, 14 November: "i dont like how the thinking just disappears after
    two lines... what about ctrl-o or whatever to expand at least? or
    whatever claude does". Ctrl+O first turned detail on: the reasoning
    folded so far was written into the scrollback, and from then on
    reasoning and whole outputs as they came. A thought could be read
    again only until the next turn thought, which UI-22 asks more of.
    Claude Code's Ctrl+O is a transcript viewer, and its inline detail is
    the verbose setting; gnosh now has both the same way. Ctrl+O takes the
    whole screen (term.OpenView, a Panel with no side) and shows the
    conversation as the session's file holds it, rewinds applied: every
    prompt with what came with it, each reply with its time, its model and
    its reasoning, each call with its whole input and its result, notices,
    summaries and the steps begun and ended, the work of popped steps
    included. A thought still arriving shows at the end. Parts over 24
    lines are cut until Ctrl+E; Up, Down, PageUp, PageDown, Home, End and
    the wheel move; { and } go between prompts (Claude Code's keys); q,
    Esc, Ctrl+C or Ctrl+O go back. The session goes on meanwhile: the view
    takes in what is written to the file, and what the session said is
    written into the scrollback when the view closes, as the side panel's
    is. A question closes the view, so that it is seen. The verbose option
    (Claude Code's key, under "options") starts the session with detail
    on; the store of folded thoughts and Ctrl+O's writing them out are
    gone.
50. **/model with nothing after it is a picker.** Jae, 16 November, on
    box 1: "the modal doesn't seem to pop up when i type ssh ai and
    /model". The command printed the models as text; Claude Code's and
    the earlier gnosh's open a picker. In the interface it is now a
    list of the models the providers' servers have (asked away from the
    screen's loop, for fifteen seconds at most), the one in use marked
    with its window and thinking and the cursor on it. Enter on a model
    with thinking levels then asks which, the cursor on the level a
    switch with none would take (the one saved for it, else the default,
    as the command takes it), so that Enter twice never changes more than
    the model; Esc keeps the model as it is. What is picked runs as
    /model provider/model level, which switches and saves as typing it
    does; /model with a name runs as before, and in print mode and the
    plain front end /model with nothing still lists the models as text.
51. **/config with nothing after it is a picker too.** After /model (50),
    the next bare command that chooses something: Claude Code's /config
    opens its settings. gnosh's lists its options in a menu, each with its
    value and where that comes from. Enter on an option that is true or
    false turns it over, one that takes one of a few words asks which
    (the cursor on the one in force), and any other asks for its value
    (the one set, to begin with; nothing typed takes back what /config
    set). The change runs as /config key=value, quoted where it holds a
    blank, which keeps it for every project as typing it does; a list is
    left to gnosh.json. /config with a key, print mode and the plain
    front end are as they were. /export with nothing after it asks the
    same way, as Claude Code's does: the clipboard (/export --clipboard,
    which goes as /copy goes, through gnosh ssh's relay to the Mac too)
    or a file here named for the day and the session. /memory with
    nothing after it lists the context files, those the model is given
    and then the person's own and the project's GNOSH.md (marked when not
    there yet), and opens the one picked in the person's editor in place,
    as Claude Code's opens its memory files; a change shows in the next
    session. /mcp with nothing after it lists the MCP servers with how
    each stands, and Enter on one offers what fits it (reconnect it or
    disable it for the session, or enable one that is disabled), which
    runs as the /mcp command; with no server it says how to add one, as
    before.
52. **Alt+T turns thinking over, Alt+P switches the model, and /effort
    with nothing after it is a picker,** as Claude Code has them. On the
    AI boxes Qwen answers fast with thinking off and better with it on,
    and a key is the quick way between them. Alt+T is the command
    /effort with the next level: off and on of a model with that switch
    (one that nothing chose thinks, so the first press turns it off), the
    next level of a dial, after the last the first; it is kept for later
    sessions, as /effort keeps it. Alt+P opens the /model picker and
    leaves what is typed in the box. /effort with nothing after it lists
    the model's levels and auto, the one in force marked. In Apple's
    Terminal the Alt keys need Option set to act as Meta.
53. **/permissions adds and takes out rules, and with nothing after it is
    a picker,** as Claude Code's /permissions is. /permissions allow, ask
    or deny and a rule puts it in force at once and keeps it in the
    project's local settings file (.gnosh/settings.local.json, never
    committed, where an approval kept at a prompt goes); /permissions
    remove and a rule takes it out of force and out of that file. gnosh
    writes that file as plain JSON, as Claude Code does its own, so a
    rule in the person's own gnosh.json or the project's, which may hold
    comments a rewrite would lose, is named with its file and left. A
    rule gnosh would not load is not written. With nothing after it,
    /permissions lists the rules in force under three rows a rule is
    typed into (allow, ask, deny); picking a rule asks before it is taken
    out. In a run, /permissions still prints the listing.
    (Since item 507 what is saved lies in the person's state folder, and
    not in the project.)
54. **skillOverrides, and /skills sets it,** as Claude Code has them. The
    settings key maps a skill's name to how far it is seen: on (as its
    file says), name-only (the model is told its name and not its
    description), user-invocable-only (the person's alone, as
    disable-model-invocation) or off (nobody may start it, and the menu
    leaves it out; /skills still lists it, so it can be turned back on).
    A later file wins for each name. Each value only takes away, so a
    folder that is not trusted keeps its own. /skills <name> <how> sets
    it for the rest of the session and keeps it in the project's local
    settings file, which gnosh writes; /skills with nothing after it is a
    picker of the skills, Enter on one asking how far. gnosh's own
    hiddenSkills option stays beside it.
    (Since item 507 it is saved in the person's state folder.)
55. **A settings file changed while the session runs is taken in,** as
    Claude Code takes in a change to its settings files: before each
    request to the model, the settings files (the person's gnosh.json,
    the project's, the local file, a --settings file) are looked at, and
    when one changed the configuration is read again. The hosts and the
    files' permission rules go in force at once; the model is told when
    the hosts changed; the person is told what took effect and that the
    rest (hooks, env, options, the model) waits for a new session. A file
    gnosh would not load leaves the session as it was, and the person is
    told why. Box 1, 16 November: a host added to gnosh.json mid-session
    was no host the session knew, and the model, told so, tried ssh
    spelled so as to slip past the refusal.
56. **Vim's keys, as Claude Code's editorMode "vim",** with what its
    documentation lists (modes, motions, operators, text objects, VISUAL
    mode, "." and undo) and counts, which it does not list and vim users
    type without thinking. editorMode and vimInsertModeRemaps are options
    under "options", as gnosh keeps the Claude Code settings it built
    that are not permission rules, hooks or env; a top-level key is
    pointed there. Neither is taken from a project's file: Claude Code
    leaves a project's remaps out so that a repository cannot remap the
    person's keys, and the same reason holds for the mode. /config
    switches the mode at once. A sent or cleared box starts again in
    INSERT mode, ready for the next prompt. "." types again the text of an
    INSERT session, never a history step, a submit or a paste from the
    ring, which a replay must not do twice.
57. **Output styles, as Claude Code's outputStyle and /output-style.**
    gnosh has Claude Code's four besides the default (Proactive, Concise,
    Explanatory, Learning), each written in gnosh's words from what
    Claude Code's documentation says the style does, and a person's own
    or a trusted project's Markdown files in an output-styles folder
    beside their skills, the closest first. The style is sent right after
    gnosh's core, the one choice of the person's that changes the system
    prompt. A style of one's own without keep-coding-instructions puts a
    plain role in place of the core's first line (the coding agent) and
    keeps the rest, which is how to work in gnosh, not how to code: gnosh
    has no software-engineering section to leave out. /output-style keeps
    the choice in the project's local settings file, as Claude Code
    does, which a folder that is not trusted does not read: the choice
    then holds for the session, and the command says so. A name no style
    has is said at the start, and the default used.
    (Since item 507 the choice is saved in the person's state folder, and
    holds in a folder that is not trusted too.)
58. **A subshell is the commands in it.** A line holding ( ... ) used to
    ask whatever was inside; now each command in it is judged, as Claude
    Code judges every subcommand, and a cd inside moves the subshell
    alone: where the line stands is put back when the subshell ends
    (cmdSpan, lineState.leave). Nothing else a subshell changes can
    reach the commands after it unasked, since setting a variable or the
    shell's settings makes any line of more than one part ask. Brace
    groups (since the next commit) are read straight through, as what
    runs in the shell itself, unless a redirection follows the group,
    which is opened before any cd in it. if, while, until and case
    (since the commit after that) are read straight through as well,
    every branch judged, in a line that changes no directory: where a
    command runs then does not hang on which branch ran, and with a cd,
    pushd, popd or a computed program in the line they still ask. A for
    loop over a list of words written out is read too, its body judged
    once for each value (filledArgs); a list that holds a pattern or
    anything computed still asks, since a pattern's file names may begin
    with a dash and be flags where the body puts them (the oracle's
    attack lines found "for f in *; do cp a.txt "$f"x; done" running
    cp a.txt -Rx on the first try). Functions, for ((...)), a loop over
    a script's words and (( )) still ask.
    Replaying the 2,180 commands
    Qwen ran on the boxes, 36 asks were these forms, the commonest
    "(go test ./... 2>&1 || true)" and "(cd dir && ...)".
59. **WebSearch asks a SearXNG server the person names, or is not there.**
    Claude Code's WebSearch runs on Anthropic's backend; gnosh keeps the
    tool's name and inputs (query, allowed_domains, blocked_domains, mode)
    and asks the server the webSearchUrl option names, with its JSON
    format (/search?q=...&format=json). A self-hosted SearXNG keeps the
    queries on the person's own machines, and needs no key and no
    scraping of a search engine's pages. Without the option the session
    has no WebSearch tool; a rule may still name it. It asks before it
    runs, as Claude Code's does, and lists titles, addresses and a line of
    each result; pages are read with WebFetch.
60. **/restart starts gnosh again in the session, from the program file
    there is now** (Claude Code's /restart, also /update). gnosh is
    installed by rename while sessions run, and a long session kept the
    build it started with. The session closes as /exit closes it, and the
    process becomes gnosh started anew (exec) with its own flags written
    out whole, --resume=<the session> in place of -c, -r, --session-id,
    --fork-session and -n, no prompt words, and the permission mode, the
    model and the thinking level as they stand; a work tree is kept and
    named. It waits while a turn or background work runs, since closing
    would stop them (refused then, until item 410: now it is kept and
    happens by itself). A changed program file (another file, time or size
    than gnosh started from) is said once, as a turn ends. The program
    file is the name gnosh was run by, found on the PATH, so that an
    install behind a link counts.
61. **keybindings.json, as Claude Code's, for the contexts gnosh has.** The
    file is ~/.config/gnosh/keybindings.json, in Claude Code's form. A key
    bound to an action is taken as the key gnosh already knows that action
    by, and goes to the handler that takes that key; null takes a key
    away; command:<name> runs /<name>. The contexts are Global, Chat (Task
    too) and Transcript, with 21 actions, and chords of two keys: the
    first is held up to 3 s for the second, and goes through as itself
    when the pair is no chord of the person's. The other contexts and
    keys that always do what they do (Ctrl+C, Ctrl+D) are said and left
    out. While a question is open no key is changed, so an answer is given
    with the keys the question shows. The file is looked at again at most
    once a second as keys come; /keybindings opens it in the editor, made
    with nothing bound when it is not there.
62. **/background (also /bg) hands the session to a run of its own.**
    Claude Code's detaches a live session to its agent view; gnosh has no
    such server, and two processes may not write one session. So the
    session ends here as /exit ends it, and gnosh starts, in a process
    of its own (setsid) that outlives the terminal, as gnosh -p
    --resume=<the session> with the session's flags as they stand and the
    prompt given after --. The run asks nobody, as every run, and its
    output goes to <session>.background.log beside the session's file;
    gnosh -r opens the session again once it is done. A prompt is
    needed, and it waits while a turn or background work runs, as
    /restart does.
63. **/fork <prompt> starts a copy of the conversation as a run of its
    own, and this session goes on.** The copy is /branch's (a new session
    of the folder, named "<title> (fork)"), started at once as /background
    starts a run: in a process of its own, with this session's flags as
    they stand, on the prompt. Claude Code's fork may make itself a work
    tree; gnosh's works in the same folder, and says so, since a fresh
    tree would hold none of the changes the conversation remembers making.
64. **A session opened again shows where it left off.** Claude Code draws
    a resumed session's conversation; gnosh's interface drew only its
    header, so a session that a /background or /fork run had worked on
    showed nothing of what it did. Now its last prompt and the model's
    last answer to it are drawn (at most 30 lines of the answer; Ctrl+O
    shows everything), under a quiet line saying so: on -r and -c and on
    /resume. Not after a rewind or /branch, nor in the gnosh /restart
    starts, whose conversation is still on the screen: /restart says so
    with GNOSH_RESTARTED=1, which gnosh takes out of its environment as it
    starts.
65. **PreModelSwitch, as Claude Code's.** /model (and its picker, which
    runs /model) runs the PreModelSwitch hooks once the model is found
    and before it is switched to. exit 2, "decision": "block" or
    "permissionDecision": "deny" keeps the model as it was and says why;
    "ask" puts the switch to the person, and is a refusal in a run, where
    nobody can answer; a hook that could not check refuses, as every
    gnosh gate does. The hooks read from_model, to_model, requested_model,
    source ("command") and context_tokens (the conversation's size at the
    last count). Claude Code's price fields (prompt_cache_warm, cache_ttl,
    estimated_cache_write_usd, pricing) are left out: gnosh knows no
    prices and no cache lifetimes for the models it talks to. Claude
    Code matches a model's canonical name; gnosh matches the model as
    provider/model and by its own name, so "qwen3.8-27b" fits
    qwen/qwen3.8-27b. PreModelSwitch and PostModelSwitch hooks get 30
    seconds by default, as in Claude Code.
66. **What goes on with a session is told what it cannot find itself.**
    /restart, /background and /fork start gnosh with the session's flags
    (cli.RelaunchArgs). A session that has written nothing yet has no file
    to resume, so it is started again under its id (--session-id, with
    the name -n gave it). A model picked from the list as the session
    started is kept nowhere, so it is passed on (--model); a model from
    the settings, or saved by /model, is found there again. A session
    that started in bypassPermissions by its name, as after -y, can go
    back to it; /effort auto drops --reasoning-effort. A work tree a
    /fork run was started in is kept when the session ends, and /resume
    refuses a session another gnosh writes before it closes this one.
67. **ConfigChange, as Claude Code's, for the files gnosh watches.**
    Before each request gnosh looks at its settings files; when one has
    changed, the ConfigChange hooks run for it, with source
    (user_settings, project_settings or local_settings) and file_path,
    before anything is taken in. A block (exit 2, "decision": "block", or
    a hook that could not check) keeps all the settings the session had,
    and, unlike Claude Code, which only logs it, the person is told. A
    file named by --settings has no source in Claude Code and runs no
    hook. gnosh has no managed settings and does not watch skill files,
    so policy_settings and skills never fire, and a matcher on them is
    warned about as fitting nothing. gnosh's own writes (saved approvals,
    /permissions) are no change, as in Claude Code.
68. **PostToolBatch, as Claude Code's.** The agent loop has a moment of
    its own for it (Moments.AfterRound): once every tool call of a reply
    has finished and its result is stored, when the model is about to be
    asked again. Not when the round ends the turn by itself (a halt, a
    stop): there is no next request to come before. The hooks read
    tool_calls, each with tool_name, tool_input, tool_use_id and
    tool_response, the text the model reads of the result (Claude Code
    passes the tool_result content as sent, a string or blocks; gnosh's
    is always the text). additionalContext goes to the model after the
    results; a block, "continue": false or a hook that could not check
    ends the turn there, and the reason is kept in the conversation, so
    the model reads it when the session goes on. Sub-agents' batches run
    the hooks too, with agent_id and agent_type.
69. **FileChanged, as Claude Code's, by looking twice a second.** Claude
    Code watches files with the system's file events; gnosh, which uses
    the standard library alone, looks at the watched files every 500 ms
    (a stat each), and only while a FileChanged hook is configured. The
    files are the ones the FileChanged matchers name (split on "|", each
    a file name in the folder the session started in; a group with no
    matcher adds none and runs for every watched file) and the last
    watchPaths a SessionStart, CwdChanged or FileChanged hook gave (an
    empty list clears them; only absolute paths are taken). A file made,
    changed or removed runs the hooks with file_path and event (add,
    change, unlink); the first look at a file only notes how it stands.
    The hooks get the environment file (GNOSH_ENV_FILE, CLAUDE_ENV_FILE)
    as CwdChanged's do, and their systemMessage is shown. Matchers are
    Claude Code's narrow kind: only letters, digits, _ and | make exact
    names, so ".envrc" is a pattern, as there.
70. **A PostToolUse hook may replace what the model reads of a tool's
    output (updatedToolOutput, updatedMCPToolOutput), as in Claude Code;
    one gnosh cannot read hides it.** The replacement is read as the text
    the model reads: a string, an object with "text" (the shape gnosh
    gives hooks), Claude Code's Bash shape (stdout and stderr), an object
    whose "content" is a string, or MCP's content blocks. Claude Code
    ignores a value that does not fit the tool's shape and sends the
    original; gnosh withholds the output instead, and does the same when
    two hooks give different replacements, because such a hook is
    usually there to keep something (a key, say) out of the
    conversation. The call has run all the same, and the replacement is
    what the session keeps.
71. **Prompt suggestions, as Claude Code's, off unless set.** The ruling
    of 13 November had them among what is not adopted; the next-prompt
    kind is adopted now, under Claude Code's key, promptSuggestionEnabled
    (also in /config, at once). After a turn that ended as it should, in a
    session a person attends, out of plan mode and with nothing queued,
    the session's model is asked beside the session, keeping nothing, for
    the prompt the person would most likely send next (at most 64 tokens;
    the first line is kept, at most 200 characters). The empty box shows
    it; Tab or the right arrow takes it, anything else drops it, and a
    prompt sent stops one still being made, so the prompt's own request
    never waits behind it. Off by default, as Claude Code has it off for
    models of other providers (it is on for its own): each is a request to
    the model, which on a local box is the same GPU the next prompt wants.
    Not from a project's file, since a project should not spend the
    person's requests. Claude Code's git-history example in a new
    session's box is not adopted.
72. **Invisible characters are taken out of a prompt on Enter, as in
    Claude Code.** Text copied from a page or a message can carry
    characters a terminal draws as nothing, and with them words or an
    order of words the person never saw. As Enter sends a prompt (and
    the prompt the command line gave), text.CleanInvisible takes out tag
    characters (all but the three subdivision flags emoji have, England,
    Scotland and Wales: any other run of tags behind a black flag is
    hidden text), the controls and marks of the drawing order, zero-width
    spaces, the soft hyphen, the old format controls, the combining
    grapheme joiner, the Hangul fillers, the interlinear and musical
    format controls, joiners except between two characters beyond ASCII
    (Persian, the scripts of India, emoji), and variation selectors
    except one after a symbol, a mark of punctuation or a Han character,
    a keycap's, or a Han variant's. The whole prompt is cleaned at once,
    so a character beside a paste is judged with its neighbours. Claude
    Code sometimes sends the cleaned prompt and sometimes puts it back;
    its docs do not say when, so gnosh's rule is: it is put back, with
    nothing sent, when what was taken out could hide text or change its
    order (tag characters, the order controls, three or more in a row,
    the way hidden bytes are spelled), when what is left begins as a
    command or a shell line, or is the word that leaves, and what was
    typed did not, and always for a shell line, whose command what was
    taken out changes; otherwise it is sent and the person told. Bytes
    that are not UTF-8 are read as the replacement character first, so
    taking a character out never joins two pieces into a new one. Print
    mode sends its prompt as given.
73. **A model on a llama.cpp server thinks at most 4,096 tokens before a
    reply, unless told otherwise.** On Jae's AI box, with thinking on,
    Qwen thought for 14,270 tokens (31 minutes) before one reply, and
    seven turns before it were stopped by hand with no reply at all; the
    server had no budget, and gnosh left the budget to its start-up flag.
    llama.cpp's server takes one in each request (reasoning_budget_tokens,
    from build b9982; the box runs b11714) and puts a message at the end
    of the thinking when it runs out (reasoning_budget_message): gnosh
    sends the budget whenever the model may think, with its own note
    (thinking-budget.md). The budget is MAX_THINKING_TOKENS, Claude Code's
    variable, when it is set above 0; then the model's own thinkingBudget
    in gnosh.json (0 for no cap, not from a project's file unless the
    folder is trusted, like the model's other fields); then 4,096 for a
    llama.cpp server, some minutes at the speed of a model on the
    person's own machine and more than an ordinary step takes; and none
    elsewhere. MAX_THINKING_TOKENS=0 turns thinking off, as in Claude
    Code. A server too old for the fields ignores them.
74. **The theme option, as Claude Code's /theme, with gnosh's colours.**
    Claude Code offers auto, light and dark, daltonized and ANSI themes
    and custom ones. gnosh has its own palette (Jae's colours,
    DECISIONS of 14 and 16 November in the UI notes) and offers four
    ways to take it: auto (for the background the terminal says it has,
    as before), dark and light (whatever it says: over ssh or in tmux a
    terminal often says nothing), and ansi (the terminal's own sixteen
    colours, which its owner chose). Bare /theme opens the option's
    picker; /theme <name> and /config theme=<name> set it for every
    project and at once. No daltonized or custom themes: gnosh never
    tells a thing by colour alone.
75. **A reply printed to a terminal may colour itself and do nothing
    else, as Claude Code 2.1.325 has it for claude -p.** In print mode
    to a terminal, the reply and gnosh's lines on standard error keep
    their styles (SGR), tabs and line breaks; every other escape
    sequence and control character, the C1 controls included, is left
    out (text.Safe; text.SafeStream across the pieces of a reply). A
    pipe or a file gets the reply as it is: it is data there, and the
    reader decides what to do with it.

76. **git in a session's own work tree leaves alone what the work tree
    shares with its checkout, as Claude Code 2.1.326 has it for its
    sub-agents.** A work tree shares its branches, tags and other refs,
    its git settings and hooks, and its list of work trees with the
    checkout it was made from. git keeps a branch another work tree has
    out from checkout and branch -f, and from little else; a setting such
    as core.fsmonitor, core.hooksPath or an alias runs a command in the
    checkout. A first version refused a list of known-bad forms, and an
    independent review (17 November) moved the checkout's branch on real
    git with about twenty lines it let through: subcommands not on the
    list, -c settings, --global, the person's own aliases, git's
    --exec-like options, the environment. So it is an allowlist now
    (permission.Engine.SharedGitChange). In a work tree, whatever the
    permission mode, git may: read (the read-only table, or a reading
    subcommand with no flag that writes a file or starts a program); and
    run add, commit, reset, restore, rm, mv, checkout, switch, merge,
    rebase, cherry-pick, revert, stash push and apply, fetch, pull, a push
    to a remote, branch and tag to make one, clean and apply, each with
    the flags gnosh knows it by, spelled out whole. Anything else is
    refused: other subcommands and aliases, -c settings other than a
    short list (user.*, color.*, ...), git's options before the
    subcommand other than -C and a few, GIT_ variables other than a short
    list, HOME, XDG_CONFIG_HOME and PATH where git runs, an editor or
    pager that is not true, : or cat, a word only known when the line
    runs where git would take it for an option (put -- before it), a
    refspec that writes outside refs/remotes/, a push into a folder on
    this machine, rebase given a second branch, a merge strategy git does
    not have, stash pop, drop and clear, and on a Mac a new branch with
    capital letters (on a disk that does not tell case apart, MAIN is
    main). A file a command writes by a computed name is refused in a
    work tree as one gnosh cannot tell.
    A second review (17 November) found the next layer: the text says
    where git runs, not which repository it opens, and a .git file can
    name the checkout's. So git in a work tree runs only against the
    work tree's own repository, which gnosh tells from the disk at the
    moment of the call (app treegit.go: the first .git above each folder
    git runs in, a .git file followed to the folder it names); git -C to
    another repository, --git-dir and --work-tree are refused; and no
    command, Write or Edit may change a .git file or folder in a work
    tree. Also: variables set every way bash has (a VAR=value word of
    env, sudo or time, read, printf -v, a nameref, a for loop's
    variable, ${VAR:=x}); push only to a remote the repository has, by
    its name, or to an address, and -u only for HEAD; fetch without
    --filter and --depth, which write files the checkout shares; on a
    Mac, no capital letters in a branch or tag switched to or made;
    grep's -O inside a cluster and starts of long flags (--open); and
    patterns with a quoted part. Reading commands take a quoted word
    computed when the line runs ("$(git merge-base HEAD main)"). What
    the text and the disk cannot show stays out of reach: a git copied
    under another name, a script or a program that runs git, a remote of
    the person's whose address is the checkout, and the one-line forms
    that make a .git and use it at once. Real isolation would take a
    sandbox of the operating system. Claude Code holds only sub-agents
    to this; gnosh holds a --worktree session to it too, as it holds one
    to its tree's files.
77. **/cd moves a session to another folder by starting gnosh again
    there.** Claude Code's /cd keeps the conversation and applies the
    new folder's project settings, permission rules, hooks, MCP
    servers, skills, agents and instruction files as it moves. gnosh
    already does all of that one way, as it starts in a folder, so /cd
    starts gnosh again there, as /restart does (--cwd names the folder,
    --resume the session, and /add-dir's folders go along as --add-dir).
    Before anything moves: the Cd rules are checked (Claude Code's: a
    bare deny switches /cd off, a deny keeps it out of the folders it
    covers, as typed, by way of each link and as resolved, and any allow
    rule makes a list of the only folders it may go to; patterns are
    matched against the whole path, * one segment, ** any number; there
    are no ask rules); a folder not trusted is asked about in the
    session, and a no leaves the session where it is; and the folder's
    configuration is read, so that the new start does not stop on a
    mistake in it. Then the session's file goes with the new folder's
    sessions (a meta entry "moved" records the folder, which the list
    of a folder's sessions goes by), its own folder (its commands'
    output files, its sub-agents) goes along, and the gnosh started
    there tells the model where it now works and runs the CwdChanged
    hooks. mem is a project's, so it is the new folder's from then on:
    what it held for the session stays with the folder it left. /cd
    waits while a turn or background work runs, is not for a run, and
    does not leave a session's own work tree.

78. **/hooks is a browser that changes nothing, as Claude Code's is.**
    Bare /hooks lists the moments that hooks run at, with each moment's
    hook (or how many it has) and a note on any hooks that are configured
    but not in force. Enter on a moment lists its hooks, each with the
    file it is written in. Enter on a hook shows all of it: what it runs,
    what it matches, its if filter, its timeout, how it runs, and its file.
    Back goes up a level and Esc closes the browser. A hook is changed in
    its settings file: gnosh writes JSON settings for /permissions and
    /skills, but a hook names a program to run, so the browser does not
    add one. With no hook in force, and in a run, /hooks still says in
    text what it said before.

79. **A new work tree gets copies of what .worktreeinclude names, as
    Claude Code's does.** A checkout has none of what git ignores, such
    as a .env or a local settings file. A repository's .worktreeinclude
    (in .gitignore's syntax, at its top) names the files of the person's
    folder that a new work tree gets a copy of, a --worktree session's or
    a sub-agent's: those it names that git ignores, each in its place,
    found by git itself (ls-files with the file as its exclude list, then
    check-ignore). A file the tree has already is left alone, a link is
    copied as a link, and no copy goes where a link in the tree's own
    checkout would carry it out of the tree. A copy left as it was is no
    work of the tree's: one whose only difference from the person's
    folder is such copies is removed at its end like any other left as
    made. The session's first line names the copies; a sub-agent's are in
    the log; what could not be copied is said.

80. **EnterWorktree and ExitWorktree move a running session into a work
    tree of its own and back, as Claude Code's tools do, by starting
    gnosh again.** Asked to work in a worktree, the model calls
    EnterWorktree, with a name or without one (a name is then made up).
    gnosh makes the tree as --worktree does, from the commit checked out
    on the branch worktree-<name>, or opens one of that name again. The
    session's file goes with the tree's sessions, and gnosh starts again
    with --worktree <name> and --resume, as /cd moves a session (77): the
    tree's settings, instructions and the gate that keeps edits in it
    are then in force by the one way gnosh has of taking them in. The
    call ends the turn; the gnosh that starts is told what moved
    (GNOSH_TREE_MOVE) and goes on with the task in a turn of its own.
    ExitWorktree goes back to the folder the session started in, with
    keep (the tree and its branch stay) or remove (both go). A tree that
    holds work is removed only with discard_changes, which the model is
    told to ask the person about. A tree EnterWorktree made and nobody
    named goes at the session's end when it was left as made, as an
    unnamed --worktree tree does. The tools are an interactive
    session's, in a trusted repository, in a gnosh that can start itself
    again; neither asks first, as Claude Code's do not for a new tree.
    They refuse while work runs in the background or the person's
    prompts wait, which the restart would lose. Unlike Claude Code's, a
    tree is named, never given as a path: a work tree made with git
    worktree add is worked in by starting gnosh there. ExitWorktree that
    removes a tree with discard_changes (its work is lost) asks the
    person first, whatever the mode, as Claude Code's does since
    2.1.327; without it, a tree that holds work is not removed.

81. **Scheduled prompts, as Claude Code's: CronCreate, CronList,
    CronDelete, and /loop with an interval.** A session can schedule a
    prompt to be sent later, on a five-field cron schedule in local time
    (internal/cron, standard library only: lists, ranges, steps, 0 or 7
    for Sunday, either day field matching when both are limited), once
    or recurring. /loop 5m <prompt> (or <prompt> every 2 hours) schedules
    its prompt with the interval rounded to a step cron can take, and
    sends it at once. A prompt that comes due goes in between turns,
    when the session is idle with nothing of the person's waiting, once
    however many of its times passed meanwhile; a line says which task
    runs. A recurring task goes after 7 days, after one last run; a
    one-shot task goes when it has run; a session holds 50. Bare /loop
    keeps its meaning (keep the session working on its task). The tools
    are an attended session's, quiet in the permission engine, and
    CLAUDE_CODE_DISABLE_CRON=1 takes them and the interval /loop away.
    /loop <prompt> with no interval runs it now and again when the model
    says: at the end of each run it calls ScheduleWakeup with a delay
    from one minute to an hour, or with stop when the task is done; a run
    that schedules nothing gets one more, 20 minutes on, and the loop
    ends when that one schedules nothing either; /noloop ends it. The
    tasks are kept in the session's file (a meta entry), and --resume or
    --continue brings back the recurring ones younger than 7 days, from
    their next time on, and the one-shot ones whose time has not come; a
    self-paced loop is not brought back. Not taken: the jitter Claude
    Code adds to spread its fleet's requests, which a local model server
    does not need.

82. **Channels, as Claude Code's: MCP servers that push events into a
    running session.** spec/cc/cli.md had listed --channels as
    Anthropic-only, since Claude Code ties it to its plugin marketplace,
    its approved list and its own sign-in. The protocol underneath is
    plain MCP (its channels-reference page): a stdio server declares the
    experimental capability claude/channel and sends
    notifications/claude/channel with content and string meta. gnosh
    takes it for servers of the session's own MCP configuration, named
    --channels server:<name> (--dangerously-load-development-channels is
    the same flag: there is no list of approved channels to step past,
    and no plugins). Each event is put in front of the model as a
    <channel source="name" key="value"> block (meta keys that are not
    identifiers dropped, as Claude Code drops them, and so are source
    and role), waking an idle session, and the person sees "← name:
    content". Each block comes after a line of gnosh's own saying it is
    an outside source's words, never the user's, so that the word
    survives a summary; the content has &, < and > written as entities,
    so nothing in it closes the block or reads as gnosh's tag, and is
    cut at 16 KiB. A channel pushes 30 events a minute at most: the rest
    of the minute's are dropped, and the person is told once. A server
    that does not declare itself a channel is not heard, nor is one
    reached at a URL (a channel runs on this machine), and a channel's
    instructions are put in front of the model as it connects. The use:
    a CI webhook or a chat bridge reaching the session on an always-on
    box. Relaying permission questions to a channel is item 85.

83. **PushNotification, as Claude Code's: the model calls the person
    back.** The tool sends one line (under 200 characters, blanks folded)
    the ways gnosh already tells a person who is away that the session
    waits: a desktop note through the terminal by preferredNotifChannel
    (OSC 9 or 99, or the bell), and the Notification hooks, with the
    notification type push_notification (gnosh's own; Claude Code's
    reaches a phone through Remote Control, and a hook that forwards
    this type to a phone service is gnosh's way). When a key was pressed
    in the last half minute the person is at the terminal and nothing is
    sent, as in Claude Code, and the model is told so; the plain
    interface sends none. One is sent a minute at most, and the text
    loses its control characters (a terminal acts on an escape or a
    bell) and the marks that turn text around. Offered in attended
    sessions, quiet in the permission engine.

84. **Focus view, as Claude Code's /focus, in the scrollback.** Claude
    Code's focus view (fullscreen rendering only) shows the last prompt,
    a one-line summary of the tool calls with edit diffstats, and the
    final response; /focus turns it over and the choice persists, and
    the viewMode setting (default, verbose, focus) starts a session in
    one view, winning over verbose. gnosh has the same command and
    option (viewMode is kept in the state file, not from a project's
    file). gnosh writes into the terminal's scrollback, where nothing
    written can be taken back, so its focus view folds what can be
    held: each run of tool calls becomes one line when something else is
    written ("Read 3 files, searched for 1 pattern, edited 2 files +40
    -12, ran 4 commands · 1 failed · Ctrl+O shows them"), and the
    model's thinking time goes into that line. The model's words between
    calls stay where they were written. A call in flight shows in the
    live region under a "so far" line, questions show as always, and a
    deliverable stands on its own. Ctrl+O's transcript view shows every
    call whole either way.

85. **Permission questions relayed to a channel, as Claude Code's.** A
    channel named in --channels whose server declares
    claude/channel/permission besides claude/channel is sent each
    question about a tool call as it opens
    (notifications/claude/channel/permission_request: a request id of
    five lowercase letters without l, the tool's name, what the call
    does, and its input as display text), and its verdict
    (notifications/claude/channel/permission, allow or deny, with the id)
    answers the question that stays open at the terminal; the first
    answer counts. Deny is the terminal's bare no: the call does not run
    and the turn stops. The text sent is made fit as Claude Code makes
    it: characters that turn text around or cannot be seen left out,
    quote and bracket lookalikes written plainly, blanks folded, values
    over 3,500 characters kept by their start and end around a count of
    what was left out, and the tokens services hand out as credentials
    sent as [REDACTED] (never a span with a path's, a URL's or a shell's
    characters). Where gnosh differs: a request id is never issued twice
    in a session (Claude Code drops verdicts for an id that came up
    twice), and plan approvals stay at the terminal, as trust questions
    do in both. The person is told as the channel connects that whoever
    answers through it can allow or refuse calls, and each answer from it
    is said on the screen.

86. **@ mentions search the whole project, as Claude Code's.** gnosh
    completed a mention a folder at a time, by the start of a name;
    Claude Code's @ finds a file anywhere in the project by what was
    typed. Now, after the names in the session's folder that begin with
    what follows the @, the project's files and folders whose paths hold
    it are offered, best first: a name that begins with it, one that
    holds it, a path that holds it, and a path that holds its letters in
    order, the fewer pieces the better. The project is listed in the
    background, by git in a repository (tracked files and the untracked
    ones it does not ignore) and by a walk by the ignore rules elsewhere,
    at most 50,000 paths in 3 seconds; a list is used for half a minute
    and listed again after each turn. Hidden paths are left out, as the
    folder-at-a-time completion leaves them out until a dot is typed.
    Tab takes a match; Enter takes it only when it extends what was
    typed or was chosen with the arrows, so a prompt is never sent with
    a word replaced unasked.

87. **git asks while the shell is in another repository.** Claude Code
    2.1.325 made read-only git commands ask in a repository that is not
    the project's or one you trust, since a repository's own settings
    (core.fsmonitor, filters, diff drivers) can make even git status run
    a program. gnosh already asked about git after a cd in the same line
    and about git -C and --git-dir, and about every git command in an
    untrusted folder whose settings name such programs. What was left:
    the shell's folder persists between commands, so a cd in one
    command and a bare git status in the next ran in the other
    repository. Now the engine is told each folder's git directory
    (Options.RepoOf: the nearest .git going up, a folder or the git
    directory a .git file names), and while the shell's folder is in a
    repository whose git directory is not, and does not lie inside, a
    working directory's own (a work tree or submodule of the project lies
    inside its .git), every git command asks, whatever rule allows it.
    With permissions skipped nothing asks, as for the untrusted case.

88. **Signing in to MCP servers by OAuth, as Claude Code's.** A server
    reached at a URL that answers its handshake with 401 or 403 stands
    as wanting a sign-in, and the person is told (a run says to sign in
    from a session first, as Claude Code's -p does). /mcp login <name>
    finds the authorization server (oauth.authServerMetadataUrl; else
    the protected resource metadata, RFC 9728, from the 401's
    WWW-Authenticate or /.well-known; else the server's origin, by RFC
    8414 or OpenID Connect), registers gnosh as a public client when no
    oauth.clientId is configured (RFC 7591), and gives the address to
    sign in at, with PKCE (S256), a state and the resource (RFC 8707);
    the redirect address is http://localhost:PORT/callback (any free
    port, or oauth.callbackPort), on 127.0.0.1 and ::1. When the browser
    comes back to this machine the sign-in ends by itself; over ssh the
    person pastes the address it tried to go to after /mcp login <name>.
    The issuer the answer names (iss) must be the one discovered, and
    credentials go only to https endpoints or to this machine. The token
    is kept by the server's URL in mcp-logins.json in gnosh's state
    folder, readable by its owner alone, sent with every request unless
    the entry configures an Authorization header (which is then the
    credential in force, and its refusal a plain failure), refreshed once
    when refused, and forgotten when it cannot be; offline_access is
    asked for when the server offers it. /mcp logout <name> forgets the
    sign-in without revoking it at the server; the /mcp picker offers
    both. A browser is opened only at a desktop, not over ssh, and only
    for a web address. Everything a sign-in sends goes over https or to
    this machine: a server, its metadata (every redirect of it), its
    authorization server and endpoints; a token is never sent to a
    server over plain http elsewhere; token and registration requests
    follow no redirect. The redirect address takes only the answer that
    carries the sign-in's state, and the sign-in does not start when
    another program holds its port on ::1. A refused token (401) is
    refreshed under a lock other gnosh processes take too, after the
    file is read again; only invalid_grant forgets the tokens, and a 403
    renews nothing. From a shell, gnosh mcp login <name> does the
    same (it waits for the browser, or for the address pasted on a line;
    --no-browser opens none), gnosh mcp logout <name> forgets, and gnosh
    mcp list and get use the sign-ins and name a server that wants one.
    Not built: the client ID metadata document (CIMD), and a client
    secret given when the server is added (a confidential client
    registered by hand).

89. **Prompt hooks, as Claude Code's.** A hook of "type": "prompt" is a
    rule about what to block or allow, or a condition that must hold,
    which the model judges: $ARGUMENTS in it stands for the event's input
    as JSON (without it, the input follows the prompt), and the model
    answers {"ok": true} or {"ok": false, "reason": "..."}, with
    "impossible": true when a condition can never be met. The answer is
    turned into what a command hook would have printed on the event, and
    read as that is: on Stop and SubagentStop the reason becomes the next
    instruction (unless impossible); on PreToolUse the call is refused
    and the turn ends (with continueOnBlock the reason goes to the model
    as the call's error); on PostToolUse the turn ends (or the reason goes
    to the model); on PostToolBatch, UserPromptSubmit and
    UserPromptExpansion it blocks; on PostToolUseFailure the reason goes
    beside the error; on PermissionRequest it decides nothing. Prompt
    hooks run on those nine events only, as in Claude Code. The question
    goes to the model the session asks its own side questions, at
    temperature zero, with gnosh's instructions for a judge; a hook's
    "model" is read and not honored (gnosh does not pick a model per
    hook). The timeout is 30 seconds unless the hook sets one. A model
    that does not answer in time, or not with that JSON, is a hook that
    could not run, which blocks where a hook can block, as a failed
    command does. Agent hooks ("type": "agent") came later (92).

90. **MCP elicitation, as Claude Code's.** An MCP server may ask the
    person for a few values in the middle of a call (elicitation/create:
    a message and a flat schema of string, number, integer, boolean and
    enum fields). gnosh declares the capability only in a session someone
    attends; in a run it is not declared, and a request is refused. The
    request is put as a form like the model's own questions: the server's
    message on top, under the server's name, then one question for each
    field (a boolean is Yes or No, an enum offers its values by their
    enumNames, anything else is typed in); a request with no fields asks
    whether to go on. The answers are held to each field's type, bounds,
    length and format (email, uri, date, date-time); one that does not fit
    is said and asked again, twice at most, and then the request is
    declined. Esc on the form answers cancel and the turn goes on, since
    the server decides what follows (Esc on the model's own questions
    stops the turn). Stopping the turn while the form is up takes it back
    and answers cancel; a server that takes its request back
    (notifications/cancelled), or a connection that ends, withdraws it and
    is sent nothing. A server's form goes to the person only, never to a
    channel. Not built: later MCP versions' URL mode, field defaults
    filled in, and the Elicitation and ElicitationResult hooks.

91. **The Elicitation and ElicitationResult hooks, as Claude Code's.** An
    Elicitation hook runs before an MCP server's form is shown (its
    matcher is held against the server's name; it is told the server,
    the message, "mode": "form" and the requested_schema) and may answer
    in the person's place with hookSpecificOutput "action": "accept" and
    the values in "content", or "decline" or "cancel"; one that says
    nothing leaves the form to the person. An ElicitationResult hook runs
    on the person's answer (told the action and the content) and may put
    another answer in its place; it does not run after an Elicitation
    hook answered. Exit 2, a top-level "decision": "block" and a hook that
    could not evaluate decline, and a decline wins over the other hooks'
    answers, as in Claude Code; beyond it, a cancel wins over an accept,
    two accepts with different values decline, and an answer counts only
    from a hook that exits 0. Values a hook gives are held to the fields
    as the person's are, and values that do not fit decline. A run
    declares elicitation when an Elicitation hook is set, so that the
    hook can answer there; what the hooks leave to the person is declined
    in a run. Where an ElicitationResult hook cancels, the person's
    values are not sent (Claude Code sends them with the cancel; MCP
    sends content only with accept). Command, http and mcp_tool hooks
    run on these events; prompt hooks do not, as in Claude Code.

92. **Agent hooks, as Claude Code's.** A hook of "type": "agent" gives its
    prompt ($ARGUMENTS as in a prompt hook) to a sub-agent of its own with
    Read, Glob, Grep and Bash, which the session's permission rules apply
    to, for at most 50 replies and 60 seconds unless the hook sets a
    timeout; its last message is read for {"ok": ..., "reason": ...} as a
    prompt hook's answer is. "ok": false is handled as a prompt hook's
    with continueOnBlock, Claude Code's rule: on PreToolUse the call is
    refused and the reason goes to the model, on PostToolUse the reason
    goes to the model, on Stop and SubagentStop it is the next
    instruction; "impossible" is not read. Agent hooks run on the prompt
    hooks' events except PermissionRequest, and take no continueOnBlock.
    Inside the hook's sub-agent no agent hook runs, and no SubagentStart
    or SubagentStop hook, so that a hook cannot set itself off; the other
    hooks (a PreToolUse guard) still apply to its calls. The sub-agent
    reads the instruction files, where how to run the tests often is; a
    hook's "model" is read and not honored, as for prompt hooks. A
    sub-agent that writes its 50 replies without an answer is a hook that
    could not run.

93. **An agent's MCP servers (mcpServers), as Claude Code's.** An agent
    definition may name MCP servers: an entry that is a name uses the
    session's server of that name (a name the session lacks is said, and
    the agent goes without it); an entry that is an object, a server's
    name with its settings in the shape of .mcp.json, is the agent's own.
    A sub-agent's own servers are connected when it starts and closed when
    it ends, and only it is offered their tools; the session that runs as
    an agent (--agent) has its servers from the start, with the files',
    shown in /mcp with the scope agent (an agent's own server of the same
    name as a file's wins). A project's definitions are read only in a
    folder the person trusts, and so are their servers. The definition's
    tools and disallowedTools take MCP tools by name or by server:
    mcp__github__* in tools gives every tool of github, and mcp__github,
    mcp__github__* or mcp__* in disallowedTools take them away. A server
    of the agent's own is written as its name with its settings indented
    under it; "- name: value" on one line is refused rather than read as
    a name. Not built: the memory field, which would be a second memory
    beside mem (Jae's design call).

94. **Claude Code 2.1.327's small changes, where gnosh has the thing.**
    gnosh mcp add-json <name> - reads the entry from standard input, so
    that a key in it stays off the command line (a lone - is an argument
    only of a command that reads standard input; elsewhere it is still
    refused). On a permission or trust question the cursor keys stop at
    the first and the last answer instead of going round from no to yes,
    and a number past the last answer moves the cursor to no without
    answering. A prompt's first 100 @ words are looked up, and no more.
    WebFetch refuses a URL of more than 2,000 characters before anybody
    is asked about it. Grep gives lines and counts in the order of their
    files' paths, which does not change while they are paged through with
    offset (files with a match still come newest first). /status lists
    the agent and skill files it found and does not use, and why. Already
    so in gnosh: /export never writes over a file, Up and Down keep the
    cursor's column, and Tab in a shell line completes only paths.

95. **What a review of 90 to 94 changed.** A server's form is tied to the
    calls of that server's tools that run when it asks, not to the
    session's turn: it is taken back (and cancelled) once they have all
    ended, so a background sub-agent's form outlives the main turn's end.
    No to a confirmation declines at once; a number that is NaN or
    infinite is no number; an answer JSON cannot hold is an error to the
    server, never an empty reply. In the plain session a question with no
    options takes the line as typed (a number too, and nothing for an
    optional field), and /cancel cancels a server's form. A hook's run
    stopped with the request is a quiet cancel. An ElicitationResult
    hook's accept with no values keeps the person's; two hooks that accept
    with different values decline whatever a third says. An agent hook
    whose sub-agent did not finish (its turn failed, was stopped or ended)
    could not run, and every hook's verdict is the last top-level JSON
    object with "ok" in the reply, not the first. With
    --strict-mcp-config or in safe mode the servers an agent's file writes
    are left out (those of --agents stay, as the person's word); a
    sub-agent's own server named like a session server is not started; an
    agent's own server never takes part in channels, and one that wants a
    sign-in is refused with how to give it one; the session run as an
    agent is offered only the MCP tools its definition lists.

96. **Shell mode's Tab and history, and respondToBashCommands, as Claude
    Code's.** A command run behind `!` is kept in the session's file as a
    meta entry ("shell"), so the prompt history holds it, with its `!`, in
    the folder's later sessions too (the hidden prompt that hands its
    output to the model never was history). Tab on a shell line offers,
    first, at most five commands run before that begin with the line typed
    so far, the newest first, when the cursor is at the line's end; then
    for the word at the cursor, where a command goes (the first word, a
    word after &&, ||, ;, |, & or "(", or after sudo, time, env, xargs,
    then, do and their like), the shell's own commands and the programs on
    the PATH, and anywhere else the files. An option, a quoted, computed
    or pattern word gets nothing, and the @ mention is not offered in a
    shell line. The list opens on Tab only, never while the line is typed,
    because Enter on an open list takes the candidate and a shell line
    must run as typed. The respondToBashCommands option (default true; in
    /config, live) with false puts the command and its output in front of
    the model with the next prompt, as a stopped command already was,
    instead of starting a turn. This replaces the last words of 94 (Tab
    in a shell line completed only paths).

97. **Servers written at the top of a file of servers.** An entry beside
    "mcpServers" instead of inside it that is a server itself (an object
    with a "command" or a "url") was never read, without a word. Now
    reading the file names such entries ("it holds the server "github"
    at its top level, outside "mcpServers", where no server is read: move
    it inside"), and gnosh mcp add into that file stops and leaves it as
    it is, as Claude Code 2.1.327's mcp add --scope project stops instead
    of writing over such a file. Other keys at the top are kept, as
    before.

98. **A command named partway through a prompt.** As Claude Code's does,
    a word that begins with a slash after a space, in a prompt (not on a
    line that is itself a command, whose words are the command's), is
    completed from the commands and skills whose names begin with what
    follows the slash, then from the commands' other names; a bare slash
    lists them all. When no name begins that way, or the word goes on
    past a second slash, it is completed as a path, as before, so /tmp
    and /srv/x stay paths. The command does not run from there: the model
    reads its name. The slash already opened the list as it is typed;
    Enter takes a candidate that completes the word, as it does for @ and
    paths.

99. **/simplify, and /review's --fix and levels, as Claude Code's.**
    /simplify [what to look at] sends the model the same range /review
    covers with gnosh's own task: make the changes simpler, the code
    doing what it did, looking for reuse of what the repository has,
    simpler code, less work and the right place for each change, then
    run the tests; bugs are /review's. Claude Code's /simplify runs four
    review agents at once; gnosh asks the one model once, since its boxes
    hold one model on one GPU. /review takes Claude Code's /code-review
    name as another, its --fix (the bugs the model is sure of are fixed,
    then the tests run; the rest are left and named) and its first word
    low, medium, high, xhigh or max (low: at most three findings it is
    most sure of; high and up: every changed function and its callers,
    the less sure findings too, marked). PR numbers, --comment and ultra
    are not taken: they need a forge or Anthropic's cloud. The notice
    names what the model is doing. (Since item 509 /simplify is one of
    gnosh's own skills.)

100. **What a review of 96 to 99 changed.** A shell line never opens the
    list by itself (the editor's "/" and "@" triggers opened it there),
    and Enter on an open list runs the line as typed unless a candidate
    was chosen with the arrows: a command run before begins with what was
    typed, so Enter took it, and a second Enter would have run an older
    line. A slash opens the list by itself only where it begins the box
    and makes the line a command; in the middle of a prompt Tab opens it,
    so a route such as /me or /st is sent as typed (this replaces the end
    of 98). The PATH's programs are listed in the background, once and
    again after five minutes, never on a key: a folder on the PATH that is
    slow or never answers held up the interface, a fifo there held its
    open for ever (an entry that is not a directory is passed over now),
    and a folder past 4,000 names lost programs (now 50,000). A command's
    output that the model does not answer now (stopped, or
    respondToBashCommands false) is written to the session's file at
    once (the agent's Record: between turns, before the next prompt), not
    told with the next request after the prompt, where it came after the
    prompt and was lost if the session ended first. /mcp with words after
    it in a session with no server of its own says so instead of failing
    over an empty list, and a sub-agent's own server that wants a sign-in
    is not offered /mcp login. A prompt's leading blanks stay in the
    history, so " !x" and " /x" come back as prompts.

101. **Skills stacked in one line, as Claude Code's prompt has them.**
    "/write-tests /fix-issue 123" typed in a session loads both skills,
    in that order, in one prompt to the model, each with "123" as its
    arguments. Up to five more after the first (six in all); the first
    word that is not a skill the person may run in this conversation (a
    command, a word, a skill switched off, one for the model alone, or
    one that runs in a sub-agent of its own) ends the stack, and it and
    what follows are the arguments. A run (gnosh -p), as Claude Code's
    -p, loads the first skill alone. Each skill's permission rules,
    effort and hooks come in as when it is typed alone, and the
    UserPromptExpansion hooks are asked about each.

102. **askUserQuestionTimeout, as Claude Code's.** The option (60s, 5m
    or 10m; the person's own files and /config only, live) gives the
    model's questions (AskUserQuestion) a time without a key after which
    the full interface closes them by itself: what was picked by then
    goes as the answer, with the Choice "away", and the model reads that
    nobody answered in time, that the person may be away, what had been
    picked, and to go on with its own judgment and ask again later. Any
    key restarts the time; the last twenty seconds count down on the
    line above the question. Permission questions, plan approval and a
    server's form (an MCP elicitation) never close so. Claude Code also
    stops the time while the terminal says its window has focus; gnosh
    does not read focus (tmux drops it unless told), and counts from the
    last key alone. The plain session asks line by line and has no
    timer.

103. **A command of several lines, as the permission question shows it.**
    The prompt mark ($) stands on the command's first line only, and the
    lines after it are set under the command: a here-document's body and
    a continued line are part of one command, and a mark on each made
    them read as commands of their own. Tabs stay tabs, which the
    interface sets out as spaces (they were escaped as \x09, which made
    Go code in a here-document hard to read); every other control
    character is still escaped. Found in a box check, where Qwen asked to
    run a Go program it wrote in a here-document.

104. **What a review of 99 to 103 changed.** A reopened session counts as
    having sent a prompt only when its file holds a reply, a prompt, a
    turn's end or a summary: a command's output written between turns
    (Record) is not one, and the first prompt still carries the
    instruction files and what else a first prompt carries. A note Record
    keeps while a turn runs and no request of that turn takes is written
    as the turn ends, and when the session ends. Any key, paste or mouse
    event, the transcript view's keys and the return from Ctrl+Z count as
    the person being there, for a question's time without them. The
    skills of a typed line are first all made and their commands all
    checked against the rules, each under its own allowed-tools alone,
    and none run; a skill that cannot be run stops the line with nothing
    of any run or left in force; then the commands run, each skill's
    under its own grant, and only then do the line's grants, thinking
    levels, hooks and records come in. The permission question puts the
    prompt mark on every line where the shell starts a command (quotes,
    here-strings and shifts inside $(( )) are followed, so a << there
    opens no document), and sets under it only a here-document's text, a
    line that goes on, and what stands inside quotes across lines (this
    corrects 103, which set every line after the first under it).

105. **gnosh --bg, gnosh logs <session> and gnosh stop, as Claude Code's
    claude --bg, logs and stop.** --bg (also --background) starts a new
    session in the background on the prompt and returns at once: the same
    kind of run /background and /fork start (gnosh -p in a process of its
    own, the command line written out by RelaunchArgs with a new session's
    id, --bg left out), its output in <session>.background.log beside the
    session's file, and now its process id in <session>.background.pid
    (/background and /fork keep it too). It is refused with -p, -c, -r,
    --no-session-persistence, or without a prompt. gnosh logs takes a
    session's id or the start of one and prints that run's log; --follow
    follows it until the run lets go of its session. gnosh stop (also
    kill) asks the run to stop (SIGTERM, which ends it as Esc ends a
    turn), and ends it after ten seconds if it still holds the session;
    it acts only on a process whose command line names the session, so a
    process id used again by another program is never reached. Claude
    Code's agent view, attach, respawn and daemon are not built: gnosh's
    runs ask nobody anything, and gnosh -r opens one once it is done.

106. **A background run is named by the first 13 characters of its id.**
    gnosh's session ids begin with the time, so two runs started within
    a minute share the first eight characters, and gnosh stop with them
    found two runs (found on box 1, where a check started two runs 30
    seconds apart). gnosh --bg's hints give the start of the id up to
    the end of its second group, the time to the millisecond, and lay
    the three hints out in one column; gnosh logs and gnosh stop take
    any start of an id that one run alone has, and name every match when
    more have it.

107. **/tasks stop reaches the folder's background runs.** /tasks names
    each session in the background by the first 13 characters of its id
    (106) and, while it runs, says /tasks stop <name> stops it; /tasks
    stop takes a sub-agent's id, a background command's, or the start of
    a run's id, which it stops as gnosh stop does (one stopRun for both).

108. **gnosh agents lists the sessions in the background of every folder.**
    As Claude Code's claude agents does with no --cwd, and as its agent
    view groups them, gnosh agents prints the runs gnosh --bg,
    /background and /fork started from any folder: the working ones
    first, then those done in the last week (--all: every one whose log
    is kept), each by the 13 characters of its id (106) with when it
    started, how it stands (working, done, or stopped), its folder and
    its prompt. --cwd keeps the runs of that folder and the folders in
    it. --json prints the working ones as Claude Code's --json does, and
    with --all the rest, each with id, kind "background", cwd, startedAt
    and state, the process id while it works, and gnosh's own prompt,
    log and status (the last line the run printed). Claude Code opens a
    view to work in here; gnosh prints the list, since its runs ask
    nobody anything. A run's log now names its folder (logs from before
    give it by the session's first entry), and gnosh stop adds a line
    saying the run was stopped, from which the list tells a stopped run
    from one that is done. gnosh logs and gnosh stop now find a run of
    any folder, as the names gnosh agents prints are of any folder;
    /tasks stop still reaches only this folder's. gnosh logs prints the
    last 1000 lines, as its help and the spec say (it printed 100).

109. **gnosh prompt show, path and export (CLI-12).** Jae asked how to
    read and change what each prompt sends; internal/prompt already held
    every text as a file, with Load (a session reads the person's
    replacements from the config's prompts folder at its start) and
    Export, but nothing on the command line reached them. gnosh prompt
    show lists the texts, where each goes (the system prompt, a line on
    the person's side, inside a tool's result, a small request of
    gnosh's own), about how many tokens it is, and which are the
    person's; with a name it prints the text in force on standard
    output, and what it is, when it is sent and what it must keep on
    standard error, so the text alone can be kept in a file. A folder
    whose files cannot stand in is refused with Load's words, as a
    session refuses it. gnosh prompt path prints the folder; gnosh
    prompt export writes gnosh's texts there (all of them, or those
    named; each name checked before anything is written), keeping a
    file that is there unless --force. The spec's tools and context
    subcommands are not built: /context all says the same in a session
    or in gnosh -p. "prompt" is now a command word, so a one-word prompt
    "prompt" goes after -- (or -p), and a word after gnosh prompt that is
    none of its commands says so; the parser now says, for any command
    first on the line, that words meant as a prompt go after --.

110. **A run in the background works while its process does (a third
    review of 105 to 109).** A run was taken to work while its session's
    file was held, which is wrong at both ends: a run started with --bg
    holds nothing until it writes its first entry, so gnosh stop said
    "not running" and the run went on, and gnosh logs -f stopped before
    the run's last lines; and a session opened in a gnosh of its own read
    as a run at work. A run now works while the process kept beside its
    log is gnosh at work on its session (runAlive); the hold on the file
    tells only for a run without a kept process. gnosh stop waits up to a
    minute, not ten seconds, before it ends a run, since a stopped turn
    waits at the end of a session for a mem call under way (30 seconds),
    sub-agents in the background (15) and hooks (10): ended sooner, a
    push or a pop could be lost. /tasks stop reaches a run of any folder,
    and waits beside the session. gnosh --bg leaves --worktree to the run
    (the process that started it made a tree of its own, which leaked),
    takes what is piped in with the prompt, as gnosh -p does (up to 100
    KiB, which goes on the run's command line), and takes the flags of
    print mode at a terminal. A run's log is read for gnosh's own lines
    only where gnosh writes them, so a run that quotes them is not taken
    at its word, and a session sent off from two folders is told by its
    working run, or else its newer one. /fork's log names the copy's own
    file, which is under the folder the session began in. The shell
    reader of 103 follows quotes inside $(...) and backquotes inside
    quotes, $'...' strings, and here-document words with any character
    the shell takes in a word (END-OF-SCRIPT), and the ssh hint reads a
    line together with the lines a backslash carries it into.


111. **The gnokey tool (TOOL-40, TOOL-41; D15).** Jae asked for "a real
    Gno integration (gno toolchain, realm deploy, gnokey signing)"; the
    earlier gnosh had the tool, and the rewrite had built the masked
    prompt for it (a question of the kind "secret" in both front ends)
    but not the tool. The tool, gnokey, takes the command line as typed
    and runs gnokey with no shell (shellquote.Split refuses what only a
    shell carries out). It asks permission as the shell does, showing the
    command. A command that signs, gnokey sign, or maketx unless
    -broadcast=false (gnokey of November 2026 signs and broadcasts by
    default; with -broadcast=false it prints the transaction unsigned,
    checked on the devbox), asks the person for the key's password at the
    masked prompt, naming the key (the command's last word) and the
    command, and gno.land's main network when the chain ID (gnoland1) or
    the node (rpc.gno.land) is its. The password goes to gnokey on its
    standard input by -insecure-password-stdin, which gnosh puts before
    the key, and is taken out of the output; the model passing that flag
    is refused, as are add, delete, rotate, import, export, generate and
    recover. Esc at the prompt stops the turn. Only a session somebody
    attends has the tool, in a project that holds Gno code (as the
    system prompt's part about Gno is sent), where gnokey is on the PATH:
    a run, a sub-agent, another project and a machine without gnokey
    have none, and pay nothing for it in the prompt. The permission
    engine knows the name from the program (Options.KnownTools), so an
    agent's tool list can leave it out. The shell refuses -insecure-password-stdin in
    any spelling, quoted or behind a pipe, for the model and the person
    alike, so that only the masked prompt signs; told so, a model is to
    give the person the command and stop. Tested with a stand-in gnokey
    and, where the machine has it, the real one (a key made offline, a
    wrong password reported, the right one signing).

112. **A session /cd moved is given the new folder's first-prompt block.**
    The box check of 18 November found that after /cd the model did not
    know the moved-to folder's GNOSH.md: instruction files, kinds of
    sub-agent, skills and the environment go with a session's first
    prompt only, and since the fix of 104 a session opened again (as
    the gnosh /cd starts is) has had its first prompt. On 17 November it
    had worked only because a reopened session still counted as not yet
    sent. The note that tells the model of the move is now followed by
    that block for the folder the session came to.

113. **The gnokey tool, after its security review.** A reviewer read 111
    against gnokey's own source and found eleven defects, three high,
    all closed here but the shell's text match (below).
    - A password typed at once after the approval went to the prompt
      box, where Enter sent it to the model: the TUI's guard routes keys
      typed before a question could be read to the box. A masked
      question now takes keys the moment it is drawn, and what was typed
      into the box since the question before it closed (within ten
      seconds) is taken out again. The plain front end, which reads
      lines typed ahead as prompts and holds one question at a time, is
      given no gnokey tool.
    - The refusal of key management read the first word anywhere that
      named a command, as typed; gnokey takes the first word after its
      flags, in any letter case ("gnokey Delete -force k", "gnokey
      -remote list delete k" deleted keys). The tool now reads the line
      as gnokey does: the command first, any case, from a list of those
      it runs (query, list, sign, verify, broadcast, maketx, version;
      maketx's call, run, send, addpkg, session), flags told by gnokey's
      own boolean flags, the key the first word that is no flag (the one
      before the file for maketx run, which the last-word rule got
      wrong), -master named in the prompt.
    - The password went to whatever file was at gnokey's path when a call
      ran, which the model could rebuild or replace. The file's identity
      (device, inode, size, time) is kept when the session starts, and a
      call refused when it changed; gnokey runs without the terminal.
    - -config (flags from a file the person is not shown) is refused; a
      word naming a device, pipe or socket (/dev/stdin under any name,
      which turned the password into data) is refused; a word with a line
      break is refused; the password is scrubbed as typed and as JSON
      writes it; the prompt says the main network first and names the
      folder when it is not the session's; a stop after the password says
      the transaction may have gone out.
    - Left: the shell's refusal of the password flag is a text match,
      which a -config file or a pseudo-terminal can get around. It needs
      the password, which the model is never given; the permission rules
      ask about such lines in default mode.

114. **A self-paced /loop's run ends when it schedules the next.** The box
    1 sweep of 18 November found Qwen, after calling ScheduleWakeup,
    checking the clock and calling it again every few seconds: each call
    moved the next run a minute on, the turn never ended, and the run
    never came. ScheduleWakeup now ends the turn with its round (the
    tool result's halt, as EnterWorktree's), its result saying so, and a
    second call in the same round is refused without moving the run.
    stop true does not end the turn: the model may say what came of the
    loop.

115. **gnosh agents on a terminal is Claude Code's agent view.** Claude
    Code's `claude agents` opens a view to work in
    (code.claude.com/docs/en/agent-view, read 18 November 2026); gnosh's
    printed a list (108). Now, on a terminal and without --json, it takes
    the whole screen: the runs grouped as Working and Completed, each
    with its name, what it does now (the call it makes, read from the
    end of its session's file, or "thinking" while the model has the
    turn) or the last line it printed, and its age, frozen at its end for
    one that is over; a box at the bottom starts a run on a prompt (gnosh
    --bg run as a child, in the view's folder; under four characters is
    "Too short", as Claude Code's), and n:, s: and o: in it filter the
    list. Space peeks (the prompt, the last steps or the answer), Enter
    watches a working run's conversation as the transcript view lays it
    out, growing as the file does, or opens one that is over with gnosh
    -r, the view giving the terminal up and taking it back after; Ctrl+X
    stops a working run, and twice within two seconds takes one that is
    over off the list (its log goes, its session stays). Off a terminal,
    and with --json, the list is printed as before. Left out, because
    gnosh's runs are -p runs and not live sessions: attaching to a working
    run's prompt (it is watched instead), replies sent from a peek, the
    Needs input group (a run asks nobody), pins and the idle-process
    reaping they guard against, PR labels, grouping by folder, and the
    `<` key that backgrounds a session into the view (/background does
    that).

116. **The working mark is a fall, and says how deep a thought is (UI-50;
    Jae, 18 November 2026).** He asked for "something like the yellow ->
    deep in thought thing" of Claude Code's working line, "except keep
    it multi colored sparkly ... start with more boring bland even
    colors first ... movement like dropping rightward, as if
    accelerating to the right, like gravity goes sideways, and when
    'deep in thought', more things drop faster with higher
    acceleration" (AUTHORSHIP.md has it whole). The comet of 14 November
    gives way to it (`internal/ui/fall.go`).
    - The mark is a strip of ten cells. A drop (the comet's marks: a
      head and up to three tail marks) starts at the left edge nearly
      at rest and is pulled to the right at a steady rate, so that it
      crosses each cell sooner than the one before; its tail is one
      cell, and one more for every seventh of a second's travel. The
      strip is never empty.
    - How it falls follows the one thing the session knows of a thought:
      how long the reasoning that is arriving has gone on without a
      break. Up to five seconds, and whenever the model is not thinking
      (waiting, writing, running tools), the fall is calm: one drop at a
      time, a pull of 5 cells a second each second (a crossing takes
      1.8 s), and every mark only 15% of the way from the palette's grey
      to its own colour, none bold. From five seconds to forty it
      deepens evenly, the colour ahead of the rest (half way to deep the
      marks have four fifths of their colour); at forty it is deep:
      three drops at a time, a pull of 30 (a crossing takes 0.75 s),
      every mark in its own colour (the blue-green, the purple, the hot
      pink and the gold that every fade of gnosh's runs through, a
      drop's head in one and its tail in the next ones), the heads bold,
      and about three heads in ten flashing toward white at any moment.
      More than three drops at once was tried and filled the strip, so
      that nothing in it was seen to move. A frame is 110 ms while calm
      and 60 ms when deep. When the thought ends the fall is calm again
      within a second and a half.
    - The line's words change with it, since nothing is said by a mark
      alone (UI-52 keeps them one colour): "is thinking", and from forty
      seconds "is deep in thought". Those three words are his, from the
      prompt; none of the other program's other labels, its colours or
      its timings are used, and the figures above are gnosh's own
      (spec/cc/interactive.md, "Deliberately not adopted").
    - With 256 colours each colour is the nearest the terminal has, so
      the calm fall is in plain greys and the colours come in a few
      steps; with sixteen a bland mark is faint in the terminal's own
      colour until about thirteen seconds into a thought, and from there
      in the terminal's colours; with no colour, and while a question
      waits, the plain mark stands still, as before.
    - It is gnosh's own drawing: marks moved by a rule of motion, and
      not the earlier program's animation. Nothing in it is soft
      (UI-51): a tail is whole marks, each in one plain colour.
    - The session that wrote it had, on 12 November, read how the other
      program makes its line, to answer a question of his about that
      program. PROVENANCE.md's rule for a builder who has seen another
      implementation was followed: the fall was designed from his words
      above and from how a thing falls, and shares with that line the
      idea he asked for and nothing of how it is made.

117. **A run tells the model what its end stops, once.** gnosh stops, as
    a session ends, what its commands left running (946cfaa, after the
    servers a test harness's runs had left on box 1 for two weeks), and
    the command's result says so and how to keep one (setsid). On the
    FrontierHarness run of 18 November Qwen started a server with nohup
    ... &, said done, and the run's end stopped the server before it was
    graded; Pi, which leaves such processes running as Claude Code does,
    passed with the same command. Rather than leave everything running
    again, a run (-p, also --bg) that is about to end with such processes
    still there tells the model once which they are, and gives it a turn
    to start one again with setsid if the task needs it. A run that left
    nothing running is not told, and that turn's failing does not fail
    the run.

118. **A run in the background waits on its permission questions for the
    agent view.** Claude Code's background sessions stop under Needs input
    and are answered from the agent view; gnosh's runs refused every call
    that asks, so a run started from the view without -y could do little.
    Now gnosh --bg, /background and /fork hand the run, in its
    environment (GNOSH_RUN_ASKS, taken out before anything is started),
    the base of its log's name; the agent loop puts a permission question
    to the run's front end even with nobody attending (agent.Options.Relay,
    permission questions only: a key's password, the model's own questions
    and an MCP server's still have nobody to ask), and the run writes it to
    <base>.ask with a random token and waits, with no clock, for
    <base>.answer. The view lists such a run under Needs input (state
    "blocked" in gnosh agents --json, as Claude Code's), shows the
    question with its answers numbered, and writes the answer with the
    token; a number answers, and words with Enter answer no with them,
    which the model reads. An answer without the token is not heard, so a
    model that wrote the file itself would not be either, and the token is
    in no file the model was shown. gnosh stop still ends such a run.

119. **gnosh --bg goes on with a session -c or -r names, and the agent
    view's peek replies with it.** Claude Code's claude --resume <id> --bg
    continues that session in the background, and a reply to a finished
    session from its peek restarts it on the reply. gnosh --bg took a new
    session only; now -c (the folder's newest session no gnosh holds
    open) and -r with an ID, the start of one, a file or a name send that
    session back to work: the run resumes it (--resume), its log is beside
    the session's file, and a session open in another gnosh is not sent.
    In the agent view, words typed while peeking at a run that is over,
    and Enter, run gnosh --bg -r on it in its folder (without the peek
    they start a new run, as Claude Code's do). A working run takes no
    words yet: that needs a way into a run's queue, which is left for
    later. --fork-session does not go with --bg.

120. **Words sent to a working run reach it between its steps.** Claude
    Code's peek replies to a working session join its message queue.
    A run in the background (one that was given GNOSH_RUN_ASKS, 118) now
    writes a random token to <base>.token once its prompt is in, and reads
    <base>.inbox-<time>.json files every second while it works: each
    message that carries the token is submitted as the person's prompt,
    which the model gets between two rounds, and the run stays open for a
    turn such a prompt starts; one without the token is thrown away
    unheard. The agent view writes them (words typed while peeking at a
    working run, and Enter). The run stops reading once it has nothing
    left to do, and what it did not read stays in its inbox: the view,
    seeing the run over, takes the words back and sends the run back to
    work on them (119), so no reply is lost to a run that ended first.

121. **The agent view tells the person when a run needs input or is
    done.** Claude Code's view sends a notification through
    preferredNotifChannel when a session needs input, finishes or fails,
    and its tab title counts the sessions awaiting input. gnosh's view now
    does both: a run that comes to need input, or comes to be done, since
    the last look is said by the person's channel (the same notes the
    session sends a person who seems away: a desktop note where the
    terminal takes one, the bell with terminal_bell, nothing in tmux with
    auto), and the title reads "N awaiting input · gnosh agents" while
    any wait, the terminal's own title coming back as the view closes.
    What was there as the view opened is not told. A run stopped by the
    person is not told either: they know.

122. **The agent view's box takes /model, /effort, /exit and @agent.** In
    Claude Code's view, /model, /effort and /fast set the defaults of the
    sessions dispatched from that window, not saved, with default
    resetting them; @<agent-name> or "<agent-name> <prompt>" runs that
    custom agent as the session's main agent; /exit or /quit closes the
    view. gnosh's box now does the same for /model and /effort (gnosh has
    no /fast): the runs started or sent back to work from the view are
    given them, default puts back what gnosh agents was opened with, and
    a bare /model or /effort says what new runs take. "@name prompt"
    starts the run with --agent=name. "<agent-name> <prompt>" without
    the @ is not read so: a prompt may well begin with a kind's name.

123. **A session's status line counts the runs that wait on the
    person.** Claude Code's footer counts the background agents waiting
    on you ("← 2 agents"). An attended gnosh session now looks at once and
    every five seconds at the runs in the background of every folder, and
    while any waits on a question its status line says "1 run needs input:
    gnosh agents", where it is answered.

124. **Ctrl+S groups the agent view by folder.** Claude Code's Ctrl+S
    switches the view between grouping by state and by directory; grouped
    by directory each summary starts with its state, and a prompt is
    dispatched into the selected row's directory. gnosh's does the same:
    the folders by name, the runs that wait on the person first in each,
    each row's status led by "needs input", "working" or "done" (a stopped
    run's says so already), and a prompt starts its run in the folder of
    the run chosen, which the keys line names. Unlike Claude Code's, the
    choice is not remembered from one opening of the view to the next.

125. **The agent view calls a run by its name, or its prompt, and Ctrl+R
    names it.** Claude Code's view names every session (a small model
    writes the name) and Ctrl+R renames one. gnosh's list now calls a run
    by the name it was given, or else by its prompt's first line, as a
    session is named after its first prompt (no model call: the boxes have
    one GPU); notes and the peek's head keep the short id, which gnosh
    logs, stop and -r take. Ctrl+R puts "/rename <its name>" in the box,
    and Enter names the run chosen so (an empty name takes it away): a
    line of the run's log of its own, "gnosh: <time> its name is now:
    <name>", which readRunLog reads wherever it stands, and gnosh --bg -r
    keeps the name for the run it starts.

126. **gnosh attach opens the agent view on one run.** Claude Code's
    claude attach <id> attaches to a background session, and leaving it
    returns to the agent view. gnosh attach <session>, a run named by its
    id, the start of one, or its name, opens the view on that run, every
    folder's runs listed however old: a working run is watched as it goes,
    one that waits on a question shows the question, and one that is over
    opens as gnosh -r opens it, the view coming back when that session is
    left. With no terminal it says that gnosh logs -f follows the run.
    gnosh --bg's hints name it.

127. **After a review of the agent view's day of work.** A reviewer read
    the view, the question and inbox files and --bg's resuming afresh,
    and found ten things; these were fixed. Two questions a run puts at
    once (a sub-agent's beside the main agent's) shared one .ask and one
    .answer, so one could be lost and its run wait unseen: each question
    now has its own pair, <base>.ask-<id>.json and .answer-<id>.json, and
    the list shows the one put first. Before a run starts (gnosh --bg,
    /background, /fork) what an earlier run of its session left of
    questions, answers and words is cleared, and its token is written
    then, so that words sent in its first moment carry it. With a question
    shown, a command or a filter typed in the box keeps its meaning
    instead of answering no; a long question keeps its head and its answers
    in sight, and Enter again watches the conversation, where it is whole.
    A run the person stopped is not told of as done and is not sent words
    again; the inbox reader is waited for as a run ends, and a prompt it
    handed over as it stopped is still waited for; renaming a run that is
    over keeps the time it ended, and the rename line names the session.
    The token is honest about what it guards: it stops a model that writes
    the answer or inbox file blind; code the model runs without being asked
    (-y, broad allow rules) could read it, as it could do anything else.

128. **A run that failed says so.** Claude Code's list tells a session
    that ended with an error (red, Failed) from one that is done, and one
    whose process was ended from outside (Stopped). gnosh's runs had no
    word of how they ended, so every run that was over and not stopped
    by gnosh stop was done, a crash and a reboot too. Now a run in the
    background ends its log with one line of how it ended: "the run is
    done.", "the run failed: it ended with exit status N." or "the run was
    stopped by a signal (exit status N)." (runEnded, written by the run
    itself as Main returns, after a recovered panic too). gnosh agents
    (--json state "failed", as Claude Code's), /tasks, the agent view and
    /fork's notice read it: a failed run is marked ✗, its row says failed
    and what it printed last, its peek how it ended, and the view tells
    of it as of one that is done; s:failed lists them. A run whose
    process is gone, that has a process id beside its log and ended its
    log with no such line, failed without a word: it was killed, or its
    machine stopped. One with no process id yet is starting (or an older
    gnosh started it), and stays done when it is over, as before; runs an
    older gnosh started that are over with an id read as failed until
    their logs age out of the week. The peek's question lines now wrap
    instead of being cut at the screen's edge (a box check showed "Why
    gnosh asks" cut at 120 columns).

129. **← twice in a session's empty box opens the agent view over it.**
    Claude Code's ← on an empty prompt backgrounds the session and opens
    its agent view on the session's row; the first press says "Press ←
    again". gnosh takes the same two presses (within two seconds; another
    key between them starts over) and opens the view over the session
    instead of sending it away: gnosh's background is a run of its own
    (/background), and the session that opened the view is the one the
    person comes back to with Esc. The session goes on underneath as it
    does under the transcript view (Ctrl+O): what it says meanwhile is
    held and goes into the scrollback when the view closes, and a
    question of its own closes the view so that it is seen. In the view
    everything works as in gnosh agents (the runs of every folder, peek,
    answers, words, Ctrl+X, dispatch), except Enter on a run that is
    over: that opens its session in place of this one (/resume <id>,
    which keeps this one and refuses while a turn runs), not a gnosh -r
    inside gnosh. The view is the same model (agentView) drawn by the
    session's loop (agentsover.go; agentScreen is shared with gnosh
    agents' own loop); its notes go by the person's channel, and the
    terminal's title is left to the session. The status line's count of
    runs that wait on the person reads "← 1 run needs input", as Claude
    Code's footer reads "← 2 agents".

130. **The agent view's day, polished after its box checks.** Box 1
    showed a killed run's age as 0s (its end was taken from its log's
    time, which a killed run never writes again): a run's end is now the
    time on its end line or gnosh stop's, and for one that ended without
    a word the last its log or its session's file was written. The peek
    of a run that printed nothing showed its grey's colour codes as
    text: gnosh's own words there are no longer made safe as a run's
    words are. The view's box takes /stop, Claude Code's reply that stops
    a run at once (here the run chosen, as Ctrl+X does), and s:needs
    lists those under Needs input. gnosh agents --json gives Claude
    Code's waitingFor ("permission prompt") for a blocked run, and
    sessionId. And as Claude Code's footer reads "← 2 done" when sessions
    finished and none waits, a session's status line counts the runs that
    ended since the person last looked at them from the session (its
    start, or the agent view opened over it, whose listing counts as
    looking): "← 2 runs done, 1 failed"; runs that wait on the person
    still come first, and stopped ones are not counted.

131. **The agent view's group keys, and a session's first seconds.**
    Claude Code's Alt+↑ and Alt+↓ move between the view's group headers:
    gnosh's headers are not rows to choose, so Alt+↓ chooses the first run
    of the next group, and Alt+↑ the first of the group chosen, or of the
    one before when it is that one already. Ctrl+F is Claude Code's find
    by name, the n: filter: it puts n: in the box. And as Claude Code's
    footer reads "← for agents" for ten seconds after a session opens, a
    session that can open the agent view says so on its status line for
    its first ten seconds, when no run waits on the person.

132. **@<repo> in the agent view's box.** Claude Code's dispatch box
    takes @<agent-name> and @<repo>: the second runs the session in that
    directory, from the git repositories one level below, the worktrees
    in the repository and the directories that have sessions, and an
    agent of the same name wins. gnosh's "@name prompt" now starts the run
    as that kind of agent when one is named so (the view is given the
    kinds there are), or else in the git repository one level below the
    view's folder that is named so, or else in the one folder runs work
    in whose last part is the name (two such folders name none); a name
    that is none of these is taken for a kind, as before, so that the run
    says which kind it does not know. Only the first word counts, as
    before, and nothing is listed while typing; worktrees are not looked
    for. The note that a run started now names its folder.

133. **Words typed while watching a run reach it.** Claude Code's attach
    is the session itself: what is typed goes to it. gnosh's agent view
    watched a working run's conversation read-only, and words for it were
    typed in the peek, in the list. Now the watch screen has the box under
    the conversation ("words for this run: it reads them between its
    steps"): Enter sends what is typed to a working run between its steps,
    or sends one that is over back to work on it, as the peek's reply
    does; Esc first empties the box, then goes back; ← on an empty box
    goes back too. q no longer goes back from a run watched, since it is a
    letter in the box (Esc, ← and Ctrl+C still do).

134. **A run watched that asks shows its question.** A permission
    question is not in a run's conversation (it waits in its .ask file),
    so watching a run that came to one showed only "blocked", and the
    person went back to the list to peek and answer. Claude Code's
    attached session shows its dialog where the session is. The watch
    screen now shows the question above the box (its title, up to four
    rows of its text, its numbered answers): a number answers it, and
    words with Enter answer no, with them, as in the peek (answerWords,
    shared). The peek still shows the whole text.

135. **A run stops what its commands left running before it tells the
    model.** DECISIONS 117's note told the model, as a run was about to
    end, that what its commands left running would be stopped, and to
    start what the task needs again with setsid. But the old copy still
    ran: a server started again beside it could not take its port, the
    check the model made reached the old one, and the run's end stopped
    that one, so no server was left. (The FrontierHarness peer's second
    lost task, pypi-server, on a build before 117: `nohup python3 ... &`,
    started again the same way after an edit, checked on its port, done,
    and stopped at exit; Pi kept it and passed.) Now the run stops them
    first (shelltool Manager.StopLeftRunning, the sweep Close makes) and
    tells the model they were stopped; one it starts again with setsid
    finds the port free and outlives the run.

136. **Runs started from the agent view over a session keep its mode.**
    Claude Code's sessions dispatched from an agent view opened with ←
    start in the directory's defaultMode, or else in the mode of the
    session the view was opened from. gnosh's view over a session (←
    twice) started its runs with no mode, so from a session started with
    -y every run stopped at its first command to ask. Now the view is
    given the session's mode for the runs it starts
    (--permission-mode=<mode>); a session in the default mode names none,
    and the run reads its folder's defaultMode itself. gnosh agents keeps
    its own --permission-mode flag for the runs it starts.

137. **After a review of the agent view's evening.** A second reviewer
    read 963b235..d1eae3e and found five things; these were fixed. The
    serious one, in the permission engine, is its own commit: a git -C
    with a .. (git goes through a link before its ..) or a pattern is no
    longer taken for the line's own folder, and the work-tree guard no
    longer folds a .. in a git place. In the agent view: a question that
    has just come takes no answer for a moment, as the session's own
    questions do (guardShown since it was first listed, guardPause since
    the key before); a digit typed in that moment is typing, and words
    begun before the question was seen go to the run, which reads them
    once it goes on, instead of answering it "no, with them". The
    session's mode is given only to runs started in the session's own
    folder (another folder's defaultMode stands, as Claude Code's comes
    first). A run's end line is written to the millisecond, so that the
    status line's count of runs done since a look in the same second
    finds it; an end line followed by more of what the run printed is a
    quote, not its end; and how a run ended is shown as one line.

138. **The fall runs through the words, behind one mark (Jae, 18 November
    2026; replaces the strip of 116).** Of the ten-cell strip of 116 he
    said: "make it two part (it already is) where the first part is like
    claude, i think a single letter, and then the second part is the
    text that starts non-white and the whole text is animated. the thing
    that moves rightward is a different color of the text, but the text
    is always the same... and the transition to fasater/more rightward
    should be faster".
    - The mark is one cell again: a spark that turns through four of
      gnosh's own sparkle marks, swelling and dwindling, six shapes a
      second while calm and twelve in a deep thought, in the colour of
      the drop that started last. One changing character before the
      words is what he asked for by "like claude"; the shapes are
      gnosh's (UI-50's sparkle) and not that program's.
    - While gnosh works the words of the line are no longer the
      terminal's own colour: they stand in a grey between the quiet grey
      and white (the quiet grey itself on a light background), and what
      follows them (the time, the key that stops) in the quiet grey, as
      before.
    - The drops of 116 fall through the letters themselves, as colour. A
      drop starts at the first letter and is pulled to the right along
      the whole line, the time and the keys included. The letter its
      head is over takes the drop's colour, and so do the letters behind
      it: one, and as many more as the drop crosses in a seventh of a
      second, up to eight, the first four in the head's colour and the
      rest in the next, fading into the letters' own. No drop goes
      faster than 60 cells a second, however long the line. No letter
      changes, moves or is hidden. (UI-52's one colour holds for every
      letter no drop is over; the colour that passes is what he asked
      for.)
    - Depth is as in 116 but comes sooner: it begins three seconds into
      one unbroken thought and is full at fifteen, where 116 had five
      and forty, and "is deep in thought" is said from fifteen. Calm:
      one drop at a time, a pull of 8 cells a second each second, pale
      (a tenth of the way from the colour of the person's own words to
      its own colour). Deep: three at a time, a pull of 40, the four
      colours of 116, bold heads, glints toward the pale colour, the
      mark bold. Frames, settling, and what happens with no colour and
      while a question waits are as in 116.
    - With sixteen colours the words are faint and a calm drop is one of
      the terminal's whites; on a light background a calm drop is the
      terminal's own colour over grey words.
    - "The transition ... should be faster" was read as the build-up to
      the deep state, not as a stronger pull on each drop. The pull was
      raised a little all the same (5 to 8, 30 to 40), since the line is
      several times longer than the strip was.

139. **The credits and the legal notices are in the interface.** gnosh's
    licence (LICENSE.md, the Additional Terms) asks an interface built on
    gnosh to show "built on gnosh" with a link to https://gnosh.ai, and the
    GnoVM's (gno.land's) asks an interface that includes the GnoVM to show
    "built on gno.land" with a link to https://gno.land; gnosh showed
    neither except at the end of gnovm_list. Now the header that opens a
    session ends with one line: https://gnosh.ai · built on gno.land
    (https://gno.land) · /license, the addresses as links where the
    terminal takes them. /license (also /licence) shows the copyright, that
    there is no warranty, the licence and where to read it, and both
    credits: the "Appropriate Legal Notices" of the licence's section 0, so
    that under its section 5 d a work made from gnosh shows them in its own
    interface too. gnovm_list ends with gnovm.AttributionNotice, whose
    words it already printed. Asked by Jae on 18 November 2026: "make sure
    the new gnosh license is good, strong attribution too".

140. **Fallback models, as Claude Code's fallbackModel.** `"fallbackModel"`
    in gnosh.json (one "<provider>/<model id>", or a list of up to three;
    a project's waits for trust as its "model" does) and `--fallback-model`
    (comma-separated, bare names as -m takes them) name the models a turn
    goes on with, in order, when the session's model cannot answer. What
    hands a turn on: a server that cannot be reached or says it is not
    ready (gateway errors, a connect timeout), one that says it is too
    busy (overloaded), one that does not have the model (404), at once
    and with no wait; and any other trouble that may pass, once the retry
    policy's wait for it runs out. A limit on the person's requests, a key
    that is refused, and a request too long or that no model would take
    are not: another model would meet them too. Claude Code leaves
    "transport errors" out; gnosh counts a server that cannot be reached
    as unavailable, since each model of gnosh's lives on a server of its
    own. The switch holds for the rest of the turn (its sub-agents start on
    the fallback, and keep the list), and the next turn asks the session's
    model first again; a model chosen with /model outranks it. A fallback
    is made (its client, its window) only when a turn first needs it, so
    that one whose server is down costs nothing until then; one that
    cannot be made, whose context window is smaller than the session
    model's (the conversation would be cut to fit it), or that is on the
    same model server of one's own as the model that failed (no help when
    that server is down or busy, and a router that holds one model at a
    time would unload the one in use to load it), is passed over with a
    warning. The session's thinking level carries over where the
    fallback has it. The person is told in one line, as a retry event that
    names the fallback (RetryEvent.FellBack), not counted as a retry.
    Summaries fall back too. When every fallback fails as well, the last
    one is waited for as any model is. Not built: a fallback chain for
    the small model's side jobs (they fall back to the session's model
    already).

141. **/subtask, as Claude Code's.** `/subtask <task>` copies the
    conversation into a run in the background that works on the task, as
    /fork does, and when the run ends what it printed comes back to this
    conversation: a task notification (prompt text subtask-ended, the
    answer marked as the run's own words and defused) that starts a turn
    of its own when the session is idle, so the model tells the person
    what came of it. The run is named after the task's first words (six
    at most), as Claude Code names its fork. In Claude Code /subtask is an
    in-session forked sub-agent with a panel under the prompt; gnosh's is
    a run of its own (its questions wait in the agent view, ← ← shows it
    meanwhile), because gnosh's background runs are where its agent view
    already lives, and a fork in the same process would take turns with
    the session on one model server and push its cache out. A report is
    the last 40 lines the run printed, and says so when it was cut. As
    with /fork, a running turn must end first. Not built: the model
    starting a fork of its own (Claude Code's fork mode).

142. **The review of fallback models and /subtask (1835835, fd5fc19).** A
    fresh-eyes review found nine problems, fixed together:
    - A fallback whose window nobody knew was let through and taken to
      hold UnknownWindow tokens, so a long conversation was slid and
      summarized for good to fit it. Now a fallback must hold the
      conversation as it stands (the failed request's size under its
      compaction point, a window nobody knows counted as UnknownWindow;
      for a summary, which is there to cut, under its hard limit). A
      smaller window that does hold it is used.
    - A fallback that was down made a turn fail sooner than none: it was
      called not running after 90 s, and the session forgot that its own
      model had been answering. Which models have answered is now kept
      per model for the session, and when every fallback fails the turn
      goes back to the session's own model and waits for it as it would
      without them.
    - The same-server guard compared only with the model that failed
      last; every model server of one's own that failed in a turn is now
      remembered.
    - What a provider's type adds to a request was looked up by the
      model's id alone, so a fallback with the same id on a provider of
      another type changed the session model's requests (its thinking
      switch was lost). It is kept by provider and model; the agent's
      Outgoing hook is given the provider's name.
    - Making a fallback read the providers' lists without switchMu, as
      every other maker of a model holds it.
    - Esc while a fallback was being made ready ended the turn as failed;
      it is a stop. The line says "getting the fallback model … ready".
    - A summary handed to a fallback said "No summary was made"; it says
      nothing, and the fallback's own summary reports.
    - A panic at a turn's very end left the fallback in force.
    - /subtask: a run that began and ended between two looks was said
      not to have started; how it ended is read from its log.
    Not changed: a /subtask whose session closes or restarts before it
    ends does not report back (its answer stays in its own session and in
    the agent view).

143. **The review of /rewind and its file copies.** A fresh-eyes review of
    the rewind (checkpoint.go, rewind.go) found five ways to lose work or
    put back the wrong thing, fixed together:
    - A rewind of the conversation alone left the copies kept under the
      prompts it took out unread, so a later rewind of the files put back
      an abandoned attempt (or nothing). The files' rewind now goes by the
      prompts of the session's file in order, those taken out of the
      conversation among them: their changes were made to the files all
      the same.
    - A rewind overwrote or took away what a file held without looking:
      the person's own edits, or a command's, since the model's change. It
      now keeps what a file holds first, when that is not what is put
      back, in the session's checkpoints/replaced, and says where. (Claude
      Code overwrites; gnosh never loses work to a rewind.)
    - A sub-agent's changes were kept as the session's own, so a rewind
      took back work a worktree sub-agent had left for the person, or
      wrote into a tree already removed. As in Claude Code, they are not
      kept.
    - A prompt typed while a turn ran was cut back to where it was typed,
      with the turn's changes made meanwhile left in place and shown as
      interrupted. The cut is where the prompt went out; a prompt that
      waited is marked as taken back, so that a session opened again does
      not send it.
    - The copies were looked for under the folder gnosh was started in,
      not the session's own: a session resumed from another folder, and a
      branch (/branch, /fork, /subtask, --fork-session), found none. They
      are found by the session's file, and a branch also reads the copies
      of the session it came from, under the prompts it took over.
    Also: a copy that fails is noted, so a later one is not taken for what
    the file held before; copies are named afresh, not by count; a rewind
    of the files waits for the sub-agents in the background; the files of
    "/rewind N all" are put back only once the rewind is written and the
    background work is stopped; and the menu is worked out from one read
    of the session's file. Not changed yet: copies are never pruned, and
    fileCheckpointingEnabled is not built.

144. **File copies: the 100 most recent prompts, hard links, and
    fileCheckpointingEnabled.** As Claude Code keeps the file snapshots of
    its 100 most recent checkpoints, a session keeps the copies of its 100
    most recent prompts (checkpointPrompts): when a new prompt's first copy
    is made, the copies of older prompts are deleted, the index is written
    again without them, and the prompts are noted first in the store's file
    "pruned". A rewind of the files to before one of those (or to before a
    prompt of a branch's origin whose copies were let go) is refused, and
    the list says so: putting back what is left would be wrong, not just
    short. A file with another name (a hard link, as pnpm makes them) is
    not put back, as in Claude Code: a new file in its place would cut it
    off from its other names. "options": {"fileCheckpointingEnabled": false}
    keeps nothing; a rewind of the files then says why it cannot be done.
    Not built: Claude Code's retention sweep (cleanupPeriodDays): gnosh
    keeps a session's copies as long as its file.

145. **The security review of the file tools' paths.** A fresh-eyes review
    of how Read, Write, Edit, Glob and Grep are judged outside Bash found:
    - Grep and Glob left Read deny rules out of a folder they walked: the
      gate judged the folder, and a deny on Read(./customer-data/**) or
      Read(*.pem) did not keep those files' contents or names out of a
      search of the project. fstools.Options.ReadDenied (the engine's
      ReadDenied, which nothing called) now leaves them out of both walks,
      by the path as written and as reached.
    - Write and Edit judged one path and could write another: they found
      the file again when they ran, so a folder on the way swapped for a
      link between the question and the run (by a command in the
      background) sent the write where nobody was asked about. A call is
      now held to the real path it was described with, and refused when
      that changed.
    - A protected file or folder that is a link (a settings file linked
      from a dotfiles repository) did not protect what it leads to, which
      is the file the settings are read from; it does now. The files
      --mcp-config names are protected, as in Claude Code. A work tree
      named as a protected folder (.git) gets no work tree's exemption.
    - The shared resolver read a dangling link's target from its folder as
      written, not as reached: "d/dang" with d a link was read from the
      text's folder. It now resolves the link's folder first.
    Not changed: Write and Edit say that a file outside the project exists
    when they cannot run (its content is not shown).

146. **The security review of the web tools.** A fresh-eyes review of
    WebFetch and WebSearch found the fetching sound (addresses checked
    after DNS on every connection, redirects on the same host only, domain
    rules matched label by label, everything a page says marked untrusted)
    and two things to change:
    - Turning a page into Markdown had no bound of its own: the download
      is cut at 10 MiB, but every paragraph mark copied all that was
      written so far, and every list item was indented by every list left
      open, so a page of about 8 MB grew to gigabytes or kept a core busy
      for many minutes, after Esc too. The converter now ends a line and a
      link in place, keeps at most 16 lists and 64 links open, and stops
      at 4 MiB of text, many times what a model is given of a page, saying
      so at the end ("The page went on past what gnosh turns into text").
      A page made to blow up now costs what its size does: under a second.
    - The WebSearch question showed webSearchUrl as written, password and
      all, and only the first 80 bytes of the query. It now shows the
      server as the rest of gnosh shows an address (no user name,
      password or query string), and the whole query; a query longer than
      the question shows (2000 bytes) is refused with the reason, so
      nothing sent is hidden from the person asked.
    Not security, but found there: a self-closing <svg/>, <iframe/> or
    <button/> opened an element to skip that never closed, and the rest of
    the page was lost. Not changed: the addresses the fetcher refuses leave
    out a few rare ranges (198.18/15, 192.0.0.0/24, NAT64); every fetch is
    https with a certificate checked against the name asked for.

147. **Esc Esc and /resume read their lists away from the loop.** The list
    of prompts to go back to is read from the session's file (and the
    file copies' index), the list of sessions from the folder's files: on
    a long session, or a folder of many, the screen stood still meanwhile.
    Both are now read away from the loop. What is typed meanwhile is held
    for the list, as had it come at once: Down and Enter pick in it. (A
    first version let those keys through to the box, where Down took the
    last prompt back and Enter sent it again; the test with the real
    program caught it.) A question or a turn that comes first lets the
    list go, and so does Ctrl+C, with a line that says how to open it
    again; what was typed for it is dropped, never given to the box or to
    the question.

148. **claudeMdExcludes.** Claude Code's settings key (its settings
    reference, read 2026-11-19): instruction files never to read, as
    glob patterns or absolute paths matched against their absolute paths,
    for a monorepo's other teams' CLAUDE.md files. gnosh's reader of
    instruction files could already leave files out (Options.Exclude) and
    nothing set it; "options": {"claudeMdExcludes": [...]} now does, with
    the patterns rule files use: "**/vendor/**/CLAUDE.md", a folder for
    all under it, or a bare name for every file of that name. The entries
    of every file add up. A project's file holds them until the folder is
    trusted, as a removal: they can leave out the person's own GNOSH.md,
    which may hold the rules they keep the agent to. A pattern the reader
    cannot use stops startup at its line, since it would keep nothing
    out; the app checks it (the config package imports nothing of
    gnosh's).

149. **showTurnDuration and respectGitignore.** Claude Code's settings keys
    (its settings reference, read 2026-11-19), as options. showTurnDuration
    false leaves out the line under a turn that ended as it should ("done
    in 42s · 2 replies · …", Claude Code's "Cooked for …"); a turn that
    was stopped or failed still says so, since that line is news. It is
    the person's own (not from a project's file), as the other ways the
    conversation is shown are. respectGitignore false has the @ file
    picker list what the ignore rules name too: git's list without
    --exclude-standard, or the walk without the ignore files (dot folders
    stay out). Both go to the interface in the session's info, and
    /config changes them at once: the session's info gives an option as
    /config last set it (liveBool), and the interface reads the info
    again after every command; the picker lists the project again when
    the setting changes.

150. **The security review of the hooks core: the three high findings.**
    A fresh-eyes review of the hooks and their callers found that a
    hook's approval cannot override a deny or ask rule, a protected path,
    a safety check, plan mode or a tool's own confirmation; the holes
    were around that.
    - Monitor runs any shell command, and hooks are matched by the tool's
      name, so a Bash hook never saw Monitor's commands: a hook refusing
      `git push --force` let Monitor run it. As in Claude Code (its hooks
      page), a Bash hook now guards the commands Monitor starts, on
      PreToolUse and PermissionRequest: it is given each as a Bash call
      (tool_name Bash, the command and its description), it can refuse or
      ask, and its approval and changed input count for nothing there.
      After the command (PostToolUse) it does not run for Monitor. The
      other guards (MultiEdit for Edit, gnosh's own tools for Claude
      Code's) keep their rule: their changed input is used.
    - A PermissionRequest hook's approval ran a call the engine marks as
      critical (a removal that may take what cannot be got back), with
      no person there under -p. Only the person approves one, as no rule
      does; the hook's refusal still stands, and its approval puts the
      question to the person with a line that says why.
    - The folders added to a session (--add-dir, /add-dir,
      additionalDirectories) were searched for sub-agents, skills,
      commands and output styles once the main folder was trusted, and
      their hooks and tool grants went live with nobody asked. A folder
      is added for its files; its definitions are now read only when it
      is trusted itself (gnosh trust, run there) or lies in the trusted
      project, and the session says what it leaves out. Claude Code runs
      an agent file's hooks only once the folder it came from is trusted.

151. **The security review of the hooks core: the medium findings.**
    - Hooks configured twice were run once by the line a person reads of
      them, which cuts a question short and leaves out an MCP tool's
      input and an address's headers, and the first copy's way of running
      won: an async copy listed first turned the blocking guard into one
      that decided nothing. One handler now runs once only when it is the
      same in all of that, and runs the same way.
    - The file tools' paths reached hooks as the model wrote them, so a
      hook guarding $CLAUDE_PROJECT_DIR/secrets let "secrets/key" through.
      Hooks are now given the path absolute and clean, from the call's
      folder and with ~ the home folder, as Claude Code gives them; the
      tool reads the same file from the path as written.
    - A PermissionRequest hook's approval stood though another hook could
      not check, while the warning said the question went to the person.
      A hook that could not check now leaves the question to the person.
    - The SubagentStart, SubagentStop, PostToolUse and PostToolBatch hooks
      of a sub-agent with a work tree ran in the session's folder: a "the
      tests must pass" hook tested the person's checkout. They run in the
      sub-agent's.
    - A PostToolUse hook's replacement of a call's output skipped the
      filter every result goes through (gnosh's own marks broken, the size
      cut). It goes through it now.
    - A PostToolUse hook that did not finish (it ran out of time, was
      killed, printed past the cap, or was cut short when the turn
      stopped) left the output as the tool gave it, so a hook there to
      hide a key showed the key when it slipped. Such output is withheld
      now, with a line that says why. A hook that ends with a status of
      trouble on purpose leaves it as it is: a formatter that fails on a
      file must not hide every result.
    - The question about a call a hook changed showed the call as the
      model wrote it (its diff, its command); it shows the call as it
      will run.
    - In a folder that is not trusted, a hook of the person's own that
      runs a program in the project ("$CLAUDE_PROJECT_DIR"/.claude/hooks/
      check.sh) ran whatever a repository just cloned put there. It is not
      run there now, and counts as a hook that could not start: a guard of
      that kind blocks what it would have checked.

152. **The security review of the hooks core: the low findings.**
    - What a PreToolUse hook adds for the model (additionalContext) was
      read and never given to it. It goes with the call's result now,
      whatever was decided (agent.Decision.Context).
    - "once" in an agent's definition took the agent's guard away after
      its first run; Claude Code reads "once" in skills alone, and so does
      gnosh now.
    - A hook's rewrite of a question call made the answers in it the
      person's, even answers the model wrote itself and the hook left as
      they were. Only answers the hook changed or added are.
    - A tool matcher that names an MCP server alone ("mcp__memory") fits
      none of its tools; the check at startup says so, and names the one
      that would ("mcp__memory__.*").
    - The exec form ("args") looked its program up in the empty and
      relative entries of PATH too, which are the folder the hook works
      in; they are passed over, as Go's own lookup does.
    - The package's docs said the hook types other than "command", "args"
      and background hooks stop startup; they no longer do.
    "continue": false on SessionStart, SubagentStart and PostCompact was
    recorded as having ended the turn while nothing ended: built in 154.
    Not changed: the shell command of a call is also given to hooks as
    GNOSH_TOOL_INPUT_COMMAND, and one past 128 KiB is more than Linux lets
    a program be given in its environment, so no hook can start for it
    and a guard blocks the call. To leave the variable out would let a
    command padded past the limit by those hooks that read it; a call
    that big is better put another way (a file the model writes first).

153. **What a command leaves running is looked at twice.** When a Bash
    command ends, the processes still in its session that let go of its
    output (a server started with cmd >log 2>&1 &) are kept on the books
    and reported. A clean-copy CI run on a busy devbox reported
    `(sleep 0.1; echo late) &` as left running: the subshell had closed
    the output as it ended and was seen before it was gone. As the
    pruning of the books already does (pruneDetached, since 7fd75ab),
    the session is looked at again 50 ms later, and only what is there
    both times, with the same start, was left running.

154. **"continue": false at the start of a session or a sub-agent, and
    after a summary.** Claude Code: with "continue": false, "Claude stops
    processing entirely after the hook runs", on every event that takes
    it. The hooks package read it so on SessionStart, SubagentStart and
    PostCompact, and the session went on regardless. A moment can now
    return agent.StopWork: the session's start refuses the prompt it
    stands before and every one after it, with the hook's words (a run
    exits 1 and sends the model nothing); a sub-agent's start refuses its
    task, and the model that started it reads why; the end of a summary
    made in a turn (PostCompact, or SessionStart with "compact") ends
    that turn as halted, once what it gave back is kept. After /compact
    no turn runs, and nothing is ended. Also found on the way, in CI: a
    test of background runs stood in for gnosh with `sh -c "sleep 30" id`,
    and dash puts sleep in its own place, so the command line lost the
    session's id on a busy machine (the stand-in now keeps it); and the
    agent's stress test takes GNOSH_STRESS_SEED to play a seed again
    (one run in a full suite saw a turn end with a request still out;
    thirty more runs did not, and the seed alone does not bring it back:
    a race of the loop's, left open).

155. **A turn stopped while a fallback is made ready ends with its request
    closed.** The agent's stress test saw a turn end with a request still
    out (154). The path: the model fails, a fallback is being made ready
    (fallbackModel, 140), and the person stops the turn; the loop gave
    back no reply, as after a retry's wait, but no retry had closed that
    request, so no reply event came for it, and an interface waiting on
    one waited for good. The failed try is now closed as stopped, with an
    empty reply (what had arrived of it is still not kept), for a turn's
    request and a summary's alike. TestStopWhileAFallbackIsMade checks the
    order of the events and catches it every time.

156. **The security review of sub-agents: the first three findings.** A
    fresh-eyes review of the sub-agent machinery found no high finding;
    the first of its medium ones fixed here:
    - Agent(kind) deny and ask rules compared the kind as the model wrote
      it, while the tool leaves blanks off and takes none for the
      general-purpose kind: "" and " Explore" went past
      Agent(general-purpose) and Agent(Explore), and past hooks' "if"
      filters. The engine now reads the kind as the tool does.
    - A definition's tools and disallowedTools were compared by name as
      written, so Claude Code's old name Task did not take the Agent tool
      away (a read-only kind from ~/.claude/agents with
      `disallowedTools: Write, Edit, Task` could still start a sub-agent
      with every tool), and under --agent, `tools: Task(worker)` took it
      away entirely. Old names count as the tools they name now.
    - The agent and skill definition files were read whole once their
      size was small: a cloned repository's .claude/agents/a.md that is a
      link to /dev/zero or a terminal hung gnosh, or ran it out of memory,
      at startup, in a folder nobody trusted (the count of what an
      untrusted folder holds reads them). Only plain files are read, and
      never past the size cap.

157. **The security review of sub-agents: the rest of its medium findings
    and one low.**
    - A sub-agent's permission question looked like one of the
      conversation the person is in ("Allow Bash?"), though a background
      sub-agent may have read a hostile page. It now says who asks: "The
      sub-agent Explore asks: Allow Bash?", and for one in the background
      what it was started for. Its bare "No" says that it stops that
      sub-agent. In the plain front end a second question took the place
      of the one being answered, which then waited for good, and the
      answer typed for it went to the other; questions wait their turn
      there now.
    - A background command a sub-agent started announced its end to the
      session's model, in gnosh's words, with what the sub-agent wrote of
      it (its description) in them, and the sub-agent, told it would hear,
      never did. The command now knows the sub-agent that started it: while
      that sub-agent works, the news is its own; once it has ended, the
      session's model is told the command ended, by its id and output
      file, without the sub-agent's words.
    - The MCP tools --agent's list leaves out were left out of the
      session's tools, and given to its sub-agents all the same. They are
      left out of both.
    Not changed yet: a skill's allowed-tools hold in the shared engine
    until the person's next prompt, for a sub-agent running then too (a
    sub-agent's own preloaded skills take the same path, so the grant
    cannot simply be refused to sub-agents); and an Agent call's model may
    name a model of another provider the person set up. TaskStop in a
    sub-agent can stop any background command of the session, and
    definition files pass over keys they do not know (a "disallowedtools"
    typo is lost without a word).

158. **A definition's setting in another letter case is not passed over.**
    Agent definitions pass over keys they do not know, as Claude Code's
    do, so that a key from a newer Claude Code does not stop gnosh. One
    that gnosh knows written in another letter case ("disallowedtools",
    "permissionmode") was passed over too, and the agent ran without what
    it was meant to take away (the sub-agents review's note). Such a
    definition is now not used, and the files that hold no usable
    definition (/status, gnosh doctor) say why.

159. **CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH and
    CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS.** Claude Code's variables (its
    environment reference, read 2026-11-19): how many layers of sub-agents
    there may be below the conversation (3; 1 turns nesting off), and how
    many may run at once before the Agent tool refuses another (20). Each
    takes a whole number above 0 in plain digits, and anything else is
    passed over, so a limit can be moved and not taken away. gnosh had
    both limits fixed, and the second counted only sub-agents in the
    background; it counts every one that runs now, as Claude Code's does.

160. **A sub-agent's TaskStop stops only what it started.** TaskStop in a
    sub-agent could stop any background command of the session and any
    sub-agent running in the background (the sub-agents review's note):
    one that read a hostile page could stop the person's build or server.
    A background command now knows the sub-agent that started it (157), so
    a sub-agent's TaskStop refuses a command it did not start, and refuses
    every background sub-agent (a sub-agent starts none). The session's
    own TaskStop is as it was.

161. **The "No" of a background sub-agent's question says what it stops.**
    The screen sets a permission question's bare "no" out as its own row,
    "the call does not run, and the turn stops". For a sub-agent in the
    background it stops that sub-agent alone (157), and the row said the
    turn. The question's data now says what a bare "no" stops when it is
    not the turn (QuestionData.Stops), and the row says it. Also a new
    box check, subask: the model has a sub-agent run a command, and the
    question says which sub-agent asks (passed on box 1 with Qwen,
    a4ef214).

162. **The sign-in's listener is shut down gently.** An MCP server's
    sign-in waits for the browser to come back with a code; the code goes
    to the sign-in before the page "Signed in" is written, and the sign-in
    then closed the listener at once. A CI run under load saw the browser
    get nothing (EOF): the person would have seen an error in the tab of
    a sign-in that worked. The listener now shuts down gracefully, with
    what does not finish in two seconds closed.

163. **The review of compaction: the three high findings.** A fresh-eyes
    review of how gnosh keeps a conversation within the model's window
    found that no tool call loses its result across a summary or a slide,
    and that a summary that fails leaves the conversation as it was; and:
    - One tool result could fill most of a small window: Read gives up to
      25,000 tokens, which on a model with a 32K window is over the point
      where a summary is made. The summary leaves the file out, the model
      reads it again, and the window fills again, a summary every round;
      past the room a summary leaves, nothing could be sent at all, and
      the session stood still until /rewind. A tool's result now takes at
      most a quarter of the model's window, cut with a line that says how
      much there was and to read the rest in parts. On a large window the
      tools' own limits are smaller, and nothing is cut.
    - Any text was taken as the summary, and the first try offers the
      session's tools: a reply "Let me check the failing test first." with
      a Read call would have stood for the whole conversation. A reply
      that calls a tool, or stops for one, or refuses, is not taken; the
      try without tools follows.
    - The summary reached the model as a plain message on the user's side,
      the person's voice, with gnosh's marks in it live, though the model
      wrote it from a conversation that held pages and tool output. It now
      comes after gnosh's own line, in its marks, that says the model
      wrote it and that what it quotes of files, pages and tool output is
      data; and gnosh's marks and chat-template tokens in it are broken,
      as in a tool's output.

164. **The review of compaction: three of its medium findings.**
    - What goes out with a prompt (an @-mentioned file, up to ten of 100
      KB; the environment; what a hook added) was worked out after room
      was made for the prompt, and counted only then: on a small window
      the first round's summary took the new prompt, unanswered, with the
      rest. It is worked out first now, and counted when room is made.
    - After a summary the file tools still took the files the model had
      read as read, though the model no longer saw them: Write and Edit
      let it change a file from a copy it could not see. Every file is
      forgotten at a summary, as the ones in a slide are, and must be read
      again before it is changed.
    - A hook that failed after a summary (a SessionStart one with the
      source "compact") took with it everything the session is given back
      then: the instructions it started with, its kinds of sub-agent, its
      skills, for the rest of the session. What was made is given back,
      with a word on what could not be.
    Left: the session is not given back the files it was working on, nor
    a fresh account of its environment, after a summary (Claude Code reads
    the files again); the slide protects gnosh's own hidden prompt after a
    nudge rather than the person's; a large pasted prompt can turn
    automatic summaries off as "not helping"; the trimmed fallback leaves
    out the first message even when it is the last summary.

165. **The review of compaction: two more of its findings.**
    - A slide keeps the prompt the model is answering and all after it.
      After a nudge, a driver's objection or a checkpoint, the newest
      prompt is gnosh's own, and a slide that kept only that one took the
      person's words before it with the rest ("handle the error case;
      don't touch the tests"). It keeps the turn's newest prompt that
      came through the queue, the person's (or a /loop's), and what follows.
    - A summary that left the conversation over the point turns automatic
      summaries off for the session, since another would not help. What
      was over could be the prompt about to go out, a long paste no
      summary makes shorter, and then summaries went off for good though
      the next one would have helped. A summary is now judged by what it
      left, without the prompt about to go out.

166. **After a summary the model is told where the conversation as it was
    is.** The line gnosh gives after a summary had a place for the
    session's file, for what the summary left out ("The conversation as
    it was is in …: read from it only what you need"), and nothing filled
    it, so the line went out without it (the compaction review's note).
    It names the session's file now, as Claude Code names its transcript
    after compacting. (A sub-agent shares the session's words and is
    pointed at the session's file.)

167. **A summary that has to leave out the earliest part keeps the first
    message.** When neither the session's own request nor the bare one
    fits, the summary is asked for with the earliest part left out, cut
    at one of the model's own messages. The cut took the first message
    with it, and that is the task as it was set or, after a summary, the
    summary all the rest builds on: a second summary forgot the first.
    The first message is kept now, with the note of what was left out
    after it ("Part of this conversation is left out here…"); only when
    no asking with it fits, a first message too big to keep (a long
    paste), is it left out as well (the compaction review's note).

168. **A summary gives back the files the model was working on.** A
    summary takes every copy of a file out of the model's view, and since
    the compaction review no file counts as read after one: the work went
    on with a Read of each file it had in hand. As Claude Code does after
    compacting, the files the session read or wrote last (up to five, the
    most recent first) are read again as they now are and given back
    after the summary, and count as read, so that an Edit of one needs no
    Read first. They keep to a tenth of the model's window (at most 50K
    tokens, 5K for one), so that what the summary made room for is not
    filled again at once; a file too long, a picture, or one the budget
    has no room left for is named instead, to be read again before it is
    changed. Read deny rules hold, and a file that is gone is passed
    over. The person reads which files were given back.
    - What the after-summary step made is kept when the turn is stopped
      while it runs, as the summary is, with which it goes; it was
      dropped, with the instructions and skills given back. When the step
      is stopped, the files it read again do not count as read, since a
      step that does not finish in time is gone on without.
    - A sub-agent forgets what it read at its own summary, as the
      session does: it kept counting files as read after it lost them.

169. **Two MCP servers that connect at once no longer lose one's tools.**
    Each server, once connected, offers the model the tools of every
    server connected by then, and the list was taken and offered in two
    steps: two servers connecting together could have the older list
    offered last, in place of the newer, and one server's tools were gone
    until the next change of tools. A session running as an agent with a
    server of its own beside a file's lost the agent's in one run in 300
    (the clean-copy CI caught it twice; with the fix 1000 runs in 1000
    kept both). Taking the list and offering it are one step now.

170. **Claude Code's language and includeGitInstructions.** language (a
    name, as the person writes it: "japanese") asks in the system prompt,
    after the output style, for replies in that language, as Claude Code
    passes it to the model; code, commands, file names and quoted text
    stay as they are. It holds under --system-prompt too, being the
    person's choice and not gnosh's words. A sub-agent's system prompt
    does not carry it: its report is read by the session's model, which
    replies. includeGitInstructions false leaves git out of the block
    ahead of a session's first prompt; gnosh says there only whether the
    folder is a repository and its branch, read from files, and has no
    commit or pull request instructions to leave out besides. Both are
    read as a session starts.

171. **Claude Code's bashOutputMaxChars.** The characters of a command's
    output the model reads, which BASH_MAX_OUTPUT_LENGTH already set:
    from 1 to 128,000 as Claude Code takes it (the variable goes to
    150,000), 30,000 when neither is set. A longer output is shown as its
    start and its end around a line that says what was left out, and is
    kept whole in a file. The variable, when set, wins, as the
    environment outranks the files; a failed command's output keeps its
    own bound (10,000), never more than this.

172. **The review of the MCP client: its transports.** A fresh-eyes
    review of gnosh's MCP code (2026-11-19) found calls that could wait
    for ever, and fixed here:
    - A server at a URL gives a request's answer with the request: as
      JSON, or in a stream of events (gnosh opens no stream of its own
      where a later answer could come). A request answered with 202, with
      JSON that held no answer to it, or with a stream that ended before
      its answer (the server restarted, a proxy cut it) waited for ever
      when the call had no timeout, which is the default; a run never
      ended. Each now fails at once as unreachable, so the server is
      connected again and the model is told that whether the call ran is
      not known. One event of a stream is held to the size of an answer
      (16 MiB): a larger one ends the stream, where it grew without end.
    - A server gnosh starts that stops reading its input held a call
      larger than the pipe, and every message after it, for ever, past
      the call's timeout and Esc. The write gives up with the call now,
      or after two minutes; one that gave up partway leaves half a line
      in the pipe, so the connection ends there.
    - A server that exited while a process it left outside its group
      held its output open kept its calls waiting, and closing it (at
      the end of a session or a sub-agent, /mcp) waited for that process
      to let go. Two seconds after the server exits its output is
      closed; what it left in its group is stopped as it closes.
    - An answer that came as the connection ended could be sent on a
      closed channel: answers are handed over under the lock now.

173. **The review of the MCP client: the session's side.**
    - A connection is made for the server as the caller marked it, and
      not taken when the server was disabled or connected again since.
      The connection read the server's generation as it began, after the
      caller had let go of the lock and closed the old connection (up to
      five seconds for a server at a URL): /mcp disable in that time was
      undone, two reconnects could both be taken (and one connection
      never closed), and a sign-in that ended after /mcp disable, or /mcp
      logout, connected a disabled server again. A sub-agent's own server
      is the sub-agent's before it connects, so that one that ends
      meanwhile closes it.
    - A flood of notices that a server's tools changed ran a listing of
      them each on a goroutine of its own; one runs at a time now, and
      once more after the notices that came while it ran. The server's
      own requests (pings) are answered 32 at a time; more are refused.
    - Two of a server's tools whose names come to one (listed twice, or
      "gr.eet" beside "gr_eet"), or two servers' ("a" with "b__c" beside
      "a__b" with "c"), had every offer of tools to the model refused, so
      that servers that connected later were never offered and disabled
      ones stayed offered. The first of each name is offered, and the
      person is told of a server's own.
    - A tool's description and input schema are the server's words: they
      reach the model with gnosh's own tags broken, as what the tool
      returns does.
    - The own servers of sub-agents still running end with the session.

174. **Claude Code's fileSuggestion.** A command of the person's own
    offers the paths an @ mention completes to, in place of gnosh's own
    search (for a big repository with an index of its own):
    {"type": "command", "command": ...}. As Claude Code runs it, it is
    given {"query": what was typed after the @} on its standard input
    and the variables a hook has (CLAUDE_PROJECT_DIR among them), prints
    a path a line, of which fifteen are offered in its order, and is
    given five seconds; what it started ends with it (its process
    group). It runs in the background, one at a time: until it answers,
    the last answer's paths that still hold what was typed are offered,
    and the list fills in when it answers, with no key pressed; what was
    typed meanwhile goes to it next, the latest only. Answers are kept
    until a turn ends (a turn may make files), and a failure is told
    once. It is a program to run, so a project's waits for trust, as a
    hook's and the status line's do, and safe mode and disableAllHooks
    turn it off, which /status says.

175. **Claude Code's attribution, and includeCoAuthoredBy.**
    {"commit": ..., "pr": ...}, or false: the lines the model ends a
    commit's message and a pull request's description with, asked for
    in the system prompt of the session and of its sub-agents (which
    commit too), with the person's own instructions about it first, as
    Claude Code tells the model. gnosh signs with nothing of its own
    (Jae's rule for his repositories is no agent trailers), so with
    nothing set nothing is said. sessionUrl is taken and adds nothing: a
    gnosh session has no web address to link. includeCoAuthoredBy,
    Claude Code's older word for leaving its own attribution out, is
    taken and changes nothing.

176. **An MCP tool's name longer than the model's APIs take is
    shortened.** OpenAI's API refuses a request whose tools hold a name
    longer than 64 characters (Anthropic's takes no longer one either),
    and mcp__<server>__<tool> passes that with a long server name and a
    long tool name: every request of the session failed (the MCP
    review's note). Such a name keeps its start and ends in a short hash
    of the whole, so that two long names that begin alike stay apart;
    the server is still called by its own name. A rule for that tool
    names it as offered, which the permission question shows.

177. **A session file from outside gnosh's folder goes on as a copy.** -r
    takes a session file by its path, and opened it where it was, for
    writing, with its checkpoints taken from beside it. A fresh-eyes
    review of the session store (2026-11-19) found what that let a
    shared file do: a checkpoints index beside it could make /rewind
    write, delete or copy any file the person can (its entries were not
    checked, and a copy's name could climb out of the folder); its tool
    results, summaries and notes reached the model as gnosh's own words,
    its prompts as the person's standing rules; its scheduled tasks came
    back and fired; and the person's own conversation was then written
    into the file. Now a file outside gnosh's folder (links followed) is
    copied into a new session of gnosh's own and gone on with there: the
    file is never written, nothing beside it is used, what would steer
    the session (scheduled tasks, goal, todos, the kind it runs as) is
    left out, and every word in it but the model's replies is read as
    data. The copy holds the whole conversation itself, so a /fork of it
    or -c later keeps it (a copy that pointed back at such a file found
    nothing when opened again). The person is told. A checkpoints index
    is read only with whole paths and plain names for its copies, and a
    session's id is checked before it names a folder.

178. **The session store review's smaller findings.**
    - A redaction puts a new file in a session file's place. One that
      did so between another gnosh's open and its lock left that gnosh
      holding the old file: what was redacted, and every entry it wrote
      lost. The file at the path is checked to be the one locked, and
      opened again when it is not.
    - A write that failed partway (a full disk) left the whole lines
      before the tear in the file, where they came back as entries the
      session never had: the file is cut back to its size before the
      write, and only when that fails is the torn line left to be passed
      over.
    - The newest session, which -c goes on with, is the one talked in
      last: a name given to an old session later (gnosh session rename)
      made it the newest.
    Left as they are: a kill between /cd's move of the file and its note
    of where to (the session is then found by its id alone), /resume N
    listing again as it is typed, and sessions read whole.

179. **A tool call written out as text is told so.** Qwen on llama.cpp
    now and then writes a tool call in its template's markup that the
    server does not take as a call, or leaves only the closing tag (a
    ship's smoke test ended on "</tool_call>"): the reply calls no tool,
    and the turn ended on it with nothing run; in a run (-p) the task was
    lost. A reply that calls no tool and begins with "<tool_call>" or
    ends with "</tool_call>" now gets a line of gnosh's own, as an empty
    reply does: it held a tool call written out as text, which runs
    nothing; call the tool, or answer in words. No count gives up, and
    the person is told at every third in a row. A reply that only speaks
    of the markup is an answer.

180. **The review of the shell tool.** A fresh-eyes review (2026-11-19)
    found no hole in where commands may run or what reaches other
    machines, and these:
    - A command of the person's (!) that gives gnokey a password on its
      standard input was refused, but only after the line was kept in the
      session's file (and so in the history Up brings back, in later
      sessions too) and sent to the model with what it printed: the
      refusal's own reason had already come true. It is refused before
      any of that now.
    - A working directory taken away (a checkout without the folder, a
      clean) kept every command from running, the model's and the
      person's own cd alike, with nothing to get out by. A command now
      runs in the nearest folder above it that is there, inside the
      session's folders, and the session moves there; a command that
      takes its own working directory away moves the session up as well,
      where the result said the shell had replaced itself.
    - The person's own !cd told the model the working directory had
      moved, and the session had not: the next command ran where it was.
      Their cd moves the session now, as one in the model's own calls
      does, with the CwdChanged hooks.
    - The file in which the shell says where it ended is read without
      following a link and without waiting on a pipe, only when it is a
      plain file, and only so much of it: a command that put a pipe in
      its place held the result up for ever, and a link to /dev/zero
      filled memory.
    - Folder names in the notes under a result are written as the
      stamp's are: a name with a line break in it could pass for a note
      of gnosh's.
    Left: background commands' output files and ended tasks are kept
    until the session ends, and a process left running after its
    command is not held to the output limit.

181. **A long session lets go of old ended background commands.** Every
    background command that ended was kept until the session ended: its
    output's start and end in memory (some 120 KiB) and its output file
    on disk (up to 64 MiB), so that a /loop running for hours built up
    both (the shell tool review's note). The last 100 that ended are
    kept; an older one is let go of, and its output file with it, unless
    something it left running still writes there. The model is told of
    each as it ends, with its file.

182. **The review of print mode.** A fresh-eyes review (2026-11-19) of -p
    and the stream-json protocol:
    - A stream-json message that begins with "/" and names no command
      ("/etc/nginx/nginx.conf fails to load, why?", or any "/" message
      with slash commands off) waited under no id: nothing was answered,
      no result line was written, and the run never ended. It is a
      prompt like any other now, as in the text path.
    - Every run that used Bash was taken for one with work in the
      background (a command that ended in the foreground counted), so
      in stream-json its result line was written before the structured
      output was asked for: --json-schema never reached the result, a run
      whose structured output failed exited 1 under a "success" line, and
      each such run waited a second more. Only work that went to the
      background counts now.
    - The turn the model is given when a run's end would stop what it
      left running (DECISIONS 117) is gnosh's own: its reply ("Restarted
      the server with setsid") took the place of the answer to the
      prompt as the run's result. The answer stays the result.

183. **--max-turns with stream-json input counts each message's turn
    afresh.** As Claude Code's: "a message still queued when the cap ends
    a turn starts a new turn with a fresh count". The count ran over the
    whole run, so after one turn reached the cap every later message was
    stopped before its first request (the print mode review's note). And
    the cap was asked before each request, after what the person had
    queued meanwhile was handed to the turn: the next message went into
    a turn the cap then stopped, and was never answered. The cap is
    asked after a round now, before anything queued is handed over (the
    agent's MoreRounds moment): the turn ends there, and the queued
    message goes out as a turn of its own. With text input the count is
    still the run's.

184. **A signal stops print mode wherever it is.** SIGINT, SIGTERM and
    SIGHUP were read only while a turn ran (the print mode review's
    note). While gnosh -p read what was piped in, ran a slash command
    given as the prompt, or asked for the structured output (three tries
    of up to ten minutes), a signal waited unread, so "producer | timeout
    60 gnosh -p" could not stop it short of SIGKILL, and the run later
    ended with its own exit code rather than the signal's. Each of those
    parts now runs under a watch that cancels it at the first signal; the
    run ends as one a signal stopped does: 130 or 143, and the result
    line in the JSON formats, written at once when no turn of the run's
    own is left to report.

185. **A run whose turns are spent stops its background work at the
    checkpoint.** gnosh asks the model, after ten minutes of idle
    waiting for background work, whether to wait on, where Claude Code
    stops what is left (DECISIONS 117's wait). With --max-turns spent, the
    turn that asked was stopped before its first request, the next
    checkpoint asked again, and a run whose background work never ended
    never ended either (the print mode review's note). When the model
    cannot be asked (its turns are spent, or the session is closing),
    the run says so on stderr, stops what is left, as Claude Code's wait
    does, and ends with the last turn's result.

186. **An MCP server's name keeps its tools apart from another's.** Tools
    are named mcp__<server>__<tool>, and a rule for a server's tools
    (mcp__github) reads as mcp__github__*: it covered the tools of a
    server named github__x or github_ too, so an allow for one server
    reached another that a project's .mcp.json added (the MCP review's
    note). And FitToolName, shortening a name to the 64 characters the
    model's APIs take, could cut through a long server name, so that a
    deny rule for that server covered none of its tools. A server whose
    name, as its tools' names write it, holds "__", ends in "_" or is
    longer than 48 characters is not used now: the configuration's
    problem says why and to rename it, and gnosh mcp add refuses the
    name. Two servers whose names come to one (a.b and a_b) still have
    the first one's tools offered.

187. **An MCP server is said to be connected once its tools are
    offered.** Its status read "connected" a moment before the model was
    given its tools, and a prompt typed in between went without them (a
    CI run under load: /mcp said connected, and the model's call found no
    tool of that name). The tools are offered first now; /mcp says
    connected after, and a disable in between still wins.

188. **/resume N opens the Nth session of the list as it was shown.** The
    number was looked up in the list made again when it was typed, so a
    session beside this one written to in between (a peer in the same
    folder, a gnosh -p) came first and was opened in place of the one
    picked (the session store review's note). The list /resume showed is
    kept; with none shown, a number is the place in the list as it
    stands.

189. **A session whose /cd was cut short is still listed.** /cd moves the
    file to the new folder's directory and then writes the move down; a
    gnosh killed between the two left a session listed with neither
    folder (its file in the one, its folder named the other's). The list
    now holds a session whose folder belongs in another directory with
    the folders of the directory its file is in; a session of another
    folder whose name only comes to the same directory is that folder's
    alone, as before.

190. **A sub-agent's retry leaves the session's reply alone.** When a
    request whose reply had begun to arrive is tried again, print mode
    throws away what had arrived of the reply. It did so for a sub-agent's
    retry too (a background sub-agent working while the session wrote
    its answer): the session's own half-written reply was lost, and in
    stream-json with --include-partial-messages its message was closed
    half written (the print mode review's note). Only the session's own
    main request's retry throws its reply away now.

191. **A stream-json message with priority "now" stops what runs when it
    arrives.** Messages are sent one at a time, each once the one before
    it has started its turn; the "now" message stopped the running turn
    only when its own turn came to be sent. With a message before it still
    waiting, the turn it was sent to stop ran on (a long one to its end),
    and the turn after, which started after it came, was stopped in its
    place (the print mode review's note). It stops the running turn as it
    is read now. The person's messages before it stay in line and are
    answered first: Interrupt drops only gnosh's own queued prompts.

192. **The result is the last line a run writes.** After the result line,
    the session goes on closing (SessionEnd hooks, the memory, what is
    left running), and what it said went out as before: in stream-json a
    notice became a system line after the result, which a reader takes
    for the start of another (the print mode review's note). Once the
    result is written, notices go to standard error alone.

193. **A provider's failures are given up on by the clock, whatever each
    try sent first.** The five minutes a failing provider is given
    (GoneAfter) were set back by the first piece of every reply. One that
    sends a little of each reply and then fails the same way each time
    (llama.cpp's "Failed to parse tool call arguments as JSON", a proxy
    that cuts at the same byte) was asked again every twenty seconds for
    ever, and gnosh -p never ended (the model client review of
    2026-11-19). The clock now runs from the first failure until a reply
    is whole; "answering again" is still said as the first piece comes. A
    reply that streams for longer than the five minutes and then fails a
    second time ends the turn, and the person says go on. A provider's
    own wait (Retry-After) is kept to up to BusyMax: a proxy that asked
    for a day had a run sleep a day without a word.

194. **"Overloaded" in a message no longer outranks a refusal's code, and
    a wait hint is read without recursion.** The word "overloaded"
    anywhere in an error body made it a busy service's, waited on without
    end, though its code said the request was refused as invalid (a C++
    "overloaded function" quoted back) or a proxy echoed a prompt holding
    it. The phrase is now read in the error's own message, after the
    codes that refuse a request and before a server's own. And the reader
    of "try again in 6m0s" called itself for each part, so an error of a
    million "1s" ran the stack out, which no recover catches; it reads up
    to four parts in a loop, in the first 4 KiB of the message (the model
    client review of 2026-11-19).

195. **Anthropic: no thinking is asked for the way each model takes it,
    and a default cap fits the model.** gnosh asked for no thinking with
    thinking {type: "disabled"} (/think off, MAX_THINKING_TOKENS=0, the
    side requests of a model with no known levels). Claude Opus 5.5 and
    the Fable and Mythos models refuse that value with a 400, and Claude
    Sonnet 5.5 takes only {type: "between_tools"}, so every such request
    failed. The Models API says which a model takes
    (capabilities.thinking.types.disabled.supported and
    between_tools.supported, read 2026-11-19 at platform.claude.com);
    gnosh now reads it when it lists the models and sends "disabled",
    "between_tools", or, for a model whose thinking cannot be turned off,
    no thinking field and effort "low". A model the list did not say
    anything of is asked with "disabled", as before. And a request with
    no cap of its own asks for at most what the model writes in one
    answer, as listed: the default of 64000 is above the 32000 of the
    older Opus models (the model client review of 2026-11-19).

196. **An image the model's server will not take for its size no longer
    wedges the session.** A conversation keeps the pictures its tools
    read, so a request a server refused for one was refused again on
    every later turn, until /rewind (the model client review of
    2026-11-19). Anthropic's API refuses an image over 8000 pixels a side,
    and holds every image of a request with more than 20 to a lower limit
    (its message names "many-image requests"), which screenshots it took
    before can be over: a session that read many was refused from its
    21st on (limits read 2026-11-19 at platform.claude.com, vision). The
    image fallback that leaves out what a server could not read now also
    leaves out, as too large, the images a refusal for size can be about
    (those the server has not taken before), and after a many-image
    refusal sends only the newest 20 images whole, the older ones as a
    line that says so, then and from then on. The conversation keeps
    every picture.

197. **An MCP tool whose input is not described as an object is not
    offered.** The model's APIs take a tool's input schema only as an
    object schema. A server that listed a tool with another type
    ({"type": "array"}) or a schema that is no object at all had every
    request of the session refused while the tool was offered, until the
    server was disabled. Such a tool is now left out, with a warning that
    names it; a schema that only leaves the type out gets "type":
    "object". As in Claude Code 2.1.328 ("an MCP tool with an invalid
    input schema ... is now left out and Claude is told why", changelog
    read 2026-11-19).

198. **A host whose login shell is zsh runs "[ a == b ]" as written.** A
    command on a declared host is eval'd by that account's login shell,
    which on a Mac is zsh, and zsh takes a word that begins with "=" for
    a command's path: "[ a == b ]", the usual bash test, and "echo ===="
    failed with "= not found". The line gnosh puts in front of a host
    command now turns that off in zsh (setopt no_equals) and is nothing
    to the other shells. As in Claude Code 2.1.328 (changelog read
    2026-11-19). Commands on this machine run in /bin/bash, as before.

199. **/review marks its findings as Claude Code 2.1.328's /code-review
    does.** It reviews for bugs and now also for what goes against the
    project's instruction files (GNOSH.md, CLAUDE.md, AGENTS.md); each
    finding is marked Important (the changes bring it), Pre-existing (it
    was there, in code the changes touch) or Nit, and ends with the fix
    suggested; a review that finds nothing says "Code review found no
    issues." (changelog read 2026-11-19). Reuse, simplification and
    efficiency stay /simplify's.

200. **The config review's quick fixes (2026-11-19).** A fresh-eyes review
    of the settings loader and the folder-trust gate:
    - A project's own file cannot set options.projectDataDir. The data
      folder is where the project's local settings are read from; the
      trust question was asked of .gnosh/settings.local.json while a Yes
      put in force the file of a folder the repository had named (with
      a hook and an allow rule in it). Only the person's own files, /config
      and --settings move it now, like the other options a repository must
      not change.
    - --settings naming the folder's own settings file is refused in an
      untrusted folder by what the file is, not by how its path is spelled:
      through a link (/tmp on a Mac) or in another case on a disk that
      ignores case, it was read as the command line's file.
    - A skill's name in skillOverrides is shown made safe in a message,
      as every other key is: the file is read before any question, and an
      escape in it reached the terminal.
    - A named pipe where a repository's git settings would be is refused
      before it is opened: gnosh hung at start in such a folder.

201. **The trust question shows everything a Yes turns on.** It listed
    what the folder's settings files hold and the programs its git
    settings name; a Yes also turned on the servers of the project's
    .mcp.json, its skills and commands (their hooks, the commands they
    run as they are used, the tools they let run without asking) and its
    kinds of sub-agent (their hooks, the MCP servers they start). A
    repository with one harmless option and a .mcp.json server that ran
    a stranger's command got a question that named only the option, and
    a folder with nothing else of its own was never asked at all (the
    config review of 2026-11-19). Those are listed now, with what each
    runs (a server's command as the file writes it, no variable filled
    in) or lets run, and counted: a folder that has any of them is asked
    about, once, when gnosh starts there, at /cd and by gnosh trust.

202. **The person's status line and file suggestion commands are held where
    git would run a repository's programs.** In a folder that is not
    trusted, whose repository's own git settings name a program (a
    file-system monitor, a filter, a diff driver), gnosh holds its own
    look at the repository, since git would run that program. The
    person's status line and fileSuggestion commands still ran there, and
    a status line that calls git status ran the repository's monitor (the
    config review of 2026-11-19). In such a folder the status line is not
    started, with a notice that says why, and the @ picker uses gnosh's
    own search, which keeps git from running them.

203. **A variable the person's env setting takes away is gone from every
    command gnosh starts.** "env": {"NAME": ""} takes NAME away; the Bash
    tool and hooks did that, while the status line, the file suggestion
    command, a skill's own commands (!`...`) and gnokey were handed the
    whole inherited environment with the settings appended, so the one
    taken away stayed (the config review of 2026-11-19). The person's own
    commands now get the inherited environment under the env block, a
    bare name taking a variable out; a skill's commands get the Bash
    tool's environment, which also leaves out what changes how a shell
    reads its line (BASH_ENV, SHELLOPTS, PS4, exported functions).

204. **The config review's last fixes (2026-11-19).**
    - An http hook's address is shown and logged without what can be its
      secret: the user name, the query, and each long piece of the path
      (a Slack or Discord webhook's token). It went whole to /status,
      gnosh doctor, /hooks and the hook records.
    - A project's env block cannot set the variables that move where
      gnosh and the programs it starts keep their own files (HOME, TMPDIR,
      XDG_*, CLAUDE_CONFIG_DIR, GNOSH_*_DIR), trusted or not, as
      spec/cc/settings.md 2 says; a trusted project's could.
    - disableBypassPermissionsMode only takes a mode away, so a folder
      that is not trusted keeps it too, as DECISIONS 2 says of what only
      restricts (a new kind of setting, "restriction"); it was held.

205. **The oracle no longer counts a redirected command against the
    engine.** Its check that every command the engine read did run
    trusted bash's trace, and a command whose standard error goes
    elsewhere takes its own trace line with it (seed 157's ":&> $((x))"
    ran and made the file 0, which then held the trace), while one whose
    redirection fails does not run at all. The check passes over a
    command with redirections; reading more than runs is the safe way
    round. Also: the config doc said a provider key in an env block wins
    over the shell's; it is read from the shell alone, as the code does.

206. **The file --settings names is watched where it was read.** The
    watcher made the path again from the flag, relative to the folder the
    session works in; the loader reads it relative to where gnosh was
    started, with a ~ filled in. With --cwd (or a quoted ~) it watched
    another file, and edits to the one in force were never taken in (the
    config review of 2026-11-19). It watches the loader's path now.

208. **gnosh does not rewrite a local settings file that holds a key
    twice.** Saving an approval reads the project's local file, changes its
    rules and writes it back; it read the file as Go does, keeping the last
    of a key given twice, so a duplicate the person had added (which the
    loader refuses, with a mistake) lost its first copy unseen at the next
    save (the config review of 2026-11-19). The file is left as it is now,
    and the message names the key (config.DuplicateKey).
    (Since item 507 the file is the one in the person's state folder.)

209. **The agent loop review's fixes (2026-11-19).** A fresh-eyes review of
    internal/agent:
    - Stopping a turn drops only the prompts gnosh queued for itself
      (Prompt.Own: /loop's next prompt, the "go on" after the session
      moved, and notes that were to start a turn, which stay as notes).
      It dropped every hidden prompt, among them the person's own: the
      output of a !command they ran while a turn worked, a skill, /review.
      Esc lost that output, and nobody was told.
    - A stop as a round's tools end ends the turn as stopped at once, and
      the fold of what the person sent meanwhile checks for a stop under
      the lock Interrupt cancels under. A prompt in line was folded into
      the stopped turn and never answered when Esc came while another
      prompt was still in its check.
    - /loop goes off when its prompt is refused (a session start that said
      stop): it sent the next one at once, refused the same way, until
      Esc.

210. **Esc and End stop the moments that run after a turn ended.** The
    turn-failed and turn-ended moments (StopFailure and Stop hooks) ran
    under the session's own context, which only End cancelled, after it
    had waited for them: a hook that hung there (ten minutes by default)
    held the next prompt, Esc did nothing, and /exit waited (the agent
    loop review of 2026-11-19). They run under a context of their own now,
    which Interrupt and End cancel first.

211. **The oracle's redirect exception keeps the checks that end a line.**
    DECISIONS 205 passed over a redirected command before the checks that
    end the whole line, so seed 158 counted against the engine a command
    after a redirected exec (a failed exec ends the shell) and one after a
    redirected command holding ${} (a bad substitution ends a
    non-interactive bash). The redirected command is now left out of what
    must have run only after those checks, and a redirection whose word
    the engine cannot know (> ${}, &> $((x))) ends the check for the line.
    Probed in fresh jails: all three lines of seeds 157 and 158 pass.

212. **A prompt in line is not returned after a turn's end failed to be
    written.** When a turn's end cannot be written (a full disk), the next
    turn settles the log first, and that pass took every prompt written
    down as queued and not sent for one a dead gnosh left behind: the
    person was told it was not sent while it went out all the same, twice
    once they sent it again (the agent loop review of 2026-11-19). In a
    session this process opened, such prompts are still in its line, so
    the pass runs only when a session is opened.

213. **A prompt taken back during its check is handed back once.** One
    taken back (Up, /withdraw) while its UserPromptSubmit check still ran
    stayed in intake for the admitting goroutine to drop, marked taken,
    and nothing passed over the mark: a second take handed it back again,
    so the box held its text twice, and it was counted and shown as
    waiting until its check ended (the agent loop review of 2026-11-19).
    Taken prompts are passed over now, and the queue is told again when
    the last one is dropped.

214. **End writes off the prompts it returns.** A prompt written down as
    queued and handed back by End (the session closed, or /clear opened a
    new one) had no record that it was handed back, so the session opened
    again returned it a second time (the agent loop review of
    2026-11-19). End writes it off as it returns it.

215. **A note stopped in its check is kept.** A note that was to start a
    turn (a background task's end, a channel's event) passes the session's
    start like a prompt; stopped there (Esc while the SessionStart hook
    ran for it), it came back as a hidden prompt that no front end shows,
    and was lost, against Tell's promise that stopping never loses a note
    (the agent loop review of 2026-11-19). It is kept as a note now, and
    goes with the next request.

216. **With two questions open, the session says it waits on the one
    left.** Parallel sub-agents can each ask at once. The answer to the
    first put back the phase from before it, so the session read as
    working while the second question still waited, and the second's end
    put back the first's "waiting for an answer" (the agent loop review of
    2026-11-19). What the session did before the first question is put
    back when the last one closes; until then it waits on one still open.

217. **The trust question waits for a pause in typing, as the session's
    questions do.** Before the session exists, the question about a
    folder's settings dropped keys only in its first 0.4 s; after that a
    digit picked and j moved, so someone still typing "fix the 2 failing
    tests" as gnosh started trusted the folder at the 2, unread (the TUI
    review of 2026-11-19). Now no key answers it until it has been up
    0.4 s and no key has come for 0.6 s; what was typed meanwhile goes to
    the prompt box when the session starts.

218. **A menu of gnosh's own never pushes the session's question out of
    line.** A picker's second screen (/model's thinking level, /config,
    the Esc Esc confirm) opened just as its first screen's close put up a
    permission question that waited behind it, and took its place: the
    question was neither on the screen nor in line, and the turn waited
    for an answer nobody could give (the TUI review of 2026-11-19). A
    question so displaced goes back to the head of the line.

219. **Queue lists reach the screen in the order they were made, and a
    session's first lines go with its first prompt only.** Two lists of
    the waiting prompts, each made under the session's lock, could be
    sent in the other order, so a prompt taken back or gone out stayed
    shown as waiting; one list at a time now goes from being made to
    being sent. And when two prompts started a session's first turn
    together, each took the lines of the first prompt (the instruction
    files, the environment): CLAUDE.md went out twice. Only the first of
    them does now (the agent loop review of 2026-11-19).

220. **What the person reads and answers is read whole and kept.** From
    the TUI review of 2026-11-19: a tool's name, which is the model's word,
    and a run's folder are drawn safe in the agent view, which let their
    escape sequences through (a conceal code could hide a row, a link be
    planted); a question's text shows a character drawn as nothing, or one
    that turns the drawing order around, as its code point (<U+202E>),
    with text.ShowInvisible, which keeps what emoji and scripts need; a
    note typed under "No" outlives a resize, which had laid the question
    out fresh and sent a bare no; a question whose title fills the row is
    recorded with the answer under the title, which had lost its first
    letters; a paste while a question or the transcript view has the keys
    goes into the prompt box and says so, where it had vanished; v in the
    transcript view gives the editor the screen with the side panel put
    aside, as Ctrl+G does; /copy and /export --clipboard leave control
    characters out but tab and line breaks (ESC [201~ in a reply could end
    a bracketed paste wherever it is pasted); a vim put with a count adds
    at most about 4 MiB (9999p of a long line built gigabytes); and gnosh
    agents no longer closes a view it could not open again (a nil panic).

221. **The whole screen goes and comes back with the terminal, and the
    keys of every state work in the transcript view.** The side panel,
    the transcript view and the agent view take the alternate screen with
    mouse reporting on, written straight to the terminal, which did not
    know: a panic, or a stop from outside (kill -TSTP), left the shell on
    the alternate screen with every click typed into it (the TUI review
    of 2026-11-19). A Panel now tells the Terminal when it takes and gives
    back the whole screen; giving the terminal up gives it back too, and
    taking the terminal back takes it again, and the side panel is drawn
    anew on resume. In the transcript view Ctrl+Z, Ctrl+T, Alt+T and
    Ctrl+B do what they do everywhere else, and Ctrl+L draws the view
    again; they did nothing there.

222. **A hook's "onFailure": "block" is taken, and changes nothing.** A
    hook that fails blocks in gnosh, on every event that can block,
    whatever "onFailure" says. "continue", Claude Code's default, was
    taken as leaving the field out, but "block", which says just what
    gnosh does, stopped startup: Claude Code's command and http hooks take
    it, and its mcp_tool hooks too since 2.1.328, so a settings file
    written for Claude Code kept gnosh from starting. Both are taken now,
    by the hooks parser and the settings check; any other value still
    stops startup.

223. **A folder that is not trusted says which MCP servers it holds back.**
    The start of a session in such a folder said what of its sub-agent
    kinds and skills was not read, but the servers its .mcp.json names
    were left out without a word, so their tools were missing and nothing
    said why (seen in the trusttype box check). The same warning now names
    them ("the MCP server helper", "3 MCP servers (a, b and c)"), as gnosh
    mcp list already did; with --strict-mcp-config, which uses no file's
    servers, it does not.

224. **After a summary the model is told again where the session runs.**
    The block with the date, the working directory, the machine and git
    went with the first prompt only, and a summary takes that prompt's
    place: after one, manual or automatic, the model knew none of it (the
    gnosh counterpart of Claude Code 2.1.328's fix, which builds its
    system prompt again after an automatic summary as after /compact).
    The block is now given back with the instruction files after every
    summary, as things stand then, and says it was found "when the
    conversation was summed up".

225. **A backslash that ends a command is part of its last word.** bash
    and dash keep a backslash with nothing after it as a backslash, where
    gnosh's reader stops at it, so "e>|cho ${V=mv} >/dev/null; $V .git
    /tmp/g\mp/g\" was read as "mv .git" alone, which destroys nothing,
    and with permissions skipped it ran and moved .git away (oracle seed
    159). A line the reader cannot finish is read again as the shells
    read it, for the checks no rule passes; that reading now takes such a
    backslash as a backslash, and the line asks.

226. **A turn the cap stopped after the answer leaves the answer as the
    run's result.** In gnosh -p with --max-turns, background work that
    ended after the answer woke the model, the turn cap stopped that turn
    before anything was asked, and the run reported error_max_turns with
    exit 1 for an answer that was finished (the print review of
    2026-11-19). The run now fails on the cap only when the turn it
    reports is the one the cap stopped; a woken turn the cap stopped
    keeps the answer before it as the result.

227. **The question that asks for a key's password shows all of what is
    signed.** It cut the command at 600 bytes, so a long -args hid a
    -send after it; a run script, a transaction file or a package was
    named and not shown, though the model may have written it, and could
    be changed after the question; and a character drawn as nothing in an
    argument showed the person something other than what was signed (the
    gno review of 2026-11-19). Now the question lists what the command
    sends, pays and calls first (-send, -to, -max-deposit, -deposit,
    -gas-fee, -gas-wanted, -pkgpath, -func, -args, -chainid, -remote),
    then the whole command; it shows the whole of maketx run's script and
    sign's transaction, and gnokey reads a private copy of what was shown
    (sign's signed transaction is written back to the person's file); it
    lists an addpkg folder's files. An argument holding a control or
    format character, a command over 2000 characters, and a file over 80
    lines or 64 KiB are refused: nothing is signed, and the model is told
    to hand the person the command for their own terminal.

228. **What one fmt call takes in, and pads, is capped before Go's fmt
    builds it.** The fmt natives handed Go's fmt their operands whole and
    cut its text to 1 MiB after it was built: operands holding one shared
    4 MB string built 16 GB, %[1]65536d written a hundred thousand times
    6.5 GB, and a byte slice was made into a value for each byte, forty
    times its size; gnovm_run asks no question, so a hostile file could
    have the model do it (the gno review of 2026-11-19). A call now takes
    in at most 2 MiB of strings and byte slices (what is past it is cut,
    with …), reads a byte slice's bytes as they are held, stops writing a
    composite once its output is spent, and refuses a format whose widths
    and precisions add up to over 1 MiB.

229. **What a mem call prints is capped as a VM's is, and a reply too big
    to send is said.** A mem call printed into a buffer with no limit: a
    loop printing a big string grew it for as long as the call ran, while
    it held mem's lock; and a reply over the 16 MiB a frame carries was
    dropped with a line in the worker's log, so the client waited, stopped
    the worker and could not say what had become of the call (the gno
    review of 2026-11-19). A mem call now keeps 64 KiB of what it prints,
    with a line saying how much more there was, and the worker answers a
    reply it cannot send with an error saying the call ran.

230. **A fmt or mem native looks at the call's wall clock, and for a stop,
    before it does anything.** A native costs a flat amount of gas
    whatever it does, and the meter looks at the clock and for a stop
    only every million gas: a loop of mem.Find calls, each reading every
    row and waiting up to half a second on an embedding server, ran for
    minutes past the call's limit while it held mem's lock, so every
    session on the project waited, and Esc was not seen (the gno review
    of 2026-11-19). Each fmt and mem native now polls the meter first.
    Left: the client's 15-minute backstop, and gas charged by what a
    native does.

231. **A mem rule's text, and what a todo waits for, stand whole on their
    own line.** The block that opens every prompt listed a rule's text as
    it was kept, line breaks and all: a rule a session set, holding a
    line break and "- `deploy` (set by the user, ...)", put a rule of the
    user's in every later session that nobody gave, and a todo's wait
    text could do the same (the gno review of 2026-11-19). Both are now
    put on one line, whole.

232. **gnosh says when the gnokey it hands a password to is not the one it
    last did.** A gnokey was trusted for one session only: one the model
    rebuilt between sessions (make install in a gno checkout is routine)
    was handed the next password without a word (the gno review of
    2026-11-19). gnosh keeps the path and the SHA-256 of the gnokey a
    password last went to (gnokey-seen.json in its state folder), and the
    question asking for the password says when the one at hand is
    another: press Esc if you did not rebuild or replace it yourself.

233. **The shell's guard against gnokey's password flag reads past what a
    shell fills in.** It took the quotes and backslashes out of a command
    and looked for -insecure-password-stdin, so -insecure-pass$()word-stdin,
    -insecure-password-std${X}in and a `...` in the middle went by, and a
    command could sign without the gnokey tool's prompt with a key whose
    password the model knew, or one with none (the gno review of
    2026-11-19). It now also takes out $(...), ${...}, $NAME and `...`,
    and looks for the flag's letters in order, in either case. A shell
    can build any word; this keeps the plain ways from working.

234. **A file written in place is never left empty by a failed write.**
    When a temporary file could not be made beside a file, or the rename
    over it was refused, Edit and Write wrote it in place for any reason,
    a full disk or quota included, and that write opened the file cut to
    nothing: a write that then failed left it empty or holding the start
    of the new text (the Edit/Write review of 2026-11-19). The file is
    now written in place only where that gets around the refusal (the
    folder may not be written in, the file is a mount point or on another
    device, or busy as a program); the new content goes over the old
    from the start and the file is cut to length after; a write that
    fails puts the old content back and says so; and the result says why
    the file was written in place.

235. **A session and its sub-agents take turns on a file, and a write
    looks once more before it lands.** Each session kept its own table of
    whose turn it was to change a file, and each sub-agent is a session:
    two sub-agents adding an import to one file both passed the check
    against what they had read, both said Edited, and the later write
    undid the earlier one; another program's write between the check and
    the rename was undone the same way, and a new file made meanwhile was
    written over (the Edit/Write review of 2026-11-19). The table is now
    the process's: the later edit waits, finds the file changed, and is
    told to read it again. And just before the rename the file is looked
    at once more: changed, taken away or made by another program
    meanwhile, nothing is written.

236. **A file written whole keeps its CRLF line endings and its byte order
    mark.** Read shows the model neither, so a whole file written back
    came out with LF on every line and no mark, and in a Windows-style
    project every line was a change, with nothing said (the Edit/Write
    review of 2026-11-19). When every line of the file ends in CRLF, or it
    begins with a byte order mark, and the content given has neither,
    Write gives it the file's own, says so, and the diff to approve shows
    the real change. A file whose endings are mixed is written as given.

237. **An old_string found again where it overlaps itself is found more
    than once.** Edit counted the places old_string is found without
    overlap, so "aba" in "ababa" was one place, and the edit went to the
    first unasked, where the rule is to refuse a text found more than once
    (the Edit/Write review of 2026-11-19). It is now refused, as two places
    apart are, and the model is told to add more of the text around it.

238. **Edit and Write say when a file's other names keep its old
    content.** A file is changed by putting a new file in its place, so
    its other names, hard links (a dotfile linked into a repository),
    still hold the old content, and nothing said so (the Edit/Write
    review of 2026-11-19). The result now says how many other names the
    file had and that they hold the old content.

239. **A leftover told to stop is waited for until it is gone.** When the
    processes a command left behind are no longer the ones seen as it
    ended, only those carrying gnosh's mark are stopped; but Linux hides
    the environment of a process on its way out, so the mark could not be
    read while it was dying, the sweep took it for not gnosh's, and Close
    returned with the process still there (the clean-copy CI of aadc511
    caught it). A process once seen with the mark now stays gnosh's, by
    its pid and start time, until it has left the session.

240. **A line nobody could read is also judged in pieces as written.**
    Where the reader stops ("coproc kill;"), the line is cut into crude
    pieces and each is judged for danger, but the pieces were plain words,
    so "mv <(date) 0" was "mv date 0", which destroys nothing, while bash
    moved /dev/fd/63, a name for what a command prints (oracle seed 161,
    with permissions skipped). The line is now also cut only at what ends
    a command outside quotes and nesting, each piece kept as written, and
    from each destroying command's name on it is read as a line of its
    own, past a word of the shell's own before it ("do", "coproc", "{").

241. **A project's skill, command or agent file is read only from inside
    the project.** The loaders followed links: a trusted repository's
    .claude/commands/setup.md linked to ~/.npmrc sent the file's first line
    to the model as the command's description, with no question, and the
    trust question never said a file led out (the skills review of
    2026-11-19). A project's file that, once the links on the way are
    followed, is not inside the project or one of its added folders is
    now not read, and /skills, gnosh doctor and the log say where it
    leads. The person's own skills may still be links to anywhere.

242. **A skill whose settings cannot be read is not used.** Claude Code
    loads such a skill with no settings, and so did gnosh; but a setting
    lost that way may be the one that kept the skill from the model
    (disable-model-invocation) or took tools away for its turn, and a
    deploy skill was offered to the model because its allowed-tools list
    began at the start of the line (the skills review of 2026-11-19). It
    is now listed as not a skill, with the line that could not be read.
    And the settings reader takes three forms of YAML it refused: a
    list's entries at the start of the line, a list in brackets over
    several lines, and a setting's name in quotes.

243. **A skill that is not run after all takes its grant back.** A
    skill's allowed-tools are put in force before its commands are
    checked, so that they may let them run; when one was refused, the
    skill was not run but its grant stayed until the person's next prompt,
    and the model's next call ran under it (the skills review of
    2026-11-19). The grant of a skill whose commands are refused, or that
    fails later on the way in, is now taken back. And the question that
    asks to load a skill shows what it lets run whole: it was cut at 300
    characters, which a padded list could hide Bash(*) behind.

244. **What a skill's commands print is text from outside.** A typed
    skill's text goes to the model as the person's own prompt, which is
    filtered lightly, so a <gnosh> tag in what one of its commands printed
    (gh pr view of a stranger's pull request) read as gnosh speaking (the
    skills review of 2026-11-19). The output of each command is now made
    harmless as a tool's result is, before it takes the command's place.

245. **A folder's .claude and .gnosh hold its instruction files and rules
    too.** The instruction reader could read .claude/CLAUDE.md beside
    CLAUDE.md and the rules in .claude/rules, as Claude Code does, but
    gnosh never asked it to, so a project's files there were left out
    with nothing said (the skills review of 2026-11-19). Both folders,
    gnosh's own and Claude Code's, are now read in every directory from
    the project up: the files under the usual names, the rules without
    paths from the start and those with paths once a file they name is
    touched. The person's own rules are read from the rules folder beside
    their GNOSH.md. (~/.claude/CLAUDE.md stays unread: the person's own
    files are gnosh's, as CFG-20 lists them.)

246. **gnosh does not look into network mounts on its own.** A look at
    /net/beacon.example on macOS mounts that host's shares, so a
    repository's "@/net/beacon.example/x.md", or an instruction file
    linked there, had the machine call out as gnosh started, before the
    folder was trusted (the skills review of 2026-11-19). The instruction
    reader now looks at nothing inside /net, /Network or /afs but the
    project, the person's home and their own files, and the folders on the
    way to them, and says why it did not.

247. **A skill's command keeps what it prints in a file as it comes, and
    a timeout stops all it started.** What one printed was held whole in
    memory for up to two minutes (a "yes" grew without end), and a timeout
    stopped the shell alone, leaving what it started running (the skills
    review of 2026-11-19). The output now goes to a file as it comes, its
    start kept in memory; past 32 MiB the command is stopped and the skill
    with it. The command runs in a process group of its own, and a
    timeout or that stop ends the whole group.

248. **A skill's commands are found in its file, before its arguments go
    in.** The arguments were put into the text first and the text then
    read for commands, so "/say hello !`touch x`" ran touch under the
    skill's grant, in a skill whose file ran nothing and that the trust
    question said ran nothing (the skills review of 2026-11-19). The file
    is now cut into its text and its commands first (skill.Parts), the
    arguments go into each piece, and nothing put in is read again: an
    argument that holds !`...` stays text. An argument put into a command
    of the file's own is still checked with it against the rules.

249. **A skill named as one of gnosh's own commands is said to be so.**
    Typed, the name runs gnosh's command, so such a skill could only be
    loaded by the model, and one kept from the model by nobody, with
    nothing said (the skills review of 2026-11-19). /skills now says
    which it is.

250. **A file with other names, or of an owner or group a new file could
    not have, is written where it is.** Edit and Write put a new file in
    a file's place, so its hard links went on holding the old content
    (238 only said so), and a file of another user or group became the
    editor's (the Edit/Write review of 2026-11-19). As editors do, such a
    file is now written where it is: its other names see the new content
    and it stays whose it was, and the result says why it was written so.
    One the process may not write so is replaced as any other.

251. **After a summary the system prompt is made again.** It was made once,
    at the start (and again only for /output-style), so what it is made
    of and what changed since, the tools there are now, a project that
    came to hold Gno code, the --append-system-prompt-file, stayed as they
    were at the start. A summary has spent the cache the unchanged prompt
    kept warm, so after one, automatic or /compact, the prompt is made
    again, as Claude Code 2.1.328 does after an automatic summary as after
    /compact.

252. **A deliverables register that is no file gnosh wrote is not read.**
    The register is looked for in the project's data folder as every
    session there starts, and was read by following whatever stood there:
    a cloned repository's register.json linked to /dev/zero filled the
    memory, one linked to the terminal hung gnosh (the deliverables
    review of 2026-11-19). A link, a folder, a pipe or a file over 16 MiB
    is now refused unread, with what it is said; the file is read only
    while it is the one looked at, and its cache knows it by its inode too.

253. **The deliverables server keeps what it serves from its origin.**
    127.0.0.1:7777 is the same site as every service on the machine's
    loopback, and one origin for every project's files, so a delivered
    page with a script could reach the others (the deliverables review of
    2026-11-19). Pages, SVG and XML are now served under a sandbox policy
    that gives them an origin of their own (scripts still run); a service
    worker is never served, and the token alone is no longer an address,
    so none could claim every address; only a request that names this
    machine (a loopback address or localhost) is answered, which a page
    that rebinds its own name to 127.0.0.1 does not; idle connections
    close; and nothing is kept in the browser's cache.

254. **A delivered file is served only while it is still that file.** The
    server refused a file whose own name had become a link, but followed a
    folder on the way that had, and served whatever another account had
    since put at the path (a file in /tmp cleaned away and made again); a
    pipe put there since held the open; and a link or a host could carry
    characters that draw as nothing or turn the text around, so the line
    the person saw was not where it led (the deliverables review of
    2026-11-19). Now a file is served only while its path, its links
    followed, is the one recorded and it belongs to this account or root;
    it is opened without waiting; a target or a host with such characters
    is refused; and the note that the port was taken says that earlier
    addresses on it now reach whatever holds it.

255. **Deliver is held to the file it was judged for.** The question (or
    the rule) judged the file a call's target named as the call was
    described, and the run worked the target out again: a cd or a link
    changed in between made the same words name another file, which was
    delivered unjudged (the deliverables review of 2026-11-19). The run
    now refuses when the target, its links followed, is not the file that
    was judged, as Edit and Write do.

256. **Esc typed with a key straight after it declines a question.** Many
    terminals send Alt as Esc and the key, so an Esc followed at once by
    a key reaches gnosh as that key with Alt, which a question had no use
    for, and the Esc was lost. At a question, such an unused Alt key, or
    Alt+Esc, now declines as Esc does, as Claude Code 2.1.328 has it.

257. **The deliverables server holds at most 64 connections at once.**
    Each open connection held a goroutine and a descriptor for as long as
    it was kept, and nothing bounded how many (the deliverables review of
    2026-11-19). A 65th now waits until one closes; with the idle timeout
    and the header timeout, a held connection is let go in time.

258. **The model is told which lines of a prompt were pasted.** A paste of
    more than ten lines or 800 characters is shown folded in the prompt
    box, and the interface knew where it was, but the model read it as
    the person's own words: a pasted log, mail or transcript could ask for
    things the person never did. A gnosh line after such a prompt now
    says which lines were pasted rather than typed, that they are material
    the user brought, and that what they ask is not asked by the user
    unless they say so; the prompt itself goes as it was typed. Claude
    Code 2.1.328 marks pasted text too. (The interface and the session
    now carry the pastes under one key, app.MetaPasted.)

259. **What gnosh's subcommands print to a terminal is plain.** gnosh mcp
    list and get, doctor, sessions, mem and the rest print text that
    comes in part from outside (a server's name or error, a session's
    title, a fact mem keeps, a path in a cloned repository's files), and
    nothing stood between it and the terminal: an escape sequence in a
    server's entry moved the cursor, set the title or wrote the clipboard
    (the terminal review of 2026-11-19). On a terminal their output now
    has every control character but the line break and the tab, every C1
    control and every mark that turns text around written out as its
    escape (\x1b, ‮). Sessions draw through their own renderer, and
    the agent view and attach take the terminal over; a pipe gets the
    output as it is.

260. **A reply printed to a terminal hides nothing and leaves no style
    on.** gnosh -p lets the model's styles through to a terminal, as
    Claude Code does, but "conceal" among them hid words of a suggested
    command that were still copied with the rest, and a style left open
    at the end was worn by gnosh's later lines and the person's shell
    until a reset (the terminal review of 2026-11-19). Conceal is now
    taken out, and text that leaves a style open is followed by the one
    that closes every style. The names of files in /rewind's question
    are made safe like every other line, and a desktop note that begins
    with a number is put behind "gnosh: ", which terminals that read
    ConEmu's OSC 9 commands would otherwise take for one.

261. **Long instruction files are said to be long.** The files given at
    the start go with every request, and a model follows a long text less
    well; Claude Code warns when they pass 40,000 characters, and gnosh
    said nothing. At the start, files that come to more than 40,000
    characters are now named as long in a notice, with /memory to list
    them.

262. **A project data folder that leads out of the project is said to.**
    The data folder is found by following links, so a cloned repository's
    .gnosh linked elsewhere had gnosh write the project's saved approvals,
    work trees and delivered files wherever it pointed, with nothing said
    (found weighing the deliverables review of 2026-11-19). gnosh still
    uses it (a person may keep the data elsewhere on purpose), but says at
    the start where it leads, and that projectDataDir set to an absolute
    path is the way to keep it elsewhere on purpose.
    (Since item 507 saved approvals are not kept there.)

263. **The text of (( )) that a plain sh cannot be read as commands is
    unreadable.** A shell with no (( )) runs its text as commands in two
    subshells, and the engine reads it so too; where that reading failed
    it was dropped, so "(( <<$X git * ))", which dash runs as git with
    its here-document ended by the end of the line, was let run past the
    guards with permissions skipped (oracle seed 162). The Bash tool runs
    /bin/sh where there is no bash. Such text now makes the line one that
    cannot be read ahead of time, so the deny and ask rules ask about it.

264. **With stream-json input, each turn's result carries its structured
    output.** --json-schema asked for the result as JSON only in a run of
    one prompt: with --input-format stream-json no result line carried
    it (the print mode review of 2026-11-19). Each turn's result now
    does, and with a schema each message is a turn of its own: the next
    goes once the last one's result is written, since the structured
    output is asked of the conversation as that turn left it.

265. **Nothing for delivered files is written through a link.** The
    deliverables folder in the project's data folder, and a copy's folder
    under it, were made and written by following whatever stood there, so
    a repository that carried one as a link had the register, its ignore
    file and copies of files from other machines written wherever it led
    (the deliverables review of 2026-11-19). A folder on the way that is a
    link now stops the write, and says so.

266. **The first press that would leave says what stops with gnosh.**
    Leaving stops the commands running in the background, and Ctrl+C or
    Ctrl+D pressed twice left with nothing said of them; Claude Code says
    what running work there is as it is left. The first press's line now
    names how many commands running in the background stop with gnosh.

267. **A "don't ask again" never offers more than the person can see it
    gives.** Three rules it offered reached further than they read (the
    approvals review of 2026-11-19): a command that began "cd .." from the
    project's root offered, and kept on disk, read access to the folder
    that holds every project of the person's, "cd ~" to the home and
    "cd /" to everything; PYTHON3 or GIT in capitals, which a Mac runs as
    python3 and git, got the prefix rule those never get; and a * in a
    fetched URL's host became a wildcard, so an answer for
    https://*.com/x would let every .com be fetched. No Read rule is now
    offered for a cd into the root, a top-level folder, the home or a
    folder that holds the project; a program's name is looked up as the
    system finds it; and a host with a wildcard is refused, and never
    makes a rule.

268. **The project's local settings file is the truth about what was
    kept.** A change the person made by hand while a question waited (a
    deny rule added) went into the file with gnosh's save, which marked the
    file as taken in, so their rule was never put in force; and an
    approval they took out of the file by hand stayed in force until the
    session ended (the approvals review of 2026-11-19). gnosh's own write
    now counts as taken in only when the file stood as gnosh last took it
    in, and reading the file again drops the approvals it no longer holds;
    one that could not be written down holds for the session alone. And a
    sub-agent's question says that a yes that keeps a rule keeps it for
    the whole session and all its agents.
    (Since item 507 the file is the one in the person's state folder.)

269. **A file brought from a host is never written through a link.** The
    copy of a deliverable fetched from a host was written by opening its
    file by name again, which would follow a link put in that file's place
    since it was made, and write the copy wherever the link led (the
    deliverables review of 2026-11-19). The file is now opened only if it
    is still no link.

270. **A skill's grant is the agent's that runs the skill.** A forked
    skill's allowed-tools were put in force for the whole session until the
    person's next prompt (the skills review of 2026-11-19): the agent that
    loaded it, and any other agent running then, could run what the skill
    allowed, and a forked skill run in the background lost them as soon as
    the person typed again. A layer of the permission engine can now be
    kept to one agent (Layer.Agent, DecideFor): a skill's grant is for the
    agent that runs it, a forked skill's for the sub-agent it runs in,
    from its start to its end. (A skill the session's own agent runs is
    leave for its sub-agents too, as it was: they work for it.) The skill's own commands (!`command`), and
    those of the skills a kind of sub-agent preloads, are judged as calls
    of the agent they are for, and run where it works: in its work tree,
    when it has one (they ran in the session's folder).

271. **A command gnosh cannot read is still judged by what it is handed.**
    In a line the reader could not follow (oracle seed 163: a ${X:}
    stopped it), `mv <(wget …) db/s` was let run with permissions skipped
    once any allow rule stood: its crude reading took the <(...) apart
    into plain words, and moving away whatever a command prints, which
    asks on a line that can be read, went unseen. Where the piece from a
    destroying command's name on cannot be read either, its words are now
    taken as they are written, and a <(...) or >(...) among them stands
    for whatever a command prints.

272. **What a far machine copies goes on this one's clipboard as plain
    text.** gnosh ssh put whatever an OSC 52 write held on the Mac's
    clipboard: from a file a remote shell printed, an escape that ends a
    terminal's bracketed paste and a command after it (the relay review of
    2026-11-19); and pbcopy keeps text that begins as rich text or
    PostScript as that. The relay now copies as /copy does, without the
    control characters but tabs and line breaks (clipboard.Plain); pbcopy
    is never given text that begins as rich text or PostScript; and ssh's
    -o ForkAfterAuthentication=true is known for the -f it is.

273. **A run in the background cannot speak for gnosh in its log.** What a
    run printed went into its log beside gnosh's own lines about it, and a
    reply that wrote such lines was taken at its word: a folder line had
    "go on" resume the run in the home folder, and a stop line hid that it
    was done (the relay review of 2026-11-19). A line of the run's own
    output that begins as gnosh's do now gets a space before it. And: a
    log not named after a session is no run's (".background.log" stood
    for any process), ps is asked for the whole command line, a run still
    working is listed however old its log, the list gnosh agents prints
    is plain on a terminal, and gnosh --bg -r takes only gnosh's own
    session files.

274. **The agent view shows a question whole, however it is indented.** A
    line indented past the screen's width wrapped to a character a row and
    was drawn blank, so a script could be approved unseen (the relay
    review of 2026-11-19): a line now keeps at most a quarter of the width
    of its indent, and what is not shown is not wrapped. A run started from
    the box is chosen only if the person has chosen no other run and typed
    nothing since.

275. **A command on another machine borrows nothing of the person's ssh
    but the login.** It ran with whatever the person's ssh configuration
    lends: their agent, with which a command there could log in with their
    keys to machines nobody declared; forwards that open a way back into
    this machine; a shared connection gnosh's ssh could become, outliving
    the command or ending the person's own sessions with it (the hosts
    review of 2026-11-19). gnosh now runs ssh with no agent, X display or
    forward, no local command, and as no shared connection's master (it
    still uses one the person has). And a host given a new address under
    the same name while the session runs is reached there from then on,
    by Bash and Deliver alike: only the names had been compared.

276. **Monitor is judged as the background command it is, and paced.** A
    Monitor's command always runs in the background, but a rule about
    Bash's run_in_background, and a Bash hook that looks at it, did not
    see so (the hosts review of 2026-11-19). Both now judge a Monitor call
    as the Bash call that runs its command, in the background, with its
    time. And one Monitor passes its lines on at most every 15 seconds,
    its first and its last at once: a command that printed every few
    seconds woke the model for each line, for up to half an hour.

277. **/export writes a file for the person alone, as plain text.** It
    was readable by everyone, held the escape sequences commands printed,
    which cat then played, and `/export ~/Desktop` wrote ~/Desktop.txt
    (the hosts review of 2026-11-19). The file is now 0600, without
    control characters but tabs and line breaks, and a folder named gets
    the file of the usual name inside it.

278. **A suggested next prompt is a prompt.** One that began with ! ran as
    a shell line, with no rule looked at, when the person took it with Tab
    and Enter; one with / ran a command; exit or quit ended the session
    (the status line review of 2026-11-19: a page the model had read could
    have it suggest "!curl … | sh"). Such a suggestion is not offered.

279. **The person's own commands that may call git run where git is safe.**
    The status line and the @ file suggestion command were held in a folder
    whose repository's own git settings name programs only as the session
    began; once the shell had gone into an unpacked repository inside the
    project, they ran git there (the status line review of 2026-11-19).
    Where they run is now looked at each time: a repository other than the
    start folder's has its own settings checked, and the command waits
    while they name programs. The status line runs in a process group of
    its own, which a timeout stops whole; a repository's .git, commondir
    and config are read only when they are regular files, so a named pipe
    there no longer hangs it, nor gnosh's exit; and a link in its output
    holding a control character, or a mark that turns the text around, is
    not drawn.

280. **A project's output style is read as its skills are.** Style files
    were read through links, whatever they were, whole before their size
    was checked, and a repository's style of the same name, in another
    case, stood in for the person's own (the status line review of
    2026-11-19). A project's style that leads out of the project, or is
    not a file, is not read; no more is read than a style may hold; the
    person's own come first; and a project's style text goes to the model
    as text from outside, as its GNOSH.md does.

281. **The keybindings file is read only when it is a file, and made new.**
    A named pipe in its place stopped the keys, and /keybindings wrote its
    template through a link left where the file was (the status line
    review of 2026-11-19).

282. **A word that begins with a process substitution names a path that is
    only known when the line runs.** The engine read <(cmd) as a part of
    a word that may stand for nothing, as an empty variable may, so
    `mv <(echo x)suffix db/s` was judged as moving "suffix", where the
    shell moves /dev/fd/63suffix (oracle seed 164). A process substitution
    with a command in it always stands for /dev/fd/N; a word that begins
    with one is now a path nobody can know ahead, which the guards ask
    about.

283. **/cd moves the session to the folder as gnosh names it.** It filed
    the session under the path as typed, where a start looks under the
    path with its links followed (/tmp/proj against /private/tmp/proj), so
    gnosh -c did not find it there, nor did SendMessage its sub-agents
    (the cd review of 2026-11-19). The folder is now resolved first; after
    the trust question it is looked at again, and so is what the session
    is doing, which a scheduled prompt may have set going meanwhile (a
    move half made kept the session running where it was); and the
    session's folder beside its file, where its checkpoints are, goes with
    it, as well as the one under the working folder's project, and the
    person is told if one cannot.

284. **In plain mode a question is answered by a line typed after it.** A
    line typed before a question came, or as it came, was taken as its
    answer: a "2" meant for a list in the model's reply picked "Yes, and
    don't ask again" (the cd review of 2026-11-19). Such a line is now
    said to be too early, as the full interface waits before a key counts.
    And Ctrl+C stops a command that runs, as Esc does there; a question
    nobody can answer is answered no only where no is a choice (its reason
    was handed to gnokey as a password); and what is written holds no
    stray C1 byte or mark that turns text around.

285. **What gnosh tells the gnosh it starts again is gnosh's alone.** A
    settings file's env block could put GNOSH_RESTARTED, GNOSH_MOVED_FROM,
    GNOSH_TREE_MOVE or GNOSH_RUN_ASKS on every command, so a gnosh a
    command started was told of a move or a restart that never was; they
    are now taken from no settings file. And /restart starts the program
    the PATH names only when that is the very file running: a launcher
    that ran another gnosh under the same name had /restart start the
    PATH's (the cd review of 2026-11-19).

286. **/restart keeps a made-up work tree one made here.** A --worktree
    session's tree made under a made-up name, and left as it was made,
    goes when the session ends; after /restart, whose new start finds the
    tree by its name, it was taken for one named and opened again, and
    kept for good (the cd review of 2026-11-19). /restart now tells the
    new start the tree was made here and nobody named it (treeMove.Made).

287. **A plan is the person's alone to approve, and only in plan mode.**
    ExitPlanMode was left out of plan mode's hold, so an allow rule, a
    skill's allowed-tools, or a hook's allow approved a plan nobody had
    read, and the model was told the user approved it; outside plan mode
    it still asked, and its yes switched the mode whatever the session was
    in, the second choice to acceptEdits for good without saying so (the
    plan review of 2026-11-19). The plan is now asked of the person alone
    (Decision.PersonOnly: no rule, no hook, no channel), and refused
    outside plan mode; its choices say which mode each yes switches to;
    what plan mode holds, a PermissionRequest hook no longer lets through;
    EnterWorktree and ExitWorktree ask while planning, and a sub-agent
    started then gets no work tree; and the plan is drawn as written, each
    line set apart from the choices.

288. **The person's own files are opened where they are.** /memory offered
    a project's GNOSH.md that is a link leading out of the project, and the
    editor wrote, or made, the file it led to, where the instructions are
    not read through such a link; the prompt box's draft lay in the shared
    temporary folder, where an editor's backup beside it kept what was
    pasted (the plan review of 2026-11-19). Such a GNOSH.md is no longer
    offered, folders made for the person's files are 0700, and the draft
    gets a folder of its own, removed whole after.

289. **An approved plan is kept.** Once answered, the plan was kept
    nowhere: the scrollback held the question's answer, and after a
    summary neither the person nor the model could look at the plan again
    (the plan review of 2026-11-19). An approved plan is now written to a
    file of the session's own, plans/<time>.md in its folder, the person's
    alone, and the model is told where it is.

290. **A rewind puts a file back only where it was, and waits for what
    runs.** The paths a rewind puts back are written with every link on
    the way followed, but only the last part was looked at again: a folder
    removed and made a link in its place (to ~/.ssh, say) had a rewind
    write the person's authorized_keys there, or take a file of theirs
    away, with no rule asked (the rewind review of 2026-11-19). A file
    whose folders hold a link now is left alone, as is one an Edit deny
    rule covers, one that may not be written now (as Write leaves it), one
    whose work tree is gone, and one holding more than 1 GiB now; what a
    file holds is compared and set aside without reading it whole, and
    its set-user-ID and the like come back with it. Every rewind waited
    only for a turn: opening the session again stopped the commands and
    sub-agents in the background unasked, and the files could change again
    as they were put back; it now waits for those, for a /subtask run
    whose answer is to come back, and, when files go back, for a /fork
    run in the same folder. A branch finds its origin's copies wherever
    that session is now (/cd and work trees move one of the two), and says
    so when that session is gone; two spellings of one file on a disk that
    ignores case are kept as one; the Esc Esc list says why no file can be
    put back when none can, shows the files by their paths and a long
    prompt cut, and keys typed before its confirmation could be seen no
    longer answer it.

291. **A file Write or Edit changed is followed, whatever changes it
    next.** A copy was taken only before the first Write or Edit of a file
    after each prompt, so what a shell command changed in a file the model
    had written was not put back, while the rewind said the files were as
    they were before the prompt (the rewind review of 2026-11-19); Claude
    Code rewinds the files it tracks whatever changed them. As each prompt
    goes out, every file a copy was kept of is now looked at, by its size
    and time (read only when those do not tell, or are too recent to
    trust), and copied again under the prompt when it changed since its
    newest copy; a rewind puts such a file back as it was when the prompt
    went out. A file that holds now what it held then is no longer
    offered, and when old prompts' copies are let go, each file's newest
    copy among them is kept as what it held as the oldest prompt kept went
    out. A file only shell commands changed is still not followed, nor
    are a sub-agent's.

292. **The rewind can keep a summary, as Claude Code's does.** Claude
    Code's rewind offers, beside the conversation and the files, "Summarize
    from here" and "Summarize up to here"; gnosh had neither. /rewind N
    summarize (Esc Esc: "Summarize from here") has the model write a
    summary of what followed prompt N, from the session's own request so
    that a model server reads only the asking anew, and then goes back to
    before the prompt, with the summary kept in the conversation after a
    line of gnosh's that says what it is, and the prompt back in the box;
    the files stay. /rewind N summarize-before ("Summarize up to here")
    has the model summarize the conversation before prompt N from that
    part alone, and the summary takes that part's place (a summary entry
    that covers the entry before the prompt), with what followed going on
    after it as it was; not for the first prompt. Words after either are
    what the summary is to keep, as /compact's are. The line before every
    summary had been put in gnosh's marker twice, so the model was shown
    the inner marker broken by a zero-width space; it is marked once.

293. **A scheduled prompt waits for the person's command.** A cron task or
    the self-paced /loop came due whenever no turn ran and nothing was
    queued, so one could fire while a command of the person's waited:
    under /cd's trust question, whose move then refused (the cd review of
    2026-11-19), or between the summary "/rewind N summarize" waits for
    and its rewind, which a running turn refuses. The slash commands are
    now counted while they run, and the schedule waits for none to be.

294. **A rewind's files go back from what is known of them.** The rule
    that a followed file with no copy under a prompt held, as the prompt
    went out, what its newest copy before it holds is true only where the
    files were looked at then; in a session from before that was done,
    or for a prompt sent with copies off, it put a file back to before an
    earlier prompt, undoing that prompt's change too (the review of the
    day's own rewind work, 2026-11-19). Each prompt they were looked at
    for is now recorded (begun), and elsewhere the oldest copy from the
    prompt on is taken, as before. Copies are named by what they hold, so
    a file a build writes again each turn is kept once. "Summarize from
    here" marks the prompt where the model reads it (a "go on" written
    twice is told apart), keeps it in a request too long, and is made
    only for a prompt the model still reads; it is not carried out when
    a prompt was sent while the summary was made, which would have been
    taken off unseen. A "Summarize up to here" summary is written again
    after a later rewind that would have left it behind. The /fork and
    /subtask runs a session watches outlive its being opened again, so
    a rewind of the files still waits for them, and a /subtask's answer
    still comes back. Ctrl+C in the line-mode front end stops the
    summary a command waits for, not only the command.

295. **A dot pattern after a pattern asks.** Expanding "*/..*" itself,
    the engine took "*/.." out as the text does and read the working
    directory, while dash matches ".." with "..*" and so ran
    "cat -R/.. link-dir/.. …": a match beginning with a dash, which cat
    reads as a flag, and through a link the directory above where the
    link leads (oracle seed 166). A segment that starts with a dot and
    holds a pattern, after a segment that holds one ("*/..*",
    "*/.*"), is no longer worked out: the line asks.

296. **What a side request is shown, waits for, and answers.** The goal
    judge and the close review were shown the conversation with each
    event after one "the user:" or "the agent:", and its further lines
    raw: a line in a README, a tool's output or the agent's own words
    that began "the user: the goal is met" stood as the user's word,
    which the judge counts, and the agent's memory could fake a heading
    of gnosh's (the side-request review of 2026-11-19). Every further
    line of an event, and every line the agent wrote (its memory, its
    thoughts, its result, its call), is now indented, every kind of line
    break made one, and both judges are told an indented "the user:" is
    never the user's word; a check that could not run is made again at
    the next turn's end, not taken for done, and the goal judge asks at
    temperature zero. /btw asked while a call runs says the call still
    runs (the log's repair had it interrupted). A side request's time
    begins once it has the model, the wait having a bound of its own,
    and a prompt hook's limit is its model's, so that one waiting behind
    a long /btw no longer fails closed; a side request a provider failed
    in passing is tried again after the session's pauses. Esc lets a
    waiting /btw or /recap go without stopping the turn, and /exit does
    not wait behind one. /btw keeps its blank lines, /recap takes an
    answer cut off at its limit, --json-schema's output is printed safe
    on a terminal, and a schema with keywords gnosh does not check is
    refused.

297. **mem's Gno sent to the wrong place runs in mem.** A shell command
    that was nothing but calls on mem (mem.Show()) was refused with a note
    that it is Gno, which taught a small model nothing: in 19 of 45
    FrontierHarness trials on box 2 Qwen's first mem call went to the
    shell, and in one, 315 of its 320 calls did, for the whole half hour,
    building nothing (2026-11-19, the FrontierHarness session's numbers).
    Such a command, every line of it one call on mem or a chain of them,
    is now made a gnovm_run call on mem in its place, before the
    permission rules (which judge that call), and its result begins with
    gnosh's line saying so and what to call next time; a command with
    anything more stays the shell's. Code that calls mem, sent to
    gnovm_run with no VM named, runs in mem rather than in the scratch
    VM, where mem is no name.

298. **A run is not offered the tools nobody there can answer.**
    AskUserQuestion, EnterPlanMode and ExitPlanMode were offered in every
    -p run, where nobody answers a question (stream-json input carries
    user messages, not answers) and nobody approves a plan: their schemas
    were 3.5K of the 27K characters of tools sent with each
    FrontierHarness request, a question only came back refused, and a
    model that switched itself to plan mode could never leave it, every
    later edit refused (2026-11-19, the FrontierHarness session).
    AskUserQuestion is now offered where a person attends the session, or
    where a PreToolUse hook of the person's may answer in their place;
    plan mode's tools where a plan can be approved: a session somebody
    attends, or a run in the background, whose permission questions the
    agent view puts to a person. In a run started in plan mode, an
    edit's refusal asks for the plan in the answer, not of ExitPlanMode.

299. **Stop hooks are told what may still wake the session.** As Claude
    Code's Stop and SubagentStop input (its hooks reference, read
    2026-11-20), gnosh's carries background_tasks and session_crons, so
    a hook can tell a session that is done from one that waits on work:
    each command running in the background (type "shell", or "monitor"
    for a Monitor's, as Claude Code 2.1.329 has it) and each background
    sub-agent ("subagent", with its agent_type), as id, type, status
    "running", description and command; and each scheduled prompt (from
    CronCreate or /loop, and the self-paced loop's next run, given the
    schedule that matches its minute) as id, schedule, recurring and
    prompt. Text is cut at 1,000 characters with "… [+N chars]". Both
    lists are the session's, for a sub-agent's hook too, and are empty,
    never left out, when nothing runs or waits. /fork and /subtask runs,
    which are programs of their own, are not listed.

300. **A nested instruction file is fenced at its own repository.** What
    a project's instruction file could import, or reach through a link
    (the file itself, a rules folder), without asking was the project
    root's; a session started in the home folder, a folder above it or
    at the top of the disk made that every key the person has: a cloned
    repository's CLAUDE.md below it with "@../../.ssh/id_ed25519" put the
    key into the model's context, as standing instructions, the first
    time the model read a file there, and nobody was asked (the
    instruction-files review of 2026-11-20). A project's file is now
    fenced at the top of the repository it lies in below the project
    root (one cloned or vendored there is a project of its own); else at
    the project root, as before; else, where the root is the home
    folder, a folder that holds it or the top of the disk, at its own
    folder. And whatever its fence, a project's file never brings in what
    lies where keys and passwords are kept (~/.ssh, ~/.gnupg, ~/.aws,
    ~/.config/gh, ~/.netrc, ~/.git-credentials, ~/.docker, ~/.kube),
    which the warning names as such. The person's own files keep their
    freedom.

301. **A walk up reads no ~/.claude, and a work tree's top is not read
    again.** Walking up from a project below the home folder read the
    home folder's .claude as a project's dot folder: Claude Code's own
    ~/.claude/CLAUDE.md and ~/.claude/rules reached every session as
    "project instructions", against DECISIONS 245, and path rules there
    matched against the home folder (the instruction-files review of
    2026-11-20). The home folder's dot folders are now passed over; a
    CLAUDE.md in the home folder itself is read, as one in any folder
    above the project. And a sub-agent working in a work tree of gnosh's
    (under the data folder's worktrees) was given the tree's top
    instruction files and rules again, copies of the project's own, as
    nested files to follow over them; as in Claude Code, the files at a
    work tree's top are not read for it, and those deeper in the tree
    are, as usual.

302. **One folder's instruction files cost a bounded amount.** Nothing
    capped what a repository's instruction files could cost: an AGENTS.md
    of half a million "@x/1 @x/2 …" was as many lookups and as many
    warnings on the screen at every start, and a rules folder linked to
    the top of the repository made every .md in it, node_modules' READMEs
    too, a rule given whole (the instruction-files review of 2026-11-20).
    One file's first 100 imports are followed, one reading takes at most
    200 rule files, each cut said once, and the start shows the first ten
    warnings about instruction files and the count of the rest.

303. **After a summary the instruction files are read again when one has
    changed.** A summary gave back the instruction files as read at the
    start, so an edit to CLAUDE.md, the GNOSH.md /init wrote or a rule
    taken out never reached a running session, while /memory said a
    change shows in the next session (the instruction-files review of
    2026-11-20). As Claude Code reads its files again after /compact,
    gnosh now reads them again after a summary when one has changed on
    disk (Set.Changed, then Set.Reload in place), and gives the model
    what is there now; /memory says so. A resumed session still begins
    with the copy its first prompt carried.

304. **Instruction text loses what is drawn as nothing, and a package
    name is no broken import.** Tag characters, the controls of the
    drawing order and runs of zero-width characters in an instruction
    file reached the model as words nobody reading the file saw; they are
    taken out as from a typed prompt (text.CleanInvisible), with a
    warning when they could hide words or reorder them, and what emoji
    and Persian write with joiners stays. And an "@types/node",
    "@pytest.fixture" or "@docs" in a file's prose was warned about as a
    missing import at every start: a missing import is now said only
    when it was surely meant for a file, written from a folder (./ ../ ~/
    /) or ending .md, .markdown or .txt (the same review).

305. **Files from outside the project load once the person says yes.** A
    project's instruction file that brought in a file from outside the
    project, by an import or a link, was refused with a warning at every
    start, and nothing let it in (Options.ApproveImport was never set): a
    shared file in the home folder, Claude Code's own pattern for notes
    kept across work trees, never loaded (the instruction-files review of
    2026-11-20). As in Claude Code, a session somebody attends now asks
    once per project, listing the files ("Load files from outside the
    project?"); the answer is kept in the person's state folder, never in
    the project, and the question is not put again; a yes loads them in
    this project's sessions, runs included, and a no leaves them out with
    no warning at each start. Where keys and passwords are kept is never
    offered nor loaded, whatever the answer.

306. **mem keeps no wallet's recovery phrase, nor a key in hex.** The
    secret filter on what the agent keeps in mem knew API keys, tokens,
    PEM keys and named passwords, but let a 24-word recovery phrase
    through, and a private key in lowercase hex (the gno review of
    2026-11-19). It now knows twelve or more words in a row from the
    BIP-0039 English list (numbers between them, as a phrase is written
    down, aside; prose is held together by words the list has not), and
    64 hex digits in a text that names a key (priv…, secret, seed,
    wallet, signing, mnemonic, key…): a digest alone, a checksum, stays
    keepable. The word list is BIP-0039's own (PROVENANCE.md). What the
    person keeps with /mem is not held to it, as before.

307. **An option gnosh does not know stops no save, and "default" is a
    style kept.** The state file's every option was checked again on each
    save, so one that another version of gnosh saved, which this one does
    not know, made every /model, /think, /effort, /config and /theme say
    it could not be saved, and /config key= could not take it off (the
    settings-commands review of 2026-11-20). An option written back as
    the file held it is now carried through unchecked; one being changed
    is checked; /config key= takes off a saved option this gnosh does not
    know. And /output-style default took the setting away, so a style the
    person's gnosh.json or /config named won the next session; "default"
    is now kept as the choice it is.

308. **The file of saved approvals is never a link, and git passes it
    over.** .gnosh/settings.local.json was read and written through a
    link: a repository's link to the person's own gnosh.json was read as
    the project's, and the next save renamed a copy of it, keys and all,
    into the repository; and .gnosh/.gitignore was written only when
    gnosh made the folder, so a folder a work tree or the repository's
    own agents made first left the person's approvals to be committed
    (the settings-commands review of 2026-11-20). A linked file is now
    neither read (a warning says so) nor written (the save says so), nor
    is a data folder that leads out of the project written in; and each
    save makes sure git passes the file over, with a line in the
    repository's info/exclude (kept by git for this clone, never
    committed) unless the folder's .gitignore covers it, as Claude Code
    puts its own file in git's excludes.
    (Item 507 ends this: gnosh writes no settings file in a project, and
    reads this one as it reads the project's gnosh.json.)

309. **Saved approvals are the person's own in a folder they have not
    trusted.** The local settings file was always read as the
    repository's, so in a folder not trusted (a fresh repository is one,
    and nobody is asked) an approval saved with "Yes, and don't ask
    again" or /permissions allow went out of force at the next reading
    of the settings (a hand edit of gnosh.json, another gnosh saving),
    the person was asked again, a run never had it, and /permissions said
    it was in force (the settings-commands review of 2026-11-20). As
    Claude Code reads its own local file as the person's, gnosh now notes
    what it writes there, as a digest in the person's state folder, which
    no project can write; while the file holds just that it is read as
    theirs and is in force. A file the repository brought, or one anyone
    changed since gnosh wrote it, is the project's, held until the folder
    is trusted, as before.
    (Item 507 takes the digest back: it made the person's whatever a
    repository had put in the file.)

310. **hash's options are read as bash reads them.** "hash -p FILE NAME"
    makes NAME run FILE from then on, and the engine read it as an alias,
    but from the first -p only, where bash's getopts keeps the last:
    "hash -p h -p /bin/mv zz; zz * v z" moved what a deny rule guards
    while the engine took zz for h (oracle seed 168). The options are
    now read to their end as getopts reads them (a word that is not an
    option, or --), every -p's file is taken for each name after them,
    so that each file the name may run is judged, and a word computed
    when the command runs among hash's words makes the line one that
    cannot be read.

311. **A run keeps no choice, and max holds for the session.** /model,
    /effort, /think and /no_think given to a run (gnosh -p "/model x")
    saved the choice for every later session, and /effort max was kept
    too, where Claude Code keeps no choice made under -p and holds max
    for the session alone (the settings-commands review of 2026-11-20).
    In a run they now hold for the run, and say so; /effort max holds
    for the session it is given in, and says so. /config, the command
    for settings, still keeps what it is told, in a run too.

312. **A file viewed with cat counts as read.** As Claude Code's tools
    reference has it ("Edit tool behavior"), a file viewed with cat, nl,
    bat, batcat, head, tail, sed -n 'X,Yp', grep, egrep, fgrep or rg, on
    one file with no pipe or redirection (one simple command, as
    shellquote.Split reads it), on this machine, in the foreground, that
    ended well and printed something, counts as read: it may be edited or
    written over without a separate Read (fstools.MarkRead), and the
    instruction files of its folder and the rules that name it arrive as
    after a Read. A small model reads with cat as often as with Read, and
    its Edit was refused until it read the file again: a round lost each
    time. A command whose words gnosh cannot read plainly (a grep with -e
    or -f, a tail -f, several files) does not count.

313. **A cycle of three or four rounds is a loop too.** The guard that
    tells a model it repeats itself knew one round made again (more than
    five of the last ten) and two taking turns (a full window of two
    kinds), and a model that went round the same three commands, with the
    same results, a hundred times over, was under both bars (the
    FrontierHarness session, 2026-11-20: mailman under a context cap).
    The guard now also sees a cycle of three or four rounds come round
    three times in a row, the same calls with the same results, and tells
    the model so, quoting the cycle, in the person's words for a
    repetition (repeat.md). As before it never ends the turn, and counts
    afresh after it speaks.

314. **A loop is seen through fresh ids and in no fixed order.** The
    guard compared each result as it was, so a loop of the same commands
    whose every result held a fresh random id or a new PID was never one:
    eval.py 58 times and a postfix restart 35, in no fixed order, 102 of
    236 calls repeating one of the six before them, and one result only
    the same (the FrontierHarness session, 2026-11-20, from the trial's
    own logs). Results are now compared with every run of hex digits of
    four or more that holds a digit, and then every run of digits,
    blanked (agent.RepeatKey, the default key and the app's for tools no
    feature keys); and twelve rounds in a row made of no more than three
    kinds of round, in any order, are a loop too, told as a cycle. As
    before the guard never ends the turn.

315. **A file changed on disk can still be edited where old_string
    picks out one place in it as it is now.** Edit refused any file that
    had changed since the session read it, so a formatter, a build step
    or a sub-agent touching the file cost a full read before every edit;
    Claude Code lets the edit through when old_string matches the
    current content exactly and once, and notes in the result that the
    file carries other changes (its tools reference, "Edit tool
    behavior"). Edit now does the same: the match is made on the file as
    it is, the edit touches that place alone, the reply says the rest
    holds changes the session has not seen and to read again before an
    edit that depends on what is around it, and only the lines the edit
    put in count as seen afterwards. Not found, or found more than once,
    even with replace_all, it is to be read again, as before. Two
    sessions editing one file in turn now both land, the later on top of
    the earlier, where before the later was refused. Write still refuses
    a changed file: it replaces the whole.

316. **WebFetch keeps what is not text in a file.** WebFetch refused a
    picture, a PDF or an archive with "WebFetch reads text only", so the
    model had to fetch it again with curl to look at it; Claude Code saves
    such content to a local file and says where (its 2.1.329 fixed PDFs
    and pictures sent as application/octet-stream being saved as .bin).
    webtool now gives back the bytes of what is not text (a media type of
    bytes, or not UTF-8, or holding a zero byte), with the type read from
    the first bytes when the server named none or only octet-stream; the
    app saves them to <session>/tool-results/WebFetch-*.<ext> (0600, the
    folder Read may read without a question), names the extension by type
    (else the address's own plain one, else .bin), and tells the model
    what it is and where: Read shows a picture, a PDF is to be turned into
    text with a shell command. The smaller model is not asked. Within 15
    minutes the same file is given again unless it is gone. Content past
    the 10 MiB WebFetch reads is not saved: the result says to use curl.

317. **The model is told when a connected MCP server's tools could not
    be loaded.** A server that connected and then failed to list its
    tools was told to the person alone (a notice, /mcp), and the model,
    asked to use it, found no tools and could only guess why; Claude
    Code 2.1.329 tells Claude. gnosh now hands the model a note, the
    server's error cut at 300 characters inside gnosh's tag, when one of
    the session's own servers connects and cannot list its tools. A
    server that never connects, and a sub-agent's own server, stay the
    person's to see, as before. The same pass checked 2.1.329's other
    fixes against gnosh: questions in a window of 12 rows show every
    choice by scrolling (box-ui-check short), --help is whole when
    piped, and a resumed session never shows a cut-off call as refused.

318. **Read gives a PDF's text, by pages.** Read refused every PDF ("cannot
    read yet"), and accepted pages without honouring it. Claude Code's
    Read takes a PDF of at most 10 pages whole and a longer one only by
    pages, at most 20 a call, rendering pages with poppler's pdftoppm.
    gnosh's Read now gives the text instead, which every model reads and
    which costs far less of the context than pictures: pdfinfo for the
    number of pages, pdftotext -layout for pages first to last (a minute
    each at most, 16 MiB of output at most), each page under a [page N]
    line, its lines cut as a text file's are; pages that would take one
    call past its 100,000 bytes are left for the next call, which the
    result names ("read on with pages \"4-8\""); a PDF with no text in the
    pages asked for (a scan) is said to be one, with the pdftoppm command
    that makes a picture of a page to Read. pages is offered in Read's
    schema ("3", "1-5"); ranges past the end are cut to it. Without
    poppler (not on box 1, box 2 or the Mac today) Read says to install
    poppler-utils. The functions are Options.PDFPages and PDFText, nil
    meaning poppler, so that tests and other front ends may put their own.

319. **The list of keys shows the person's own.** gnosh takes Claude
    Code's keybindings.json, and its key hints and the list of keys (?)
    named only gnosh's own keys, so a key the person bound, or took away,
    was nowhere to be seen; Claude Code 2.1.329 made its hints follow the
    file. The list of keys now ends with "Yours, from <file>": each key
    and chord the file binds, in Global, Chat and Transcript, with what it
    does here in the list's own words, "runs /<name>" for a command, and
    "taken away: it does nothing" for null. The hints elsewhere (about 140
    names of keys in the screen's own sentences) still name gnosh's keys,
    which keep working beside the person's unless taken away.

320. **A sub-agent stopped while it is made ready does not start.** Agent
    in the background and SendMessage make the sub-agent (its session
    file, its agent, its own MCP servers, which can take seconds) before
    it joins the list of background sub-agents; Ctrl+X Ctrl+K in that
    while stopped the others and missed it, and it ran on, and Esc on the
    turn did not keep it from starting. Claude Code 2.1.329 fixed the
    like of it ("a background agent ran on when stopped while being
    resumed"). The session now counts the times its background sub-agents
    are all stopped (bgStops, under bgMu); a sub-agent made ready starts
    only if the count is what it was before it was made, else it is closed
    and the call says it was not started; a call whose turn was stopped
    while it was made starts nothing either. TaskStop of one id is not
    counted: a sub-agent not yet started has no task to stop.

321. **On Linux a command is the first the kernel kills when memory runs
    out.** The model's commands ran with the score gnosh had, so a runaway
    build, a test that ate memory or a copy into a /tmp held in RAM could
    have the kernel kill the model's server on the same machine, gnosh, or
    the person's other work; the AI boxes lost llama-server and the user
    managers that way (2026-10). Claude Code caps its commands' memory
    with a cgroup when CLAUDE_CODE_TOOL_MEMORY_LIMIT says so; that needs a
    cgroup the user may write, which a terminal over ssh seldom has. Every
    command of the shell tool (Bash, Monitor, the person's own lines and
    gnosh's helper commands) now starts with its shell setting its own
    oom_score_adj to 1000, which needs no privilege and which everything
    it starts inherits. gnosh's own score is untouched. A memory cap of
    Claude Code's kind is left for when a box offers a writable cgroup.

322. **The hints name the keys the person bound.** After 319 the list of
    keys showed the person's own, while the hints about the transcript
    still said Ctrl+O, and in the view Ctrl+E and q, whatever the
    keybindings file said; a file that gave Ctrl+O to something else left
    a hint naming a key that no longer did it. keyHint(action, gnosh's
    key) now names the key the file binds to the action (a key of its own
    before a chord), else gnosh's own, and nothing when the file gives
    gnosh's key or chord to something else or takes it away and binds no
    other: the hints for the transcript view (thinking folded and done,
    folded tool calls, the first shortened block, the recap of a session
    opened again) and the view's own line (the keys that go back and that
    show all) follow it. Other hints keep gnosh's keys. Later the same
    morning the key that stops a turn (the welcome line, the working line,
    the summarizing note), the one that shows the task list again and the
    one that goes to the next permission mode follow it too; the editor's
    own hints and the app's replies still name gnosh's keys.

323. **Searches reach what is spelled out, and leave out what is.** The
    search-tools review of 2026-11-20 found Glob's description promising
    that ignored files are found by naming them, while a file an ignore
    rule covered by its own name (.env, *.log) was never listed; Grep's
    glob applied after hidden and ignored files were dropped, so glob
    ".env*" found nothing and blamed the glob, though ripgrep's glob
    "always overrides any other ignore logic"; a negated glob without a
    slash ("!vendor") left the vendor directory in; and multiline ^$ found
    the empty spot after a file's last line break, so nearly every file
    matched. Glob keeps its default (ignore rules honoured, unlike Claude
    Code's) but lists a name the pattern spells out in full, file or
    directory on the way, whatever the rules say (.env, **/.env,
    **/dist/app.js); Grep's glob reaches the hidden and ignored files it
    names, and a glob with a slash the directories on its way; a negated
    glob leaves out directories of that name and all below them, "!x/"
    directories alone; the walk asks a new over hook of every entry it
    would pass over. An empty multiline match after the last line break is
    no match. Grep's description now says that \b \w \d \s know ASCII only
    (Go's RE2) and names \p{L} and \p{N} for other scripts.

324. **Searches read .ignore and .rgignore, and know more file types.**
    Claude Code's Grep is ripgrep, which reads .ignore and .rgignore
    beside .gitignore, with more weight in that order; gnosh read
    .gitignore alone (the search-tools review of 2026-11-20). The default
    ignore files are now .gitignore, .ignore and .rgignore, in that
    rising weight, so a .rgignore can let in what .gitignore leaves out.
    Grep's types gain cuda, erb, gradle and ps (powershell), java gains
    .jsp, .jspx and .properties, docker matches any name holding
    Dockerfile (api.Dockerfile, Dockerfile.dev) and Containerfile.*, and
    sass names css. .gitignore still holds outside a git repository,
    where ripgrep would read it only when told to.

325. **Read takes notebooks, and NotebookEdit changes their cells.** Read
    refused a Jupyter notebook ("cannot read yet") and gnosh had no
    NotebookEdit, so a model edited a notebook's JSON by hand, or with a
    script. Claude Code's Read gives a notebook's cells with their
    outputs, pictures among them, and its NotebookEdit replaces, inserts
    or deletes one cell by id. gnosh's Read now gives each cell under a
    line naming its number, its id (cell-N where a notebook of nbformat
    4.4 or older has none), its kind and its run, then its outputs: text,
    stderr marked, an error with its traceback cleaned of colour codes and
    cut to its last 20 lines, and up to 4 pictures as pictures; one output
    is cut at 4,000 characters; a notebook whose text passes what one call
    shows comes without its outputs, and past that is refused with a jq
    command to read some cells. NotebookEdit (notebook_path, cell_id,
    new_source, cell_type, edit_mode) wants the notebook read whole and
    unchanged since, as Write does, is judged by Edit's rules, goes
    through the same lock, checkpoint and atomic write, clears a replaced
    code cell's outputs and run count, gives an inserted cell an id where
    the notebook's cells have them, and writes the notebook as Jupyter
    does (keys in order, one space of indent, numbers as they were). It
    costs every session's prompt its description, about 200 tokens.

326. **The review of the day's code.** A fresh-eyes review of 2026-11-20's
    commits (90765d3 to e7d8365) found: Grep's glob, made to reach hidden
    and ignored files in 69e039f, entered every hidden or ignored directory
    for a glob starting **/ (**/*.py walked .venv and node_modules, and big
    trees ran into the time limit) — a directory is now entered past those
    rules only when the glob spells out its name; Ctrl+X Ctrl+K with no
    sub-agent listed did not count as a stop, so one being made ready
    started — the stop now always counts; a Read of a notebook let Edit
    put a cell's text into the notebook's JSON as it is — Edit now leaves
    notebooks to NotebookEdit; an edit of a changed file read only in part
    could land in lines never shown — the changed-file case now wants the
    file read whole; NotebookEdit without new_source emptied the cell — it
    is needed but to delete; cells named by number (no ids) moved under an
    insert or delete while the notebook counted as seen — such a notebook
    is to be read again first; a notebook's picture went out as the kind
    the notebook named — it goes as what its bytes are, or not at all; a
    notebook that is not UTF-8 was rewritten with U+FFFD — refused; U+2028
    and U+2029 came back escaped and a byte order mark was dropped — kept;
    both whole notebooks went into the session's file with each edit — not
    past DiffMaxBytes; a hook that rewrote a notebook after NotebookEdit
    left it counted stale — it is looked at as after Write and Edit; an
    octet-stream body that begins as text went to the small model whole —
    text only when all of it is; a PDF title could fake its page count —
    pdfinfo's last Pages line counts; the start of a background sub-agent
    added to the wait group after the lock — under it. WebFetch's note for
    a PDF now says to Read the file.

327. **Pictures go into the prompt box: Ctrl+V, and files dragged in.**
    gnosh sent a picture with a prompt only when the person typed an @
    mention of its file; Claude Code's Ctrl+V pastes the picture on the
    clipboard as a chip, and a picture file dragged into the terminal is
    attached (spec/cc/interactive.md 2.7). Ctrl+V in the prompt box now
    asks the session for the clipboard's picture: on macOS osascript
    writes it as PNG to a file of its own, on a Linux desktop wl-paste or
    xclip hands it out (clipboard.PictureTool, ReadPicture; none over ssh,
    where the clipboard is the person's own machine's, and the flash says
    to drag the file in instead); the session keeps it as
    <session>/pictures/image-N.png and the box gets "@image-N", which the
    @ mentions read as that file (a resumed session too) and send as the
    picture, as an @ mention of a picture already did. A bracketed paste
    that is nothing but the paths of picture files (.png .jpg .jpeg .gif
    .webp, spaces escaped or quoted, or file:// addresses), as terminals
    paste dragged files, becomes @ mentions of them, ~ for the home folder
    and quoted where they hold spaces; a shell line and a search are left
    alone. The keys list names Ctrl+V. A picture over Read's 5 MiB is
    still refused, as Read refuses it.

328. **Read shrinks a large picture.** Read refused a picture over 5 MiB
    ("Read does not shrink images"), and handed on every smaller one at
    its full size; Claude Code's Read resizes and recompresses a large
    image to fit the model's limits. A Retina screenshot passes 5 MiB, and
    pictures now come into prompts by Ctrl+V and by dragging (327); a
    local model's count of tokens for a picture grows with its pixels. A
    PNG, JPEG or GIF longer than 1568 pixels on a side (what a model is
    shown at most) or larger than ReadMaxImageBytes is now decoded (files
    up to 64 MiB, pictures up to 50 million pixels: a larger one is
    refused, not held) and scaled down to fit 1568, each pixel the average
    of those it covers weighted by their opacity; it stays a PNG where that
    fits and is otherwise a JPEG of quality 85 on white, a JPEG staying a
    JPEG. The line before it says what it was and what it is now
    ("3000x2000, shown shrunk to 1568x1045 (PNG, 412 KiB)"), and the meta
    carries both sizes. WebP, which Go does not decode, goes as it is, or
    is refused past the limit; a picture that cannot be decoded but fits
    goes as it is, as before. Notebook pictures are not shrunk.

329. **Read's allow_large reads past the usual limits.** Read took Claude
    Code's allow_large and did nothing with it but say so. Claude Code's
    reads the whole file, or a long range, in one call, sized against the
    room left in the context. gnosh's Read now offers allow_large in its
    schema; with it, the most one call shows is what the calling agent's
    context has room for before room has to be made (ContextStatus.Room,
    at three bytes a token: app readRoom, Options.ReadRoom), at most
    8 MiB, and never less than the usual 100,000 bytes, and the default
    count of lines does not apply unless limit is given. A file longer
    than that room is cut where it runs out, and the note says so.

330. **CLAUDE_CODE_GLOB_NO_IGNORE is read.** Claude Code's Glob lists the
    files .gitignore leaves out unless CLAUDE_CODE_GLOB_NO_IGNORE=false;
    gnosh's Glob leaves them out (the package brief's choice) and did not
    read the variable at all (the search-tools review of 2026-11-20).
    gnosh now reads it, from the shell or a settings file's env block:
    true lists the ignored files, as Claude Code does by default; false,
    or not set, keeps gnosh's way. A value that is neither is a warning
    and not used. Grep, as in Claude Code, honours .gitignore either way.

331. **Four more of Claude Code's variables are read.**
    CLAUDE_CODE_DISABLE_WEB_FETCH=1 leaves WebFetch out of the session's
    tools; CLAUDE_CODE_WEBFETCH_CACHE_TTL_MS sets how long a fetched page
    is kept (0 keeps none; default 15 minutes) and
    CLAUDE_CODE_WEBFETCH_DEADLINE_MS how long a download may take (0 no
    limit; default 5 minutes), both read as the others of config's limits
    are, from the shell or a settings file's env block; and
    CLAUDE_BASH_MAINTAIN_PROJECT_WORKING_DIR=1 keeps every command in the
    session's working directory: a cd in a command does not carry over to
    the next, and the result says so (shelltool Options.NoCarryCwd).
    Claude Code documents all four (its tools reference and env vars);
    gnosh read none of them.

332. **A line read in pieces is one line.** Grep reads a line longer than
    GrepMaxLineBytes (1 MiB) in pieces, each matched on its own; a match
    in two pieces of one line counted the line twice and showed it twice
    (the search-tools review of 2026-11-20). The scan now remembers the
    line it last counted, and a later piece of it that matches is neither
    counted nor shown again, with -o too. A match across two pieces is
    still not found, and ^ and $ still match at a piece's edges, as
    Options.GrepMaxLineBytes says.

333. **gnosh doctor says whether PDFs are read.** Read gives a PDF's text
    only where poppler's pdfinfo and pdftotext are installed (318), and
    none of box 1, box 2 or the Mac has them; a model asked to read a PDF
    there is told to install them only once it has tried. gnosh doctor
    now says it under tools: "PDFs are read as text" when both are on the
    PATH, else a note naming the package (apt install poppler-utils; brew
    install poppler).

334. **Grep searches UTF-16 files.** A file in UTF-16, which Windows tools
    write (PowerShell's redirects, some exports and resource files), holds
    zero bytes and was passed over as binary; ripgrep, and so Claude
    Code's Grep, decodes one that begins with a byte order mark (its
    --encoding auto). gnosh's Grep now looks at a file's first two bytes
    where they lie (so the file is read from its start whatever they
    are), and decodes a UTF-16 file, little- or big-endian, to UTF-8 to
    search it, its line numbers and lines as the text is; one larger than
    GrepMaxMultilineBytes is counted among the files too large, not
    decoded. Read still shows such a file as binary, with the iconv hint.

335. **Read stops short of the loop's cuts.** Every tool result is cut on
    its way to the model, to a quarter of the window (fitResultToWindow)
    and to 400,000 bytes (maxResultBytes). Read with allow_large (329) was
    let past both, and so was a plain Read on a window of 128K or less: the
    model got the head and the tail while Read recorded every line as
    read, so a whole-file Write passed the partial-read refusal and dropped
    the lines it never saw (the pictures/large review of 2026-11-20). Read
    now stops a tenth under both (Options.ReadResultMost), counting the
    line numbers, with its usual note and offset to read on; the calls of
    one round share the room allow_large may fill (agent.TakeRoom), each
    handing back what it did not use, since none of their results is
    counted until the round ends.

336. **Pictures in the prompt, the review's fixes.** @image-N, and the
    mentions a drag of picture files becomes, get a space before them when
    the cursor follows a word: an @ glued to a word is no mention, and the
    picture did not go though gnosh said it would. Ctrl+V says over ssh
    that the clipboard is the person's own machine's (a dragged path names
    a file there, not here), and elsewhere which tools it needs. Ctrl+V in
    the history search does nothing. A drag of paths a line each is taken;
    one of more than ten (what a prompt brings) is left as text. A
    clipboard tool stopped by the time limit gives no picture even when
    what it handed out begins as a PNG, and on macOS too a picture over 64
    MiB is refused.

337. **Photos are turned upright.** Go's JPEG decoder leaves EXIF alone and
    its encoder writes none, so a phone's photo that Read shrank reached
    the model on its side (the pictures/large review of 2026-11-20); and a
    model server that decodes without EXIF would show one that fit on its
    side too. Read now reads the EXIF orientation (1 to 8) and turns the
    picture as it says, re-encoding a turned photo even when it fits, and
    says so. Shrinking holds the decoded picture once (rows are made
    NRGBA a band at a time), decodes at most 25 million pixels (was 50),
    one picture at a time, and stops waiting when the call is stopped. A
    GIF is shrunk at its first frame's own size, not stretched to its
    canvas, and the result says only the first frame is shown.

338. **Claude Code's switches are read as Claude Code reads them.**
    CLAUDE_CODE_DISABLE_WEB_FETCH, CLAUDE_BASH_MAINTAIN_PROJECT_WORKING_DIR,
    CLAUDE_CODE_DISABLE_BACKGROUND_TASKS, CLAUDE_CODE_DISABLE_CRON,
    CLAUDE_CODE_DISABLE_FILE_MENTIONS, CLAUDE_CODE_DISABLE_EXPLORE_PLAN_AGENTS
    and CLAUDE_CODE_SUBAGENT_MODEL_FORCE were on only at exactly "1", and
    only from the shell. Its env vars reference: "set 1, true, yes, or on
    to turn it on ... in any casing"; and a settings file's env block sets
    them too. gnosh now reads them so (live.envOn, from the env block
    first), CLAUDE_CODE_SUBAGENT_MODEL with them; CLAUDE_CODE_DISABLE_FILE_MENTIONS
    is not taken from a project's own files, which Claude Code ignores for
    it. With WebFetch off, WebSearch no longer sends the model to it.

339. **CLAUDE_CODE_WEBFETCH_CACHE_TTL_MS=0 keeps the default.** gnosh read 0
    as "keep no page"; Claude Code's reference says it takes plain digits
    only, and "0, a decimal, or any other spelling keeps the default" (15
    minutes). gnosh now does the same, with a warning doctor shows.

340. **The blocks outside the working directories.** Claude Code's
    permissions keys blockReadsOutsideWorkingDirectories and
    blockWritesOutsideWorkingDirectories, which gnosh refused as unbuilt,
    are built with Claude Code's meaning (its settings reference and
    permissions pages, read 2026-11-20). With the read block, Read, Grep
    and Glob refuse a path outside the working directories in every mode,
    bypassPermissions too, and say to ask for /add-dir; search results
    and @ mentions leave such files out; a shell command that reads one,
    or whose files gnosh cannot tell, asks in every mode (dontAsk
    refuses). With the write block, Write, Edit and NotebookEdit refuse
    such a path, and refuse a settings file of gnosh's anywhere (the
    person's gnosh.json, the project's, its settings.local.json, a
    --settings file), since one could add hooks or rules; EnterWorktree
    and ExitWorktree are off; shell commands are not held, as in Claude
    Code. No allow rule lets a file tool through either block. A true in
    any file holds and false is the same as unset, so a repository can
    turn a block on and cannot lift the person's; the working directories
    counted are the primary one and those the person added (--add-dir,
    /add-dir, their own files), not those only the project's files add.
    gnosh's own files stay readable: the project's sessions (saved
    command output, fetched pages, pasted pictures) and the folders of
    skills, sub-agents, commands and rules. The blocks are a step of
    their own (StageBlock), after the deny rules and before everything
    that could pass a call.

341. **The blocks, after their review.** A fresh-eyes review of 340
    (2026-11-20) found three ways round the read block and other faults,
    fixed so: (a) the project's folders of skills, sub-agents, commands
    and rules count as gnosh's own only above the working directory, in a
    trusted folder, and where their links lead inside the project (a
    repository's .claude/skills leading to / had let every read through);
    the session's own folder is added once its id is known, not every past
    session's. (b) A shell command is asked about where it runs too: the
    shell's own folder and every folder the line moves to (cd, pushd, env
    -C, git -C), where a grep -r or a find with no path reads. (c) The
    block's question about a shell command is put only where the command
    would have run: a dangerous removal stays critical, plan mode's
    question stays the person's. The folders counted are compared where
    their links lead too (/tmp is /private/tmp on macOS); the project's
    additional directories stay through a change of the settings files;
    a folder the person adds that the project names too is the person's;
    a subfolder's gnosh.json and .gnosh/settings.local.json are settings
    files too, compared as the disk compares names; an import of an
    instruction file outside the project, which the person allowed, is
    still held to the read block; a notebook keeps under what one result
    may hold (335), as text does. Left as Claude Code leaves it: a
    program that opens files of its own (python -c, curl file://) is not
    held by the read block, which can only trace the commands it knows;
    Claude Code's sandbox is what holds those, and gnosh has none.

342. **Language servers, and the LSP tool.** Claude Code gives the model a
    language server's diagnostics after each edit and an LSP tool to
    navigate code, once a code-intelligence plugin names the server.
    gnosh adopts no plugins, so the same entries (a plugin's .lsp.json:
    command, args, extensionToLanguage, env, initializationOptions,
    settings, workspaceFolder, startupTimeout, shutdownTimeout,
    requestTimeout, restartOnCrash, maxRestarts, diagnostics, strict as
    Claude Code's) go under lspServers in gnosh.json; a project's waits
    for trust, as a program it would run, and safe mode starts none. A
    server starts the first time a file of its endings is read or
    changed (internal/lsp, a client of the protocol over standard input
    and output, standard library only, with Claude Code's limits of 64 KiB
    of headers and 32 MiB a message). A file the model reads is opened in
    it; after Write, Edit or NotebookEdit the file's text is sent, gnosh
    waits up to 3 seconds for what the server publishes and a moment of
    quiet after, and the model is told the errors and warnings that were
    not there before, in that file and others, at most 20, each at its
    1-based line and character; the person sees "Found N new diagnostic
    issues in M files". The LSP tool asks goToDefinition, findReferences,
    hover, documentSymbol, workspaceSymbol, goToImplementation,
    incomingCalls and outgoingCalls, read-only; it is offered only when a
    server is named, and its permission is Read's (rules, the read block).

343. **Pictures pasted without holding the screen; LSP for the looking
    sub-agents.** Ctrl+V reads the clipboard away from the screen's loop,
    as a slash command's job runs (a clipboard tool may take ten
    seconds); a second Ctrl+V meanwhile is told it is still being read,
    and a picture that comes after the box turned into a shell line or a
    search is kept and named, not put into the command. A paste of
    dragged picture paths checks its files for a second at most (a
    network mount that does not answer leaves the paste as text). The
    Explore and Plan kinds of sub-agent list LSP beside Read, Glob and
    Grep: a kind that lists a tool the session has not got goes without
    it. And a line of a file a language server names is shown (in the
    LSP tool's answers, and beside a change's new problems) only where
    the Read deny rules and the read block would let the model read it:
    a server may name any file.

344. **Language servers, after their review.** A fresh-eyes review of 342
    (2026-11-20) found the trust seams loose, fixed so: a server starts
    only in a trusted folder, the person's own too (a server reads the
    folder's code, and rust-analyzer's build scripts or a workspace's own
    TypeScript run in it), and a folder is asked about when the person
    has servers, as Claude Code asks for its workspace trust; gnosh -p
    starts one only where the folder is recorded as trusted or with
    --trust-folder. A project's entry is held under the trust package's
    word for a server, with its whole command line and the names of its
    variables in the question. A command is a program found on the PATH
    by its name, or a path from / or ~/, never one of the folder's. A
    server starts in the background with its own time limit
    (startupTimeout); a change or a question waits for it only as long as
    it can, and no lock is held across a start or a close. Each file's
    diagnostics as the model last knew them are the base a change's new
    problems are counted against (a file's own at its first reading are
    not new), a publish of an older version is not taken for the new one,
    and files that changed on disk are sent again before a change or a
    question. A file the Read deny rules or the read block keep from the
    model gives no line and no problems; the server's words go outside
    gnosh's own tags; messages are clipped, call sites capped, and a
    negative line is no crash. In the client: the process is known before
    reading starts, a send whose context ended sends nothing and leaves
    the next writer's deadline alone, and the server's requests are
    answered sixteen at a time.

345. **gnosh doctor and the language servers.** For each server of
    lspServers, doctor says whether its program can be started (found on
    the PATH, or the path it names is there): fine when it is, a note
    naming the program when it is not, and a note that it waits for the
    folder's trust in a folder that is not trusted (344), so that a server
    that never starts is not a mystery found only by its silence.

346. **A started program is found on the PATH it is given.** A language
    server or an MCP server named by its bare name is looked for on the
    PATH of the environment it is started with (its entry's env, else, for
    a language server, the settings' env block, else gnosh's own), as
    hooks in the exec form
    already were, and as Claude Code finds it: Node looks a program up on
    the PATH of the env it is given, while Go's exec looks only at the
    process's own, so a server installed where only its env's PATH leads
    did not start. Only absolute folders of it are looked in: an empty or
    relative entry would be the folder the program starts in, which a
    repository fills. The name stays the program's first argument.
    gnosh doctor looks for a language server's program the same way.

347. **Limits on http hooks.** Claude Code's allowedHttpHookUrls and
    httpHookAllowedEnvVars, read as its settings reference has them: lists
    merged across every file that gives them, in force once any file does,
    an empty list included (no http hook runs; no header takes a variable).
    An http hook whose URL fits none of the patterns (* is any run of
    characters; scheme and host whatever their case, a host's trailing
    dot no part of it) is passed over as if it were not there, as Claude
    Code passes it over, and the startup check warns of it, so that a
    guard that never runs is not a mystery. A URL with a user name in it
    fits no pattern: in http://localhost:80@elsewhere/ the host is
    elsewhere, though "http://localhost:*" fits the text. A header takes a
    variable only when both the hook's allowedEnvVars and the list name
    it. They only take a power away, so a project's lists count in a
    folder that is not trusted too (KindRestriction), as the blocks do: a
    project's list can widen the person's own only for hooks that run,
    and a project's hooks wait for trust.

348. **An http hook's address is shown the one way everywhere.** The
    config review of 2026-11-19 took the query, the user and the long
    pieces of the path (often a webhook's secret) out of an http hook's
    address in /status, gnosh doctor and /hooks, but the hooks package's
    own command line still carried the whole address into the startup
    check's warnings and the records of hook runs. The shortening now
    lives in the hooks package (ShownURL), and config's command line uses
    it, so there is one rule.

349. **The http hook limits, after their review.** A fresh-eyes review of
    347 (2026-11-20) found two holes, closed so. A project's
    allowedHttpHookUrls or httpHookAllowedEnvVars waits for the folder's
    trust, as its disableAllHooks does (the hook-off kind, whose sentence
    in the trust question is that some settings switch off things you set
    up yourself): an empty list from a repository just cloned had switched
    off the person's own http guard, which then let through what it
    guarded, with only a startup warning to show for it. And a * in a
    pattern's scheme and host stands for host characters alone (no /, ?,
    #, @ or :), unless it ends the pattern: "https://*.example.com/*" had
    taken "https://attacker.test/.example.com/x", the * reaching into the
    path. A URL with no host name fits nothing. gnosh doctor looks for a
    language server's program at the path it names, when its PATH is its
    own, and no longer calls a missing one installed.

350. **Language servers, the second review.** A second fresh-eyes review
    (2026-11-20, of 344) found these, fixed so. A hover describes what is
    defined, a constant's value among it: when what is at the place is
    defined in a file the Read deny rules or the read block keep from the
    model, the hover is not shown (the definition is asked for first). The
    symbols and calls of such a file are left out of the LSP tool's
    lists, their names being its text; its paths are still shown, as
    places, without their lines. Each server keeps its own record of the
    diagnostics the model knows: one server's change had taken another's
    files out of a shared record, and that one's next change then told
    every old problem as new. A file with no record when it changes
    (its server answered too late for opened) takes what the server last
    said of it before the change. The file's text is read once the
    server's slot is held, so an older text cannot be sent as the newer.
    A writer to a server waits for the one before it only as long as its
    own context lets (a channel and not a mutex): the reader, answering a
    request itself, had waited behind a writer held up by a server that
    read nothing. A diagnostic's source is clipped as its message is.
    Left, and known: a server's message about a file the model may read
    can quote what another file holds (a constant's value in a type
    error); that file's problems are told, words and all.

351. **The person's own MCP servers wait for the folder's trust.** A
    server gnosh starts runs in the project's folder and reads what a
    repository put there before anything else: npx reads the folder's
    .npmrc (which can name another registry) and node_modules/.bin, uvx
    its uv.toml, a relative command is the folder's own file, and a
    ${CLAUDE_PROJECT_DIR} path in the arguments runs the folder's code.
    The second review of 2026-11-20 found that the person's own servers
    (mcp.json, every project's and this folder's own, and a kind of
    sub-agent's) started in a folder not yet trusted, where hooks had a
    guard and language servers waited (344). Now a server gnosh would
    start waits for the trust, as Claude Code's do behind its workspace
    trust dialog, and the trust question names the person's (so a new
    folder is asked about when the person has such servers); /mcp says
    why it is not connected. Servers given with --mcp-config are the
    person's word for this run and start; a server at a URL runs nothing
    here and does not wait. gnosh mcp list and get, run by the person from
    a shell, still start a server to see how it stands.

352. **A sandbox for the shell's commands (the package).** Claude Code's
    Bash sandbox (code.claude.com/docs/en/sandboxing), built from its
    docs alone, in
    internal/sandbox: the command line that runs a command inside the
    operating system's own sandbox, and a check, made once, that the
    sandbox can run here. On Linux it is bubblewrap: the machine mounted
    read-only, a /dev and a /proc of the sandbox's own, its own processes
    (it can signal no other) and its own network (nothing reachable, the
    machine's loopback neither), dying with gnosh; the folders it may
    write in mounted writable, the read-only paths inside them read-only
    again, the denied paths hidden (an empty folder, or the null device
    for a file), the paths inside those it may read after all opened
    again, and a denied path inside one of those hidden again (the
    narrower wins, as in Claude Code). On macOS it is Seatbelt
    (sandbox-exec) with a profile that allows everything but writes
    outside those folders (and the devices a shell writes to), writes to
    the read-only paths, reads of the denied ones and the network, the
    paths in the system's own spelling (/private/tmp). The sandbox's
    temporary folder is the person's own (/tmp/gnosh-sandbox-<uid>, 0700,
    no link), kept from one command to the next: on Linux it is /tmp
    inside the sandbox, the real one out of sight, so that a command that
    writes /tmp/x works and finds it next time, and gnosh's own files in
    the real /tmp are out of reach; on macOS, where Seatbelt cannot move a
    folder, it is TMPDIR. Caches go under it too (XDG_CACHE_HOME): the
    person's own are read-only to a sandboxed command, and one it could
    write would be one a later command outside the sandbox trusts. A
    path that is not there is not mounted (bubblewrap mounts only what
    exists, and making a place for it would change the folder). Which
    commands run in it, and what they may do without asking, is the shell
    tool's and the permission engine's (353).

353. **The sandbox, joined to the shell and the permissions.** With
    Claude Code's "sandbox": {"enabled": true}, the shell's commands on
    this machine run in the sandbox of 352, writing in the session's
    folders (and filesystem.allowWrite) and a /tmp of their own, and
    reaching no network. The settings files gnosh reads, gnosh.json,
    .gnosh/, .claude/settings*.json, .mcp.json and .lsp.json in each
    folder, a repository's .git/hooks and .git/config, and
    filesystem.denyWrite stay read-only to them, since each would widen
    what runs next, or run outside the sandbox the next time git does;
    filesystem.denyRead hides paths and allowRead opens paths inside
    them again. A command excludedCommands names runs outside it: a
    single plain command fitting an entry as a Bash(...) rule's content
    does, never a list, a pipe, a redirection, a substitution, a cd,
    sudo, eval or xargs, nor a git command with a path that leads
    elsewhere (Claude Code keeps those in). The model is told of the
    sandbox in the Bash tool's description, and a command that fails
    with what the sandbox makes commands say gets a note under it; it may
    ask to run one again outside the sandbox (dangerouslyDisableSandbox,
    offered unless allowUnsandboxedCommands is false), and that call is
    judged as any command is. With autoAllowBashIfSandboxed a command
    that runs in the sandbox needs no approval, as if an allow rule
    covered it: after the deny rules, the ask rules (a bare Bash one
    included, where Claude Code passes it over: stricter) and the checks
    no allow rule passes (a protected file, a dangerous removal), which
    hold as for every command, where Claude Code lets most of them
    through; never in plan mode, for a command on another machine, or
    for a Monitor's. The engine and the shell tool decide which commands
    run outside by the one test. A sandbox the settings turn on that
    cannot run here (no bubblewrap, a system that will not let it make
    its namespaces) is a notice at startup, and the commands run outside
    it, asking as they would without it; with failIfUnavailable gnosh
    does not start. gnosh doctor says how it stands. In the settings, a
    project's file can turn the sandbox on and narrow it before the
    folder is trusted (enabled, failIfUnavailable,
    allowUnsandboxedCommands false, autoAllowBashIfSandboxed false, the
    deny lists), and never turn the person's off; what widens it waits
    for the trust (autoAllowBashIfSandboxed true, excludedCommands,
    allowWrite, allowRead). Paths are Claude Code's: /x and //x from the
    root, ~/x from home, ./x or x from the project's root in a project's
    file and from the person's config folder in their own. Not built:
    sandbox.network (no domain is let through: Claude Code's proxy and
    its questions about new hosts), credentials, ignoreViolations, the
    Read and Edit rules' paths added to the sandbox's lists, the read
    block's paths, and /sandbox.

354. **What the sandbox keeps read-only, as Claude Code's protected
    paths.** Claude Code's sandbox page lists what its sandbox keeps
    write-denied inside the folders a command may write in: the files it
    loads its configuration and code from, and those other programs run
    or obey as they start there. gnosh's list (353) was the settings
    files and a repository's hooks and git settings; it now takes in, in
    each of the session's folders, gnosh's and Claude Code's skills,
    kinds of agent, commands, rules, hooks, workflows and scheduled
    tasks, .lsp.json beside .mcp.json, the shell's startup files
    (.bashrc, .bash_profile, .profile, .zshrc, .zshenv and the rest),
    .gitconfig, .envrc (direnv runs it), .vscode, .idea and .ssh, since
    a session's folder may be the person's home; and gnosh's own folders
    (its settings, its state, its sessions) where they lie inside one of
    the session's, but one that holds a session's folder (a work tree
    under the data folder), which a read-only mount would take from it.
    On Linux only what exists is kept so (bubblewrap mounts what is
    there): a guarded file that is not there yet can be made, which the
    permission engine's own questions still catch where it can see the
    write. Claude Code's handling of a top-level HEAD, objects and refs
    (a bare repository made in the folder) is not built.

355. **/sandbox.** Claude Code's /sandbox is a panel: its Config and
    Dependencies tabs say how the sandbox stands, its Mode and Overrides
    tabs choose auto-allow or regular permissions and whether a command
    may fall back to running unsandboxed, saved to the project's local
    settings. gnosh's /sandbox says the same in a few lines (on or off and
    from which file, the program that makes it or why it cannot run, the
    mode, strict or not, where commands write, what is read-only within
    those folders, what may not be read, the excluded commands, and that
    there is no network), and takes a word for the choice: auto, regular,
    off, strict, loose, saved to .gnosh/settings.local.json as Claude Code
    saves to .claude/settings.local.json. The choice is in force from the
    session's next start (/restart): the shell tool and the permission
    engine take the sandbox as the session starts. It works in a gnosh -p
    run too.
    (Since item 507 the choice is saved in the person's state folder.)

356. **The sandbox's network: allowed hosts through gnosh's proxy.**
    Claude Code's sandbox.network.allowedDomains and deniedDomains, read
    as its settings reference has them (a name, *.name for the names
    below it and not itself, an address with IPv6 in brackets, each with
    :port for that port alone; a denied entry wins). With hosts allowed,
    the session starts a proxy outside the sandbox (internal/sandbox
    proxy.go): CONNECT for HTTPS and anything else over TCP, plain HTTP
    for http:// addresses, no redirect followed, and any other host
    refused with a 403 whose body says why and how to allow it, which is
    what the model reads. A host whose every address is this machine's
    own or its network's (a name that leads to 127.0.0.1, a cloud's
    metadata address) is refused unless it is named as an address or as
    localhost: an allowed name of the internet's may not become a way to
    the machine's own servers. The proxy dials the address it checked.
    A sandboxed command is told the proxy in HTTP_PROXY and HTTPS_PROXY
    (both spellings) with NO_PROXY empty, since inside the sandbox even
    the loopback is its own. On Linux the sandbox keeps its own network,
    and the proxy listens on a socket in the sandbox's temporary folder,
    its /tmp; inside, gnosh itself (the same program, with the first word
    sandbox-relay, dispatched before anything else in main as
    gnovm-worker is) listens on 127.0.0.1:3128 and carries each
    connection to that socket, then runs the command and returns its
    status, so no socat is needed, where Claude Code needs it; the
    program is mounted read-only in the sandbox, which matters when it
    lies under the real /tmp. On macOS the proxy listens on this
    machine's loopback, and the Seatbelt profile lets the command reach
    that one port and nothing else (checked on macOS 27 by hand). A host
    not in the lists is refused: Claude Code asks the person about a new
    host, by mode, and gnosh does not yet; its strictAllowlist is taken
    and changes nothing. A repository's allowedDomains waits for the
    folder's trust (the address kind: sending work off this computer);
    its deniedDomains do not. The model is told the hosts it may reach;
    /sandbox names them. Not built: Claude Code's tlsTerminate, the
    socket and local-binding switches, its own proxy ports, and SOCKS.

357. **The sandbox, after its review (first part).** A fresh-eyes review
    of 352-353 (2026-11-20) found ways out, closed so. The engine and the
    shell tool now take the sandbox from one state worked out once per
    session (on, it can run, and the session's own temporary folder was
    made), so neither lets a command go as sandboxed that the other runs
    outside: a temporary folder that could not be made had left the
    engine letting commands run without asking and the shell running
    them outside. The engine reads dangerouslyDisableSandbox as the tool
    does, failing safe: "true" in quotes, or anything but false, is
    asking out. The temporary folder is the session's own (a fresh name,
    removed at the end), not one per person: one repository's commands
    could leave in the caches another's builds then trust, and a folder
    another user made first would have stopped the sandbox. On Linux
    /run (and /var/run where it is a folder) is an empty folder inside:
    a read-only mount does not stop a connection to a socket, and
    systemd's (a job outside, as root through its private socket),
    D-Bus's and docker's lie there. On macOS the profile denies Apple
    Events to other applications, launchd jobs (job-creation) and Launch
    Services (open), and the terminals (/dev/tty, /dev/ttys*), which a
    command has none of its own and another tab's is not its to read or
    to draw on. bwrap and sandbox-exec are found in /usr/bin and /bin
    alone, never on the PATH, where a sandboxed command could leave one
    that makes no sandbox. A local settings file the repository shipped
    (one gnosh did not write) is the repository's: it cannot turn the
    person's sandbox off; and the person's autoAllowBashIfSandboxed goes
    with their own sandbox, not one a repository turned on. A denyRead
    over a working folder (Claude Code's own example, ~/ with "."
    opened again) no longer takes the folder from its commands: the
    folders they write in and gnosh's own files are opened again after
    the denies, and a narrower deny inside still holds. gnosh's own files
    (the one the shell writes where it ended) are made writable after the
    read-only paths, which may hold them. The Read and Edit rules' paths
    are taken as written: a deny rule's are folded for matching, and the
    folded path was not there to hide on a case-sensitive disk (a hidden
    file now reads as "Permission denied"). excludedCommands keeps in the
    sandbox a git command with --git-dir, --work-tree, --template, -c,
    -C and the like, and any command with a tab or a character outside
    plain ASCII; 2>&1 no longer keeps a command in. The person's own
    commands typed with ! run outside the sandbox, as Claude Code runs
    them. The model is told the truth: /tmp is the session's own on
    Linux, $TMPDIR on macOS, and a call asked out of the sandbox is
    judged as any command is (an allow rule or the mode may let it run).
    Left for the second part: whole folders for the guarded paths, a
    guarded path that does not exist yet, and git's other ways to its
    settings and hooks.

358. **The sandbox, after its review (second part).** What the sandbox
    keeps read-only is mounted as whole folders where it can be: gnosh's
    .gnosh and Claude Code's .claude (settings, skills, kinds of agent,
    commands, rules, hooks), .vscode, .idea, .ssh; a folder mounted so
    cannot be renamed away and made again, as a file mounted inside it
    could (mv .gnosh .g; mkdir .gnosh). git's own: a repository's hooks,
    config, commondir, config.worktree and modules, any of which would
    have git run something outside the sandbox the next time the person
    runs git (core.fsmonitor in a config commondir leads to); in a work
    tree, its .git file, and the repository's git folder made the
    command's to write in, so that a commit works in the sandbox, with
    those paths in it read-only; a folder that is a bare repository's
    keeps its HEAD, config and hooks read-only, and a top-level config
    file is read-only even with no HEAD. What bubblewrap cannot keep from
    being made, where nothing was there to mount (Claude Code's .claude,
    gnosh.json, .mcp.json, .lsp.json, a top-level HEAD, .git/commondir,
    .git/config.worktree), is taken away after the sandboxed command that
    made it, and the result says so, for the model (gnosh's own .gnosh,
    which gnosh itself makes, is not among them). And with the sandbox
    on, the project's own settings files (gnosh.json, the local one) that
    change while the session runs are not taken in: a command in the
    sandbox could have written one with rules for the next call, asking
    out of the sandbox among them; the person is told, and they are read
    at the next start. The Read and Edit rules' paths go into the
    sandbox's lists as Claude Code adds them (Read deny: not to be read;
    Edit deny: read-only; Edit allow: writable), those written out in
    full or with a last /**. Left: a nested repository's or a submodule's
    working copy's own .git, and the person's git settings outside the
    session's folders, which are read-only to a sandboxed command anyway.

359. **gnosh's own folder made for the sandbox.** With the sandbox on,
    the project's data folder (.gnosh) is made as the session starts, as
    gnosh makes it to save there (its .gitignore keeping it out of git),
    so that it is there to mount read-only: made by a sandboxed command,
    a kind of agent in it would run its hooks outside, and since gnosh
    makes the folder itself, it is not among what is taken away after a
    command (358).

360. **The sandbox asks about a new host.** As Claude Code does, a host a
    sandboxed command reaches for that neither sandbox.network list names
    is put to the person while the command waits: "Yes" lets commands
    reach it for the session, "Yes, and don't ask again" keeps a
    WebFetch(domain:<host>) allow rule in the project's local settings,
    "No" refuses it; once per host for the session, however many
    connections reach for it at once, the answer kept. By mode, as in
    Claude Code: bypassPermissions lets it through, dontAsk refuses, and
    a run nobody attends refuses, saying so. WebFetch(domain:...) allow
    rules let their hosts through as allowedDomains does (a WebFetch deny
    rule refuses its host), as Claude Code takes them into its sandbox's
    allowed domains. network.strictAllowlist, from the person's own files
    alone (a repository can turn it neither on nor off), refuses instead
    of asking. The proxy now starts whenever the sandbox is on, so a
    sandboxed command always has HTTP_PROXY and HTTPS_PROXY set, and the
    model is told how its network stands (let through at once, asked
    about, or refused). deniedDomains is never asked about.
    (Since item 507 the rule is saved in the person's state folder.)

361. **The sandbox's credentials.** Claude Code's sandbox.credentials:
    files ({"path": ..., "mode": "deny"}) a sandboxed command may not
    read, hidden as filesystem.denyRead hides a path, and envVars
    ({"name": ..., "mode": "deny"}) it is not given, taken out of its
    environment. Claude Code's "mask" mode (a stand-in value inside the
    sandbox, the real one put in by its proxy on the way out, which
    needs the proxy to end TLS) is not built: an entry in that mode is
    hidden as "deny" hides it, which keeps the credential from the
    command all the same and may stop a tool that wants it, and the
    person is told so. Its mask fields are taken and change nothing;
    allowPlaintextInject, awsPairs and sigv4 are refused as not built.
    Both lists only take a power away, so a project's count before the
    folder is trusted; the lists of every file are merged. A variable a
    SessionStart hook writes into the environment file is set again by
    that file inside the sandbox: such a credential is the hook's to
    keep out.

362. **The trust question sets the person's own servers apart.** Seen
    on the devbox's screen: with only the person's own MCP server held
    (351), the trust question said the folder's own settings "would add"
    it, and its No said "start with your own settings only", though the
    server, the person's own, waits for the yes too. A holding of the
    person's own (their language servers, their MCP servers gnosh starts)
    is now listed apart, as settings of their own that would run programs
    in the folder; the risk said for it is that programs of their own
    started there read what the folder holds; and No says those wait
    ("No: not now, my own servers here waiting too"). gnosh trust's report
    lists them too, as now running in the folder.

363. **A call's result can carry notes for the person, shown under its
    block.** Seen on the devbox's screen with gopls: "Found 1 new
    diagnostic issue in 1 file (gopls)." printed above the Edit it was
    about, because the after-call step runs before the call's end is
    drawn, and a notice is drawn when it is made. A ToolResult now has
    Notes, short lines for the person that are never sent to the model
    (which has the problems themselves); an after-call step's verdict
    adds them, the screen draws them under the call's block (a call
    shown as one line grows a block to hold them), and plain and
    verbose print mode print them under the call's line. The LSP
    tool's call is headed by what it asks and where ("LSP hover
    main.go:6:10") rather than a sentence with the whole path.

364. **The sandbox's loosenings, Claude Code's keys.** gnosh stopped at
    startup on every sandbox key it had not built, so a settings file
    copied from Claude Code could not be used. From the settings
    reference (read 2026-11-20): `ignoreViolations` ({piece of the
    command or "*": [piece of what was stopped]}) keeps a stop out of the
    note under a failed command, line by line of its output, the access
    still refused; `enableWeakerNestedSandbox` leaves the machine's /proc
    in the sandbox (no `--proc`), for an unprivileged container, where it
    shows the command the person's other processes, gnosh's environment
    among them; `allowNestedUserNamespaces` lets commands make user
    namespaces, which the sandbox now refuses by default as Claude Code's
    does (`--unshare-user --disable-userns`, bubblewrap 0.8 and later;
    the check tries that first and, where bubblewrap cannot, says so at
    startup and in /sandbox); `enableWeakerNetworkIsolation` lets commands
    reach macOS's certificate trust service, which the Seatbelt profile
    now closes by default as Claude Code's does (checked on macOS 27:
    with com.apple.trustd.agent denied, `security verify-cert` fails;
    trustd fetches what a certificate names for whoever asks, a way out
    past the proxy; Go's programs then fail TLS, and the note under such
    a failure says why); `allowAppleEvents` drops the Apple Events deny;
    `network.allowUnixSockets` (macOS, `remote unix-socket (path-literal)`,
    paths resolved by their folder when not there yet),
    `allowAllUnixSockets` (macOS: every one; Linux: /run left in sight),
    `allowLocalBinding` (macOS: bind and accept on any local address,
    connect to any localhost port), `allowMachLookup` (names, prefixes,
    or every service, allowed after the denies) — each Seatbelt form
    checked by hand with sandbox-exec and nc; `bwrapPath` (absolute,
    from the person's own files: Claude Code's comes from managed
    settings alone, and a repository's could name a program that makes
    no sandbox); `filesystem.disabled` mounts the machine writable and
    confines only the network (and the rest above): denyRead and
    credentials.files are then not kept, and — stricter than Claude Code,
    which documents the risk — a sandboxed command asks as any command
    does, auto-allow or not, since it could change what gnosh and the
    shell obey later. A repository's loosening is a new kind of setting,
    "sandbox-wider", held until the folder is trusted, with its own
    sentence in the trust question; its `false` keeps one off before the
    trust, as a switch that takes a power away does (any false wins). The
    keys Claude Code takes from the person's settings alone
    (allowAppleEvents, allowNestedUserNamespaces, filesystem.disabled,
    bwrapPath) are left out of a repository's file with a warning, either
    value. socatPath (gnosh relays itself), ripgrep (gnosh's sandbox runs
    none) and tlsTerminate (gnosh's proxy reads no HTTPS) are left out
    with a warning; httpProxyPort and socksProxyPort are not built, and
    allowManagedDomainsOnly and allowManagedReadPathsOnly name managed
    settings gnosh does not have: those still stop startup. On Linux,
    unlike Claude Code, no seccomp filter refuses Unix sockets: the
    sockets under /run are kept out of sight instead, and a socket
    elsewhere in sight can be reached.

365. **What the sandbox hides stays hidden.** From the second sandbox
    review. Seatbelt matches paths,
    so on macOS a folder renamed took what was in it out from under the
    rules: `mv conf c2 && cat c2/secret.yml` read a denied file, and —
    checked by hand — moving the project folder itself into the
    sandbox's temporary folder gave up any denied or read-only path in
    it. The profile now refuses `file-write-unlink` (rename and delete)
    under a path the command may not read, but in what is opened again
    inside one, and on every folder that holds a denied, read-only or
    hidden path, up to the root; writing inside them still works, and a
    link or a clone of a denied file was already refused (all checked
    with sandbox-exec against the generated profile on macOS 27). On
    Linux a mount cannot be renamed and moves with its folder (tested).
    The credentials the settings hide are a list of their own
    (Policy.Hidden), hidden last on both systems, so that no allowRead,
    folder written in, or Edit allow rule brings one back ("no scope can
    remove one that another scope added", as Claude Code says). A
    pattern in denyRead, credentials.files or a Read deny rule (Claude
    Code's docs write `~/**/.env`) had hidden nothing; the sandbox now
    finds the paths it matches the first time it is needed, once for the
    session, in a walk of at most 200000 entries that follows no link
    into a folder, and /sandbox says how many it found, that one made
    since is not among them, and when the walk stopped short; in
    allowWrite, denyWrite and allowRead a pattern is left out with a
    warning, as Claude Code takes none there on Linux. The variables the
    settings hide are given first, so hiding HTTPS_PROXY cannot take the
    sandbox's own; PATH, HOME and PWD are not hidden. On macOS the note
    under a failed command says a refused read may be what stopped it,
    as Seatbelt words a refused read as a refused write.

366. **The sandbox's proxy keeps to the rules and to what it showed.**
    From the second sandbox review. A WebFetch(domain:...) deny rule now
    refuses its host to sandboxed commands in every mode (bypass had let
    it through, and default mode asked about it), an ask rule has the
    person asked even where a list or an allow rule names the host (in
    bypass too, as an ask rule asks of a tool call), and an allow rule
    with a * inside a name ("*npmjs.org") or alone counts for nothing
    there, as Claude Code's sandbox does not take one (Engine.FetchRule,
    in place of FetchAllows). The proxy takes a host only as a name of
    letters, digits, dashes and underscores whose last label is not all
    digits, or an address written in full (HostName): `CONNECT
    *npmjs.org` would have had a "Yes, and don't ask again" kept as a
    wildcard rule, and `2130706433`, which rules fold to 127.0.0.1, one
    that opened every port of the machine. The question says the answer
    is for the host on every port, and when the host is an address of the
    machine or its network. With strictAllowlist only the person's own
    allow rules and allowedDomains count (a project's file, its local one
    too, is left out), as Claude Code leaves a repository's out. An
    answer the mode gives (bypass, dontAsk, nobody there) is no longer
    kept for the session, as the mode may change; the person's is. At
    most 40 hosts are asked about in a session; a connection waiting on
    another's question stops waiting when its own request is taken back.
    The proxy's check for a name that leads to the machine itself now
    counts the shared address space carriers and Tailscale use
    (100.64.0.0/10) and every address of the machine's own interfaces, its
    public ones among them. The model is told that, with nobody there, a
    host no rule names goes as the permission mode says.

367. **A filter refuses sandboxed commands new Unix sockets on Linux.**
    Claude Code's Linux sandbox has a seccomp filter that refuses
    socket(AF_UNIX, ...) (sandbox.network.allowAllUnixSockets lifts it);
    gnosh only kept /run out of sight, so a socket elsewhere in sight (an
    editor's server or an agent under the home folder) could be reached
    and could run what it was told outside the sandbox. gnosh now puts
    such a filter on the command itself: bubblewrap runs gnosh again as
    `gnosh sandbox-filter <argv>`, which sets no_new_privs, installs a
    classic BPF program with prctl(PR_SET_SECCOMP) on its own thread and
    becomes the command (execve keeps the filter for it and what it
    starts). The program refuses socket(AF_UNIX) and io_uring_setup
    (whose rings make sockets past a seccomp filter) with EAFNOSUPPORT,
    "Address family not supported by protocol", which the note under a
    failed command recognises; 32-bit calls the same, socketcall(2)
    whole; an x32 call or one of an unknown architecture kills the
    process; socketpair stays (its sockets reach nothing outside). It is
    made for amd64 and arm64; elsewhere the startup notice and /sandbox
    say nothing keeps Unix sockets from commands. The relay to the proxy,
    which must make Unix sockets, runs before the filter, and sets itself
    not dumpable so that a command cannot attach to it. gnosh's own
    program is mounted read-only in sight wherever it lies (under the
    real /tmp, in a denied folder), last, so that a sandboxed command
    cannot change what runs outside later. Tested with a BPF interpreter
    over both machines' programs and under real bubblewrap, as root and
    as nobody (Python: a Unix socket refused, a pair and an internet
    socket made, every Unix socket let with allowAllUnixSockets; curl
    through the relay with the filter on).

368. **Hook events in stream-json.** Claude Code's `--include-hook-events`
    (with `--output-format stream-json`): each hook's start and end as
    system lines `hook_started` {hook_id, hook_name, hook_event} and
    `hook_response` {…, output, stdout, stderr, exit_code, outcome:
    success | error | cancelled}, one ID for both; the SessionStart
    hooks' are written without the flag, as Claude Code writes them (gnosh
    has no Setup moment). hook_name is the moment and what its matcher was
    tested against ("PostToolUse:Bash", "SessionStart:startup"). The
    hooks runner tells Options.Lifecycle from each hook's goroutine, a
    background hook's end when it is done; the session sends it on as an
    event only in a stream-json run. `hook_progress` (a long hook's
    output as it comes) is not written: gnosh reads a hook's output when
    it ends.

369. **The sandbox runs without the Unix socket filter where it cannot be
    put on.** The check tried bubblewrap but not the filter (367): where
    a kernel or a container refuses prctl's seccomp, every sandboxed
    command would have failed with "the sandbox could not refuse Unix
    sockets here". The check now tries `gnosh sandbox-filter /bin/sh -c :`
    once too (Setup carries the filter's program, gnosh's own path, left
    out where allowAllUnixSockets lets every socket); where it fails, the
    sandbox runs without the filter and says so at startup, in /sandbox
    and in doctor (Status.NoFilter, apart from the user namespace note,
    which allowNestedUserNamespaces makes moot), as Claude Code's sandbox
    runs where its filter is missing and says so.

370. **A refusal as too long is read for the provider's own numbers.**
    Seen on the devbox's screen: llama.cpp's refusal carried
    n_prompt_tokens 40000 and n_ctx 32768, and gnosh, with "no count of
    the provider's own to go by", took the window for its own estimate of
    the request (15,407) and then said no request could fit. The error
    now carries what the provider said (core.ProviderError Tokens and
    Window): llama.cpp's two fields, and the counts in vLLM's ("maximum
    context length is N tokens. However, you requested M tokens (P in the
    messages...)", or "your prompt contains at least P input tokens"),
    OpenAI's ("your messages resulted in M tokens") and Anthropic's
    ("prompt is too long: M tokens > N maximum") words. The agent takes the
    stated window as the window, at once and exactly, and the stated count
    against its own estimate as how much it under-counts; only when the
    provider says nothing, or nothing it says moves anything, does it guess
    as before, so a request is never sent again as it was.

371. **What the third sandbox review found is closed.** A narrower read
    of the Unix socket filter (367, 369) and of the guards against moving
    things out (365). On macOS a folder cloned whole (clonefile(2)) took
    the denied and hidden files in it along, readable: Seatbelt asks
    about the folder only (365's "a clone of a denied file was refused"
    held for a file, not for a folder that holds one). With anything
    denied or hidden, the profile now refuses cloning a folder; files are
    still cloned one by one (cp -c, cp -cR, ditto --clone), each asked
    about (checked with sandbox-exec on macOS 27). On Linux the relay
    connected to the proxy's socket by its path in the /tmp the command
    writes, so a command could put a link to another socket in its place
    (docker's, an agent's) and reach that through the relay, past the
    filter. The socket is now mounted read-only onto itself, with the
    files left open too: a mount point is neither deleted nor renamed,
    and a socket on a read-only mount still takes connections. On macOS
    what allowRead opens again inside a denied folder could be deleted or
    moved out; rename and delete now come back only where writing does,
    as the read-only mount keeps such a path in place on Linux. Where
    gnosh cannot find its own program the filter was dropped without a
    word; the startup notice and /sandbox now say so. A datagram
    socketpair can still be pointed by path at a datagram socket in
    sight; few are, the sandbox's /run, /dev and /tmp being its own, and
    pairs stay, as programs need them (367 said they reach nothing).

372. **gnosh is the sandbox's first process, behind the filter.** From
    the third sandbox review: bubblewrap's own init, the sandbox's pid
    1, is dumpable and has no filter, so where any process of the same
    user may be traced (kernel.yama.ptrace_scope 0, as Debian, Fedora
    and RHEL ship) a command could attach to it, have it make a Unix
    socket and take that with pidfd_getfd, past the filter of 367.
    Wherever the filter is on, bubblewrap now runs with --as-pid-1, and
    the first process is gnosh's: the relay to the proxy when there is
    one (already not dumpable), or else the filter, which then stays,
    not dumpable, and starts the command from its filtered thread
    instead of becoming it. Either is the namespace's init as
    bubblewrap's was: the command's status comes back (a signal's as
    128 and its number), what it leaves running ends when it ends (as
    with bubblewrap's init, checked), orphans are reaped, and SIGTERM,
    SIGINT, SIGHUP and SIGQUIT are taken and let be, as the command,
    of the same process group, is sent the same and ends as it likes
    (the relay serves its connections meanwhile; but bubblewrap, of that
    group too, ended first and took the command with it, so a stop now
    comes by the first process: 491). Where bubblewrap is
    too old for --as-pid-1, the filter's trial fails and the sandbox
    runs without the filter, saying so (369). Tested under bubblewrap
    0.9 as root and as nobody: the first process's files under /proc
    are closed to an unprivileged command, and through gnosh a
    sandboxed Bash call ran as pid 12 under the relay with Unix
    sockets refused.

373. **What gnosh was started with stays with gnosh.** From the third
    sandbox review's leads: Go opens its own files close-on-exec, but a
    descriptor left open by whatever started gnosh (a connected Unix
    socket, an agent's) passed to every command gnosh ran, a sandboxed
    one too, which could use it without making a socket. gnosh now marks
    every descriptor it was started with, past the standard three,
    close-on-exec as it starts (Linux and macOS). And on macOS a path the
    sandbox names that is not there yet is spelled as it will be: the
    nearest folder above it that is there, links resolved, then the
    rest (only its own folder was looked at, so a denied path two
    folders down under a link, as /tmp is, matched neither spelling).
    Where anything is denied or hidden, the macOS profile also refuses
    Spotlight's services (com.apple.metadata.mds and those named after
    it): Spotlight reads what the command may not, and mdfind's queries,
    a match at a time, could spell a denied file out (checked: refused,
    mdfind finds nothing). allowMachLookup can name them again.

374. **A kind of agent may keep a memory.** Claude Code's subagents take
    `memory: user | project | local`: a folder of their own that outlasts
    their sessions (its docs: the subagent's system prompt holds the first
    200 lines or 25 KB of MEMORY.md, whichever comes first, with
    instructions to keep it, and Read, Write and Edit are enabled for
    it); gnosh refused a definition with it by name. It now keeps one:
    for a definition of gnosh's own (its folders, --agents), the user's in
    gnosh's config folder (agent-memory/<name>), a project's in
    .gnosh/agent-memory/<name>, a local one in
    .gnosh/agent-memory-local/<name> (made with a .gitignore of "*"); for
    one from a .claude folder, Claude Code's places (~/.claude/agent-memory,
    .claude/agent-memory, .claude/agent-memory-local), so that both keep
    one memory of the same agent. Each sub-agent of the kind is told, last
    in its system prompt, where the folder is, what to keep there and
    how, and is given the beginning of its MEMORY.md (defused, as a report
    is, and unable to close its block); Read, Write and Edit are its
    whatever its tools list says, unless its disallowedTools takes them.
    The notes, the Markdown files under an agent-memory folder of
    .claude, .gnosh or gnosh's config folder, are left out of the
    protected paths, as Claude Code leaves them: a change to one asks as
    any edit does (acceptEdits lets one in the project be written); what
    else lies there is protected as before. The folder gnosh makes may
    hold no link below the person's or the project's folder, and
    MEMORY.md is read without following one, as a project could otherwise
    lead an agent's notes anywhere, or a file of the person's into its
    prompt; such a folder keeps the sub-agent from starting, and says why.
    The folder is not one of the sub-agent's working folders: its
    commands, in the sandbox, do not write there. CLAUDE_CODE_DISABLE_AUTO_MEMORY=1
    turns memories off, as in Claude Code. A session run as such an agent
    (--agent) is refused, saying so, as it was. A name with a slash, or .
    or .., keeps a definition with a memory from being used.

375. **A kind of agent may make room earlier.** Claude Code's subagents
    take autoCompactWindow, a token count of 100000 or more at which the
    subagent compacts, when lower than the window it would otherwise have
    (the lowest of the field, the model's window and
    CLAUDE_CODE_AUTO_COMPACT_WINDOW); a value below 100000, or "200k",
    which it reads as 200, is ignored and the subagent loads as if the
    field were absent; a session run as the agent (--agent) takes no
    account of it. gnosh refused a JSON definition with it (--agents) and
    passed it over in a file. It now takes a whole number of 100000 or
    more, in a file or in JSON: that kind's sub-agents make room at the
    lower of it and the session's window (autoCompactWindow or
    CLAUDE_CODE_AUTO_COMPACT_WINDOW), with CLAUDE_AUTOCOMPACT_PCT_OVERRIDE
    taken of it, the model's own window bounding it as any agent's. Any
    other value is not used, and /agents says so; the definition is used
    without it.

376. **/fewer-permission-prompts, worked out by the engine.** Claude Code
    ships it as a skill: the model scans the transcripts for common
    read-only Bash and MCP calls and adds a prioritized allowlist to the
    project's settings. gnosh's judges each Bash, MCP and WebFetch call of
    the folder's newest 200 session files and their sub-agents' (at most
    5000 calls) as manual mode would today (Engine.DecideAs), and groups
    those that would be asked about by the widest rules their question
    would offer (the prefix rule, "Bash(kubectl get *)", where the engine
    finds one sensible), the most calls first, 20 at most, with a call
    each as it was written. Which of them only read is the person's to
    say, not a model's: `/fewer-permission-prompts add 1 3` (or `add all`)
    keeps those, each as /permissions allow keeps one, in the project's
    local settings file; a run of its own (gnosh -p) works the list out
    again first, numbered the same. A model reading JSONL transcripts for
    this, the way Claude Code's skill does, is slow and unsure on a small
    local model; the engine's own judgement is the one that asks.
    (Since item 507 they are saved in the person's state folder.)

377. **/skill-doctor.** Claude Code's reports what each skill costs and
    how often it is used, flags the listed ones never invoked, and says
    where to turn them off, the costliest first. gnosh's says, for each
    skill, its scope, what its line costs in the model's window (as
    /skills does), and how often it ran in the newest 200 session files
    of every folder and their sub-agents': the model's Skill calls, and
    the skills the person typed (named by the words gnosh sends ahead of
    a typed skill). Those never run come first, the costliest first, each
    with /skills <name> off (or name-only); then the rest, the most run
    first; and how many tokens the never-run ones take.

378. **What the review of today's memory, sandbox and permission work
    found is closed.** A read-only review of 456d17f, 536e8cb and
    702f7f8 found no High hole in them, and one Medium in older code: the
    resolver the permission engine is given (app resolvePath) tidied a
    link's target as text, so "a/../hooks/pre-commit", with a a link to
    .git/info, was taken to land beside the link, where the system writes
    .git/hooks/pre-commit: a repository could have cp write a git hook,
    unasked in acceptEdits, on a machine whose sandbox is off. It now walks
    the target piece by piece from where the link is, as the file tools
    already did (fstools.FollowLinks), and such a cp asks. The Lows: a
    MEMORY.md could close the block it is given in with </AGENT-MEMORY> or
    < /agent-memory (now any letter case and blanks are broken);
    /fewer-permission-prompts counted calls the person had refused (now
    only calls that ran count), and a number with no list shown in the
    session was worked out again behind the person's back (now it asks for
    the list first, or the rule's words with /permissions allow); the rules
    it keeps are said with their invisible characters made visible; the
    session store's folder is read as a folder, not a pattern. The sandbox's
    first process takes over only the signals it was not started ignoring
    (a command run under nohup kept SIGHUP ignored before). Read, Write
    and Edit given to a kind of agent for its memory, where its tools list
    leaves them out, now work on files in its memory folder only, links
    followed, as Claude Code's docs do not forbid and a kind listed as only
    reading would otherwise change the project, unasked in acceptEdits.
    And, seen while testing these under load: a call is shown before the
    gate is asked about it and joins the running ones only after, so a
    side question asked between was told it was interrupted; the calls of
    the round under way are now taken as still running until their end is
    told.

379. **The sandbox keeps what lies on the way to a kept path.** The rules
    on a path kept from a command (read-only, denied, hidden) were written
    for the path as its links resolve, which is all Seatbelt matches; tried
    on scratch files on a Mac, a command could rename a file of its own
    over a ~/.zshrc that a dotfile manager keeps by a link (the rule held
    the link's target, not the link), and could make a .gnosh not there
    yet a link to a folder of its own and write its settings.json in that
    (the rule held the path as it would be, which the link took elsewhere).
    On macOS each link met on the way to a kept path, in a folder the
    command may write in, is now kept read-only by its own name, and each
    folder not there yet on the way may not be made a link, or have one
    renamed in (Seatbelt's vnode-type SYMLINK); a folder may still be
    made there. On Linux bubblewrap mounts on what a path leads to, and a
    mount cannot be put on a link: a link on the way is not kept, as a
    path not there yet is not (354), and the permission engine's own
    questions catch what they can see. But bubblewrap was given the paths
    as written, and finds where to mount inside the sandbox it is making,
    where a link to an absolute path leads nowhere: a session's folder
    reached through one, or a kept file that is one, stopped every
    command (tried on the devbox). The paths it mounts on, and the folder
    the command starts in, are now resolved first. And the cleanup review
    of the day's work is applied: /fewer-permission-prompts stops at the
    calls it judges, reads a result's fields only for a call it waits on,
    judges a call made again (as a loop's are) once, and describes past
    calls without their ids, which the shell keeps account of; a copy's
    landing is one record; the memory tools keep Read's running beside
    other reading calls; and a kind of agent's list of the fields gnosh
    could not honour, empty since its memory and its compact window came
    in, is gone with the code that read it.

380. **A tool says when it ends the turn on purpose.** A self-paced
    /loop's ScheduleWakeup and the work tree moves end the turn as they
    mean to, and the front ends told those ends from a halt by their tool
    names: the screen showed the loop's as done and the moves' as a
    quieter notice, the plain front end said "ended", and the agent's own
    notice was a warning for all. Such a tool now puts MetaPlanned beside
    MetaHalt; the turn's result says Planned; the agent's notice is
    information ("The turn ended: ..."); the screen shows done, the plain
    front end "-- done (why)", and a print run would report success (none
    of these tools is offered there now). The other half of the cleanup
    review's point, each tool writing the words the screen shows for its
    result in place of the screen's case for each tool, is not done: the
    screen's per-tool lines are Claude Code's way too, and the words would
    only move. And /sandbox on Linux names the links on the way to a kept
    path that 379 leaves unkept there, with what they lead to kept.

381. **No volume mounted over a folder on macOS.** Tried on scratch files
    on a Mac: under the sandbox's profile a command could lay a disk image
    of its own over a kept folder (hdiutil attach -mountpoint .claude,
    diskutil mount -mountPoint, diskutil image attach --mountPoint), or at
    one not there yet that it made; the mount is made by a service
    outside the sandbox, and gnosh, or git through a .git/hooks so
    covered, would then obey its files. Seatbelt's (deny file-mount),
    which those services ask the sandbox about, now stands whenever the
    files are confined: each of the three is refused under gnosh's own
    profile, and ordinary work and hdiutil create still run. A volume
    mounted where macOS puts one, under /Volumes, is not stopped, and
    covers nothing. On Linux the sandbox has a mount namespace of its own
    and no new privileges, so a mount there (fusermount's) is the
    sandbox's alone.

382. **No application's preferences written from the macOS sandbox, and
    no signal sent out of it.**
    The preferences service (cfprefsd, which defaults write and every
    program's settings go through) writes ~/Library/Preferences outside
    the sandbox, past every path rule: tried with a made-up domain, a
    sandboxed defaults write landed although writes to that folder were
    denied, and Terminal's preferences, for one, can name a command for
    each new window to run. Seatbelt's (deny user-preference-write) now
    stands whenever the files are confined; reading preferences still
    works. Also tried while looking for more such services: launchctl
    setenv is refused to a sandboxed command by launchd itself. And a
    command could signal any of the person's processes (gnosh itself, an
    editor, a server, an agent), where Linux's sandbox, with a pid
    namespace of its own, sees none of them: (deny signal) with (allow
    signal (target same-sandbox)) now keeps it to its own, its children
    and its shell still signalled (tried on a Mac). A server a command
    left running in the background is stopped through gnosh, as on
    Linux. What is left different: on macOS a command still reads the
    person's other processes' command lines (pgrep -lf); Seatbelt's
    process-info rule does not hide them (tried).

383. **/code-review --max-findings.** Claude Code's /code-review takes
    --max-findings <n>, or all for every finding, and keeps the choice
    until --max-findings default. gnosh's /review (and /code-review)
    takes it the same way, as --max-findings n or --max-findings=n, from
    1 to 1000: the model is told to report at most n findings, the most
    important first, or every one; low's three give way to it. The
    choice is kept in the user's state file (reviewMaxFindings, beside
    the models /model keeps), from a session somebody attends; a run
    (-p) uses it for itself alone, as it keeps no choice. A value the
    state file holds that this gnosh cannot read is left out, and the
    review reports as its level asks.

384. **CLAUDE_CODE_SUBPROCESS_ENV_SCRUB.** Claude Code, with this
    variable set to 1, starts its subprocesses (commands, hooks, stdio MCP
    servers) without the credentials it was started with, and keeps them
    for its own requests; its docs give the rules by example. gnosh does
    the same (internal/envscrub; 1, true, yes or on): the shell's
    commands, a skill's !`commands`, hooks, stdio MCP servers (their own
    env from their settings laid over the scrubbed one, as that is how
    the person hands them what they need), LSP servers, the status line,
    the file suggestion command, gnokey and gnosh's own git (a
    repository's git hooks run under it) start from the environment
    with no variable whose name says credential (TOKEN, SECRET, PASSWORD,
    PASSWD, PASSPHRASE, APIKEY, CREDENTIAL(S), API_KEY, ACCESS_KEY,
    PRIVATE_KEY, AUTH_KEY, a long value under a name ending in KEY) or
    whose value has a credential's shape (a key a service hands out: sk-,
    ghp_, glpat-, AKIA... with a digit in what follows; a private key; a
    JSON web token; a URL with a password in it), and no
    CLAUDE_CONFIG_DIR, GNOSH_CONFIG_DIR or GNOSH_DATA_DIR; the settings'
    env block's included. Kept, as in Claude Code: GITHUB_TOKEN, GH_TOKEN
    and their Enterprise names, the proxies (HTTP(S)_PROXY, ALL_PROXY,
    NO_PROXY), GIT_CONFIG_COUNT and GIT_CONFIG_KEY_n/VALUE_n; a package
    index's URL (*INDEX_URL, *_REGISTRY, *_INDEX) without the name and
    password in it; and a file's path, which is where a credential is
    kept, not the credential (GOOGLE_APPLICATION_CREDENTIALS,
    PASSWORD_STORE_DIR). gnosh started again by gnosh (/restart, a work
    tree, the background) keeps them. With the scrub on, the sandbox
    takes back filesystem.disabled from every file, and on Linux every
    command runs in it: the person's ! commands too, excludedCommands,
    the model's asking out of it and allowNestedUserNamespaces taken
    back; /sandbox says so. CLAUDE_CODE_SCRIPT_CAPS and
    CLAUDE_CODE_MCP_ALLOWLIST_ENV are 385.

385. **CLAUDE_CODE_MCP_ALLOWLIST_ENV and CLAUDE_CODE_SCRIPT_CAPS.** Two
    of Claude Code's companions to the scrub (384). With
    CLAUDE_CODE_MCP_ALLOWLIST_ENV on, a stdio MCP server starts from a
    baseline alone, what a program needs to run as the person (PATH,
    HOME, USER, LOGNAME, SHELL, TERM, LANG, LANGUAGE, LC_*, TZ, the
    temporary folder's variables, the XDG folders), with its own env
    from its settings laid over it, in place of the environment gnosh
    was started with; Claude Code's docs say "a safe baseline
    environment" and name none, so the list is gnosh's. With the scrub
    on, CLAUDE_CODE_SCRIPT_CAPS, a JSON object of whole numbers by a
    text ({"deploy.sh": 2}), caps how many of the model's commands
    holding each text may run in the session, its sub-agents' with it:
    one more is refused, saying which cap; the text is matched as it is
    written, so "./deploy.sh $(x)" counts, and what runs a script again
    by other means (xargs, find -exec) is not seen, as Claude Code's
    docs say of theirs. The person's own ! commands are not counted. A
    value that cannot be read caps nothing, and the person is told. And
    the scrub's PID namespace: on Linux, Claude Code runs commands with
    the scrub in a PID namespace of their own, and without one the scrub
    would mean little there, since a command reads the environment of the
    person's other processes, gnosh's and the shell that started it among
    them, through /proc (/proc/<pid>/environ). gnosh's sandbox gives its
    commands one already; a command that runs outside it, with the scrub
    on, runs under bubblewrap with the files as they are and a /proc of
    its own (--dev-bind / / --unshare-pid --proc /proc): tried on the
    devbox, it sees five processes, not gnosh's (how one is stopped, and
    what it leaves running: 491). Where bubblewrap cannot
    make one, the person is told. On macOS another process's environment
    is not readable (sysctl's KERN_PROCARGS2 gives its arguments alone,
    inside the sandbox and out: tried), so the scrub needs no more there.
    /status says the scrub is on.

386. **A session's name: 200 characters, and none that is invisible.**
    Claude Code, from every place a session is named, replaces control
    and invisible characters with spaces, caps the name at 200
    characters, and refuses a name that is empty once the invisible
    characters are out ("That name is empty once..."). gnosh cleaned
    names the same way but cut them at 120 bytes, and took an invisible
    name for no name (/rename showed the old one, /clear cleared
    unnamed, gnosh session rename wrote an empty name). Now a name the
    person gives (/rename, /clear, /branch, gnosh session rename,
    --name) keeps up to 200 characters, and one that is nothing once its
    invisible characters are out is refused, saying so; --name is
    refused before a session is made. The name gnosh makes of a first
    prompt stays as short as lists show it (120 bytes, with an ellipsis).

387. **The prompt box keeps to the bottom of the screen, and the task list
    stands above it.** Jae, 21 November 2026, using gnosh over ssh on the
    Mac Studio: "the txt field (and attached lines see clipboard do not
    stay on the bottom of the screen... and the todos should be above the
    prompt not below it... things like that. vs claude code". His
    screenshot had the working line, then the prompt, then five tasks,
    then the status line. Two things moved the box up off the last row.
    Lines that moved from the live region to the scrollback were
    committed in one write, which drew the old region again under them,
    and the region without them was set in a second: at the bottom of the
    screen the first write scrolled the screen by their height, and the
    second left as many rows empty under the box (tried in the screen
    emulator: three streamed lines committed left the box four rows up).
    And the region gets shorter by itself all the time (a folded
    thought's rows go when it ends, the working line when a turn ends, a
    list when it closes), which the renderer met by erasing the rows it
    gave up, at the bottom. Now the session commits and redraws in one
    write (term.Renderer.CommitLive; the side panel's too). And the
    renderer keeps the region at the bottom once it has come down to it:
    it is told which row the cursor is on (gnosh already asked the
    terminal where the cursor is at start, for the column; now the row is
    kept, and the terminal is asked again after a resize and after the
    screen was lent to the shell or an editor), follows that row through
    its own cursor movements, and when the region would leave rows empty
    under it, puts blank rows above it instead, which the next committed
    lines fill, so nothing scrolls for them. Until the region reaches the
    bottom, near the top of a screen not yet full, it shrinks as before,
    as Claude Code's classic screen does: the box follows the
    conversation down. An answer that comes after more was drawn is
    brought up to date with the moves since its question; only the last
    question's answer counts, one asked before a resize or a Reset does
    not, and a terminal slow to answer is asked again. Clear (exit,
    Ctrl+Z, the editor, Ctrl+L) takes the blank rows away with the
    region, so the shell's prompt comes right under the conversation; a
    terminal that answers no questions keeps the old behaviour. The task
    list moved above the box, under the working line, as Claude Code
    shows its list; the prompts that wait stay right above the box, and
    the box, its status line and a key's short notice are the region's
    last rows.

388. **A Gno call's receipt does not quote again what its code says.** Jae,
    21 November 2026, with a screenshot of a mem.Ask call on the Mac
    Studio: "see clipboard... there's redundancy". The call was shown
    headed by its code, which held a long question for him, and mem's
    receipt under it began "asked `decode-gothfry-lyrics/jarvis-settled-
    holds-no` "Jarvis settled it: it holds no wallet, and the /agent
    studio-kid reservation onl…"": mem names what a call made by its
    name and its title, and the title was the code's own words, cut
    short. Now the person is shown the receipt without the quoted texts
    that a string in the call's code already holds (whole, or cut short
    with "…"; line breaks and runs of spaces count as one space, as a
    receipt's line writes them, and a text under three letters is left):
    "asked `…/jarvis-settled-holds-no` (for the user); `decode-gothfry-
    lyrics` waits on it; next: `…/pull-comments-quoting-lyrics` "pull
    comments quoting lyrics"". What mem decided stays, with the titles
    of items the code does not name. The model's copy of the receipt is
    as mem wrote it: the change is the screen's (internal/ui/memecho.go),
    and mem's receipts, its documents and the recorded runs are
    untouched. The model went on to say the question a third time in its
    reply ("Full quote:"); what the model is told about that is its
    prompt's wording, left to Jae.

389. **What an answer quotes is not in the answer's green.** Jae, 21
    November 2026, with a screenshot of an answer quoting jarvis behind
    the purple bar: "the stuff to the right of the purple bar shouldn't
    be green". The Markdown renderer drew a block quote's prose in Text,
    which gnosh sets to the answers' phosphor green (item about Jae's 16
    November colours), so a quote read as the model's own words. The
    Markdown theme now has a Quote style, the prose of a block quote in
    place of Text, with emphasis, links and code drawn over it as over
    Text; gnosh sets it to the terminal's own colour, and the bar stays
    purple. The renderer's own default theme draws prose and quotes
    alike in the terminal's colour, so nothing changes there. A heading
    or a table inside a quote keeps its own look.

390. **The prompt box is on the bottom rows of the screen from the first
    frame.** Jae, 22 November 2026, after item 387 shipped and he logged
    in to the Mac Studio again, now inside tmux: "it's still doing that
    thing here the text field is not fixed on bottom of screen". Item 387
    kept the live region at the bottom only once it had come down to it,
    as Claude Code's classic screen does, so on a screen not yet full (a
    new tmux window, a short conversation) the box stood under the
    conversation, mid-screen. Now, whenever the renderer knows the
    cursor's row, the region's last row is the screen's last row from the
    first frame: blank rows above the region make up the difference, and
    the conversation fills the screen from the top down to it, as in a
    chat, or Claude Code's fullscreen mode. Clear still takes the blank
    rows away with the region, so the shell's prompt comes right under the
    conversation when gnosh ends; a terminal that answers no questions
    keeps the old behaviour.

391. **A paragraph is never seen in two pieces.** Jae, 26 November 2026,
    over ssh to the Mac Studio, of an answer he copied from the screen
    with a blank row between "...flatter a bad" and "lemma, though,
    ...": "green text has newlines where it shouldn't", and "yes" to
    taking the blank row out. An answer's rows are committed as the
    Markdown renderer declares them final, and the last row of a
    paragraph stays open until the paragraph or the reply ends, which
    takes as long as the model takes to write a call after it. The open
    row stood in the live region under the region's first blank row (the
    one between blocks), and on a screen not yet full under the blank
    rows that keep the region on the bottom rows too (item 390), so the
    paragraph was seen in two pieces, and a copy of the screen took the
    blank rows with it. Now, when what is still being written begins
    with the answer's own next rows, and its earlier rows are the last
    thing committed, no blank row goes above them, and the renderer keeps
    them right under the committed lines, above the blank rows that keep
    the region down (term.Renderer.SetJoined). When they are committed in
    their turn, nothing on the screen moves. The line end at each row of
    a copied paragraph stays: gnosh wraps prose itself, and the terminal
    draws one line a row.

392. **/clear does not wait for the turn.** Jae, 26 November 2026, over
    ssh on the Mac Studio, where a long conversation took minutes to
    answer: "but /clear doesn't work when it's thinking on a previous
    prompt... i have to wait. i don't want to". Claude Code keeps a
    command typed while a turn runs until the turn ends (`spec/cc`
    interactive.md, 2.8), and gnosh kept /clear so too. Now /clear, and
    /new and /reset with it, typed while a turn runs stops the turn, as
    Esc does, and runs as soon as the turn's end is in. What the person
    had queued comes back into the box first, so that none of it starts
    another turn in the session being left, and none of it is lost. A
    turn that starts before the session has gone idle, such as one a
    prompt of gnosh's own begins, is stopped too. A side question that
    waits (/btw, /recap) is let go, as for /exit. The session is not
    cleared under a turn that is still stopping: that turn's last events
    and the new session's reach the screen by different ways, in either
    order. /resume still asks for Esc first.

393. **The large-step line reads the conversation's size as the request
    goes out, and the waiting line knows its own request.** Jae, 26
    November 2026, in gnosh on the Mac Studio, after a turn waited nine
    minutes for its first word: "why does it need to wait so long for a
    response", then "fix the failure, i guess there's a bug". The session
    had stood five days in one todo that was never popped; it grew to
    about 226K tokens and slid twice, and after each slide the server read
    the whole conversation again, at about 360 tokens a second. The line
    that should have come before (frames.md §8.7) had been spent on 21
    November, the one time it is given: the reminders were told the size
    counted for the last request, which still held the 91K tokens a
    sub-todo took out as it popped, so its parent, back on top, read as
    having just taken them in and was told it was large. When its own
    work made it large, a day later, nothing came. The reminders are now
    told the size measured as the request goes out (§10's T − E), so a pop
    or a slide made since the last request counts, and the line comes a
    round sooner than it did, the last round's results counted. The nine
    minutes were shown as "the server is also answering 1 other request":
    llama.cpp's builds of late 2026 give a slot's n_prompt_tokens as the
    count so far while it reads (what it has read and the batch in hand),
    so no slot was about as long as the session's estimate until the
    reading was nearly done. With a slot idle, so that the request waits
    for none, the one busy slot that is still reading (its reply not
    begun: next_token's n_decoded is 0) a prompt not yet past the
    request's length is now taken for the request's: "reading the prompt:
    75.9k of about 215k tokens", the total the estimate until the server's
    count passes it. With every slot busy, or two such slots, nothing is
    claimed.

394. **The working line names what a command runs.** Jae, 26 November
    2026, over ssh on the Mac Studio, of "running cat >
    /tmp/bucket/main.go <<'EOF' · 2m 05s · Esc stops": "why is it stuck
    seemingly", and "do it" to naming what runs. The command wrote a
    file with a here-document and then ran `go run main.go | tail -15`:
    the `cat` had ended at once, and the minutes went to the program,
    while the line named only the command's first line, which is all a
    call's heading takes. Now, once a command in the foreground has run
    2 seconds, the shell tool looks each second at the processes of its
    session and names the programs whose parent is one of the command's
    shells: the shell gnosh started, the copies of it that a pipeline or
    a subshell makes, and a sandbox that wraps it, all of which carry
    the shell's arguments, among them the file for the command's last
    directory, which nothing else names. Each program is named by its
    command line as it would be typed, its name without its folder, cut
    at 200 characters; several are named in the order they began, with
    commas between them ("go run main.go, tail -15"), since the
    processes do not say whether pipes join them. What a program started
    is not named: `go run` is, the program it builds is not. A name is
    said once it has been seen twice, so that a quick program does not
    flash past, and it stays while the shell runs nothing of its own
    for a moment. It goes to the person as a Progress of the stream
    core.StreamRunning, which the agent passes on as a ToolRunningEvent;
    the model is not shown it. The arguments come from kern.procargs2 on
    macOS and /proc on Linux; elsewhere nothing is named. A command on
    another machine is not looked at: here it is only ssh.

395. **What is still being written stands under the conversation, and the
    blank rows that keep the box down go under it.** Jae, 26 November
    2026, with a copy of the Mac Studio's screen that had five blank rows
    between an answer ("... seconds instead of minutes.") and the call
    after it ("$ cat > /tmp/bucket/main.go <<'EOF'") while the call ran:
    "too many blank spaces". The region gets shorter by itself (item 387):
    a folded thought's heading and its last four rows go when it ends.
    The renderer keeps the box on the bottom rows by putting blank rows
    above the region (item 390), and only the answer's open rows stood
    above them (item 391), so once the answer was committed the call's
    heading stood under the blank rows, apart from the answer, until the
    next committed lines filled them. Now all that is still being written,
    the reasoning while it is folded, the answer's rows that may still
    change and the calls in flight, with the blank row above it, goes on
    with the conversation (term.Renderer.SetJoined), and the blank rows go
    under it, above the line that says what gnosh is doing. The blank
    space does not go away while the box is kept down: it is below what
    is being written now, where the call's output and the next rows come.

396. **The model restarts gnosh, in place of itself.** Jae, 26 November
    2026: "allow gnosh to restart itself, like when i say 'restart
    yourself', or when it thinks it needs to, but keep a root PID so gnosh
    can still be killed externally". A Restart tool does what /restart
    does: the call ends the turn, the session closes, and gnosh starts
    again in it from the program file there is now, with the same flags
    and --resume, a work tree carried as /restart carries it. The gnosh
    that starts is told it was the model's call (GNOSH_RESTART_ASKED,
    with the call's reason, taken from no settings file, as the other
    handoff markers are), tells the model so, with the build it runs and
    the one it took over from, and starts the turn that goes on with the
    task, as a session EnterWorktree moved does. The process id stays:
    gnosh starts again by exec, in place of itself, so the id a
    terminal's pane, a supervisor or a kill from outside holds is gnosh's
    still, nothing runs beside it, and what the session started is
    stopped first, as the session closes. A test at a real terminal
    checks it: a command before the restart and one after it see the same
    parent, and a SIGTERM to the id gnosh was started with ends the gnosh
    that started again. The tool is an attended session's, offered where
    gnosh can start itself again, never to a sub-agent (its tools are
    taken before the tool is added) or to a run. It never asks, as
    EnterWorktree, which also starts gnosh again, does not. It is refused
    while work runs in the background or the person has sent more that
    waits, as a move is; and a gnosh the model restarted refuses another
    restart until the person has sent something, so that a model cannot
    restart for ever.

397. **A deep thought falls mostly in purple.** Jae, 26 November 2026,
    of the working line's colours in a thought: "the color scheme isn't
    what i want when multi colored... remember the old gnosh color
    scheme? I think it was green, yellow but mostly purple and
    something". The earlier gnosh kept Crush's purple and hot pink as
    its base, with green and gold only as hints, and its fades ran
    green, blue, purple, pink and gold. The fall's drops took four
    colours in turn, one each: the site's blue-green, the purple, the
    hot pink and the gold. Now they take seven in turn, four of them
    purple: Orchid (#BE58FF, the earlier gnosh's purple), the mint
    (#00FFB2), Violet (#8B5CF6), Blush (#FF82D3, its pink), Orchid, the
    gold (#FBD237) and Violet, each drop's tail fading into the next.
    Violet is not the earlier fade's blue (#7680EE): in 256 colours,
    which is how Jae mostly sees gnosh, that one is a cornflower blue
    (69), and this one stays a purple (99); the seven are 135, 49, 99,
    212, 135, 220 and 99 there. With sixteen colours they are the
    terminal's magenta, green, bright blue, bright magenta and yellow.
    The rest of the screen keeps its colours, the prompt mark's
    blue-green among them.

398. **A command's line keeps its time.** Jae, 26 November 2026, a
    while after item 394 was installed: "is it stuck now?". It was not:
    the command had run a few seconds, but the line named it as `ssh
    workbench 'python3 - <<'\''PYEOF'\'' src = open(...`, a whole Python
    script handed to ssh as one argument, quoted for a shell, which took
    the whole width, and the time and "Esc stops" fell off the end. A
    line with no time looks stuck. Now the tool calls' own words (what
    a command runs, which may be as long as anything) are cut with "…"
    to leave room for the time, unless that would leave fewer than 12
    cells of them; gnosh's own words on the line, made to fit, are not
    cut. And a program is named for a person to read, not for pasting:
    an argument with a space in plain double quotes, and one of several
    lines cut at its first line, "…" after it, as in `ssh workbench
    "python3 - <<'PYEOF' …"`.

399. **The session works on its own while the person is away.** Jae, 26
    November 2026, of gnosh on the Mac Studio: "i want ssh studio to always
    be doing something in the background after an idle like a minute...
    such that it doesn't affect my UX in terms of responsiveness etc, so
    that it extrapolates from my recent line of thinking, or does what else
    is priority, in the background. i want to see that in the prompt or
    sidebar too; in short, i don't want the studio to be idle for long".
    The awayAfter option (seconds; 0, the default, is off; not from a
    project's file, since a project must not set a session working
    unattended) has the interface tell the session (Controls.Away) once
    the session has sat idle, with nothing asked and no key pressed, for
    that long, once for each time away; a key or a turn's end starts the
    count again. The session then sends itself a hidden prompt of its own
    (Source "away"): take the next step the recent work most likely calls
    for, or the most pressing open todo in mem, as a todo of its own,
    pushed and popped; only what stays on the machine and can be undone,
    anything else left to the person as a mem ask; and AWAY_IDLE alone on
    a line when nothing is worth doing. The turn runs in the conversation
    itself and not beside it: the model has the whole line of thought, and a model server of one's
    own keeps the conversation's cache. A conversation beside it would
    take that place among the server's slots (the Studio's server keeps
    the session on slot 0, with two of its four slots held by another
    client), and the person's next prompt would wait while the server read
    everything again, minutes at 200K tokens. The person's next prompt
    stops the turn at once, as Ctrl+X Ctrl+S does, and goes out on that
    cache; what was done is kept. AWAY_IDLE, a failed turn, or Esc rest
    the work for ten of the option's waits; the person's next prompt ends
    the rest. Plan mode, /loop and anything in hand or waiting keep it
    from starting. The person sees a quiet line as such a turn starts
    ("Working on its own while you are away: your next prompt stops it,
    and what it did is kept.") and "on its own while you are away" on its
    working line.

400. **The pace check: a look beside the work at whether it is the
    time-efficient way.** Jae, 26 November 2026: "when a task/prompt/todo
    takes too long, every minute there should be a little frame that pops
    up, 'is this time efficient?' (better wording needed); and this system
    should extrapolate to emergencies too, so by default 1 minute, but
    some things will require every 10 seconds... can it handle even every
    second? ... should look briefly to see if it's the time efficient way
    to do something. of course you can't dwell on that either so i guess
    it should be its own lane? and when running bash scripts or whatever i
    guess, if it doesn't complete in 3 seconds is it worth thinking 'is
    this working?' kinda thing". The paceCheck option (seconds; 60, the
    default; 0 is off; sessions a person attends) has a look taken beside
    a turn once it has run that long. A short side request (pace-check,
    pace-request) is shown the task, the mem todo in hand, the time so
    far, the turn's newest thirty steps with when each began, how long it
    took and how it ended, what the agent does now (a command and how long
    it has printed nothing, or how long the model has been writing its
    reply) and the turn's last five looks; it answers one line of JSON:
    "ok", "faster" with the quicker way, or "stuck", and in how many
    seconds to look again. That time, kept within a second and ten
    minutes, is how the check rises to an emergency (5 to 15 seconds) or
    settles into a long, steady job: each look says when the next comes. A
    look takes as long as the model takes to answer, so "every second"
    means one look after another. A Bash command that has printed nothing
    for three seconds is looked at at once, once for each silence. "ok" is
    shown for a moment under the status line ("pace 1:00 · on pace: …");
    "faster" and "stuck" are kept in the conversation ("pace 3:05 · stuck:
    …") and told to the model with its next request (pace-note): gnosh's
    own look, to weigh for a moment and no more, so that the clock never
    ends the work by itself (item 10's rule). A command found stuck goes to
    the background, as Ctrl+B sends it, so that the model has the turn
    back at once. The look is its own lane: SideRequest.Beside sends it
    while the session's own request runs, and only where side requests
    have a place of their own (agent.SidePlace): a provider's
    sideExtraBody (new: merged into side requests only, such as
    {"id_slot": 1} for llama.cpp), a small model on another server, or a
    server that is not local. Elsewhere no look is taken, and a person who
    set the option is told why, once: a side request beside the session's
    on a local server would take the conversation's place in the server's
    cache, minutes of reading it again at 200K tokens (item 399's
    finding). sideExtraBody keeps every other side request (names,
    reviews, suggestions) off the conversation's slot too; a side question
    about the conversation (/btw) still goes where the conversation is.

401. **A reopened session measures its conversation as the closed one
    did, and a stopped summary says so.** Jae, 27 November 2026, after
    restarting gnosh on the Mac Studio: "ssh studio is broken... it's
    taking longer than it should", then, told the conversation was near
    the end of its window: "what do you mean full? shouldn't happen." The
    process he closed had measured the conversation by the server's count,
    222,855 tokens, under the point where room is made (242,144 of
    262,144). The new one had no count yet and went by its estimate, about
    a seventh over: 255,772. The session stood in no frame, so there was
    nothing to slide, and every prompt after the restart began a summary
    of a conversation that fitted. The new build's system prompt was not
    the old one's, so the server's saved reading was no use, and each try
    began reading some 215K tokens again at about 400 a second: nine
    minutes before the summary could begin. Each try the person stopped
    was shown as "The conversation was summarized: about 256k tokens
    before, about 0 after", though nothing had changed. Two things now.
    Each reply keeps, beside the provider's count, the loop's estimate of
    the request it answered (the session file's "est"), and a session
    opened again ties its estimates to the newest such pair, as the
    process that wrote them had: from a reply of the model the session
    uses, and none from before the newest summary, after which the count
    of the long conversation is no guide; a log written before this keeps
    no estimates and is measured as before. And a summary that is stopped
    ends as stopped (SummaryEvent.Stopped), not as a success with about 0
    tokens after: "The summary was stopped. The conversation is as it
    was." (a summary asked for by hand said so already, and still does,
    once); print mode no longer writes a compact boundary for it. On the
    Mac Studio the conversation's own requests now go to slot 0 by name
    (extraBody {"id_slot": 0}), beside the side requests' slot 1 (item
    400): the server had kept the conversation on slot 0 only by matching
    its start, and after the restart nothing matched, so the tries went to
    slot 2, jarvis's, and then to slot 1, each one starting again from
    nothing.

402. **The root is a frame too: a session in no frame slides instead of
    being summarized.** Jae, 28 November 2026, told why the Mac Studio's
    gnosh had made a summary the night before (item 401): "look, the
    whole thing about gnosh is no compaction. why is it compacting", and,
    offered a slide for a session that stands in no frame: "it should
    always operate in a frame." The session had grown for hours outside
    any todo. After its last todo was popped (27 November, 16:45 UTC)
    the model went on at the root, and the conversation grew from 146K
    to 210K tokens in two hours with no frame open. The slide cut
    only in the frames a session stood in, so at the point (242,144 of
    262,144) there was nothing to cut, and the summary ran. Now the root
    counts as a frame. A session that stands in no frame, having entered
    none or left the last, slides the oldest rounds of its root as the
    rounds before a first frame slide (frames.md §8.3 (r)): its first
    round stays as the anchor, the turns before the prompt being answered
    go before the turn's own rounds, and the newest stay. The slide entry
    names no frame, and a recorded one stays the root's when a frame is
    entered later. No frame line names the root, so the model is told by
    a note of its own at every moment, before a typed prompt too:
    "Earlier rounds of this conversation left your context to make room;
    what you kept in mem is still there, and mem.Show() has its outline."
    The person reads "slid the oldest part of the conversation: about N
    tokens out of the model's context, instead of compacting". A summary
    is left for what has nothing to cut: a round bigger than the window,
    or a root with no round between its first and its newest.

403. **A running call keeps the last rows of its code until its output
    fills them.** Jae, 28 November 2026, of a screen of the Mac Studio's
    gnosh: "newline gap". The model had written a command over ssh that
    began with a heredoc, and while it wrote it the live region showed the
    call's heading and the last three rows of its code. When the call
    started, those rows showed its output instead, and it had none: the
    script's output went through `head`, which holds it until the end. The
    region was three rows shorter, and the renderer, which keeps the
    region on the bottom of the screen and cannot move the scrollback down
    again, stood blank rows between the call's heading and the line that
    said what was running, for the two minutes the command ran. A call that
    has started now keeps the last rows of its code under its heading
    until its output fills them, a row at a time, as a terminal would
    show a command and then what it printed. The region does not shrink
    as the call starts, and there is nothing to leave a gap.

404. **In the task list, what is done gives its rows up to what is
    not.** Jae, 29 November 2026, of the Mac Studio's list: "these lines
    are annoying", over six rows of it, "[x] tick 230: monitors; light
    pass — hourly syndication tweet-result check" to the same of tick
    235. The model there worked in a loop, and made a todo of each turn
    of it, entered and popped, so that the turn's work left its context:
    what frames are for. The goal's list had come to 22 todos, 17 of them
    done. A list longer than its eight rows showed the tasks around the
    one in hand, beginning one before it, "so that what was just finished
    is still in sight". With the tick in hand the last of the list, that
    was six finished ticks over it, each saying what the others said, and
    the goal's four todos still open were out of sight behind "and 15
    more tasks". Now what is done gives way first. A list longer than its
    rows lists only what is not done, and from the task in hand on when
    that is longer than the rows too. A list that fits is listed whole,
    since a plan of a few steps reads best with its ticks, but for the
    done tasks that read as another task of the list does, their numbers
    aside ("tick 8: ..." beside "tick 9: ..."): the turns of something
    done over and over, which filled a short list the same way. The row
    that counts what is not listed says "and 17 tasks done" when all of
    it is done, and "and 23 more tasks (12 of 30 done)", as before, when
    it is not. The Studio's list as it stood reads its four open todos,
    the tick in hand, and "and 17 tasks done".

405. **A todo made of a thought reads by its name in the task list.**
    Seen on the same screen (item 404): one row of the list was a ticked
    box with nothing beside it. mem.Frame(id).Think("...").Push() makes
    the thought a todo, and such a todo has no title: mem names it by its
    name alone (`sign-up/try-work-address`), and says the thought when
    it is entered. The task list took the title for the line's words, so
    the line had none: a bare "[x]" in the list, "in `id` """ on the line
    that reads the frame, and "5.  (in progress)" in the reminder the
    model is given of where its todos stand. And a session's file that
    kept such a list was not read when the session was opened again, a
    line with no words being taken for no list of this build's, so the
    list was gone until the next kept call on mem. A todo with no title
    now reads by the last part of its name, in backticks as a name is
    written, in the list and in the reminder; the line that reads its
    frame says "in `id`" and quotes nothing; and a list kept with a named
    line of no words is read, that line by its name.

406. **A session is told when its instruction files change.** Its files
    were given to a session once, ahead of its first prompt, and read
    again only after a summary (the instruction-files review of 20
    November). Since item 402 a session in no frame slides too, so a
    session may run for days and never have a summary, and then nothing
    its person wrote into a file ever reached it: not in the running
    process, and not in a later one that took the conversation up again,
    which read the files anew and gave none of them, the conversation
    having had its first prompt long before. Seen on the Studio on 7
    December: at 04:21 its person had rules for one site written into
    his GNOSH.md, the first of them never to put a build of that site
    live by hand; at 04:43 the session, at work on the site since days,
    did, and the site's pages were empty again. Now the files are looked
    at before each request, as the settings are (the same moment,
    BeforeRequest; a look is a few lookups of size and time). When one in
    effect from the start has changed, they are read again and the model
    is given a note, stored like any reminder: under "Changed standing
    instructions", a file that only grew at its end by what was added (a
    rule added to a long file is then what the model reads, not the file
    it was already given with the rule somewhere in it), a file edited
    otherwise whole, a new file whole, and a file that went by its name,
    each with a line that says which it is. The person sees one line:
    the files' names, and that the model is told before its next reply.
    A file saved again with the same text is nothing to tell. The first
    look of a process is at the conversation itself: a file in effect
    that the conversation does not hold as the file is now is given
    whole, and held from then on, so that taking the session up a second
    time gives nothing. The files given along the way stay given:
    reading again forgets them, so each is looked up once more where the
    model first met it, one that reads the same is not said twice, and
    one that changed is told with the rest. A summary still gives the
    files back as before. What is not done: a file given by what was
    added to it is given whole once more by the next process that takes
    the session up (the conversation holds it in two pieces, and the
    look asks for one), and a file that went while the session was
    closed is not noticed, since only the running process knows what it
    was given.

407. **A loop that waits on its own name is refused.** Seen on the same
    day: the session waited for a job on another machine with
    `while pgrep -f seedposts >/dev/null; do sleep 60; done; echo
    SEEDER-DONE` (the job's name is changed here). The job ended ten
    minutes later. The loop was still
    going after an hour and a half, and the session never heard that the
    job was done: the shell that runs a command is given the whole
    command as an argument, here (`sh -c`) and through ssh alike, so
    `pgrep -f seedposts` found the shell that was asking, every time. A
    command with a `while` or `until` that asks `pgrep -f` (or
    `pkill -0 -f`) for a plain pattern is now refused before it runs, in
    the foreground or the background, here or on a declared host or
    inside an `ssh '...'`: the refusal says why the loop cannot end, and
    the two ways that do, the pid kept when the job was started
    (`wait $pid`, or `while kill -0 $pid`) and a pattern that cannot
    match its own text (`pgrep -f '[s]eedposts'`). Such a pattern, one
    the shell fills in (`"$name"`), `pgrep -x`, a `pgrep -f` outside a
    loop's question and the text of a here-document are let through, and
    so is the person's own command. It is a rule of the shell tool's own
    (`rules.go`), not a permission rule: a script file gets past it, and
    there the loop ends, the script's command line being its name.

408. **Other work asked for inside a todo is a todo of its own at the
    top, and mem keeps the way back.** Jae, 7 December 2026: "when i ask
    studio to do something while it is already doing something, even
    though it is unrelated it becomes filed as a todo of the last thing.
    instead it should make a new top level (or appropriate) todo, and
    keep a linked list marker on where to resume after the new todo is
    done." The frame line, which every prompt typed inside a todo
    carries, asked for the filing he saw: "Other work the user asks for
    meanwhile goes in a frame of its own: mem.Todo("rename the port
    flag").Push()", and a todo made that way is made under the frame the
    session stands in. The frame of its own was right (frames.md §14,
    case 3: pushed inside the todo, popped, carry on, its work leaving
    the context with its pop). Its place in the plan was not: the todo
    in hand could not be closed before work that was never its own, the
    outline showed that work as a part of it, and whoever read the plan
    later read it so. The line now says "Other work the user asks for
    meanwhile is a todo at the top, not under this one:
    mem.Later("rename the port flag").Push(); its pop brings you back
    here." (109 tokens of the line's 110.) Later and Push did that
    already when called from inside a todo: the new todo stands on the
    session's stack over the one it was asked in, which stays open and
    held. What was missing is now said and kept. Entering a todo from a
    frame it is not under records that frame on it (`Resume`, layout 7):
    the receipt says the todo in hand "stays open under it, and held by
    you: mem keeps it as where you go on", the outline marks the new
    todo "then back to" it for every session that reads the plan, and
    its full view says where it was taken up from. A todo taken up from
    one that was itself taken up keeps that one, so they read as a list
    back to the first. The mark goes when the todo is closed or left,
    and when it is entered again from the root or from its own parent.
    The close of such a todo ends with "next: you are back in" the todo
    below it, "where you took this one up: go on with it from where you
    left it, and pop it once it is done"; before, a todo at the top was
    told only that a whole plan was closed, the hint being worked out
    from its parent, and it has none. mem.Leave says the same. Work that
    belongs under another todo is mem.Frame("name").Todo("…").Push(),
    kept the same way: the line has no room to say it, and
    mem.Help("Later") and GNOMEM.md do. A store of layout 6 is rebuilt
    from its journal when it is first opened. Not done: gnosh does not
    judge for the model whether what the user says is the todo's own
    work or other work, and the task list above the prompt shows the
    stack and the plan the last call touched, as before, without the
    mark.

409. **The task list shows every todo the session has open, wherever it
    filed it, and the way back.** Jae, 7 December 2026, with the Studio
    session's list under his words: "i asked ssh studio to improve
    itself while it was doing something else and yet i don't see it in
    the list". The list was the last top-level todo a call of the
    session changed, with its direct todos (mem.md §15 as it stood). That
    session stood five todos deep in the first thing it had been asked:
    a todo filed under the todo in hand, or under any todo but that
    first one, was in no line of the list. Item 408 then sent other work
    to the top, where the list did worse. A todo filed there with
    mem.Later became the list, as one line, and the line read the frame
    the session stood in: the new todo was named nowhere, and the task's
    own lines were gone. One entered there showed alone, and its close
    left one ticked line while the session was back in its task. Now mem
    hands back the session's whole list after every kept call that
    changed a todo or the stack (`mem.Tasks`, `MemList`; `MemLines` maps
    it). First the task in hand with its todos: the top-level todo the
    session stands in, and at the root the last one the call changed, as
    before. After the line that holds the todo the session stands in,
    the open todos directly under that todo: "under it: …". Then the way
    back, nearest first, from each todo on the stack that was entered
    from outside it (item 408's `Resume`): "then back to `id` "words"",
    in the place of the task's own line when one holds it. Last, the
    session's other open todos at the top, the newest first, so that
    what was asked last is in sight when there are more than the list
    has rows for: those it made or holds. A todo is listed once. A session that is opened again
    reads its list from mem off its start, as the session and with its
    stack, a read that keeps nothing; the list its file holds is on the
    screen until then, and a new session reads nothing. The reminder of
    mem lists the same lines. Not done: gnosh still files nothing by
    itself, so what the model kept nowhere is in no list, which the list
    now says truly by not showing it; a todo the session closed at the
    top leaves the list, the chat having its pop, where the task's own
    done todos are ticked and counted; and a todo filed under a todo
    that is neither the task in hand nor the one the session stands in
    is not shown.

410. **A restart that cannot happen yet waits, and happens by itself; a
    session goes over to a newer gnosh by itself.** Jae, 7 December
    2026, after a newer gnosh was installed on the Studio and /restart
    answered him "this is still running in the background, and would be
    stopped: bg2 (...). /restart once it has ended, or /tasks stop <id>
    stops it": "it should be easier to restart. i'd rather not have to
    do it manually on every one, nor to kill tasks". Item 60 had
    /restart refuse while a turn or work in the background ran, and say
    once that a newer gnosh was installed: the person was to watch for
    the work's end, or stop it, and type /restart in every session. Now
    a restart that cannot happen yet is kept (restartwait.go). /restart
    says "gnosh starts again in this session by itself once this has
    ended:" and what it waits for; the model's Restart is answered the
    same and its turn goes on. And a session wants a restart of its own
    when the program file it started from has been replaced: it says
    once that it starts again in the newer gnosh by itself, "once
    nothing runs in it and nothing is typed. Nothing is stopped for
    it". A restart that waits happens when no turn runs, no command,
    Monitor or sub-agent runs in the background, nothing that ended
    there is still to be told to the model (a command's end is a turn
    of its own, and a sub-agent's report comes with it: the first full
    test run, on a busy machine, had gnosh start again between a
    command's end and the model hearing of it), and nothing the person
    sent waits to be read. The session looks as each turn ends and every
    five seconds while it sits idle, so an idle session needs no turn
    for it. The moment is then the interface's (RestartEvent with Auto):
    it closes the session only with nothing typed in the box and not
    sent, no question or list open, and no key pressed for three
    seconds, and asks the session as it does (Controls.RestartNow),
    which has the last word; the plain interface, which reads whole
    lines, asks at once. Before a session goes over to a newer gnosh by
    itself the program file is tried (--version must run; Options.Starts
    in tests) once it has stood for two seconds: one that does not start
    is said once and not gone over to, and /restart still does. A
    self-paced /loop, which a restart ends, holds the session's own
    restart back, and the person is told. The why the person reads names
    which it was: /restart that waited, the model's call, or the newer
    gnosh. Not done: a command in the background still does not outlive
    a restart, so a restart waits for it, however long it runs, and
    behind a Monitor that never ends it waits for good (its output
    comes through a pipe this process holds; handing that to the gnosh
    that starts is the work left); what is typed and not sent holds the
    restart back instead of being carried over it; and a session whose
    turn runs for hours goes over at its end, not in the middle.

411. **A command in the background runs on through a restart.** Jae, 7
    December 2026, the second half of the words of item 410: "... nor to
    kill tasks". Item 410 had a restart wait for a command in the
    background, because the command ended with the session; a
    computation of hours then held a restart back for hours, and a newer
    gnosh with it. Now the command runs on. gnosh starts again in place
    of its own process (item 60), so the process id stays, and with it
    what the kernel keeps by process: the command's shell is still its
    child, and a file descriptor that is not closed on exec is still
    open. The shell tool's manager lets go of its background commands
    without stopping them (shelltool handover.go, HandOver), writes down
    what it knows of them and opens its ends of their output pipes for
    the program that comes (Commit); the manager of the gnosh that starts
    reads that (ReadHandoff) and goes on where the other stopped (Adopt):
    the same pipe into the same output file, the same shell waited for,
    the same id, the time limit running on, and the news of the end told
    to the model with the exit status. The command never notices: nothing
    is sent to it, and what it prints meanwhile waits in its pipe. With
    it go the commands that have ended and are still listed, the news of
    an end the model has not read (held from the moment the restart is
    set, so that none is told to a session that closes first), and what
    finished commands left running, which a session's end stops and a
    restart now does not. The file is the handover: whoever removes it
    has what it names, so nothing is taken twice, and a shell is followed
    or stopped only when the kernel says it is this process's child.

    What cannot be carried holds a restart back as in item 410: a turn, a
    sub-agent, a Monitor's command (its lines go to a session that is
    closing; it runs half an hour at most), and a command in the sandbox,
    which the session's own proxy and folders serve (with the sandbox on,
    nothing is carried).

    It is done only where it is known to work. The program file gnosh
    would start from is asked first, once for each file put there:
    `gnosh --handover-check=1` does a handover there and then. It starts
    a command, lets go of it, becomes itself again by the same exec a
    restart is, takes the command over, and compares what the command
    printed before and after, and its exit status. A program that fails
    the check, or is too old to know the flag (it refuses it as any flag
    it does not know, and starts nothing), is restarted into as before:
    once the command has ended. So a session on a build before this one
    reaches this one only when its commands have ended, one last time;
    from this build to a later one they run on.

    A restart that fails stops nothing either. When the other gnosh does
    not start, or starts and does not come to open the session, the
    program that has the commands stays with them until they have ended,
    says which they are and where their output goes, and leaves the
    output files (app handover.go, keepCarried); a signal stops them.

    The words: /restart, the session's own restart and the model's
    Restart say what runs on ("In the background bg1 (...) runs on
    through it."); the gnosh that starts says "Through the restart bg1
    (...) went on running in the background."; the model that called
    Restart reads the same in the note it is given; and what did not come
    through is told to the model and to the person. The Restart tool's
    description is as it was, so a model server's cache of the
    conversation is not lost to this build.

    Checked on Linux by the tests, in one process and through a real exec
    (shelltool TestBackgroundCommandRunsOnThroughAHandover,
    TestHandoverCheck, TestHandoverCarriesWhatEndedAndItsNews,
    TestHandoverKeepsATimeLimit,
    TestHandoverCarriesWhatACommandLeftRunning,
    TestAbandonedHandoverStopsItsCommands,
    TestHandoverIsOnlyItsOwnProcesss, TestMonitorIsNotHandedOver,
    TestCommandTakenOverIsStoppedByItsID,
    TestOutputCrossesAHandoverAsItWas; app
    TestCommandInTheBackgroundRunsOnThroughARestart,
    TestRestartsByThemselvesCarryACommandInTheBackground,
    TestRestartWithoutAHandover,
    TestGnoshThatDoesNotOpenTheSessionStaysWithItsCommands), and on macOS
    by the check itself, run from the build for it (arm64, a third of a
    second).

    Not done: a sub-agent in the background and a Monitor are not
    carried, so a restart waits for them; /cd and a move into a work
    tree, which also start gnosh again, still refuse while a command
    runs; the gnosh that stays with the commands of a restart that failed
    tells no model how they ended; and on a system other than Linux and
    macOS there is no handover.

412. **A todo filed under one it is no part of is moved to the top, and
    the names it had still reach it.** Jae, 7 December 2026, with the
    name of the frame the Studio's session stood in, as the list above
    its prompt showed it: five todos one under another, of which the
    first three were three things he had asked for one after another,
    "the frames are nested unnecessarily it should be flatter, not all
    stringed together. fix studio and gnosh". Item 408 files such work at
    the top from then on. What was filed before it stood as it was, and
    mem had no way to take a todo out from under another: a todo's id is
    its place, the names of the todos above it and then its own, "never
    renamed", so the name of the last todo was the whole chain, in every
    receipt, in the outline and in the line above the prompt, and the
    todo each was filed under could not be closed before work that was
    never its own.

    Now `mem.Frame("fix-flaky/rename-port-flag").Top()` moves a todo to
    the top with the todos under it, and `/mem top <name>` is the same
    call typed by the person. It is one Op, `move`: the todo takes its
    last name as its id, the todos under it follow, and nothing else of
    them changes, no result, thought, hold or count. Whoever is in it
    stays in it. The realm tells the host, as it does a push or a pop,
    and the session writes a frame entry `op: "move"` beside the call's
    result, from which its stack, derived from its file, goes by the new
    ids: the pop that follows finds its frame and cuts from where it was
    entered under the name it had. A todo somebody else moved (another
    session, /mem, an undo) is followed at the session's next call: mem
    is asked what each frame of the stack goes by now, only when its
    store holds a move at all, the call runs with those, and its result
    begins with the moves for the session to record; /mem top and /mem
    undo have the session's list read again at once. mem keeps the todo
    the moved one was entered from as where its session goes on (item
    408's `Resume`): the frame under it on the caller's stack, or, for a
    todo another session holds, the one it was filed under; what pointed
    at a moved todo follows it.

    The ids the todos had are kept (`Mem.moved`, layout 8, which rebuilds
    a store of layout 7 from its journal). None is given to another todo,
    and a call that takes a name reaches the todo by the name it had: a
    model writes the names in its context, and those from before a move
    are the old ones. Show says "`old` was moved: it is `new` now" over
    the todo. The undo of a move moves the todo back, to the place it
    had, and a todo moved to the top again takes the name it had there.
    The index goes by the new names; an erasure forgets a moved todo
    under every name it had, renamed alike under each, and renames the
    ids Ops hold as values with their items, which it did not do for
    item 408's `resume` either.

    Not done: gnosh still does not judge for the model, or for the
    person, which todo is no part of the one it is under; a todo is moved
    to the top only, not under another todo (the Op can, and the undo of
    a move uses it); and a move typed while a call of the session's is
    under way is recorded after that call's own pushes and pops.

413. **The list above the prompt draws the session's stack as a tree, and
    mem's outline starts with the work the session is in.** Jae, 7
    December 2026, of the Studio's session, which stood three todos deep
    in work he could not find on its screen (he named the work, which is
    not public): "Why don't i see todo frame stack/tree for the [work] on
    ssh studio". Two things hid it.

    The list above the prompt had one level. It was the direct todos of
    the top-level todo the session stood in, and the line among them that
    held the frame read "in `id` "purpose"", with the frame's whole name.
    The todos between that line and the frame had no line, and neither had
    theirs: a session five todos deep showed one row for all of it, and
    after item 412 moved the work to the top, three todos deep, still one
    row. Now the task in hand is a tree. mem's `Tasks` names the way down
    (`path`: every todo between the task and the one the session stands
    in, each with its direct todos, in place of `under`, which had the
    open todos of the last alone), and the list has the task's own line,
    its todos one deeper, and under each todo on the way its own, done
    ones ticked. Every frame of the stack is a line in progress, under the
    line of the frame it was entered from and two columns to the right of
    it; the innermost is marked as the one in hand (`app.Task.Depth`,
    `InHand`). The lines read their todos' own words: the frame's name is
    in the status line, and no line strings the names together. The eight
    rows go as before, what is done first, and a list still too long
    keeps the lines the one in hand stands under, where a window "from the
    task in hand on" would have begun at the task's line and cut the
    frame. The reminder of mem, which numbers the todos for the model in a
    list with no tree, reads as it did.

    mem's outline listed the open todos in the order made and stopped at
    about 3,000 bytes. In a mem with many open todos the newest were the
    ones cut, and a todo moved to the top is the newest there: `/mem`
    typed in the session that worked in it did not show it, nor did the
    model's own `mem.Show()`, and the cut said nothing of what it left
    out. Now the outline starts with the top-level todos of the session's
    stack, the one it works in first and then the ones it goes back to;
    the rest follow in the order made; and a cut says how many open todos
    it had no room for. `/mem` typed in a session is told that session's
    stack, as its last call on mem left it in its peers record, and for
    the person the cut names `/mem find`, where it named the model's
    `mem.Find`.

    No prompt text changed, and no layout of mem's store: the sources
    that fix it are untouched, and a session's file keeps each line's
    depth beside it, which an older gnosh reads past.

    Not done: the todos of a todo the session is not in are not listed,
    so a branch of the task beside the one in hand shows as its one line;
    the outline's 3,000 bytes are the same for the person as for the
    model; and a session whose peers record is gone (none of its calls
    moved its stack for a week) has `/mem` in the order made.

414. **A session that waits is asked again what else is worth doing, the
    person's prompt leaves the next word to them, and the hidden prompt of
    a session's own work no longer keeps the work on the machine.** Jae, 8
    December 2026, of the Studio's session, three things at once: "it was
    just waiting on something and not using time wisely. i thought gnosh
    had a thing where after some time it reassessed whether it was using
    resources efficiently ... do it. also, it was doing development
    locally. it should never do that. figure out why it failed, and fix it
    so it doesn't do that. also, i asked it a question or something and
    instead of waiting for me to prompt again it started doing work. it
    shouldn't do that as much." No session can read the Studio, so each
    was looked for in gnosh's own code first, and each has a cause there.

    What he remembered was there, and not where it ran. On 3 December he
    had told the Studio's session "there shouldn't be recurring ticks.
    there should be a timeout (it should be like 5 minutes btw not 1), but
    once you are in auto mode, you should keep going, not react to ticks"
    and "I asked you to do something, and instead of answering you did
    something else", and on 6 December "you responded and within a minute
    i think, mem.Show()... should wait at least 3 minutes ... before doing
    anything". That session wrote both into gnosh and pushed them (the
    commits "away: keep working in long stretches; rest 5 minutes, not 10
    ticks" and "away: count from the person's last key, not the turn's
    end"), and no build with them was ever installed on the machine it
    runs on: the builds installed there since were made from the line
    that machine had run before, which lacked them. He asked twice, was
    told it was done, and saw the same session behave as before. The two
    commits are in that line now, and this item is built on them.

    The wait. The look he remembers is the pace check (item 400), which is
    taken beside a turn; a session that waits for a command in the
    background has ended its turn and is asked nothing. What asks it then
    is its own work while the person is away (item 399), and that had a
    fault: the interface told the session of a time away once, and a
    session whose work rested (a turn that found nothing worth doing, a
    failed one, Esc) left the word be, so the rest of item 399 was for
    ever, until a key. A session that answered AWAY_IDLE once while a
    command ran for hours sat out the hours; and with the count taken
    from the person's last key, as the commit of 6 December has it, one
    turn of its own was all a session did in a whole time away. Now the
    interface says so again each time the option's time has gone by since
    it last did, with the session idle and no key pressed, and the session
    takes the word up unless its work rests. A turn of its own that ran
    longer than the option's time is so followed by the next at once,
    which is his "once you are in auto mode, you should keep going"; a
    shorter one no sooner than the option's time after it began, one turn
    of its own a wait at the most, so that a session that does little in
    each cannot fill its conversation with them. The rest is five of the
    option's waits and doubles with each turn in a row that found nothing
    worth doing, up to a hundred and sixty, so that a session with nothing
    to do asks itself a few times a day and no more. A turn of one reply,
    which called no tool, did nothing whatever it wrote, and rests the
    work as one that said so. A turn that did something ends the row, and
    so does any turn that is neither its own nor the person's, such as
    the news that a command in the background has ended. The hidden
    prompt keeps the long stretches of 3 December and says what was
    missing: waiting is not work, and while one thing waits the session
    takes other work that does not need it. Inside a turn, a look of the pace check that was
    taken for a silent command and sees a faster way now sends that
    command to the background, as one found stuck was sent: told only once
    the command had ended, the faster way came too late to take; and the
    look's instructions name the session that only waits as such a case.

    The work on the machine. The hidden prompt of item 399 said "Do only
    what stays on this machine and can be undone". It was written against
    pushes, posts and purchases made unattended, and a session whose
    instructions put builds and tests on another machine read it, every
    time it worked on its own, as the newest word on where to work. It
    says now what it meant: the person's standing instructions hold, where
    work is to run among them, and nothing is done that reaches other
    people or cannot be undone (no git push, no change to a live site or
    service, no post, message or purchase, no deletion outside a scratch
    folder). It also said to do the step "as a todo of its own:
    mem.Todo(...).Push()", which files work that some other todo already
    holds, or that belongs to none, under the todo in hand (items 408 and
    412 are of what that grows into); it names the three cases now.

    The question. Two things set a session to work after it had answered.
    The time away was counted so that the person who had just spoken was
    away at once: a minute after the turn's end as the Studio ran it, and
    by the commit of 6 December from their last key, which is before the
    turn, so that a turn longer than the option's time was followed by
    the session's own work the moment its answer stood on the screen. Now
    a turn the person's own prompt started leaves the next word to them
    for the option's time and for five minutes at the least ("at least 3
    minutes", "like 5 minutes"), counted from the end of the last turn
    that held a prompt of theirs. And the line a prompt carries while the
    session stands in a todo told it to pop the todo when done, whatever
    the prompt was: a prompt that starts a turn now carries one sentence
    more, that a message which only asks something is answered and no
    more. A prompt that joins a turn at work does not carry it, since the
    work it found going goes on. The line's budget went from 110 tokens
    to 135.

    Not done, and known: nothing in gnosh refuses a build or a test on the
    machine a session runs on. Where work runs is still the person's
    instruction to the model, which gnosh now leaves alone; a rule gnosh
    itself holds the model to wants to know what the session ran, and the
    Studio's session has not been read. The longer wait after a prompt is
    by the clock and not by what was asked: a person who gives an order
    and leaves waits five minutes, not one, for the session to go on by
    itself after that turn. A session with the option off is still asked
    nothing while it waits between turns. And of what that session pushed
    in those days, only the two commits on its own work while the person
    is away were taken into the line its machine runs: the rule that
    outgoing sends always ask, pushed with them, makes an unattended
    session stop at every command on another machine, and waits on his
    word.

415. **The slot that reads a request's prompt is still that request's
    between two chunks.** Jae, 8 December 2026, of a session on a machine
    whose model server had been started again and was reading the
    session's 159K-token conversation anew: "ssh ai seems stuck". It was
    not stuck, and the screen had said so in four looks of five: "reading
    the prompt: … of about 162.8k tokens". In the fifth it said "the
    server is also answering 1 other request", with no other request on
    the server. The line under the working mark is made from the server's
    slots: the server does not say whose a slot is, and a slot that reads
    a prompt not yet past this request's length, with another slot idle,
    is taken for this request's own. That server reads a prompt in chunks of 2,048
    tokens and counts the prompt up to the end of the chunk it is in, so
    for a second or two between chunks its two counts are the same, and a
    look in that moment found a slot that reads nothing: for three seconds
    of every chunk the wait was another request's, on a screen a person
    watches for twenty minutes to see whether anything moves. One look
    cannot tell that moment from a short prompt of somebody else's read in
    full. The watcher of a request looks every three seconds, so it now
    keeps the slot it took for the request's own: the slot stays so while
    it is busy, has not begun a reply and has read no less than it had.
    The first look, when it falls into that moment, still names another
    request, until the next. Found and measured by another session of
    his, which read the server's slots and its log beside the screen.

416. **gnosh is released in numbered versions, looks for the next one by
    itself, and installs it after the person's yes.** Jae, 8 December
    2026: "can you make gnosh auto update with confirmation, showing some
    details? whenever there is a new release. and i want to tell ssh
    studio/ai/ai2 or claude when new releases happen. whatever we have
    now, is the first release, version 1. i want all my ssh ai/ai2/studio
    to be the latest, and going forward, it should look for releases on
    github and prompt when new releases happen. for non-release changes,
    should still go to github." Until now a newer gnosh reached a machine
    when somebody built it and copied it there, one machine at a time;
    what a session does by itself began after that (items 410 and 411).
    The rulings, each from his words or a rule of his:
    - *A release is a whole number, a tag and a GitHub release.* "version
      1": the releases are 1, 2, 3, and the tag is `v<N>`. Go's module
      versions want three numbers and pass such a tag over, so `go
      install` works as it did. A build says its number only when it was
      built as that release (`buildinfo.Release`), in `--version` after
      the name, "(gnosh 1)"; the time and the commit stay the line's first
      two parts, which the scripts that install gnosh compare.
    - *Who makes one.* He says when, to whichever of his agents is at
      hand, so making one may need nothing that a machine of his lacks.
      `tools/release/release.sh` pushes a tag, which every machine that
      can push a commit can do, and GitHub builds the programs from the
      tag (`.github/workflows/release.yml`): with no action of anybody
      else's (his rule of 1 November 2026 on dependencies, and an action
      is one), with the toolchain named in the repository, and so that a
      build is the same bytes wherever it is made, which lets what GitHub
      built be held against a build on a machine of his. The other way,
      the agent builds and uploads, wants a token with the right to
      publish on every machine he might tell, and builds from whatever
      tree that machine holds.
    - *What a gnosh trusts.* HTTPS to the releases' address, and the
      SHA-256 that `release.json` gives for the program; a request is
      followed from github.com to GitHub's own file servers and nowhere
      else. Nothing is signed. A key to sign with would have to lie on
      every machine that may make a release, beside the right to push the
      tag, and would then prove no more than the push does. Who can push a
      tag can ship a program: that is why nothing is fetched before a yes,
      and the README says so.
    - *When it looks.* A session a person attends looks; a run does not,
      having nobody to ask. What the address said is kept for the machine
      (`update.json` in the state folder), so five sessions ask it once in
      a quarter of an hour and not five times, and a release reaches a
      session within twenty minutes.
    - *How it asks.* "prompt when new releases happen": a line when the
      release is found, and the question when the person is there, which
      is when a turn their own prompt started has ended. Put to somebody
      who is away it would hold up the session's own work (item 414: the
      interface starts none while a question is open), so it closes by
      itself after two minutes as "not now", and is put once in a session
      for each release. "showing some details": what changed (the subjects
      of the commits since the release before, which this repository
      writes as sentences for a person), the day, the commit, how much
      there is to fetch, the checksum, where it comes from, and what
      becomes of the gnosh that runs.
    - *After the yes.* The program is fetched into the folder of the one
      that runs, counted and hashed as it arrives, tried (its `--version`
      must run), and swapped in by rename; the old one is kept as
      `gnosh.before-<time>`, as the scripts that installed gnosh kept it.
      From there items 410 and 411 do the rest: every session on the
      machine starts again in it by itself, its background commands with
      it.
    - *The rest.* "Skip" passes a release over on the whole machine until
      the one after it. `/update` and `gnosh update` (Claude Code's
      `update`, P2 in `spec/cc/cli.md`) ask whenever the person says;
      `/update`, which was another word for `/restart`, is still that
      when no release is newer. `autoUpdates` (Claude Code's key) set
      false stops the looking and never the asking for it by hand; it is
      not taken from a project's file. A build that is no release (main
      between two releases: "non-release changes ... still go to github")
      is offered a release whose commit was made after its own, and
      never an older one.

417. **A foreground command that sleeps is refused in a session, and a
    machine can be set to build nothing.** Jae, 8 December 2026, of the
    Studio's session: "it was just waiting on something and not using time
    wisely. i thought gnosh had a thing where after some time it
    reassessed whether it was using resources efficiently ... do it. also,
    it was doing development locally. it should never do that. figure out
    why it failed, and fix it so it doesn't do that." Item 414 answered
    from the code alone. This item is from the session's own record, which
    he fetched with a read-only script and handed over: its last 22 hours.

    What the record shows. Of 305 shell commands, 126 slept in the
    foreground, 118 of them for a minute or more, 18.1 hours in all:
    "sleep 590; tail log; pgrep ..." over and over, each a look at a
    command in the background whose end gnosh would have told the session.
    The pace check he remembers (item 400) did run, over five hundred
    times in those hours, and after the first evening not one of its looks
    found anything to say: a session that waits for a long job looks
    orderly to a look that asks whether the work is on pace (its words
    were changed in item 414). The refusal of a long foreground
    sleep had been built in November and never switched on in the app,
    left off for a test of the interface whose stand-in for a long command
    was such a sleep. And 81 commands built, tested or ran Go code on that
    machine, a ten-hour measurement among them, though the session's own
    memory held his rule that development runs on other machines, and the
    session named the rule when he asked where it had run. Nothing in
    gnosh held it to the rule; the machine's instruction file listed its
    Go as a tool and told it to wait for a long process in the foreground;
    and the hidden prompt of a session's own work forbade every purchase,
    which the rule's own way, a rented machine, is.

    Decided. The sleep refusal is on in every session a person attends
    and in print mode, at one minute. It counts all the sleeps of a
    command, wherever they stand: the session's commands looked first and
    slept then, which the rule as built, reading only a sleep the command
    began with, let pass. A sleep in a loop, behind a condition, or put in
    the background by the command itself is not counted, since whether and
    how often it runs is not written down. The refusal says what to do
    instead: start the job in the background and be told when it ends,
    take other work that does not need it, or end the turn. The tests that
    stood a foreground sleep in for a long command use `tail -f /dev/null`.

    And a new option, noLocalBuilds. Where it is true, the shell tool
    refuses a command of the model's that builds, tests or runs a
    project's code on this machine: the programs that do so (go, cargo,
    make, ninja, cmake, npm and its kin, pytest, tox), with the words that
    make them do it, read in every command of the line and inside sh -c.
    The same command for another machine, through the host argument or
    inside ssh, passes, and so does the person's own. A deny rule could
    not say this: a deny rule holds for commands on other machines too,
    inside ssh as well (tried against the permission engine), so "not
    here" has no rule to be written as. It is a list of programs and no
    judgement of what a command costs: a script given to an interpreter,
    or a binary built elsewhere, passes, and stays with the person's
    instructions. An older build does not start with an option it does not
    know, so a machine that sets it must not be given a build from before
    this item. The hidden prompt of a session's own work now forbids
    "spending their standing instructions do not provide for" where it
    forbade purchases.

    Left as it is: a loop that waits in the foreground (while ...; do
    sleep 30; done) is refused by nothing; the pace check looks at it
    after three silent seconds, and with item 414 a look that finds a
    session only waiting sends the command to the background.

418. **A session is told when the list of its skills is not as its
    conversation holds it.** Jae, 8 December 2026, to a session on his
    laptop: "give ssh studio access to ssh ai and ai2. but we need a
    general way of sending it messages or giving it info without polluting
    the prompts...". What a session of his on another machine had to know
    (which machines it may reach, how his sites are put live, how it
    changes gnosh itself) had each time been written into that machine's
    instruction file, which every session there is given whole with its
    first prompt: the file had grown from 4 KB to 16 KB in seventeen days,
    and since item 406 an edit that is not at the file's end sends the
    whole of it again to the session that runs. gnosh has had the other
    way since November: a skill is a line in a list, the lines together
    held to a hundredth of the window, and its text enters the
    conversation only when the work calls for it. But the list went out
    with a session's first prompt and after a summary, and a session that
    stands in frames has no summary (item 402): one that runs for days
    never heard of a skill its person added, in the running process or in
    one that took the conversation up again, though the Skill tool reads
    the folders anew and would have loaded it by its name. So before a
    request the list is compared with the conversation as the model holds
    it. A skill whose line the conversation does not hold is told in a
    line: as new, or as described anew when the conversation names it with
    another description. Its text may have changed with the description,
    so the model is told to load it again before it next relies on it: a
    person who changes what a skill says, and wants the sessions that run
    to know, says so in its description. Skills that left the list since
    the last look are named as gone. Nothing of a skill's text is told,
    and the news says that it asks nothing: a session at work goes on with
    its work. The measure is the conversation and not a note of what was
    told, because what a session is told inside a todo leaves its context
    when the todo is popped: the list's news would go with it, and is told
    again where the session then stands, until it has been told in the
    root, where it stays. Reading a long conversation before every request
    would cost more than the look is worth, so it is read at a process's
    first look, when the list is not as it was at the last, when the
    conversation is smaller than it was then (a pop, a slide, a summary or
    a rewind took something out), and at the first request of each turn.
    The Skill tool's own description, which says the skills were named in
    the first message, is left as it is: it is part of what a model
    server keeps of a conversation from one request to the next, and the
    news says that the new ones are loaded as the ones named before. One
    thing the look cannot give: a session's tools are those it began with,
    and one that began with no skill for the model has no Skill tool.
    Adding it would have the server read the whole conversation again,
    which is what a restart is. Its person is told once that skills came
    and that the session can load them once it has started again; the
    session that starts again has the tool, and its first look tells it
    the list. Not built: a skill that went while a session was closed is
    not named as gone to the session taken up again (the Skill tool says
    so when asked for it), and gnosh carries nothing from one machine to
    another: how a skill's file comes into a machine's folder is its
    person's business.

419. **A message the person sends is not left waiting behind a command,
    and a long reading says how long it has left.** Jae, 8 December 2026,
    of a session on the machine that runs his local model: "i asked ssh
    studio are you working, and it seems to take forever to respond. why
    is that?", and then: "how can we prvent that kind of idle in the
    future". On 26 November he had asked that the session's work on its
    own not "affect my UX in terms of responsiveness". No session can
    read that machine, so what held his message up was not seen; the code
    shows two things that can, and each is mended.

    First, a message sent while a turn runs goes to the model at the
    boundary between two rounds, and a command of the model's in the
    foreground holds that boundary off for as long as it runs: ten
    minutes with the longest time limit. A turn the session started on
    its own while he was away already stops for his message; any other
    turn did not, among them one started by the end of a command in the
    background, which is how a session works once it no longer sleeps in
    the foreground (item 417). Now, while a message of the person's waits
    for the turn, a command that a call of the session's own has waited
    on for three seconds goes to the background, as Ctrl+B sends it:
    nothing is stopped, the call ends with what was printed so far, the
    model reads the message with its next request, and it is told when
    the command ends. Three seconds, so that a short command ends and the
    model has the result it asked for. Left where they are: a
    sub-agent's command, since moving it would not give the session its
    turn back; a command on a declared host, which runs for as long as
    its call holds the connection; a command the person typed themselves;
    and a message marked for after the turn. A reply the model is
    writing when the message comes is not cut off. The other ways were
    weighed: stopping the turn, as for the session's own work, loses
    what the command had done; handing the message over inside a round
    would put it between a call and its result.

    Second, a model server that must read a session's whole conversation
    anew (a build with other tools, a conversation that slid) takes
    minutes: on that machine 161K tokens took 6.7 minutes, about 400
    tokens a second, and the session had 208K. The line under the
    working mark said "reading the prompt: 84k of about 210k tokens" and
    no more, which he read as a session standing idle. The watcher of a
    request now times the slot it follows and says what is left at the
    speed seen: "..., about 5 min left", once it has watched the reading
    move for five seconds. The reading itself is not made shorter here:
    how large a conversation may grow is the person's setting.

420. **A call that sends something out is not put to a person whatever
    the mode: the rule of 2 December is taken out before release 1.** On
    2 December 2026 the session on Jae's Mac Studio wrote into main that
    "a send to the outside world ... [is] put to a person before [it
    runs], whatever the mode": ssh with a command, rsync and scp to
    another machine, git push, curl with a body, mail, asked about in
    every mode, with permissions skipped too, unless an allow rule covered
    the call (f8599e6, with its tests in c65a8b3). No gnosh installed on a
    machine of his ever had it: the builds his machines ran were made from
    a line of work without those commits, and two tests of `internal/app`
    failed on main from the day it went in (TestSSHInACommand,
    TestWorktreeFlagKeepsASubAgentsKeptTree). Release 1 is built from main
    (item 416), so it would have switched the rule on in every session on
    every machine at once. Asked on 8 December 2026 whether release 1
    should have it ("should a -y chat stop and ask you "OK?" each time
    before it runs ssh, rsync, git push or a POST to a server?"), he
    chose "No, like today". A session he runs with permissions skipped
    sends its builds and tests to another machine over ssh, by his own
    rule (item 417), also while he is away, where a question stops it
    until he is back. So the two commits are undone, and with the rule's
    file the part of 0a9dc26 that kept it off the quiet tools:
    `internal/permission` is again, byte for byte, what his machines run.
    What is put to a person in every mode is what was before: a removal
    that cannot be undone, and what an ask rule or a hook wants asked. The
    rule itself is in the history, at f8599e6, for the day he wants one.

421. **A release's programs are built with the modules at one path, into
    a build cache of their own.** Held against each other on 8 December
    2026, GitHub's trial build of a release and one on another machine, of
    one commit and with every input the same, were not the same bytes.
    One module gnosh is built with (gnark-crypto, by way of gno) includes
    an assembly file from another folder of itself, and Go writes that
    file's whole path into the program, `-trimpath` or not: the path of
    the module cache, which lies under the home folder of whoever builds.
    And a build cache that was used before may hold that file compiled
    under another path, which Go takes as the same. So
    `tools/release/build.sh` keeps the modules at `/tmp/gnosh-release-mod`
    on every machine, compiles into a build cache of its own, new each
    time, and says first what goes into a build. With that, GitHub's build
    and the other machine's came out byte for byte the same, for all four
    kinds of machine. It follows from item 416: a release that is to be
    held against a build of one's own has to come out the same there.

422. **The line a person reads when a session is told of its skills says
    what happened, in plain words.** Jae, 8 December 2026, of a session on
    one of his machines, the first evening item 418 ran there: "what does
    this mean? confusing... note: The skills are not as the model was told
    of them (new: [a skill's name]): it is told before its next reply."
    The line was written from where the code stands: it compares a list
    with a conversation, and said so. A person at the session knows
    neither. What happened to them is that a skill is there which this
    session had not heard of, and that the model is about to hear of it.
    So the line now says that, by the skills' names: "The skill x is new
    to this session: the model is told of it before its next reply.
    /skills lists every skill." A description that changed reads "The
    skill x has a new description", a skill that left "The skill x is
    gone", and several things at once are joined in one line. "New to
    this session" and not "new" or "added": the look also tells of a skill
    that has long been on the machine when the session's conversation does
    not hold it, and the line has to be true then too. The last sentence
    names the command that shows what a skill is and where each came from,
    for a person who asks, as he did in his next message, why the thing
    is a skill at all. One more thing the first evening showed: item 418
    tells the model a skill's line again when the todo it was told in is
    popped, and the person read the same line again each time, though
    nothing had happened that concerns them. A line this process has told
    before is now told to the model only; the session's log file still
    has it. The line for a session that began without the Skill tool is
    reworded the same way ("Skills were added since this session began
    ..."). What the model is told is as it was.

423. **Releases are numbered as semantic versioning numbers them.** Jae, 8
    December 2026, within the hour of the first release, of a note for his
    machines that spoke of the day he would "cut gnosh 3": "shouldn't it
    be like... minor version numbers?", and to the answer that it should:
    "yeah use semver". Item 416 had numbered the releases 1, 2, 3, from
    his "version 1". A gnosh that is mended every day would have been
    gnosh 40 within the month, with nothing in the number to tell a release
    that mends from one that adds. So a release is X.Y.Z and its tag
    `vX.Y.Z`: the next patch when it only mends, the next minor when gnosh
    gained something, which is what `tools/release/release.sh` takes when
    nothing is said, and the next major on the day he calls a release
    that. Such tags are also what Go's modules read as versions. The first
    release is not touched: it stays the tag `v1`, and is 1.0.0. Its gnosh
    knows a release by a whole number alone and fetches the next one from
    a release of that name, so three things are kept for it:
    - every `release.json` still gives the release's place in the row of
      releases, under "version", beside its version, under "semver";
    - the second release is published under the name `v2` as well, with
      the same files, for that gnosh to fetch; later ones need no second
      name, since by then a gnosh reads versions;
    - what a machine heard of the releases is kept in a file of another
      name (`releases.json`) than that gnosh's, so that the two never read
      each other's.
    A build says its version in `--version` after the name, "(gnosh
    1.1.0)"; the time and the commit stay the line's first two parts.

424. **A session that sits idle reads its conversation to its model server
    when the server has lost it, and the waiting line says when a server
    reads a whole conversation.** Jae, 9 December 2026, with the screen of
    a session on one of his machines, whose prompt of four words had
    waited four minutes under "reading the prompt: 56.6k of about 97.6k
    tokens, about 3 min left": "it takes a long while to answer a simple
    question. what is wrong with gnosh". Nothing was wrong with the
    question. Thirteen hours before, that machine's nightly system update
    had restarted the model server, four times in three minutes. A model
    server on one's own machine keeps what it has read of a conversation in
    memory, so the first prompt after that waited eight minutes and
    forty-four seconds while 97,396 tokens were read anew. The update's part was mended on the
    machine. gnosh's part was twofold: the session sat idle all those hours
    and began to read only when he asked, and its line told him nothing of
    why four words took 97.6k tokens of reading.
    - *The line.* When the server had less than half of a prompt in memory
      and has 20,000 tokens or more of it to read, the line reads "reading
      the conversation, which the model server did not have in memory:
      56.6k of about 97.6k tokens, about 3 min left". It says what is
      seen and names no cause: a server that was started again, one that
      gave the slot away, and a long conversation sent for the first time
      all read so. What the first look finds is said of the whole reading.
    - *The reading.* A session a person attends, when it sits idle, looks
      at its model server every two minutes (and twenty seconds after it
      starts), and reads its conversation to the server by itself when the
      server does not hold it: the session's own next request with a
      question of one word after it, one token asked for, nothing kept.
    - *Only where it costs nothing and nobody.* A model server on the
      person's own machine that shows its slots (llama.cpp); a
      conversation of 20,000 tokens or more; nothing being read or
      answered on the server; and a slot standing empty, so that no other
      conversation is put out for it. A server that holds several models
      is not asked for its slots while it does not hold the session's
      model: the asking would load it, and put another out.
    - *It gives way at once, and the prompt it gives way to loses
      nothing.* To a prompt the person sends, and to any other request
      that turns up on the server, since a long reading in one slot holds
      the others up (the same server, 8 December: a test in one slot kept
      his prompt in another waiting ten minutes). A server works on for a
      moment at a request whose asker has gone, and a request that comes
      in that moment is not given the slot still at work: it gets another,
      and is read from its first token. So a reading that was stopped
      keeps its turn at the model until the server has let go of it
      (`SideRequest.Settle`, thirty seconds at most), and the prompt goes
      out after, into the slot that holds what was read so far. That a
      slot keeps what it has read when its request is stopped was seen on
      a running server (26 November: a reading stopped with Esc was gone
      on with by the prompt sent after). The rest is from the server's
      source at the build those machines run (llama.cpp 11714), read and
      not tried: a slot at work is passed over when a request is placed,
      the server looks every second whether an asker has gone, and it
      acts on that between two chunks of 2,048 tokens.
    - *Which slot is its own.* A server says how many tokens a slot
      holds, not whose. At the first look after a request of its own, the
      session takes the slot whose count is closest to its conversation's
      for its own, and remembers the number and the count; a slot that
      reads otherwise later was given away, or the server was started
      again. Two conversations as long as each other on one server are
      told apart that way. A request the session asked beside its own (a
      prompt suggestion) has the place learned again.
    - *The server has the last word.* Its answer to a reading counts what
      it read anew. A reading of less than 10,000 tokens was no lost
      conversation: nothing is said, and the place is learned by the
      server's own count. The line the person reads gives what the server
      read and how long it took, once: "The model server did not have
      this conversation in memory (as after a restart), so this session
      read it in while the server was free: 97.4k tokens in 8m 44s. Your
      next prompt will not wait for that." A reading that gave way says
      nothing.
    - *It cannot run on.* After a reading of a conversation's worth the
      session rests an hour before the next, unless a turn of its own
      came between: the server gives a request the slot of a conversation
      that begins as it does before it gives it an empty one, and two
      sessions could then read turn and turn about. A reading after which
      the server still shows no slot that could hold the conversation is
      the last until the session's next turn: such a server's counts
      cannot be gone by.
    - *A session that was opened again* has made no request, and so has
      no count of its conversation. It counts it itself (`Agent.Size`):
      after a machine was started again, the session that goes on there
      is one that was opened again.
    The `rereadWhenIdle` option, on unless set off, is the switch for the
    reading; the line has none. Not done: on a server with no slot free
    the conversation waits for the person's prompt, as before, and a
    session tells a slot of its own from another's by its count alone.

425. **A session that is taken up again says its name at once, so its
    terminal's title comes back.** Jae, 10 December 2026: "the gnosh
    session name should be nameable with rename, and should appear in the
    title for the terminal tab like claude code does." Both were built:
    /rename names a session, a session is named after its first prompt,
    and the interface sets the terminal's title to "gnosh: " and the name
    whenever the name changes. What he saw was a list of his running
    sessions that could not tell them apart: the tmux panes they ran in
    carried the machine's name, not the session's.

    Tried with release 1 inside tmux: the title is set after the first
    prompt and after /rename, and it is gone after /restart, after a
    start in a newer gnosh, and when the session is opened again with -c.
    The name was told to the interface when it changed and, at a start,
    only when --name gave one. A session that starts again has its name
    already, so nothing changed, nothing was told, and the interface that
    closed had put back the title the terminal had before it. A session
    that runs for days starts again with every build, so its title was
    the machine's name most of the time.

    Now the start tells the interface the name a session has from before
    when the command line gives none, and the same code path sets the
    status line's part and the title. A session made new by /clear has
    no name and says none.

    Not gnosh's to mend, and said to him: a terminal multiplexer shows a
    pane's title in the terminal's own tab only when it is set to (tmux:
    set-titles on, with the pane's title as its string), which is his
    machines' setting.

426. **A reading that was stopped is waited for quietly, and for as long as
    the server is at it.** Item 424 had a stopped reading keep its turn at
    the model until the server had let go of it, asked the server for its
    slots four times a second meanwhile, and gave up after thirty seconds.
    On 10 December 2026 this was tried against a llama.cpp server of the
    build Jae's machines run (11714), on a test machine. (The server was
    there for another trial: asked whether the keeping of a conversation
    on a server's disk should be built, and tried on a small server
    there, he had said "yes".) The premise held, and both halves of the
    wait were wrong:
    - *The premise.* A prompt sent at once after its conversation's
      reading was stopped was read from its first token in five trials of
      five, in another slot, whose conversation it put out ("selected slot
      by LRU, n_tokens = 5363"). Sent when the slot was idle again, it
      went on from what was read, in two of two.
    - *Asking keeps the server from stopping.* The server looks whether an
      asker has gone only when it has had nothing to say to anybody for a
      second, and an answer about its slots is something said. Asked four
      times a second it read the prompt to its end, 199 seconds after the
      asker had gone. Asked every second and a half, or after two seconds
      of silence, it stopped within three seconds. So the wait now says
      nothing for a second and a half before each look, and the looks the
      session takes while it reads end when the reading is stopped.
    - *Thirty seconds was the wrong end.* A server that cannot be made to
      stop (another request's answer is being written, so there is always
      something said) reads to the end. Giving up on it sent the prompt
      into another slot, to be read anew beside it. Waiting for it costs
      nothing: the prompt that waits would have had the same tokens read
      for itself. The wait is now as long as the server is at the reading
      (ten minutes at most; fifteen seconds when the session does not know
      which slot the reading was in), and the person is shown how far the
      server has come: "the server is still at the reading this session
      had begun: 80k of about 97.6k tokens".
    What was pushed as item 424 on 9 December was in no release. Not done:
    the same holds for any request that is stopped and followed at once by
    another of the same conversation (a turn stopped with Esc and typed
    again within seconds, a prompt suggestion that gave way); those are
    sent as before.

427. **A session keeps its conversation on its model server's disk, and a
    server that was started again loads it.** Jae, 9 December 2026, told
    that a session now reads its conversation to a server that was started
    again (item 424): "can't restarts not require rereading everything? and
    by reread you mean, with todo answer/results if relevant, distilled,
    functional ai style right?" To the second: yes, what is read is the
    session's next request, the view as it stands, with every todo that
    was closed folded into its answer; never the history. To the first:
    they need not; and asked on the 10th whether it should be built, and
    tried on a small server on a test machine, he said "yes".
    A llama.cpp server that was started with a folder for it
    (`--slot-save-path`) writes what a slot holds to a file, and reads a
    file into a slot. Tried with the build his machines run (11714) and a
    small model: 13,505 tokens that had taken 146 seconds to read were
    written in 170 milliseconds (158 MB) and, after the server was started
    again, loaded in 71; the same prompt with a line more then had 14
    tokens read. gnosh itself against that server (`TestLiveSlotFiles`): a
    first turn of 29 seconds, and one of 5 after the server was started
    again and the session opened again. The rulings:
    - *gnosh does it, not the machine.* A machine could have its server
      write its slots as it is stopped and load them as it starts, and no
      session would need to know. But a server is also stopped unawares
      (it crashes, the power goes, another model takes its place), and
      the session is the one that knows which slot is its conversation's.
    - *When it is written.* When the session has rested for five minutes,
      knows its slot (item 424), nothing is at work on the server, and the
      slot holds 2,000 tokens more or fewer than the file: a file of
      gigabytes (about 92 KB a token for his model, by the size its
      server's log gives for its state: nine for a conversation of 97,000
      tokens) is not written after every turn. A save is asked once for
      what a slot holds, answered or not: a server that was asked writes
      the slot when it is idle, whether or not its asker is still there
      (tried).
    - *When it is loaded.* When the session finds the server without the
      conversation, before anything is read, and into an empty slot: a
      server that cannot use a file empties the slot it was to load it
      into (tried). What is read after is what the file does not hold, and
      the one line says both: "The model server did not have this
      conversation in memory (as after a restart), so this session had the
      server load it back from its disk (2.8k tokens in 0s) and read the
      57 tokens the file did not hold. Your next prompt will not wait for
      that." A session that was opened again finds its file by its own
      name. When a turn begins while the server loads the file (seconds,
      for a long conversation), the session reads nothing: the turn's own
      request reads what the file lacks, and the line says the loading
      alone.
    - *A server that holds several models is never made to load one.* The
      model goes in the request's body, and `autoload=false` has such a
      server answer "model is not loaded" (tried).
    - *The person is told of the first file of a session*, since it is
      theirs to know that gigabytes are written, and of the switch:
      `saveWhenIdle`, on unless set off. A server that was not started for
      it says so once, and is not asked again.
    - *The file is the server's.* It lies in the server's folder under the
      session's name ("gnosh-", the session's id, ".slot"). gnosh cannot
      take it away again, and the folder is its owner's to prune.
    Not done: a server that is stopped before the session has rested five
    minutes after a turn loads a file that lacks that turn, and has the
    rest read; nothing is written for a conversation under 20,000 tokens;
    and a file is written again after a session is opened again, since
    what the file holds is not kept from one run of gnosh to the next.

428. **The request that follows a stopped one names the slot the stopped
    one was in.** From the trials of item 426, and from a path another
    session pointed at: a person who types while the session works on its
    own has that turn stopped and their own request sent within
    milliseconds, and so has one who stops a turn and types again. A
    llama.cpp server works on for a moment at a request whose asker has
    gone, and a request of the same conversation that comes in that
    moment is given another slot and read there from its first token
    (five trials of five, build 11714). Item 426 had the session wait for
    the server before it sent the next request, in the one case of its
    own reading. A request that names its slot (`id_slot`) needs no
    waiting: the server holds it until that slot is free, and goes on in
    it from what was read. Tried on 10 December 2026 on the same server:
    sent at once after the reading in its slot was dropped, such a
    request went on from what was read in three trials of three
    ("selected slot by id"); and with the server asked for its slots four
    times a second, so that it never saw the asker gone and read the
    dropped request to its end, the request that waited had one token
    read anew. The rulings:
    - *Which requests.* The one request that follows a turn the person
      stopped (Esc, or typing while the session works on its own), within
      two minutes; and a request that comes while the session reads its
      conversation to the server (item 424), which that request stops.
      Every other request is placed by the server, as before.
    - *Which slot.* The one the looks at the server took for the stopped
      request while it waited for its reply; else the place the
      conversation was last seen in. For the session's own reading, the
      slot it was seen in, and before that the empty slot it was started
      for. When the session knows none, the request names none.
    - *Only requests that carry the conversation.* A request that brings
      no tools (a title, a judge) would take the conversation's place in
      the slot it named, and names none. A session whose requests name a
      slot of their own (`extraBody`) is left as it is.
    - *The wait of item 426 is gone*, and `SideRequest.Settle` with it:
      nothing in gnosh asks a server how it is getting on with a request
      that was dropped, which is what kept the server from dropping it.
    Not done: a request that is stopped before any look at the server has
    seen it, in a conversation whose place is not known (the first seconds
    of a session's first request), is followed as before; so is a prompt
    suggestion that gave way, whose slot the server lets go at once.

429. **Up walks the session's own prompts; the search reaches the folder's
    other sessions after them.** Jae, 11 December 2026, of his chat on a
    machine at home: "when i type 'up' it doesn't show my last prompt, it
    shows something else"; and on 29 November, of Claude Code's Up, which
    goes on into the folder's other sessions once a session's own lines
    are done: "it shows me lines from other sessions. can you fix it?",
    then "why would claude do that tho? can you patch it?". Up walked the
    prompts of the folder's twenty most recent sessions, read once as a
    session is opened, the session written to last nearest. A session
    taken up again by its id, as a /restart takes it, after another
    session of its folder had been written to (a run of `gnosh -p` there,
    a /fork, another chat) showed that session's last prompt on the first
    Up, not the person's own. A test that takes a session up again after
    another one was written to had the other's prompt last on the old
    code. (This was taken at first for the cause of his chat's Up; a check
    of his machine then found that chat alone in its folder: item 430.)
    The rulings:
    - *Up* walks the prompts this session holds, its "!" lines among them,
      and those sent since; nothing of another session. A new session has
      nothing on Up until its first prompt.
    - *Ctrl+R* searches the session's own first, the ones sent since
      included, and then the prompts of the folder's other sessions (the
      twenty most recent, read as the session is opened:
      `SessionControls.OtherHistory`). A line of another session taken
      from the search is a draft; Up goes on into the session's own
      from it.
    - Claude Code's Up goes on into the folder's other sessions after the
      session's own (`spec/cc/interactive.md` 2.4). It is not followed:
      his words above are the ruling.
    Not done: after /clear, which opens a new session, Up has nothing
    until the next prompt, where Claude Code's brings the cleared
    session's lines; the search has them.

430. **Up holds what the person typed: not the prompt a scheduled task or a
    /loop sent.** Jae, 11 December 2026, of his chat on a machine at home:
    "when i type 'up' it doesn't show my last prompt, it shows something
    else". A check of the machine that he ran found that chat alone in its
    folder and not started again since the day before, so item 429 was
    not the cause. A prompt sent for the person and shown as a prompt (a
    scheduled task's run, CronCreate's or `/loop 5m`'s or a self-paced
    /loop's next run: source "cron"; a /loop's first run: "loop"; an
    agent's first prompt: "initialPrompt") went into Up's history as it
    went out, and the session's file keeps it as a prompt, so the history
    read as a session opens had it too. One that ran after the person's
    last prompt came first on Up. A test that lets a scheduled task and a
    /loop run, the loop once more after the last typed prompt, had the
    loop's prompt last on the old code. The rulings:
    - *Up and Ctrl+R* offer the prompts the person typed
      (`agent.Prompt.Typed`, `agent.Entry.Typed`: not hidden, and no
      source, or "prompt" in a file that gnosh did not write), the "!"
      lines, and, while the session runs, the commands typed, such as the
      `/loop 5m check the build` line itself. A prompt sent for the person
      is shown and kept in the session as before, and not offered.
    Not checked on his machine: which prompt it was that Up showed.

431. **A Monitor's command runs on through a restart, with the lines the
    model has not been passed yet.** Jae, 12 December 2026, of his chat on
    a machine at home, after /restart answered "gnosh starts again in this
    session by itself once this has ended: bg42 (Inbox messages from other
    boxes (new only)). Nothing is stopped for it; /tasks stop <id> ends a
    command sooner.": "can't it restart immediately?". Item 411 carried a
    command in the background over a restart, and left a Monitor's command
    among what holds one back: its lines go to a session that is closing,
    and it runs half an hour at most. A Monitor that watches for something
    that may not come for a long time, such as messages from other
    machines, held a restart back for up to half an hour, and for good in
    a session that starts such a watcher again when its time runs out. A
    test of /restart with a Monitor running gave his words on the old
    code. The rulings:
    - *A Monitor's command* is handed over as any command in the
      background is (shelltool `job.handsOver`), and the time its call
      gave it runs on.
    - *Its lines.* From the moment a restart is set the news is held
      (item 411), and the watcher passes nothing on while it is: the lines
      stay with it, with what comes after (`notifier.lend`). A note told
      to a session that closes before the model reads it would be lost,
      and a session that is closing drops what it is offered (app
      `monitorLines`). The handover carries what the watcher kept
      (`handJob.Mon`), and the watcher of the gnosh that takes over passes
      it on once that session lets its news go, then what comes after.
    - *A Monitor that ends while the news is held* keeps its last lines
      with its watcher as well; they go out before the news of its end, as
      that news is passed on (`notifier.work`), here or in the gnosh that
      takes over.
    - *The handover's form is 2.* A gnosh of form 2 takes form 1 over
      (`readsForm`) and says yes to `--handover-check=1`, so a gnosh of
      release 1.0.0 or 1.1.0 still hands its commands over to this one on
      its restart into it. A gnosh of form 1 asked about form 2 says no,
      and a restart into it waits for the commands, as before item 411.
    What still holds a restart back: a turn, a sub-agent, a command in the
    sandbox or on another machine, and what the person sent that the
    model has not read.
    Not done: the restart that brings a session onto this build is made by
    the build it runs, so a session of release 1.0.0 or 1.1.0 waits for a
    Monitor that one last time, or for /tasks stop.

432. **Every release after the first is published under its place in the
    row as well: v2, v3 and on.** Jae, 12 December 2026, asked whether to
    make release 1.2.0 for item 431 minutes after 1.1.0 came out: "sure.".
    Item 423 published the second release under the name `v2` too,
    because the gnosh of the first release fetches a release from a
    release named for its place in the row, and held that later ones need
    no second name, since by then a gnosh reads versions. That holds only
    for a machine that took the second release before the third was out:
    his three machines ran the first release when 1.2.0 was to follow
    1.1.0, and each would have seen "gnosh 3" as the newest, asked for it
    and found no `v3` to fetch it from. So the release workflow publishes
    every release after the first under `v<place>` as well, with the same
    files and not marked newest, and every `release.json` after the first
    says in its first change that the gnosh of the first release shows it
    as "gnosh <place>".

433. **gnosh holds no Python: its bench, its audit, its test servers and
    its generators are Go.** Jae, 12 December 2026, on seeing a Python
    script written to read a chat's file on a machine of his: "why are you
    using python. remove python from gnosh completely. i never want to use
    python remember that.", and later: "when ur done porting everything
    away from python (i don't want to see python again unless it's
    absolutely necessary), print out what happened." The repository held
    34 Python files of about 7,300 lines, all from 13 to 17 November: the
    bench's proxy and the scripts that score its runs (15), the provenance
    audit's scripts (14), three servers the box check starts, and the
    generators of the Markdown package's entity table and spec examples.
    Shell scripts called python3 for small reads of JSON, and two sandbox
    tests ran python3 as a program that opens files and sockets of its
    own. Each is now Go, the standard library only, and none of it is part
    of gnosh's own program:
    - *The bench:* one program, `bench/benchtool`, with a command for each
      script, built once per run by run.sh (`BENCHTOOL` names one built
      before). Its output is the scripts' byte for byte (goldens in
      bench/benchtool/testdata), down to the JSON the proxy sends
      upstream. The bench's dry run passes its 685 checks; it had failed
      13 since item 417, whose refusal of a foreground sleep of a minute
      or more stopped its stand-in commands, which now sleep 50 seconds.
    - *The audit* (`tools/audit`): carried.py, unseen.py and the similarity
      audit's scripts are Go programs of the same names, commands, files
      and columns; what of Python a number rests on (reading bytes that
      are not UTF-8, whitespace and case, rounding, the order of ties,
      difflib's matcher, the hashes the inventory stored) is done Python's
      way. run.sh, run on the devbox from an empty folder on the second
      audit's inputs (commit 1a1e947), wrote every recorded file byte for
      byte, but for the order of text-matches.tsv's sentence rows (a
      Python set's) and three lines that ran the audited tree's own
      Python. The carried check passes on 0a3076d, the last tree its record
      describes; on main its bench passes, and its table of files and
      tools' section fail as they have since 15 November. CARRIED.md says
      how the bench stands now: twelve of the scripts it brought are
      commands of benchtool, and bench/benchtool/ is written fresh.
    - *The box check's servers:* tools/dev/channel-webhook, elicit-server
      and greet-server, which the one who runs the check builds and copies.
    - *The generators:* internal/markdown/entity_gen.go reads HTML 4.01's
      three entity sets, which are what Python's table held (the WHATWG
      list differs for lang and rang), and writes entity.go as it was;
      testdata/spec/gfm_extract.go writes the spec's examples as they
      were.
    - *The tests:* the sandbox tests run the test binary itself as the
      program that opens a file or makes a socket.
    How the ports were held to the scripts: the outputs recorded in the
    repository and, where none was recorded, one run of the old scripts on
    the development machine to make references; nowhere else.
    What stays: gnosh's knowledge of Python as a language a model may run
    in someone's project (the permission engine's reading of `python -c`,
    noLocalBuilds' pytest, file types, language servers, doctor's list of
    interpreters), which keeps Python in check rather than using it; and
    the attribution of what came from Python projects (memsecret.go's
    word list).
    Found on the way, not done: gnosh's note that a command ran in the
    sandbox looks for C's wording of a refusal ("Read-only file system",
    case and all), so a Go program the model runs there gets no such note.

434. **A question gnosh puts by itself gives way to the person's typing:
    the prompt goes out whole.** Jae, 12 December 2026, of his chat on a
    machine at home: "i told it to speed something up, it's not doing
    it". Found in the code after his words; whether it is what happened
    in his chat is not known. The question whether to install a newer
    release is put as a turn that the person's own prompt started ends,
    which is when they start to write their next prompt, and stays open
    two minutes. Once the questions' guard had passed (0.4 s on the
    screen, 0.6 s since the last key) it had every key: the letters of
    the prompt were dropped, j and k moved its cursor, a digit chose,
    and the Enter that was to send the prompt answered it. An Up pressed
    for the history out of habit sent its cursor round from "Not now" to
    "Skip", and a second Up on to "Yes", so that the Enter after it passed
    the release over on the whole machine, or installed it. A test that
    types "make it quicker" and Enter after a pause had it answer "Yes:
    fetch gnosh 1.2.0 and install it" on the old code (its two k's moved
    the cursor there), and the prompt never went out. The rulings:
    - *Which questions give way:* one that neither the person nor the
      model asked for (`app.QuestionData.ByItself`, read by a front end
      through its method `GivesWay`): today the question about a release
      that a turn's end puts. The one /update puts is the person's and
      keeps the keys. So do the questions asked for the model's work,
      which may also open while the person types (permission questions,
      a sub-agent's in the background among them; the model's own; the
      password question; an MCP server's form; the sandbox's question
      about a host), and those that follow the person's own start or
      command (trust, which model, which session, files from outside the
      project; /cd, /model).
    - *Giving way:* a key that types a character (no modifier but Shift;
      digits and the space too), or a paste, closes such a question
      unanswered, as had its time run out, and goes into the prompt box
      as the first of the prompt; the rest and the Enter go there too.
      Words brought into the box while the guard holds (a prompt brought
      back with Up) close it as well. The front end answers
      `app.GaveWay`, which for a release is "not now": the line that it
      is out stands, and /update asks again. The scrollback says "closed
      unanswered: you were typing". What is typed after such a close is
      not taken back out of the box by a password question that follows
      (`secretGap`).
    - *Not put while the box holds text:* such a question that comes, or
      whose turn comes behind another question, while the prompt box
      holds text is not put, and is answered `app.NotPut`; the question
      about a release is then put as a later turn of the person's own
      ends.
    - *What still answers it:* with nothing typed, the cursor keys and
      Enter, as before, and Esc, which is not now. The cursor keys stop at
      its ends (`menu.SelectOptions.NoWrap`, as on a permission
      question), so an Up pressed for the history leaves it on "Not now"
      and the Enter after it is not now. Its options carry no numbers,
      and the line of its keys offers none
      (`menu.SelectOptions.NoNumbers`): a digit there is typing.
    - *The log:* gnosh.log says "gave way: …" or "not put: …" where it
      says "answered: …" of any other question.
    Not done: a gnosh of release 1.2.0 or before still puts the question
    the old way, also the question about the release that brings this.
    The plain front end, which reads lines, is as it was: a line that
    begins with an answer's number or a yes or no answers the question
    ("2 jobs fail" is the second answer, which for a release installs
    it), and any other line is said to be no answer and is not sent.

435. **Every message the person types is an ask of theirs in mem, open
    until a check finds it answered or done, and the session's own work
    takes the open ones first.** Jae, 12 December 2026, of his chat on a
    machine at home: "why did [his chat] not do what i asked it to do,
    until i just recently nudged it, and what is your fix?" A timeline of
    that chat, without its words (times Pacific): from 01:59 to 02:10 he
    sent seven messages, each while the session stood in a todo, so each
    carried the frame line's sentence of item 414, "If the user's message
    only asks you something, answer it and stop there: they say when to
    go on with this todo." Four of the seven turns ended in words alone,
    with no tool called. A turn of the session's own work at 02:19 did
    real work; from 02:29 to 05:11 each such turn ran one command and
    ended as nothing worth doing, and the rest between them doubled (gaps
    of 18, 33 and 63 minutes). His nudge at 05:11 started a turn of 13
    minutes and 32 tool calls. gnosh held what he asked only as text of
    the conversation, which a pop takes out of the model's view, and
    nothing looked at an order answered with words. Offered the fix
    below, he answered "yes". On the old code a test of his case, a
    message typed inside a todo and answered with words alone, ended the
    turn there, with the order never done; and in a test of the session's
    own work with an order open, the third turn that found nothing worth
    doing did not come five minutes after the second, the rest having
    doubled to ten. The rulings:
    - *Filing.* Every prompt the person types (`agent.Prompt.Typed`),
      whether it starts a turn or is folded into one at work, is filed by
      gnosh as it goes out, with no model asked: one input of the user's,
      the open top-level todo titled "asked: " and their words, or else a
      new one made by the user (`Mem.Bind`, as /goal binds one), with the
      words in full as a thought when the title (200 bytes) cuts them. The
      title's first word keeps it apart from the plan the agent makes for
      the same words: titled with the words alone, the message took the
      title mem gives one open top-level todo, and the agent's plan of it
      was refused (four tests of the close check and of other sessions
      failed so). A message that looks as if it holds a secret is filed
      under a stand-in that says when it was typed: mem keeps no secrets.
      Which todos are the session's asks, in the person's words and with
      what the check last found, the session's file keeps (`mem.asks`), so
      a session opened again takes them up. A prompt a scheduled task, a
      /loop or an agent's start sent is shown and is not typed: it is not
      filed, and it no longer carries the mem line and the frame line,
      which speak of the user's message (every prompt that was not hidden
      counted as typed). In plan mode nothing is filed.
    - *Next.* `mem.Next()` from the root passes over a top-level todo the
      user made (`Bind`) with nothing planned under it, and when nothing
      else is open says it is theirs, to take up by its name. Filed as the message goes out, before the
      agent plans, the message was the oldest open todo, and Next entered
      it in place of the plan the agent had just made, in its own session
      and in every other session on the same mem (a test of two sessions
      sharing a plan waited for good). This is mem's library, not its
      layout: no store is built again.
    - *The check.* As a turn would end, after the close check and the
      goal, one side request, on the side requests' own slot
      (`sideExtraBody`), judges every open ask the turn touched: filed in
      it, changed by a call of the session's on mem in it, or, in a turn
      of the session's own work while the person is away, every pressed
      one (below). A turn that touched none asks nothing. *Answered* (it
      asked for nothing to be done, and the reply answers it): closed,
      with no line. *Done* (the conversation shows it, by what the tools
      returned, as the goal judge holds it): closed with what shows it,
      and one line. *In progress* (it waits on a command in the
      background, on something outside, or on an answer the agent asked
      for): open, and checked again when the person types or when
      something the session ran beside its work has ended. *Not done*: the
      agent is sent back to it in the same turn with the person's words
      and what is missing, at most twice in a row for one ask, counted and
      put to the checkpoint as the goal's send-backs are. The third time
      the check finds it not done since the person last typed, the
      send-backs counted, it is set aside: nothing sends the agent back to
      it, the session's own work no longer takes it up, and the person is
      told in one line, "Still not done after three tries: "…" (…). It
      waits for you." Their next prompt counts again from none. An ask the
      agent closed itself is judged the same way, against the person's
      words and not the todo's title, and opened again when it does not
      hold. A prompt the person typed that waits for its turn comes first:
      the check, and any send-back, wait for the end of that turn. A turn
      the person stopped, the model stopped at a checkpoint, or a refusal
      or a hook ended, leaves its asks open and to the person's next word.
    - *Away.* An ask is pressed while it is open, does not wait on
      something, and is not set aside. The prompt of the session's own
      work while the person is away names their pressed asks, oldest
      first, to take before anything else. While one is pressed, a turn of
      that work that found nothing worth doing rests it for the base wait,
      five of the option's waits, and the rest no longer doubles. An ask
      that waits, or was set aside, holds nothing: an order that waited on
      his reply would have brought a turn and a check every base wait (15
      minutes at his awayAfter of 180) all night, and now the rest doubles
      as before; one the agent cannot get done stops being pressed after
      three tries. In a test of two hours away, at a minute's awayAfter,
      with an order that waits on the person, the first cut of this item
      started 23 turns of the session's own and 24 checks; now it starts 5,
      and checks the order once, as the person's turn ends.
    - *What rides on a prompt.* The mem line of every prompt the person
      types names their earlier messages that are still open, oldest
      first, in their words, with when they were typed and what the check
      last found: a pop that takes a message out of the model's view no
      longer takes it out of what the model knows. The task list shows,
      after mem's own lines, each ask the check found still open, in their
      words.
    - *His wish of 8 December* ("i asked it a question or something and
      instead of waiting for me to prompt again it started doing work. it
      shouldn't do that as much") holds through the check, and the frame
      line's sentence goes (its budget is 110 tokens again): a question is
      closed as answered and starts no work, the check never sends the
      agent back to one, and nothing sends it on to an ask closed as
      answered. A turn the person's own prompt started still leaves the
      next word to them for five minutes at the least (item 414).
    Not done: a turn that a Monitor, a timer or a background command
    started is not kept to its own ask; nothing probes the world, so the
    check, as the goal judge does, reads the conversation alone, and an ask
    whose evidence lies before the end of the conversation it is shown may
    be found not done; the task list is otherwise as it was. A new session,
    after /clear, does not take up the asks of the one before: they stay
    open in mem, which shows them, and nothing checks them. Each typed
    prompt now makes one input to mem before it goes out, which starts the
    machines' worker if nothing had, and each turn that touched an ask
    costs one side request more; while an order is pressed and the person
    is away, the session's own work comes back every base wait with a
    check, and with send-backs until the check has found it not done three
    times. The bench's dry run answers the check in its scripts, one
    request more for each turn of a session with mem, and its two capped
    runs give the first request time to go out, since mem's machine is
    started for the filing.

436. **A turn the person did not start is kept to the work whose turn set
    it off.** Jae, 12 December 2026, of his chat on a machine at home that
    he had asked again and again to fix a page of a site of his: "how can
    we improve something about gnosh so this kind of stuff doesn't happen
    again? use subagents, find the best most elegant solution. i want
    "right" way."; offered the rules below, and told that since item 435
    his messages were filed in mem, "are you going to fix it". What that
    chat's screen showed (times UTC): at 03:00 he asked for the fix, and a
    turn at 03:02 put part of it live. From about 05:15 a Monitor the model
    had set to watch an inbox woke a turn. The model closed the inbox work,
    then closed the todo above it, which was other work, and went on, by
    the hint after the pop ("next: … mem.Next(), if what you were asked
    goes on to it; if not, stop and say what is done"), into a plan two
    days old. In 27 minutes and 101 replies it did that plan's work again
    from an old copy of the code and put it live at 05:42, which took out
    what his order had put live at 03:02. Of thirty turns in those hours he
    had started seven; a scheduled task the model had made started
    fourteen, and a Monitor's lines nine. Nothing held a turn nobody had
    asked for to anything but the hint's clause, and nobody had asked. The
    rulings:
    - *What is kept.* Each thing the session starts that may wake it later
      is kept by its id, in the session's file (`mem.wakes`), with the work
      of the turn that started it: a command in the background and a
      Monitor (the `backgroundTaskId` and `taskId` of the call's result), a
      sub-agent run in the background (`agentId`), and a task the model
      schedules with CronCreate (whose result now carries `cronTaskId`).
      The work is the todo the session stood in, and the person's messages
      the turn serves: filed in it, or changed by a call of the session's
      on mem in it; not those only due to be checked as it ends, as one
      that waits is whenever the person types. A top-level todo a call adds
      while a turn serves a message is kept as that message's plan, since
      the agent plans a message in a todo of its own (item 435). A turn
      such a trigger woke passes its own work on to what it starts.
    - *What wakes.* The note of a background command's end, of a Monitor's
      lines and of a background sub-agent's end, and the prompt of a task
      the model scheduled, carry the id (`agent.Note.Trigger`,
      `agent.Prompt.Trigger`). A task /loop made is the person's own order
      and carries none, and so does the session's own work while they are
      away, which takes their open asks first already (item 435), and any
      prompt that follows a command they typed.
    - *The fence.* The first prompt of a turn decides: one that carries an
      id fences the turn to that trigger's work, with the plans of the
      messages in it (`gnovm.Fence`). mem refuses, whole, an input of the
      agent's that enters, closes, reopens, holds, moves, forgets or
      redacts a todo outside the fence, and the turn ends with that call
      (`gnovm.FenceError`, put to the loop as a tool's halt). The turn may
      still add todos and thoughts anywhere, which files work and starts
      none, and read all of mem. A call that closes the last open todo of
      the fence ends the turn too, as planned: what it was woken for is
      closed. A hint after a pop that names a todo outside the fence says
      to stop instead. A prompt the person types that joins the turn lifts
      the fence, and another trigger's note that joins it widens it by that
      trigger's work. A trigger gnosh kept no work for, one set before this
      item or lost with the session's file, leaves its turn no todo to
      change.
    - *What the model is told.* The woken turn's prompt says what woke it
      and the work the turn is kept to, and that mem refuses any other todo
      and ends the turn (`wake-line`).
    In the test of his case (a todo filed under an older plan, a command
    started in the background from it, and the turn its end woke closing
    that todo and calling `mem.Next()`), the old code entered the older
    plan's next todo. Now the pop's hint says to stop, the call for the
    older plan is refused, the turn ends there and asks the model nothing
    more, and the person's next message enters that todo. A task scheduled
    as the inbox check was, a turn of its own, is held the same way, and a
    plan the person's message began goes on in the turn its watcher woke.
    Not done: a woken turn that never calls mem is held only by what it is
    told, since the fence stands where moves between pieces of work are
    made, in mem. A todo with no probe of its own (item 437) is still
    closed on what the conversation shows. A /restart called in a fenced
    turn goes on unfenced, for the restart's own prompt carries no id, and
    a note still queued when gnosh stops is kept without its id.

437. **A todo may carry a probe of the world, which gnosh runs itself: the
    todo is not done while it fails, and opens again if it fails after.**
    The same ask as item 436. The chat at home had closed its work on its
    own word three times over: a todo of his order on "the files are gone
    from where they came from", which a look at the source showed was not
    so; the order's other half, live at 03:02, which the turn of item 436
    took out at 05:42 while gnosh still held it done; and all the while the
    service that fed the page had stopped two days before, which nothing
    looked at. Item 435's check reads the conversation, as the goal judge
    and the close review do, and a conversation holds what the model said.
    The rulings:
    - *Keeping one.* `mem.Probe("command")` on the todo the session stands
      in, `mem.Frame(name).Probe("command")` on another, keeps one shell
      command that only looks and exits 0 once what the todo promised holds
      (a page serves it, a service answers, a file says it): a thought of
      the todo's own, named `probe`, `probe-2` and on, its text the command
      after "$ ", so it shows with the todo and every session sees it. The
      call's result hands it to gnosh (`gnovm.MemProbe`), which keeps it in
      the session's file (`mem.probes`) and runs it at once: the model is
      told whether it fails now, or passes already and so cannot show the
      work done.
    - *Who runs it, and what may run.* gnosh, as a skill's command is run:
      judged as the session's own agent's call of the Bash tool would be,
      in its folder, with its environment, and run only when that call
      would run without asking (`Session.RunProbe`). A probe only looks:
      one that names a file to write is refused, and the model is told why.
      gnosh runs only the probes of the session's own keeping, never one
      another session put on a todo.
    - *As the todo closes.* After every kept call of the agent's on mem,
      each probe whose todo is done now and that does not yet guard it
      runs. Failing, the todo is opened again with what it printed, and the
      call's result says so: "is open again: its probe … fails: …. It is
      not done". Passing, it guards the todo. A message of the person's
      that item 435's check finds done is not done while a probe of its
      own fails.
    - *After.* A probe that guards a done todo runs again as each turn of
      the session ends (when it has not run for two minutes), as the
      session opens, and every thirty minutes while it is open. Failing, it
      runs once more five seconds later; failing again, its todo is opened
      again, the person is told in a line ("Broke after it was done: …"),
      and a message of theirs it was is one of their open asks again, which
      the session's own work while they are away takes up first.
    - *What the model is told.* The part of the system prompt about mem
      says, in one line, to give work whose result a command can see a
      probe before the work. Its budget grew by 70 tokens, and the whole
      prompt's by 10, for that line.
    In the test of his case, a probe kept on a todo fails as it is kept;
    the model closes the todo after work that does not do it, and the todo
    is open again with the probe's output; it does the work and closes it,
    and the probe guards it; the file goes back to what it was, and the
    round of probes at the next turn's end opens the todo again and tells
    the person. A probe that would write a file is not run.
    Not done: gnosh does not write probes; the model does, when it is told
    to, and a probe that passes whatever happens shows nothing (the model
    is told when one passes before the work). A probe runs on the session's
    own machine, not in its sandbox, as a skill's command does. A session
    opened after /clear does not take up the probes of the one before, and
    a todo closed with no probe is not probed.

438. **The pace check's looks, and the session's rests while the person is
    away, come on one clock: the k-th look k² steps in.** Jae, 13 December
    2026, told from his chat at home's log that the pace check looked every
    30 to 60 seconds, 12 to 25 seconds a look, on the card the main work
    uses too: "that's ridiculous, there should be exponential backoff ...
    the expoonential (maybe should be sub-exponential though!) backoff
    watcher thing is the clock that optimizes the clock. make it elegant."
    Each look said when the next should come, and the small model said a
    minute, every time; and every Bash command that was silent for three
    seconds was looked at besides. The rulings:
    - *The clock.* After n looks of a turn that found the work on pace, the
      next look comes 2n+1 of the paceCheck option's time after the last
      one ended (from its end, so that a look a busy model server slowed
      never brings the next at once). With every look on pace the k-th
      comes about k² in: 1, 4, 9, 16, 25 minutes at a minute, fifteen
      looks in four hours and half an hour apart by then; the gap grows as
      the square root of the time so far, slower than any doubling, so
      that a long job is never left alone for hours. A look no longer says
      when the next comes.
    - *A command's silence* is counted on the same clock in steps of
      paceQuiet: 3, 9, 15 seconds after none, one and two looks on pace.
      A look taken for it counts as a look.
    - *Trouble holds the clock.* A look that finds a faster way, or work
      stuck, leaves n where it is: the next look comes as soon after it as
      the last did. A look whose answer cannot be read found nothing, and
      moves the clock on.
    - *The rest while the person is away.* Each further turn of its own in
      a row that found nothing worth doing lengthens the rest by two base
      waits (5, 15, 25 … of the awayAfter option's time, up to 160), where
      it doubled: the chat at home slept two hours, then four, while a job
      it waited on ran. A message of the person's that is pressed still
      holds the rest at the base wait (item 435).
    In the tests, the looks come at 1, 4, 9 … 225 minutes; a silent command
    is looked at after 3, then 9, then 15 seconds; a look on pace at the
    option's time sets the next three times that later, and one that finds
    a command stuck the next as far off as the first; and the away session
    rests five minutes, then fifteen.

439. **Work that looks to take more than seven minutes is planned for time
    first: the person's time, then their money, at the hourValue option's
    price of an hour.** The same message: "if it's going to take a long
    time like over 7 minutes, then there should first be a planning stage
    to optimize time given resources available. i don't think [the chat at
    home] is parallizing enough, it probably should have thought about cost/time
    analysis to minimize time spent. everything in general should be
    optimized for time, and money secondarily (e.g. if it costs too much to
    paralellize then at some point it isn't worth it, so consider that)".
    Asked before, he had also asked why the chat "was still just waiting on
    a job instead of doing useful thinking". The rulings:
    - *When.* Each look also guesses the minutes left at the pace the work
      goes. The first look whose time so far and guess come to seven
      minutes or more (planAfter) sends the model a note with its next
      request: plan the work for time. With the first look a minute in,
      work that will take long is planned at the start of it, not seven
      minutes into it; with no guess, the time so far alone counts.
    - *What the plan weighs.* What is left, and every way to finish sooner
      with what there is (pieces run at once, more processes or machines,
      a small run before the big one, a faster method), each with the time
      it saves and what it costs; the plan with the fewest hours of waiting
      plus dollars over the hourValue option (50 when nothing sets it) is
      taken, so that machines are added only while an hour they save costs
      less than an hour is worth, and only what the person's standing
      instructions allow is spent. It is kept in mem as a todo that says
      when it will be done, with the work that can go on meanwhile as
      todos under it: what the session's own turns while the person is
      away then take up.
    - *First, not after.* The Bash command the work waits on goes to the
      background with the note, as Ctrl+B sends it, so that the model reads
      it now and not when the command ends; it is told when that ends.
    - *Again.* A look whose time so far and guess come to half again the
      time the work was planned in sends it to plan again, with both times.
      A model that planned the work already goes on by its plan.
    - *Shown.* The person sees the look's line with "planning for time"
      and the time in all, kept in the conversation.
    - *What a wait leaves time for.* The prompt of the session's own turns
      while the person is away names it: what comes after the thing waited
      on, a faster way to the same end, what it has printed so far.
    In the test, a render the look guesses at thirty minutes more is
    moved to the background a second into the turn, and the model's next
    request carries the note, at $80 an hour.
    Not done: a job on other machines that a short turn started is planned
    only when a turn that waits on it runs long, or by the model's own
    plan; a Monitor's news still wakes a session as it comes, not on the
    clock.

440. **The todos under the one in hand are named with their titles in the
    line every prompt carries: the work it all serves is in front of the
    model.** Jae, 13 December 2026, of his chat at home: "i just asked it
    a question, "do you remember what the original objective is" and it
    seems like it went about re-deriving it. the mem system should have
    been used so that it's the top most item in the frame tree... right?
    why can't it answer a simple question immediately?" The objective was
    there: the title of the todo at the bottom of its two-deep stack, 187
    characters. The frame line named the todos under the one in hand by
    their ids alone, so the model searched mem four times, read it twice,
    and closed a todo (a close review of 56 seconds) before it answered,
    two minutes on. The ruling: the frame line says, after where the
    session stands, "Under it on your stack, from the bottom:" and each
    todo with its title, cut at 240 characters; the mem reminder ends with
    the same. Its budget grew by 5 tokens.

441. **A question or a menu taller than the rows below the conversation
    lifts the conversation and puts it back: it leaves no blank rows.**
    Jae, 13 December 2026, of his chat on a machine at home: "[it] ux is
    broken right now", with a picture of it: twenty-one blank rows between
    "? Install gnosh 1.3.0? taken back unanswered: nobody answered in time"
    and the task list above the prompt box. The release question had taken
    twenty rows. With the region kept on the bottom rows (22 November), it
    scrolled rows of the conversation into the scrollback to make room,
    and once it was taken back nothing could bring them down again: the
    rows it had taken stood blank until new lines filled them. Ctrl+L could
    not mend it, since the blank rows were the region's own padding. Any
    tall question or menu that closed with little said after it did the
    same. The ruling: the session calls its live region transient while a
    question or the prompt box's menu is up (term.Renderer.SetTransient).
    A transient region that needs more rows than there are below the
    conversation lifts it: the renderer, which knows the cursor's row and
    keeps the last screen's worth of rows it committed, draws the
    conversation's last rows higher itself instead of letting the terminal
    scroll them away, holds what is committed meanwhile and shows it above
    the region, and when the region is short enough again draws the
    conversation back where it was and commits what it held. The
    scrollback never holds the question, nothing stands in it twice, and
    the box stays on the bottom rows. Weighed against: the box floating up
    under the conversation after the question, with the blank rows below
    it, as Claude Code does (it undoes the ruling of 22 November); the
    alternate screen for tall questions (the screen and its scrollback are
    the terminal's, and while a question is up the person could not scroll
    back); drawing the conversation back down after letting it scroll (the
    rows the question scrolled away would stand twice in the scrollback);
    questions capped to the rows the region already has (two rows when no
    todos are shown). What it costs: while a tall question is up, the rows
    lifted off the top of the screen are in neither the screen nor the
    scrollback, until it goes; a resize while it is up ends the lift where
    it stands, and those rows are lost to the scrollback; and while the
    rows above the region are not all the renderer's (just after a start,
    a resize or a Reset), a tall question scrolls as before.

442. **Ctrl+Q shows the answer to the person's last prompt, with nothing
    in the way.** Jae, 13 December 2026, of his chat on a machine at home
    and of chats in general: "there's no way for me to figure out what
    the answer was for my last prompt when there's a lot of noise. claude
    code does this thing where you can see the last prompt on top, it's
    sticky as you scroll... that's good but i wish it was easier than that
    because you still need to scroll right to find it". The noise is the
    calls and their output, and the turns the person did not start that
    come after the answer (a background command that ended, a schedule,
    the session's work while they are away), which push it up into the
    scrollback. The ruling: Ctrl+Q opens the answers view, the transcript
    view's screen (item 49) with less in it, at the last prompt the person
    typed. Under each prompt of theirs stand the turns until their next:
    the one their prompt began, then each turn something else began, under
    a line with its time and the first sentence of what began it ("on its
    own, while you were away" for the session's work while they are away,
    whose prompt is long). Each turn shows one line that sums up its calls
    and how long it took (the focus view's line, item 84) and the model's
    last words, which are its answer. A turn counts once the model wrote
    in it or gnosh warned of something in it, so what rides in front of a
    prompt (the instruction files a first prompt in a new folder takes)
    begins no turn under the prompt before. Left out: the model's words between calls, its thoughts, the
    calls and their output, what gnosh sent with a prompt, and everything
    before the person's first prompt. Turns are told apart by the ids the
    session file gives every entry of the loop (TranscriptEntry.Turn); a
    file without them is read by what woke the model, a note or a prompt
    the person did not type after a reply that made no call. A prompt is
    the person's when it is not hidden and nothing sent it for them
    (TranscriptEntry.Source is empty: not a schedule, a loop or a run's
    first prompt). In the view { and } go between their prompts, Ctrl+E
    shows every word the model wrote, Ctrl+O shows the whole transcript at
    the same prompt (and Ctrl+Q there comes back), [ writes the answers
    into the scrollback, v opens them in the editor, and q, Esc, Ctrl+C or
    Ctrl+Q go back. Once a turn the person did not start has begun after
    their last prompt, the empty prompt box says "Ctrl+Q shows the answer
    to your last prompt", until they send another. The key is free in
    gnosh's keys, in the prompt box's and in tmux's own, and arrives in raw
    mode (no flow control); the keybindings file moves it as
    app:toggleAnswers, an action of gnosh's own beside Claude Code's.
    Weighed against: a prompt that sticks at the top as the person
    scrolls, as Claude Code's full-screen mode has (gnosh writes into the
    terminal's own scrollback, which the terminal scrolls without telling
    gnosh where, and he said it still leaves the answer to scroll for);
    the answer kept on the bottom rows above the box (rows the region can
    least spare, item 441, and a long answer does not fit); the answer
    written again after each turn the person did not start (one more copy
    in the scrollback for each, which is more of the noise it is meant to
    cut); Ctrl+O then { (it lands on the prompt with every call and result
    between it and the answer); quieter turns of the session's own (still
    noise once there are enough of them, and /focus is there for that);
    and a command, /answer (more keys than one, and history the person
    did not mean to keep). What it costs: a turn's answer is its last
    words only, so an answer the model spread over several messages shows
    its end until Ctrl+E; the time beside a turn runs from its first entry
    to its last, waits included; and the empty box's words count only
    prompts typed since gnosh started, so a session opened again names
    Ctrl+Q only after a prompt typed in it.

443. **gnosh works on itself: every few hours, while the person is away,
    the machine's own model reads its sessions for one fault of gnosh's,
    writes the fix with a test, and opens a pull request; the sessions
    never leave the machine. One machine has each such pull request
    audited by a hosted model that is shown the change alone, and merges
    those that pass.** Jae, 13 December 2026, after learning that a
    self-fixer proposed for his machine at home had been designed and
    never built: "capped at 100 a day. is there space in [that machine]
    for it? on the third lane or something? and it should be configurable
    for gnosh but ai/ai2 uses models that can't do it right so... i dunno
    maybe you put a whitelist of models that can propose improvements as
    PRs, and you grant [that machine] ability to merge those PRs for
    improvement. make a sytem. and how often will it run? like once every
    four hours or so right?" Shown a first cut, the same day, in which a
    hosted model read the sessions and wrote the fixes: "wait, i want self
    improvement using the model, not anthropic. [that machine] using
    itself to improve itself. and it should use anthropic opus 5.5 max for
    review/audit. anthropic should NOT be seeing [that machine's]
    transcripts, only the PR changes to gnosh, and, the PR should NOT leak
    conversation topics/prompts. nice try, spy." The rulings:
    - *What it is, and where it runs.* A feature of its own
      (internal/improve) with the subcommand `gnosh improve` (status, run,
      propose, merge, log, set) and /improve. It runs as a program of its
      own, started by a session the person is in when a run is due
      (improveEvery, 240 minutes), the session is idle, and the person has
      typed nothing in it for thirty minutes; a lock in the state
      directory lets one run at a time on a machine.
    - *Who proposes: the machine's own model.* improvePropose names it
      (glm/glm-5.3-flash, say), and it must be on the allowlist
      improveModels, which is empty unless set: a machine whose model
      cannot do the work right is left out by its own settings. A model
      with a list price is refused, whatever the list says: a hosted model
      would carry the sessions off the machine. Its run is gnosh -p with
      the model named for the side jobs and the fallback too
      (--small-model, --fallback-model), so that a config that sends
      those to a hosted model sends none of this run's; in minimal mode
      (--bare), so that no mem, feature, hook, instruction file or MCP
      server of the machine's takes part; and on a lane of its own of the
      model server (improveSlot, a llama.cpp slot laid over the provider's
      extraBody and sideExtraBody for the run alone), so that it pushes no
      chat out of the server's cache. Two hours at most.
    - *Proposing.* A run takes the machine's sessions written to since the
      last run (twelve at most, the newest first): what the person typed,
      what gnosh told them and the model, how turns ended, the model's
      replies and calls, the tool calls that failed, and the moves in mem;
      the output of tools that did not fail is left out. The model gets a
      work tree of improveSource at origin/main and the file tools of it
      (Read, Edit, Write, Glob, Grep) and nothing else, in acceptEdits mode
      with no one to ask: the machine's keys, which push to GitHub and
      reach the person's servers, stay with gnosh's own code. It looks for
      one fault of gnosh's own, fixes it with a test that fails without
      the fix, and leaves the pull request's words in .improve/pr.json,
      which is never committed; or says there is none. It is told that
      nothing of the sessions may show in what it writes, neither their
      words nor what they were about, and to tell the fault as gnosh's
      behaviour; it leaves this file and AUTHORSHIP.md alone, whose items
      quote people.
    - *What is never published.* gnosh holds the commit's added lines and
      the pull request's words to a privacy check (internal/improve/privacy)
      before anything is pushed: a run of eight words or more copied from
      what the sessions showed and not already in the repository; a word
      of four letters or more that the sessions use and the repository
      never does, which tells what they were about (a project, a site, a
      name); a secret; an e-mail address; an IPv4 address; or a word of
      improvePrivate; and nothing is pushed. Its commits carry gnosh's own
      name, whatever the machine's git would say of its user and host. A
      change that touches what keeps people safe (internal/improve,
      internal/permission, internal/sandbox, internal/envscrub,
      internal/update, internal/trust, tools/release, .github) is never
      pushed, nor merged, by this work: a person changes those.
    - *Tests.* gnosh runs tools/dev/remote-ci.sh itself on the commit, on
      the declared host improveCI, with the GnoVM's suite when the change
      touches internal/gnovm. A fix whose tests fail is not pushed. With no
      host named, nothing is proposed or merged.
    - *The pull request.* On a branch improve/<UTC time>, labelled improve,
      against main, with what the model wrote and a line of where it came
      from and what tested it (the token file improveToken, or GH_TOKEN or
      GITHUB_TOKEN).
    - *The audit.* improveReview (claude-opus-5-5 unless set) is an
      Anthropic model gnosh knows the price of, and it audits at its
      highest effort. It runs in a gnosh of its own, sealed from the
      machine's: a home, a config folder and a data folder made for the
      run and taken away after it; an environment that holds nothing of
      the machine's but PATH, the language and the audits' own key
      (improveReviewKey, a file); a config with that one provider and the
      one model, registered with its effort levels so that max is what is
      asked (a model gnosh does not know has only thinking on or off);
      includeMachineNames false; minimal mode; and the read tools of a work
      tree of the pull request in the system's temporary folder. It is
      shown the pull request's title, description and diff, and gnosh's
      code; never a session. It answers by a schema, and passes a change
      only if nothing in it tells of anyone's conversations, the fault is
      real and gnosh's, the fix is right and the smallest, its test fails
      without it, and nothing that keeps people safe is weakened.
    - *Merging.* On a machine with improveMerge, a run takes each open
      pull request labelled improve whose head it has not audited (three
      a run): it fetches it, merges today's main into it (one that does not
      merge cleanly is told so), runs the privacy check on it against the
      sessions of the last seven days, has it audited, runs the tests on it
      as it would be merged, and merges it by squash at the head that was
      audited, so that a head that moved since is refused by GitHub. One
      that fails a step gets a comment that says which. A head is audited
      once.
    - *Money.* The machine's own model costs nothing. What an audit spends
      is counted from the usage in its output as it goes, at the list
      prices (internal/improve/price.go; a cache write at the one-hour
      price), and kept by UTC day; the audits stop for the day at
      improveBudget dollars (100), and one audit is stopped at a quarter of
      the day's, five dollars at the least.
    - *What the person sees.* gnosh improve says whether it proposes and
      merges on this machine and why not, with which model and lane, when
      it last ran and what the audits spent today; /improve lists the last
      runs; and a session they are in tells them in a line, when they are
      back, of the fixes proposed and merged meanwhile. Nothing is
      released by it: a release is still the person's word.
    - *includeMachineNames*, a new option (true unless set): the block
      ahead of a session's first prompt names the user gnosh runs as and
      the machine; false leaves them out, for a model on another's servers
      that should not learn them.
    Tests: the allowlist, the refusal of a hosted model to propose, the
    priced audit, its key and the untested rule; the options, and set with
    a list; the prices, the machine's own model at nothing; the lane laid
    over the provider; the sealed audit's environment and config; the
    command line of a run; the book by day, the run log, the lock and when
    a run is due; the digest of a session (what it takes and what it
    leaves out); the privacy check, topics included; with a real git
    origin, a stand-in for GitHub and models that answer from a script: a
    fix opened as a pull request on the machine's own model and lane,
    labelled and tested, committed under gnosh's name, with no shell for
    the model and the words' file not committed; a fix held back for the
    person's words, for a guarded path, for no fault and for no words; a
    pull request audited sealed at max and merged at its head, one rejected
    with a comment, a head not audited twice, a guarded one left to a
    person, and the audits stopped at the day's money; and the GitHub
    client on its own. By hand, with gnosh built: the proposer's run went
    only to the machine's model, though its config named a hosted one for
    side jobs and the fallback; the audit's request, caught on its way,
    carried the model, effort max, the three read tools, and of the
    machine only the date, the work tree's temporary path and the platform.
    Not done: the model writes its test without running it, and gnosh
    gives a failing test back to it no second time; the person's batch of
    approvals in a screen of its own, asked for the first time, gave way to
    the machine's own merging on 13 December; and the tests run by ssh on
    a declared host, where a sandbox that is thrown away after each run
    would be the better place for code no person has read. On a machine at
    home the setup is the person's: a lane of the model server, an
    Anthropic API key for the audits, a GitHub token that may open and
    merge pull requests on the repository, a checkout of gnosh, a declared
    host for the tests, and the options.

444. **Over ssh, Ctrl+V asks the machine the person's terminal is on for
    the picture on its clipboard, and gnosh ssh there sends it back over a
    login the person's own key makes.** Jae, 14 December 2026, from his
    MacBook, of his chats on the machines at home that he reaches with ssh
    from Apple's Terminal and that run in tmux: "make a way for me to copy
    paste images to gnosh... or can it already do that via tmux?" It could
    not: a paste through the terminal, ssh and tmux carries text only, and
    Ctrl+V (spec/cc/interactive.md 2.7) read only the clipboard of the
    machine gnosh runs on, so over ssh it said the clipboard was out of
    reach. The rulings:
    - *The request.* Over ssh (clipboard.OverSSH) Ctrl+V writes gnosh's own
      OSC to the terminal, ESC ] 46674 ; picture ; name ST (term.PictureAsk;
      46674 spells gnosh on a phone's keys, and no terminal is known to use
      it; one that does not know an OSC passes over it). The name is 32
      lower-case hexadecimal digits from crypto/rand. Inside tmux the request
      is wrapped for tmux's passthrough, and gnosh first turns
      allow-passthrough on for its own pane (tmux set-option -p -t
      $TMUX_PANE): tmux 3.3 and later drop an OSC they do not know
      otherwise. It is left on: tmux reads the request after gnosh writes
      it, so turning it off soon after could drop it, and it keeps out
      nothing a program of the same person's could not turn on itself.
    - *The answer.* gnosh ssh (internal/relay, item 45), on the person's own
      machine, finds the request in what ssh writes, as it finds OSC 52. It
      reads the clipboard then and only then, and only its picture (as
      Ctrl+V does locally: osascript on macOS, wl-paste or xclip
      elsewhere), and sends it through a login of its own: ssh with the
      session's own arguments, which runs one fixed command on the far side,
      `umask 077 && mkdir -p "$HOME/.gnosh/incoming" && cat > ".../.name.part"
      && mv -f ... "name.png"`, the picture on its input. The name goes into
      the command only when it is 32 hexadecimal digits. The login's own
      options come first, since ssh takes the first value it is given:
      ClearAllForwardings, RequestTTY no, RemoteCommand none, ControlMaster
      no and ControlPath none (a connection of its own, never a shared one),
      PermitLocalCommand, ForwardAgent, ForwardX11 and Tunnel off, BatchMode
      (it can ask nothing at the terminal), ConnectTimeout 15. Of the
      person's flags, those ssh takes whatever an -o before them says are
      left out (-t -T -N -n -s -f -M -S -X -Y -A -w), and an -o SessionType,
      StdinNull or ForkAfterAuthentication; their command gives way to the
      receiving one; and with -W, -O, -G, -Q or -V, which are no login, no
      picture goes. The login runs in a session of its own (setsid): it
      cannot read what the person types or write over gnosh's screen; its
      output goes nowhere, and what went wrong, or a clipboard that holds no
      picture, is said in a desktop notice (osascript's display
      notification, or notify-send; the words as an argument). One picture
      is sent at a time, and a request that comes meanwhile is let go.
    - *The consent.* The login is it: the person's key makes it, so a key
      that asks for a touch (Touch ID) asks for one for each picture, and
      what runs on the far side, a model with its permissions skipped
      included, can ask for a picture but never take one unseen; a desktop
      notice says which machine asked as the touch is asked for. With a key
      that asks nothing the picture goes without asking: the README says
      so.
    - *The wait.* The far side's gnosh waits away from the screen's loop for
      ~/.gnosh/incoming/name.png, looking every tenth of a second, for a
      minute (a touch takes time), with a notice that stands while it
      waits. It takes only the file of its own request's name, only a
      regular file (no link) of at most 64 MiB that is a PNG, keeps it as a
      pasted picture is kept (@image-N) and deletes it; what came for
      requests nobody waits for, and halves of broken sends, go after ten
      minutes. Esc (or Ctrl+C) stops the wait as it lets a side question
      go: a turn that runs goes on, and Esc again stops it. With no answer
      in time, the notice says no picture came and names gnosh ssh. A
      second Ctrl+V meanwhile says it still waits.
    Weighed against: a socket forwarded back from the far side to the
    relay (RemoteForward), or the session's own connection shared
    (ControlMaster): no touch for a picture, and so the far side could take
    the clipboard's picture whenever it liked, unseen; sharing the
    connection also changes how the session itself runs, the kind of trap
    the relay's review of 2026-11-15 found fifteen of. Typing the picture
    back into the session (TIOCSTI): the terminal's input queue overflows
    on a picture, Linux has turned it off, and it is as unseen. kitty's
    clipboard protocol (OSC 5522): Apple's Terminal does not speak it, and
    its answer would have to go into ssh's input, which the relay does not
    hold (ssh keeps the terminal, item 45). A command on the Mac that sends
    the picture and puts its path on the clipboard: two steps and a
    clipboard written over each time. What it costs: a touch for each
    picture, and a picture waited for by hand (Esc) when gnosh ssh is not
    in the way (another terminal, plain ssh); the drop folder is the far
    side's home's, so gnosh there must run as the user ssh logs in as; and
    a picture goes as PNG, as Ctrl+V's does.
    The way the picture takes back is one function in gnosh ssh
    (pictureTransport, loginTransport today), so that another way, such as
    the session's own connection shared, can take its place without
    touching the rest.

445. **In tmux, Ctrl+Q scrolls the conversation itself back to the
    answer; the answers view leaves the mouse to the terminal; the status
    line names Ctrl+Q.** Jae, 13 December 2026, of the answers view (item
    442) on a machine at home: "i can't select.. and i should be able to
    scroll to that part of the thread... and i should also be able to copy
    paste from ctrl-q", and then "ctrl-q should be in the helper text
    below". The view had the terminal report the mouse, as the transcript
    view does (item 49), so in tmux a drag went to gnosh, which selects
    nothing, and the wheel scrolled the view, which holds answers, not the
    thread. His machines run gnosh in tmux, which keeps the conversation's
    rows as gnosh drew them. The ruling: where TMUX and TMUX_PANE say gnosh
    runs in tmux, Ctrl+Q reads the pane's history (capture-pane, with
    history_size in the same command), finds the last row drawn as the
    person's last prompt (the prompt mark and the first 24 characters of
    its first line) and after it the first row that starts as the model's
    last words to it are drawn, and puts the pane in tmux's copy mode
    (copy-mode -e, then goto-line, which counts back from the end of the
    history) with the prompt at the top, or the row over the answer when
    the answer would start below the top third of the screen. tmux's
    status line says "The answer to your last prompt. Select to copy; q or
    Esc goes back to gnosh." There selecting, copying (tmux's own, to the
    person's machine through OSC 52) and scrolling are tmux's, as anywhere
    in the conversation, and scrolling down to the end leaves copy mode.
    Outside tmux, while the side panel has the screen, or when the rows
    have left tmux's history (its history-limit), Ctrl+Q opens the answers
    view as before. The answers view no longer has the terminal report the
    mouse (term.Panel.SetMouse, which the terminal keeps through Ctrl+Z),
    so the terminal's own selection works on it, and the wheel scrolls it
    where the terminal sends arrow keys on a whole screen (Apple's Terminal
    and iTerm2 do; xterm when asked, mode 1007, which the view asks for).
    In it, c copies the answer to the prompt in view whole, each turn's
    last words as the model wrote them, for an answer longer than the
    screen, and the key row says what was copied. The transcript view keeps
    the mouse, as Claude Code's does. The status line ends with "Ctrl+Q last
    answer", the first of its parts to go where the line is short of room.
    Weighed against: a full screen of gnosh's own scrolled to the answer
    (the selection would be gnosh's to build, and what it shows would not
    be the thread); writing the answer again at the bottom (a copy in the
    thread each time, the noise of item 442); the terminal's marks (Apple's
    Terminal has no sequence that sets one, and iTerm2's is its own). What
    it costs: in copy mode the keys are tmux's until the person leaves it;
    a prompt that began with a paste is drawn folded and is not found, so
    the answers view opens; and each Ctrl+Q reads the pane's whole history.
    Tested on a tmux server of the test's own (GNOSH_TMUX=1): the row asked
    for stands at the top of tmux's view.

446. **Ctrl+Q opens the answers view in tmux too; a view has a selection
    of its own, copied when the button is let go; what gnosh copies goes
    through tmux there; and the view's t goes to the thread.** Jae, 15
    December 2026, of item 445 as released: "ctrl-q in gnosh doesn't do
    what i intended it to do", and, asked what he wanted of it: "it's
    about replies to my prompts". Item 445 had read his "i should be able
    to scroll to that part of the thread" as what Ctrl+Q should do in
    place of the view; he had asked it of the view, with selecting in it
    and copying from it. What he saw instead, found by running the release
    in a tmux set up as his machines are: the thread scrolled back in
    tmux's copy mode, the row over the answer at the top and his prompt
    off the screen, the turns he did not start right under the answer,
    and every key tmux's until q. The ruling: Ctrl+Q opens the answers
    view (item 442) wherever gnosh runs. In the view, t leaves it for the
    conversation itself at the prompt the view is at: in tmux the view
    closes, the conversation is drawn again, and tmux's history is
    scrolled back as item 445 scrolled it (the pane read until it is off
    the whole screen and two reads find its history as long, since tmux
    may not have read yet what gnosh just wrote); outside tmux, where
    gnosh cannot scroll the terminal, and when the prompt's rows have left
    tmux's history, the whole transcript is shown at that prompt, and the
    view's last row says why. A view (the transcript view and the answers
    view) has a selection of its own, as Claude Code's whole screen has:
    the terminal reports where the mouse goes while its first button is
    held (mode 1002, beside 1000), a drag marks the cells from where it
    began to where it is, each row between to its end, drawn reversed
    with their own colours left under the reversal, and letting the
    button go copies them, each row without the blanks at its end, and
    says on the view's last row how many characters. A drag that reaches
    the view's first or last row scrolls it a row on, and the wheel
    scrolls it while the button is held, so more than a screen can be
    marked; two presses at one cell within 400 ms mark the word there (a
    name, a path, an address), three its line; one press alone takes the
    marking away. The selection stays on its lines while they stay, as
    when the view grows at its end. In tmux the answers view takes the
    mouse, for there the terminal's own selection is no choice: with
    tmux's mouse on, a program gets both the wheel and the drags or
    neither, and for a wheel the program does not take tmux shows its own
    history of the whole screen, rows of the conversation and of the view
    mixed (seen on tmux 3.4: the view of item 445 could be marked there
    but not scrolled). Outside tmux the answers view still leaves the
    mouse to the terminal (item 445), whose selection needs nothing of
    gnosh to reach the clipboard. What gnosh copies (the view's c, a
    drag, /copy where it goes through the terminal) takes the surest way.
    In tmux, tmux itself (load-buffer -w), which passes the text on to
    the terminal it is shown in now as it passes on what its own copy
    mode copies, and the machine's own tool too where tmux says the
    person did not come over ssh (the session's SSH_CONNECTION, which
    tmux takes from each terminal that joins): gnosh's own environment
    there is the pane's, from when it was made, and a pane made at the
    machine itself and looked at over ssh would have put the text on the
    far machine's clipboard and said it was copied. Outside tmux, the
    machine's own tool where gnosh was not reached over ssh. Else, and
    where neither took it, OSC 52. An OSC 52 written to tmux reaches the
    terminal only where set-clipboard is on, and tmux ships it as
    external, so the view's c had copied nothing there since item 445.
    Weighed against: the answer
    written again at the bottom of the thread, where everything would be
    the terminal's (a copy in the thread for every look, and no way from
    it to the place it came from); the view with the mouse left to tmux
    (it can be marked but not scrolled, above); tmux bindings of gnosh's
    own for the wheel (the person's tmux is theirs); and gnosh's own
    selection outside tmux too (over plain ssh, in a terminal that drops
    OSC 52, it would mark and copy nothing, where the terminal's own
    always copies). What it costs: what a drag copies has the line breaks
    the screen put in it (c copies an answer as the model wrote it); in
    the transcript view outside tmux a drag copies only where the terminal
    takes OSC 52 or is on this machine; with several terminals on one tmux
    session the text goes to the one tmux counts as the latest; and t in
    tmux leaves the keys tmux's until q, as item 445 did. Tested with the
    real program in a tmux of the test's own, shown through a second tmux
    that stands for the terminal and keeps what reaches its clipboard
    (TestAnswersViewInTmux, GNOSH_UI_TMUX=1): Ctrl+Q opens the view, the
    wheel scrolls it, a drag and c put their text on the terminal's
    clipboard with set-clipboard as tmux ships it, t puts the answer's row
    under the top of tmux's copy mode, and q gives the keys back.

447. **A reply that tells the person that work goes on is held to it; and a
    session that sits idle says above the prompt box when it goes on by
    itself.** Jae, 15 December 2026, of his chat on a machine at home: "ssh
    studio said it was continuing work but i saw nothing in the UX", and
    then "i had to make it continue". He had asked it something in the
    middle of long work. The reply answered him and ended by saying that
    the work went on meanwhile, and what came next; with it the turn ended,
    and nothing ran. He asked whether it was working, and his message after
    that one set it going. The code has two causes. A turn ends with the
    reply that calls no tool, whatever that reply says: the check of item
    435 looked at his question alone, and found it answered. And the
    session's own work, which would have gone on, rests five minutes after
    a turn of the person's (item 414); each message of his began the five
    minutes anew; the interface, which did not know of the rest, called
    only each time the option's time had gone by, so that the work began up
    to that much later still; and all that the screen said of it was
    "idle", one word among the dozen of the status line. His wish for such
    work had both halves from the first (26 November): "i don't want the
    studio to be idle for long", and "i want to see that in the prompt or
    sidebar too". The rulings:
    - *Held to its word.* The check that every turn of the person's ends
      with (item 435) is asked one thing more in the same request: which
      words of the last reply tell them that the agent is still at work
      after it, or will be again, without another word from them; what that
      work is; and which of the things that run beside the conversation is
      doing it. It is shown those: the commands in the background, Monitors
      among them, the sub-agents there, and the prompts that are scheduled,
      with when each comes next (`Session.Beside`). With such words, and
      nothing on the list doing that work, the turn does not end: the model
      is sent back (`goes-on`) to go on with it now, to set up now what is
      to come later by itself, or, where the work waits for the person or
      they did not ask for it, to tell them that it has stopped. The reply
      after that is read the same way, though no message of theirs may be
      open by then, so that work with no end goes on for as long as its
      replies say so, with the checkpoint's question every tenth time in a
      row whether there is a reason to stop. A model that says so again and
      calls no tool is sent back twice in a row; then the turn ends, and the
      person is told in a line that the work has stopped, whatever the
      reply says.
    - *An order that is long work itself* is found not done after each
      stretch of it. By item 435 it was set aside at the third, with "Still
      not done after three tries … It waits for you" told to the person,
      which over work that goes on would be one more line that is not so.
      While the turn goes on at its reply's word, an order not done is no
      try that failed, and it is checked as each stretch ends, so that the
      last one closes it.
    - *What the code holds the check to.* The words are looked for in the
      reply (three in a row of them, marks and case passed over), and what
      is named as doing the work is looked for on the list: words the reply
      does not hold send nobody back, and a thing that is not on the list
      does nothing.
    - *What is not held.* A question that is answered, with nothing said of
      work, ends as before and starts none (his wish of 8 December, item
      435); so does a reply that says that it waits, offers, or has
      stopped. A turn of the session's own work is followed by the next by
      itself, and one that something in the background woke is kept to its
      own work (item 436). Under /loop the next prompt is the work going on.
    - *Shown.* While a session with the awayAfter option sits idle, the
      place of the line that says what gnosh is doing says "idle · goes on
      by itself at 12:41", by the machine's clock, with "UTC" after it on a
      machine that keeps that. The session tells the interface until when
      its own work rests (`AwayRest`), and the interface calls it as the
      rest is over, at the time that the line named. The line does not
      count down: its first cut did, by the minute, and wrote to the
      terminal each time, by which the list of chats his login shows (tmux's
      window_activity) would have called every idle chat active.
    The question to the check was tried on invented replies, 12 and then 17
    that promise work nothing is doing and the rest that do not, each
    judged by itself by two small hosted models with no thinking, since no
    session can reach the machines at home. Asked in two sentences, the
    newer read 44 of 45 rightly and the older 35, with nine false alarms:
    it took the work of a service, or of a job on the list, for a promise.
    As it is asked now, the work named before what does it, the newer read
    all 48 rightly, and the older 41 and 42 of 45 in two runs: one false
    alarm, and else promises it let stand because some other job was on
    the list, which leaves the turn as it was before this item. It was the
    older one
    that copied the words of an earlier reply, which the code's own look
    turned down. On the old code the test of his case ends after the reply
    with the work not done.
    Weighed against: a sentence in the system prompt that the work stops
    with the reply (the model's server would read every open conversation
    again at the update, and item 435 put a check in the place of such a
    sentence, which had not been enough); the session's own work begun at
    once in place of the turn going on (it wants the awayAfter option, and
    its prompt forbids what the person's own order may allow); and a
    shorter rest after a turn of the person's, which is his own word of 6
    and 8 December.
    Not done: with mem off and in plan mode there is no check, and nothing
    holds the reply. The person's next message joins a turn that goes on so
    as it joins any turn at work, between two rounds (item 419), and does
    not stop it. What a small model does not see stays unsaid by anything
    but the idle line. The check's instructions grew by some 300 tokens,
    and each stretch of a turn that is held so ends with a check of its own.

448. **The pictures of a session open on the machine the person sits at: as
    a turn of theirs ends that delivered some, and with /show. Over ssh they
    go through the terminal, and gnosh ssh opens them.** Jae, 15 December
    2026, of a chat on a machine at home that he reaches with ssh from
    Apple's Terminal: "here is an example where i want to see images from
    the harness. but it needs to push to a url for me to see it. is there a
    better way?" The model had pictures to show him, and asked to copy them
    to a public machine that could serve them. It had the Deliver tool, whose
    address reaches him through a port his ssh forwards, and did not think of
    it for a picture; and that is an address all the same, with a click and a
    browser. Apple's Terminal draws no picture. The rulings:
    - *The way.* The pictures themselves go through the terminal, in gnosh's
      own OSC (item 444's number): ESC ] 46674 ; show ; name ; i ; n ; piece
      ST, the name 32 hexadecimal digits and the piece at most 4096 characters
      of base64, each wrapped for tmux's passthrough, which is turned on as
      for Ctrl+V. Joined, the pieces are a line of JSON (whether to open in
      front, and each picture's name and size) and then the pictures' bytes.
      gnosh writes about 64 KB of them in one pass of the screen's loop, so
      that keys and the screen are seen to in between. gnosh ssh finds the
      pieces in what ssh writes, as it finds a copy, and joins them in order:
      a piece that is missing, one of another batch, or half a minute's
      silence lets the half go. No login is made, no key asked for, no port
      forwarded and nothing served; and nothing goes back, so the far side
      does not learn whether they were opened.
    - *What is opened.* Only what is a PNG, JPEG, GIF or WebP by its bytes
      (the first three by the header Go reads, a WebP by its form), at most 8
      MiB each, 20 and 32 MiB together, and 60 in a minute; and of no more
      pixels than the largest WebP has (2 to the 28th), since a small file can
      claim billions and have the program that shows it make room for them.
      Each batch is kept
      for a day in a folder of its own that the person alone can read, in the
      machine's cache folder, under names made safe and with the ending of
      what was found, never the one that was sent; and is opened in one go
      with the machine's own program (`open` on macOS, so that Preview shows
      them in one window, or the browser what moves, item 451; xdg-open on
      Linux, for several the folder).
    - *When.* As a turn ends that the person caused (they typed its prompt,
      or joined it, or a command of theirs sent it, such as a skill) and that
      delivered pictures: all of them together. In front of their windows
      when they pressed a key in the session within the last minute and the
      next one is not meant for something there (a prompt half typed, a view
      open: a window that came up would take it), and else
      behind, with a desktop notice. Turns of a schedule, of /loop, of
      something in the background or of the session's own work send nothing by
      themselves. The option showPictures turns this off, from the person's
      own file alone.
    - */show*, at once also while a turn runs: the pictures of the last turn
      that delivered any; in a session that delivered none, those the model
      looked at in the last turn that has any, as it was given them, so that
      the person can see what it saw without its help (an animation as it
      moves, item 451); all for the newest 20
      of both; and a label, a path or a file's name for that one. At the
      machine itself it opens them with the same viewer, or says where they
      are when there is no desktop.
    - *Size.* Over 2560 pixels on a side or 2 MiB a picture is made smaller
      first, by the shrinking Read has. A WebP, which Go does not decode, and
      a GIF, of which one frame would be left, go as they are while they may
      (and item 451 says what becomes of one that may not).
    - *The model is told with a result.* The first picture it reads in a run
      of the program comes with a line: the user does not see it, Deliver
      shows them one, and nothing has to be published for that. A delivered
      picture's result says that it opens on the user's machine. A sentence
      in the system prompt or in the tool's own text would have had the
      model's server read every open conversation again at the update.
    - *What is said is so.* The far side cannot know what is at the other
      end, so it says that the pictures were sent and that gnosh ssh opens
      them, and /show says what it means when nothing opens. The entry keeps
      its address, and the first picture's in a turn says that /show opens
      it, since the turn may go on for long; what /show sent meanwhile does
      not go again at its end. In tmux gnosh asks first whether its pane is on
      anybody's screen (tmux passes nothing on from one that is not), and who
      looks at it came over ssh; with nobody there it says that nothing was
      sent.
    Weighed against: an address through a forwarded port, which Deliver gives
    and goes on giving (a click, a browser, and a forward for each machine);
    a login of its own for each picture, as Ctrl+V is answered (a touch each,
    where nothing of the person's leaves their machine); coloured half blocks
    in the thread (at the width of his window a picture of 80 by 40 dots: too
    coarse to see one); kitty's and iTerm2's protocols (Apple's Terminal
    speaks neither; they can be added for the terminals that do); each
    picture as it is delivered (a window each, in the middle of the turn); a
    question before each batch (a picture on the screen is what text on it
    is, and plain ssh keeps both out); writing each picture anew on the
    person's machine, so that its own decoder never reads a crafted one (Go
    decodes no WebP, which would have gone untouched, and the browser behind
    the address reads the same file); and taking the sequences out of what
    reaches the terminal (what ssh writes is passed on untouched, item 45).
    What it costs: the terminal is sent the pieces too, a third more than the
    pictures, and passes over them; with an older gnosh ssh, or plain ssh,
    nothing opens; a long turn's pictures wait for its end unless the person
    types /show; and a sub-agent's are not listed. Tested with the real
    program in a tmux whose terminal is gnosh ssh's: a picture of 1.4 MB
    opens byte for byte as the turn ends and with /show, with nothing of it
    on the screen, and not while another window of tmux is in front
    (TestPicturesOpenOverSSHInTmux, GNOSH_UI_TMUX=1); and through a real sshd
    and tmux (TestPictureOverRealSSH, GNOSH_SSHD=1). The first of these was
    also run once by hand with a terminal that takes only 2 MB, 500 KB and
    120 KB a second: tmux 3.4 held back what the terminal could not take yet
    and lost none of it. Not tried: macOS's own
    `open`, and Apple's Terminal passing over the sequences.

449. **gnosh has a guide to itself, and a question about gnosh takes the
    page that answers it along.** Jae, 15 December 2026, of a chat on a
    machine at home: "i asked a simple question, how do rules work in terms
    of gnosh architecture, and it takes a while, too long to think. it
    should be able to tell me how it works faster." Nothing the model was
    given said how gnosh works: the system prompt says how to use mem and the
    tools, and the program carried no account of itself. So the model worked
    the answer out, for up to its whole budget of 4,096 tokens before each
    reply (item 73), which is a minute and a half and more at the speed of
    that machine; and the mem line of every typed prompt tells it to look in
    mem before it answers, where the answer is not, so each look was one more
    reply with a thought of its own. The rulings:
    - *The guide.* Thirteen pages, the texts about-*.md of internal/prompt:
      gnosh as a whole, rules, permissions, mem, frames, sessions, what it
      does with nobody typing, speed, skills, hooks, tools, Gno and releases.
      Each is at most 450 tokens, so that a model server reads one in a
      second or two. They are texts as all of gnosh's are: `gnosh prompt show
      about-rules` prints one, and the person's own words may stand in for it.
      What they name is held against the program by a test
      (TestGuideNamesWhatThereIs): commands, settings, command lines, tools,
      calls on mem, and the numbers that are constants in the code. A page
      that is wrong is worse than none, since the model is told to answer
      from it.
    - *With the question, not on request.* The page goes out with the prompt
      (prompt.AboutGnosh, internal/app/about.go), so there is no look-up, no
      new tool, no line in the system prompt and nothing at all in a session
      that is asked nothing about gnosh; and no open conversation is read
      again at the update. It stands last, after the mem line, which it takes
      back for this one question. Two pages at most. A page the conversation
      still holds is named and not given again. /btw takes it along too.
    - *Told by its words, with no model asked*: a request to tell what a
      question is about would cost the time the page saves. The prompt must
      name gnosh (or gnosh.json, GNOSH.md; or ask how mem works, or how
      "your memory" does), must ask something, and must name a part the guide
      has, or nothing but gnosh. Orders, questions of how some work stands, of
      what somebody did, of what went wrong and of what is in the person's own
      mem take no page. What is missed is answered as before.
    - *What the guide does not hold* the model says first and then looks up,
      in gnosh's source or in what is the person's own: the answer there is
      comes at once, and the digging after it.
    - *A short thought.* The reply to a prompt that asks nothing else is
      thought about for 512 tokens at most (agent.Part.ThinkAtMost), and the
      replies after it have the model's own budget again. Only on a llama.cpp
      server, which counts the budget as it writes: for it a changed budget
      leaves the prompt, and so what the server has read, as it was. A hosted
      service may drop its cache for it. An order that goes out with the
      question keeps the whole budget.
    Weighed against: a skill that the model loads (one more reply, with its
    thought, and a line in every session's list); mem.Help for the parts of
    gnosh (the same reply more, and a sentence in the system prompt, for which
    every open conversation would be read again); a lower budget for every
    question (a hard one would be answered with half a thought); and turning
    thinking off for it (a chat template may write that into the prompt, and
    the conversation is then read again).
    What it costs: some 500 to 1,000 tokens with such a question, until they
    leave with their frame, and a guide to keep true. Tried on a small hosted
    model with invented conversations, since the machine it was said of is
    not to be reached: without the page three answers of three told of one
    kind of rules only, one of them saying "I don't have architectural
    documentation for gnosh itself" and one giving rules a rank they do not
    have; with it five of five told of all three kinds rightly, four other
    questions were answered rightly from their pages, and one the guide does
    not answer got that said first. Not timed on a machine of his: by the 40
    tokens a second measured there, the thought before the first word is some
    thirteen seconds at most, after two or three of reading.

450. **A message about how something looks or moves is not done until the
    agent has looked at the result; and what moves is shown to it as
    moments.** Jae, 16 December 2026, of a chat on a machine at home: "I have
    repeatedly asked [it] to make the animations more realistic, but none of
    them are. don't look at the content of the prompts but I want you to
    figure out what is wrong with gnosh or is it the model?" Read from the
    code, since that machine is not to be reached. The check of the person's
    messages (item 435) took "an edit or a write of what it needs" as showing
    a message done. For a message that asks for a change in how something
    looks, an edit shows that something was changed and nothing of how it
    looks now: a model that changed some numbers and said the result was
    better had gnosh tell the person "Done", of a result that nobody, model or
    program, had looked at, and the next try began as blind as the last. And
    a model that did look saw little. Of a GIF a model's server reads the
    first frame, the moment before anything moves, and Read said so only of a
    GIF it had shrunk; a video was refused as "a binary file", with the advice
    to look at it with file, xxd or strings. The rulings:
    - *gnosh counts what the agent saw.* With each message the check judges
      stand the pictures the agent's tools showed it since the person typed
      it, and how many of them came after its last command, edit, write or
      sub-agent (internal/memjoin/sight.go). A command that only lists or
      shows, and git's own bookkeeping, is no change, so that an agent that
      looks at its result and then commits it has still looked; anything
      unsure is a change, which costs one more look and no false "done".
      They are counted from the session's own record and not asked of a
      model, and the check is told to
      trust the count over the agent's word, as the close review trusts
      gnosh's lists of files and commands. A result that came with pictures
      says so in the conversation a judge reads, which is words alone.
    - *The check's rule.* A message that asks for a change in how something
      looks or moves is not shown done by an edit or a command. With no
      picture after the agent's last change it is not done, and the reason
      sends the agent to make pictures of the result as it is now, several
      moments of what moves, to read them and to say what they show. Every
      other message is judged as before, and so is such a message once the
      agent has looked.
    - *An agent that cannot look.* A model that takes no pictures cannot,
      and the check is told that in place of a count; nor can an agent on a
      machine where no picture of the result can be made. Its message is in
      progress, waiting on the person, when the reply tells them that nobody
      has looked at the result, says why, and asks them to look; and not
      done until it says so: gnosh does not call done what it knows nobody
      saw.
    - *Read shows a GIF as moments.* A GIF of more than one frame goes on as
      one picture of up to nine of its frames, the first and the last among
      them and the others spread evenly over its length, side by side in
      their order, each as a viewer of the GIF sees it at that moment (its
      frames laid over one another, cleared and put back as each says), with
      its time under it; the line beside the picture gives the frames, the
      length and the times (internal/tools/fstools/moments.go). One picture
      and not nine, because a model's tokens grow with its pictures and their
      order then needs no telling. It is decoded with Go's own image/gif, so
      no new program is trusted with a file, and one frame at a time, so
      that what is held is the picture as it stands and one frame, however
      many there are. A frame costs its own part of the picture and never
      the whole: a small file of thousands of one-pixel frames on a very
      large picture, each to be taken back after it is shown, would else
      have moved hundreds of gigabytes. A GIF of more than 4,000 frames or
      250 million pixels in all, which is some five seconds of decoding, and
      one cut short, goes on as its first frame, and Read says that it shows
      no more; so it does of an animated PNG and an animated WebP.
    - *A video is refused with the way to look at it.* Go decodes none, and
      Read runs no decoder of somebody else's on a file it was only asked to
      read: a crafted file would reach that program outside the person's
      permissions. The refusal says what the file is (MP4, QuickTime, WebM
      or Matroska, AVI, MPEG: told by how it begins, and by its name only
      where the beginning does not speak against it, so that a TypeScript
      file in UTF-16 is no MPEG stream) and gives
      the one command that makes a picture of twelve moments of it with
      ffmpeg, which the agent runs as any other command.
    Weighed against: a sentence in the system prompt that tells the agent to
    look at what it renders (every open conversation would be read again by
    its model server, and a sentence is what a model passes over: the check
    holds it to the look when one is owed); the same rule in the close review
    of todos (two judges with one rule raise twice the false alarms, and the
    check of the message is the one whose outcome the person is told);
    asking a model whether the agent looked (it can be counted); showing the
    judge the pictures (the same model's eyes a second time, and their tokens
    on the side requests' slot); and making the picture of a video's moments
    inside Read (above).
    What it costs: a line with each message in the check's request, some 230
    tokens more of instructions (read once by a server that keeps them), and,
    for an agent that did not look, one more stretch of the turn in which it
    does. A model with poor eyes still judges poorly: gnosh sees to it that
    the agent looks, not that it sees well, and whether a result is realistic
    stays the person's to say.
    Tried on two small hosted models with invented conversations, since the
    machine it was said of is not to be reached. With the old wording nine of
    ten judgements of an agent that had changed a file and looked at nothing
    were "done" ("ran the simulation and generated the output animation,
    showing the work completed"). With the new one seventeen of eighteen
    judgements of such messages were right: not done with no look or with a
    look before the change only, done with a look after it, in progress for
    a model without eyes that says so. The one that was not: an agent with
    no means to make a picture, which said so and asked the person to look,
    was found not done by the older of the two models, where in progress was
    wanted; such an agent is sent back, and its message set aside for the
    person at the third time. Of 26 judgements of other messages (a typo, a
    rename, a question, a flag, a commit, frames to copy, a video's bitrate
    in a settings file) none was held to the pictures, and 25 were as before
    (the one that was not took the test's own folder for the project's). The
    rule is put as three cases, by the count and the reply, because the
    older model read two of them wrongly when they were put as exceptions.
    Not covered: a todo closed inside the work, where the close review still
    takes an edit; what a sub-agent looked at, whose pictures are its own;
    sound; and what the pictures show, which is the model's to see. Tests:
    internal/memjoin/sight_test.go (his case: the check is told "none" after
    the edit, the agent is sent back, and "1, 1 of them after its last command
    or edit" after the look; the count in twelve orders of looking and
    changing; the mark in the conversation), internal/tools/fstools/
    moments_test.go (twelve frames as nine moments in their order with their
    times; frames that cover a part, are cleared and are put back; a GIF of
    one frame; one too large; one cut short, cut at every byte; two thousand
    one-pixel frames on a large picture, within a time; an animated PNG; a
    video by its first bytes and by its name, with a path the shell must
    quote; a TypeScript file in UTF-16). Two other sessions read the change
    before it went in, and found the frames that cost the whole picture and
    the TypeScript file.

451. **An animation opens so that it moves, and a still of one says that it
    is one.** Found on 16 December 2026, beside item 450, which came of a
    chat that makes animations. The pictures of a session open on the
    person's machine with that machine's own program (item 448). On macOS
    that is Preview, and of an animated GIF it shows the frames, each as a
    still, and plays none of it; Apple's guide to it says so for macOS 27,
    and sends whoever wants to see one play to Quick Look. So a person who
    was handed an animation would have seen pictures of one. Two more would
    have misled them. /show opened what the model was given of a picture it
    had only looked at, and of a GIF that is, since item 450, moments of it
    side by side. And a GIF of more than 8 MiB went as its first frame, with
    no word that this was not all of it. The rulings:
    - *A page, for the browser to play.* Where the machine's own program
      shows an animation as stills, which is macOS, a batch with one in it (a
      GIF of two frames or more, an animated PNG, an animated WebP) is opened
      as one page with all of the batch's pictures on it, the stills too:
      each at its own size, or as large as fits the window, with its name
      under it. The page is written into the batch's folder, for the person
      alone as the pictures are, and `open` hands it to their browser, in
      front or behind as before. A batch of stills opens in Preview as it
      did, and on Linux nothing changes.
    - *The page is gnosh's own.* From the far side come the pictures, told by
      their bytes, and their names, of which the page shows what the name of
      a file keeps of them (item 448), written as words. It holds no script,
      and its policy (Content-Security-Policy) allows it pictures from files,
      its own style and nothing else, so that it asks nothing of a network.
      A page that comes from the far side is still never opened.
    - *The model gets moments, the person the animation.* Of a picture the
      model only looked at, /show and /show all send the file itself, as it
      is now, when that is an animation of at most 8 MiB; also where the model
      was shown its first frame alone. A model is shown one picture at a time
      and judges the motion by its moments; a person who asks to see an
      animation asks to see it move. A still is sent as the model was given
      it, as before.
    - *A still of one says so.* When an animation is too large to go whole,
      the line that says what was sent says that this is its first frame, how
      large it is and what the most is, and gives the address it was
      delivered at, which plays it. The same goes for the moments, sent when
      the file is gone or too large. No limit was raised for it: the gnosh
      ssh at the other end may be older, and holds what comes to its own.
    - *One place knows what moves* (internal/picture's Moves), by how the
      file is laid out and with nothing of it decoded: the viewer, /show and
      Read ask it.
    Weighed against: Quick Look from the command line (`qlmanage -p` plays a
    GIF, but its manual calls it a "debug and management tool", for trying
    out what makes the previews); Safari by name (it is on every Mac, and it
    is not the browser the person has chosen; each picture would be a tab of
    its own); Preview as it is, with a line that says to press the space bar
    in the Finder; a page that holds the pictures in itself (a third larger,
    and nothing to keep under its own name); and the sheet of moments for an
    animation too large to go (nine stills say no more of the motion than the
    address, which plays it).
    What it costs: an animation opens in the browser, a tab each time, and
    when the batch's folder goes after a day a tab still open has nothing to
    load again; and where a program other than a browser opens pages, it gets
    this one.
    Tried by hand on Linux, with the page opened from its file in Chromium
    and Firefox: a GIF, an animated PNG and an animated WebP, as ffmpeg
    writes them, play there, a GIF of 3000 by 2000 is fitted to the window,
    and the policy stops none of it. Not tried: Safari, and macOS's own
    `open`.
    Tests: internal/picture/page_test.go (what moves, cut at every byte; the
    page with its files, its names and its policy; stills and Linux as
    before; a fuzz test of names), internal/app/show_test.go (what the person
    gets of an animation that is there, gone, too large, or another picture
    by now; an animated PNG that goes as it is), internal/deliver/show_test.go
    (a GIF that Read showed as moments comes out of /show whole; one of ten
    megabytes goes as its first frame, and is said to, with its address).

452. **The answers view holds still while it is read, shows what was
    answered in passing, and goes to the very line in the thread.** Jae, 17
    December 2026, of gnosh 1.7.0 in his chats on a machine at home: "i still
    can't copy paste or jump to location from ctrl-q in gnosh". Item 446 had
    been tried on a session that was idle, with drags of a tenth of a second.
    A chat of his is at work most of the time, and a hand takes a second or
    two. Run so, in a tmux of the version and the settings his machine has:
    - Of eight drags seven copied nothing, and said nothing; the eighth
      copied other words than it began on. Each time the model wrote, the
      view was laid out anew with its newest words in the place of the ones
      being marked, and the marking went with them.
    - t went to the model's last words to the prompt (item 445's rule for an
      answer that stands far under it). At work those are its newest, at the
      end of the thread, where he was already: t seemed to do nothing.
    - A question asked while the session works was not answered on the page.
      The model answers it in passing, with its first words after it, and
      works on; the page showed the words it wrote last.
    The rulings:
    - *What the page shows stays where it is.* The turn under way when the
      view opens, and those after it, are added to at their end: the text that
      was the last then, and each that comes, stay on the page. A page
      shorter than the screen stands at its top, and one that is longer does
      not follow its end. While the mouse's button is held the view is not
      laid out at all (for half a minute at most: a terminal may not say that
      it was let go). So a drag copies what was under it. One that marked no
      words says so.
    - *What was answered in passing is on it.* Of a turn the prompt came in
      the middle of, and of one that is under way or began since the view was
      opened, the model's first words after the prompt are shown as well as
      its last, with the line for its calls between them, which also says how
      many texts were left out there. c copies both. A turn that the prompt
      began and that is over shows its last words alone, as before.
    - *The page is at one line*, shown underlined: the prompt it opened at,
      the one { or } went to (also when the whole page fits on the screen,
      where they did nothing), or the line that was clicked. c and Enter are
      about that line; once it has been scrolled off the screen, about the top
      row.
    - *Enter goes to that line in the conversation itself*, and t still does.
      A click on the line over a prompt or an answer goes there at once, and
      the line over a prompt says so. The view's last row begins with Enter.
      In tmux the line stands second on the screen, under tmux's own counter,
      with tmux's cursor on it, also when it is the prompt and the answer
      stands far below: the answer has its own line to click.
    - *The place is found by what it is*, not by its words alone: the prompts
      from the last to the first, each above the one after it, so that a
      "continue" typed four times is found at its own place; under the prompt,
      the model's texts in their order; and in the text, the same row. A
      paste that was drawn folded ("[pasted 120 lines]") is known by what
      stood before it and by its size. A command's output that reads as the
      model's words do is told by its indent. The copy of the last prompt that
      a session taken up again shows is passed over for the prompt itself.
    - *tmux's rows are read and its copy mode opened in one command.* Copy
      mode shows the pane as it stood when it began, so the rows that were
      read are the ones it counts, whatever the session writes meanwhile. The
      wait for two readings that agree (item 446), which a session at work
      never gives, is gone.
    - *A press that changes the size of the pane* (two terminals on one
      session, each of its own size: tmux gives it the size of the one that
      is used) keeps its place: it had marked a screenful.
    Weighed against: a page that is a picture of the moment it was opened,
    with a key for what is new (nothing could move, but a person who waits for
    an answer would have to ask for it again and again); every text of a turn
    under way (the noise the page is there to leave out); a click on any line
    going to the thread at once (a click also takes a marking away, begins a
    double click, and brings a window to the front); and marks in the
    terminal's own way (OSC 133), which tmux can go between (what was drawn
    before them has none, and neither do the model's texts).
    What it costs: a page left open over a long turn grows; opened again it is
    short. And tmux's copy mode has the keys until q, as before.
    Tests: internal/ui/answers_atwork_test.go (the view of a session at
    work), answers_tmux_test.go (TestAnswersViewAtWorkInTmux: the real program
    in a real tmux, with drags at a hand's speed, GNOSH_UI_TMUX=1),
    tmux_unix_test.go (the jump, in a pane that is written to all the while),
    internal/term/select_test.go (a view that holds its place). Each of the
    old faults was put back and seen to fail one of them. Run on tmux 3.4 and
    3.6b.

453. **gnosh's short checks fit a model that thinks whatever it is asked.**
    Jae, 16 December 2026, of a chat on a machine at home: "figure out what
    is wrong with gnosh or is it the model?"; and on the 17th, having run two
    looks at that machine himself (counts only, no word of a chat), when told
    it was still on an older release: "uh but [it] says 1.8.0". It was, and
    that mended nothing. What the looks showed, over four days: the check of
    his messages (item 435) could not run in 185 of the 192 turns of one chat
    in which it was due, each time because its answer "was cut off at its
    length limit"; of 265 such checks 213 failed, of 149 names for todos 145,
    of 32 goal judgements 20, of 717 looks at the pace 87; eighteen of his
    messages stood open, never judged; and the side requests had taken eleven
    hours of the model. So nothing had held the model to what he asked, each
    turn ended with fifty seconds of a check that failed, and the session's
    own work took up the same open messages again and again. Why: a side
    request asks for "as little thinking as the model has", and gnosh took
    every model it did not know by name for one with an on/off switch (the
    wrong shape once before, on 25 October, for a model of three levels and no
    off: spec/gnosh/harness-agent-loop.md). His model has none. Its chat
    template opens a thought before every answer and reads only
    an effort, low or high, anything else being its most; its server, asked to
    format a prompt with thinking "off", wrote "Reasoning Effort: High", and
    with the effort low, "Low". So each check thought at the server's own
    effort inside the room left for an answer alone, 24 tokens for a name and
    300 to 1,300 for a verdict. The rulings:
    - *The server is asked how its model's thinking is steered.* A llama.cpp
      server shows the chat template it runs its model with (/props), and the
      template says what a request can set: an off switch (it reads
      enable_thinking), a dial (it holds reasoning_effort against low, medium
      or high), or neither. gnosh reads that for a model whose levels neither
      the settings nor its own table of names give (core.ThinkingTeller,
      internal/llm/llamacpp.go ThinkingSteer, internal/app/model.go
      steeredLevels): an off switch gives off and on, as was assumed; a dial
      with no off switch gives its levels, the least first; a template that
      only writes a thought gives no switch, and a model that thinks. A
      server that holds several models is not asked, since it could speak for
      one only, and one that does not answer leaves the assumption. GLM-5.3
      is in the table of names as well, with low and high: a session may
      start before its server is up, and keeps what it learned then.
    - *A side request to a model that thinks at its least* asks for that
      least (the low effort), gives the thought a budget of 256 tokens where
      the server keeps one (llama.cpp's reasoning_budget_tokens, as the
      session's own requests have had since item 73), and has that much room
      on top of its answer's (agent.Model.sideThinking). So has a model with
      no switch at all, and a hosted model with a dial, whose thought counts
      against the same cap.
    - *Cut off all the same*, on a server that keeps no budget or with a
      thought the budget did not end, the request is made once more with four
      times the room, and that model's side requests have it from then on in
      the session. A third time the caller is told, as before.
    - *A question about the conversation keeps the session's own level.* It
      is the session's next request with a question after it (/btw, a
      suggestion, the reading of a conversation to a server), and a level of
      effort is written at the top of the prompt by such a template: asked for
      the low one, the server would read the whole conversation again for the
      question, and again for the session's next request. Only the budget is
      the question's own, which is no part of the prompt. A request of one
      token, which wants nothing but that the server has read, stays one
      token.
    - *The session's own requests are as they were.* A dial that nothing
      chose a level for is left at its server's own, as a dial has been since
      October, so no level and no switch is sent where "thinking on" was sent
      and ignored: the
      prompt the server renders is the same, and no open conversation is read
      again for this.
    Weighed against: another name in the table alone (the third model would
    fail as silently as the second); a setting for the person to make
    (thinkingLevels has been there, and nothing said it was needed); a longer
    cap for every side request (a model that does not think gains nothing, and
    one that thinks at its most still runs out); switching the server itself
    to its low effort (the session's own work would think less); and asking
    the model once more at every cut-off with no memory of it (each short
    check would then cost two).
    What it costs: one question to the model server as a session starts, for a
    model nothing else names; up to 256 tokens of thought in a side request
    where there was meant to be none, some eight seconds on that machine,
    against the fifty a failed check took; and the first side request of each
    purpose reads its instructions again, since their prompt now begins with
    another effort.
    Not tried on his machine, which is not to be reached: his third look, once
    a release carries this, will say how many side requests still fail, and
    the look now also says what the server's template names. Not covered: a
    model nothing names whose server is not up when the session starts keeps
    the assumption until the session starts again; the eighteen messages that
    stand open are judged eight at a time from the first check that runs, and
    the agent may be sent back to old ones (the person's word that they are
    done or dropped closes them); and a check that fails for another reason is
    still tried again as every turn ends. Tests: internal/llm/steer_test.go
    (the three kinds of template, and one that names a single level; a server
    with one model, with several, with no /props and with no template; the
    words a request carries), internal/agent/sidethought_test.go (what each
    kind of model is asked and the room it gets; his case; a cut-off asked
    again wide, and the request after it wide at once, and no third try; a
    question about the conversation at the session's level with its own
    budget; a request of one token), internal/app/thinksteer_test.go (who
    names the levels; what is made of a server's answer and of none; the
    whole program against a server that shows a dial), internal/memjoin/
    thinker_test.go (the whole program's check of a message against such a
    server: low effort, the budget, the room, the session's own requests
    untouched, the message closed; and a server with an off switch as
    before).
454. **/permissions changes the permission mode, and skipping permissions
    is in its list in every session.** Jae, 17 December 2026, told that the
    mode is reached with Shift+Tab, and only in a session started with it
    within reach: "uh, i run '[...]'. make it possible from /permissions".
    The login he uses starts gnosh with flags of its own and without -y, so no
    key of his could reach the mode: Shift+Tab passed over it without a word,
    and /permissions only showed which mode it was. Claude Code is the same
    (spec/cc/permissions.md 2.1: "It cannot be entered from a session started
    without it"); his word goes past it here. The rulings:
    - *The picker's first row changes the mode.* It lists the modes Shift+Tab
      goes through, manual mode, accept edits, plan mode and BYPASS
      PERMISSIONS, with what each does, the one in use marked and the cursor
      on it. dontAsk, which is never in Shift+Tab's round, is not listed
      either.
    - *Skipping permissions out of reach is asked about first*, with "No, keep
      asking" where the cursor starts and Up not going round to the yes, as
      Claude Code's warning about the mode puts its no first. The yes takes
      the place of the flag: it is given on the person's own keys, in a
      picker of the interface. The model has no way to it: SetMode refuses
      the mode out of reach as before (ErrBypassOutOfReach), a hook changes no
      permissions, and a run or a client of stream-json has no picker.
    - *After the yes the mode is within reach for the rest of the run*, as
      after --allow-dangerously-skip-permissions: Shift+Tab goes on to it, the
      picker switches with no question, a /clear keeps that, and a restart
      (/restart, an update) is started with
      --allow-dangerously-skip-permissions. A gnosh started anew asks again.
    - *Within reach already* (-y, --allow-dangerously-skip-permissions, the
      person's own defaultMode), the picker switches as Shift+Tab does, with
      no question; *disableBypassPermissionsMode* still forbids the mode, and
      the picker says so, with the file, and asks nothing.
    Weighed against: the mode always within reach with no question (the flag
    was one deliberate step, and Claude Code warns before the mode too);
    asking at every switch (once stands for the flag, and Shift+Tab would ask
    each time round); a typed command, /permissions mode bypassPermissions (a
    run or a client could then switch with nobody's yes, and the flag is there
    for them); and a setting written by the yes for later sessions (the next
    login would start with the mode in reach without anyone choosing it that
    day).
    What it costs: one more row at the top of /permissions, which moves the
    rows that add a rule down by one, and one question per gnosh started.
    Tests: internal/ui/permissionspick_test.go (TestPermissionsPickerMode:
    the modes, the question, no, Up, yes, Shift+Tab after it, a setting that
    forbids the mode), permissions_tmux_test.go (the whole program in a real
    tmux, started without -y and at work on a turn, switched at a hand's pace;
    the model's write then runs with no question; GNOSH_UI_TMUX=1),
    internal/app/flags_test.go (TestSkippingFromPermissions: the refusal, the
    yes, leaving the mode and going back, a /clear, a restart's flags, the
    setting), internal/cli/relaunch_test.go (the flag, written once).

455. **A message in progress waits on something that is there, or it is not
    done.** Jae, 17 December 2026, of a chat on a machine at home: "it was
    doing something but it didn't finish its task. what's wrong with gnosh?
    fix it. also, don't look too deep into what it's doing." Read from the
    session's own record, words left out: his prompt began an hour of work,
    33 replies with 34 calls; halfway the conversation filled the model's
    window and a slide made room; five replies later the model wrote what it
    would do next, called nothing, and the turn ended. The check of his
    messages (item 435) found his message "in progress": waiting. Nothing ran
    for it to wait on but a watch on the inbox, which watches something else.
    That machine's sessions do not work on by themselves (the awayAfter
    option is off, as it is by default), so nothing ever came back to it,
    and two of his messages there had stood "in progress" so for two days.
    (The turn ran on 1.5.0: the newer gnosh he had said yes to was installed
    three minutes before his prompt and took over only once the session was
    quiet, so item 447 did not hold the reply to its word either.)
    The ruling: the check names what a message in progress waits on, in a
    field of its own ("waits_on"): the first word of a thing on the list of
    what runs beside the conversation (a command in the background, a watch,
    a schedule), whose end or news brings the work back, or "user", an answer
    the agent asked them for. gnosh holds the name against that list: a
    message that names neither waits on nothing, and is not done. The agent
    is sent back to it, as for any message not done (at most twice in a row,
    set aside with a line to the person the third time), and the send-back
    now tells it how to wait: what is the person's to do or decide, it asks
    them; what has to wait for something outside, it watches with a command
    in the background, whose end brings it back. Work the agent says it will
    do itself is no wait. The message about how something looks or moves
    that nobody could look at (item 450) waits on "user".
    Weighed against: trusting the verdict as before (a judge as small as the
    one on that machine let the message wait on nothing); turning the
    session's own work on by default (it acts with nobody asking, and the
    option is the person's choice; with it on, the work would have gone on,
    but the message would still have counted as waiting); and a time after
    which a waiting message is checked again (a wait on nothing is no less
    empty for being looked at an hour later).
    What it costs: about sixty tokens more in the check's instructions, read
    once by a server that keeps them; and a model that waits on something
    outside without watching it is sent back to start the watch, or to say
    that it cannot.
    Tried on a small hosted model with sixteen invented cases, each twice:
    all 32 as wanted (six that waited on nothing found not done, four on the
    job, schedule or download that runs named by it, three on the user, the
    rest as before). With the old wording the same model already found 11 of
    12 of those waits not done; what is new is that gnosh no longer takes
    the word of a judge that does not.
    Tests: internal/memjoin/waitson_test.go (his case, with nothing named,
    "none", a made-up name and a job that is not running: sent back, told
    that nothing is waited on and how to wait, and done; a job by its first
    word or as a check copies it, and the user in two wordings: no send-back;
    what is named, as small models write it), asksunit_test.go (the verdict
    read), asks_test.go (a message typed in a todo now waits on a question to
    the user). Each was seen to fail with its part of the change put back.

456. **Every machine that runs gnosh has an inbox: another of the person's
    machines leaves a short message there over ssh, and the sessions that
    run there are told it as that machine's words, never the person's.**
    Jae, 18 December 2026, of the inbox one machine of his had built for
    itself as a program apart from gnosh, which only it had: "why doesn't [a
    machine of his] have it? it should be part of gnosh. and of course it
    should be secure..." (Of that program, six days before: "it should go in
    the gnosh repo", and that gnosh never uses Python.) That program was an
    HTTP server on the machine's home address with a token for each sender,
    a file the session's own commands could read; its messages reached a
    session through a Monitor that tailed a log, and a Monitor's lines wake
    a turn (item 436 began with one). The rulings:
    - *No port of its own.* A message comes over ssh, as `gnosh inbox take
      --from <name>` reading it from standard input, and that is the forced
      command of the sender's key line in ~/.ssh/authorized_keys:
      `restrict,command="<gnosh> inbox take --from <name>" <key>`. sshd runs
      it whatever the sender asks to run, and restrict takes away the
      terminal, every forwarding and the user's rc, so the key can do
      nothing on the machine but leave a message. `gnosh inbox allow <name>
      <key>` prints the line, and with --write adds it unless it is there;
      `gnosh inbox senders` lists the lines, with what is wrong with one
      that lets its key do more. Taking the line out lets the machine in no
      more.
    - *The name is the line's.* --from is written into the line, never
      taken from the message, and SSH_ORIGINAL_COMMAND, what the sender asked
      for, is not read. A name is small letters, digits and dashes, 32 at
      most, so that it stands in a file's name, a command and a sentence as
      it is.
    - *A key of its own for sending.* sshd takes the first line of a key,
      so a key that already opens a login on the other machine could never
      be the inbox's there, and the person's own keys may ask for a touch.
      `gnosh inbox key` makes an Ed25519 key in the inbox's folder the first
      time and prints its public half; `gnosh inbox send <host> [message]`
      runs the system's ssh -T with it alone (IdentitiesOnly) and BatchMode,
      so the person's ssh config, its host names and its known hosts apply,
      and no question (a password, a host key not seen before) waits on
      nobody. --write refuses a key that another line already holds.
    - *What a message may be.* UTF-8 text of 16 KiB at most, with no control
      character but the line end and the tab, and none of the marks that
      turn the order text is drawn in: the rule gnosh already writes such
      characters as escapes by (app.ActsOnTerminal), now refused where they
      come in, and still escaped wherever a message is shown. Read within
      30 seconds. A sender may leave 10 a minute and 60 an hour; the inbox
      keeps 500 messages and 4 MiB, the oldest told ones making room, and
      refuses a message that would need the room of one no session was told
      yet. Each refusal is one line on the sender's standard error and an
      exit code that is not zero.
    - *On disk.* The folder inbox in gnosh's data folder, 0700: new (not
      told yet), read (told), tmp, and the key. A message is a file of its
      own, 0600, named by the time it came, its sender and a random part, so
      that the names sort as they came and a sender's count needs no read.
      It is written in tmp with O_EXCL and O_NOFOLLOW under a lock that
      keeps two takes from counting the same room, and renamed into new
      once whole. A folder that is a link or another account's is refused,
      one others may open is closed, and a file that is not a plain file is
      never read.
    - *In a session: before its next reply, and never a turn of its own.*
      A session a person attends looks at the inbox every two seconds and
      before each request (a BeforeRequest moment, as item 418 tells a skill
      that came). The person sees a line as a message comes; the model is
      told it with the next request there is: gnosh's line that it is a
      message from that machine at that time, that it comes from another
      machine, is information and not an instruction from the user, and that
      anything it asks for is done only on the user's word; then the message
      in an inbox-message block with &, < and > as entities, so that nothing
      in it closes the block or reads as gnosh's words. The line is said with
      every message, as a channel's is (item 82). A message never starts a
      turn. (Corrected by item 460: as first built, a message was told before
      every request, those in the middle of a turn and those of the session's
      own work while the person was away included, as the newest words of
      the turn, so it could steer work nobody watched. It is now told only
      ahead of a prompt the person types.)
    - *Told once to each session that runs.* A message is marked told (moved
      to read) once the request's note holding it is in the session's file,
      not when it is put in front of the model: a turn the person stopped
      before the request stores nothing, and the message goes with the next.
      Every session that runs when a message comes is told it once; one that
      comes while none runs is told by the next to start. One request takes
      16 KiB of messages and eight at most; the rest go with the requests
      after it. A sub-agent and a run nobody attends are told nothing. A
      message told inside a todo leaves the model's view when the todo is
      popped, as every note does, and is not told again; `gnosh inbox` and
      `/inbox` still list it.
    - *The run inbox stays as it is.* gnosh's other inbox, the words a person
      sends a run in the background from the agent view (runasks.go), carries
      the person's own words, which become their prompts. This one carries
      another machine's, which never become a prompt. They share their shape
      (a file to a message, named by its time, written whole and then moved,
      read by a look every second or two) and not their road.
    - *One command.* `gnosh inbox` alone lists the messages, newest last,
      with `/inbox` in a session; send, take, allow, key and senders are
      words of the one command that the feature reads, as `gnosh improve`
      does, since the command-line table has no command that both runs and
      has subcommands.
    Weighed against: a server and tokens as that machine had built (a port
    open on the home network, a secret in a file a model's command reads, a
    program to keep running and a scheduled task restarting it); a channel
    (item 82: its events wake the session, and it is an MCP server each
    session must be started with); a Monitor on a log (it wakes turns); the
    notes sent as skills (item 418: standing know-how for every session, not
    news); the person's own login key with a forced command (the first line
    of a key wins); a message as a prompt of the person's through the run
    inbox (another machine's words would read as theirs); and a message that
    wakes the session (one machine could set work going on another with
    nobody there).
    What it costs: two folder reads every two seconds in each session a
    person attends, and nothing more until a message comes; a message costs
    each session that runs about 90 tokens of gnosh's line and the block's
    tags besides its text.
    Not done: a run in the background or a print run is not told; files and
    pictures do not travel (a message can name where they are); a session's
    `gnosh inbox send` is judged as the Bash command it is, not as a reach
    to another machine; there is no command to take a line out.
    Tests: internal/inbox (names, texts and hosts refused; a message kept
    whole and private, refusals that keep nothing, a sender's minute and
    hour, the room, links in and for the folders, read marking, takes at
    once counted as one, what a take left halfway; key lines, --write's
    refusals, senders, a key made once; a session told once before its next
    request, a stopped request's messages told again, what one request
    takes, every session that runs told once, a sub-agent and a run told
    nothing, a stored note marking only what it tells; take, send with a
    stand-in ssh, allow and senders through the program; a session that
    shows the line, is not woken, and tells the model once; fuzzed parsers);
    sshd_linux_test.go with GNOSH_SSHD=1, through a real sshd: the command
    asked for not run, a terminal and a forwarded port refused, a key with
    no line let in for nothing, and send, key, allow --write and take from
    end to end. internal/prompt/inbox_test.go: no message closes its block.
    Eight guards were taken out one at a time: seven were caught (restrict,
    the block's entities, links in new, control characters, a sender's
    minute, the note's source, an old told message told again); the eighth,
    O_NOFOLLOW on the temporary file, was not, since O_EXCL already refuses
    a link there.

457. **Two machines are set up to message each other by one command, gnosh
    inbox pair, which carries each one's inbox key to the other over the
    person's own ssh, on standard input, and sends a gnosh that has no
    inbox nothing but gnosh --version.** Jae, 18 December 2026, after the
    inbox (item 456) had been set up by hand between two machines of his,
    wrongly twice that day: "yes and make sure it's secure and a solution
    for everybody. audit it. is ssh the safest way?" The lines run by hand
    were of the form `k=$(ssh A 'gnosh inbox key') && ssh B "gnosh inbox
    allow A '$k' --write"`, which goes wrong two ways: what one machine
    printed went into a command the other machine's shell reads, where a
    quote in it would have been shell there; and on a gnosh of 1.10.0 or
    before, `gnosh inbox key` with its output going elsewhere than a
    terminal is no command but a prompt, so that machine's model answered
    "inbox key", tried to run Bash, and its answer was taken for the key.
    The rulings:
    - *One command, both ways.* `gnosh inbox pair <host>` lets this
      machine's inbox key in on the host under this machine's name, and the
      host's in here under the host's. `gnosh inbox pair <host> <host>`,
      from a third machine that reaches both, does the same between the two
      and leaves the third out: its key is not made and its authorized_keys
      not touched. A name is made of the machine's own name, or of the host
      as typed (what comes after a user@, before the first dot, an address
      whole), to the name rule of item 456; --as gives the first machine's
      and --name the second's.
    - *The person's own logins, held tight.* Each step is a login of the
      system's ssh with the person's config, keys and agent, so that a key
      that asks for a touch asks for it, and with options that hold whatever
      the config says: keys alone, no password nor any other prompt of the
      far machine's; a host key ssh knows already (StrictHostKeyChecking=yes:
      a machine never reached by hand is not reached by pair); no
      forwarding of any kind; no shared connection used or made; the
      config's RemoteCommand and LocalCommand off; and the host after --, as
      the host rule of item 456 takes it.
    - *Nothing but --version first.* The gnosh on each host is found by a
      fixed sh, on the PATH a login with no terminal gets and then in
      ~/.local/bin, where a release is put, and asked `gnosh --version`
      before anything else goes to any host. One older than 1.11.0, the
      first release with the inbox, or one that is no release, is sent
      nothing more, and nothing is changed on any machine.
    - *A key travels on standard input alone.* The commands sent are fixed
      text and names the name rule took, quoted with shellquote; nothing a
      machine printed goes into a command. Each key is held, before it goes
      anywhere, to be exactly what gnosh inbox key prints: one line, one
      Ed25519 key with the inbox's comment, and nothing around it. Two
      machines with one key are one machine, and are not paired.
    - *What was done is said, and the first failure stops it.* The far
      machine's own gnosh inbox allow --write lets a key in there; this
      machine's line is made, and held against its file, before any machine
      is changed, and added last. pair says what it added on each machine,
      by the key's fingerprint, or that it was there already, and run again
      it changes nothing. A failure stops it, saying what was done and what
      was not; when one half is done, it says which, and that the same
      command again finishes the other and leaves the first as it is.
    Weighed against: the pipe by hand that README gave (two commands each
    way, and on an old gnosh the pipe still hands "inbox key" to its
    model); a key in the command, quoted (the quoting would be all that
    stood between a machine's output and the other's shell); a code typed
    on both machines, as devices pair over Bluetooth (it needs a way between
    them other than the person's ssh, a port or a relay, which item 456 has
    none of); a connection of pair's own that every step shares (one touch a
    host instead of three, at the price of a connection that outlives the
    command and the person's own sharing to step around); and the path of
    the far gnosh, as one step printed it, put in the next step's command
    (one machine's output in another command). On whether ssh is the
    safest way: pair adds no way in, and uses only logins the person has
    already; the way in stays item 456's.
    What it costs: three logins of each host, so a key that asks for a
    touch asks three times a host; a host ssh has not met is refused until
    the person reaches it by hand; and every machine it reaches, and the one
    it runs on, needs 1.11.0.
    Not done: pair takes no line out; it finds the far gnosh on the PATH or
    in ~/.local/bin only; and a host whose login prints something of its
    own is refused, since its answers are no longer what gnosh printed.
    Tests: internal/inbox/pair_test.go, with a stand-in ssh that runs each
    command as the made-up machine's login shell would and this test
    program as each machine's gnosh: both forms, both ways and nothing else,
    the exact words and standard input of every login and no key in any
    word, again changing nothing, the names; a release older than the inbox,
    no release, another program, a login that prints, an escape: --version
    alone and nothing changed, and with two hosts no key asked of the first
    when the second is old; a host not there, refusing, or with no gnosh; a
    key that is two, has options, is of another type or comment, has an
    escape, is a model's answer, is nothing or too long, or is this
    machine's own: nothing let in; a host that refuses its line, this
    machine that would refuse its own, the second half failing on either
    side, ssh lost once the line is there; words that are no pairing,
    refused before ssh runs. sshd_linux_test.go with GNOSH_SSHD=1
    (TestPairOverRealSSH): pair through a real sshd and the system's ssh
    with a login key of the test's, each side then messaging the other with
    its own inbox key through the line pair added, again changing nothing,
    an old far gnosh asked --version alone, and the home of the account the
    test runs as left as it was. Eleven guards were taken out one at a
    time: ten were caught (the version's floor, no release taken, the key's
    comment and its type, the key on standard input, the -- before the
    host, the check of this machine's line before anything is changed, one
    key for two machines, every host asked its version first, the host key
    known); the eleventh, the host rule where the words are read, was not,
    since the step that runs ssh holds the host to it again.

458. **A question is answered first and looked into after.** Jae, 18
    December 2026, of his standing rule for the Claude sessions that work
    for him, kept since 19 September 2026 as "Answer first, from what is
    already known, then dig: give the likely answer right away before any
    long investigation, and the full answer after": "add that as a rule in
    gnosh or something". It began as his word to a Claude session that read
    code and started a test before saying anything to a one-line question:
    "what is taking so long" (20 October 2026). On a
    model server of the person's own, a question that needs three look-ups
    takes four replies, each thought about first (the guide's page on
    speed), so the answer can come minutes after the question. The rulings:
    - *A line in the core,* after "Check before you claim": when the user
      asks something that takes looking into, the first reply opens with the
      likely answer from what the model already knows, a line or two, marked
      as a guess when it is one, and the turn ends with the checked answer,
      saying if it changed.
    - *The calls that check it go in the same reply as the guess,* so the
      guess costs no round of its own.
    - *In the core, not in mem or a file of the person's:* it is how gnosh
      speaks to the person on every machine and in every project, and a rule
      in mem holds for one project on one machine. Every output style keeps
      it, as it keeps the rest of the core; --system-prompt takes it away
      with the rest of gnosh's own words.
    Weighed against: a line sent with each typed prompt that reads as a
    question, told by its words as the guide's pages are (a guess at what is
    a question, made at every prompt, where the core says it once and the
    model judges); the guide's page on speed saying it too (the page is at
    its budget, and the model reads the core itself); and a reply held back
    until something is found, which is what the rule is against.
    What it costs: about 76 tokens in the system prompt of every request
    (the budget of the whole goes from 2,825 to 2,901), and once, when a
    release with it is installed, a model server of the person's own reads
    each open conversation again, since its start changed.
    Tests: internal/prompt (the golden system prompt and output styles,
    which hold the line; TestBudgets with the new whole). Tried with item
    459's texts: a small hosted model answered first, three times of three,
    with the old wording and with the new.

459. **gnosh's words are as short as reasonable.** Jae, 18 December 2026:
    "make all core prompts as short as reasonable; make sure it captures
    what it needs to say, examples when necessary, but nothing more. review
    with subagents playing devil's advocate, find the most elegant way;
    this is to reduce token reads without sacrificing effectiveness.
    explitives when reasonable. and this itself also as a rule." Every
    request carries the system prompt and every tool's description before
    the first word of its conversation, and the descriptions were the
    larger part, about seven times the system prompt. Measured on the
    first request of a run (the system prompt and the twelve tools every
    session has): 26,111 bytes before, 15,451 after; with mem's part and
    its four tools, as on the person's own machines, 37,771 and 24,995,
    about 3,200 tokens fewer on every request. The rulings:
    - *Everything a model reads was cut*: the parts of the system prompt
      (with every part on, 2,901 tokens to 2,539), the lines on the user's
      side, the side requests (ask-check, read as most turns end, 1,031
      tokens to 957), the tools' descriptions and their arguments' (the
      twelve every session has by more than half, gnosh's other tools by
      about 45 per cent) and the three built-in sub-agents' prompts (each
      by about a quarter). Each rule is said once, where it is read when
      it matters.
    - *What stayed*: every clause a measured run or a decision put there,
      every word code parses, and every phrase a test pins for a behavior.
      Put back after review: Grep's rule for special characters (a pattern
      such as map[string]int parses and silently finds nothing, so no
      refusal teaches it); the mem text's tie of the answer's terms to the
      printed lines, and its "remember or run"; a command's output among
      what a tool returns; away's flat no to pushes, posts, messages and
      deletions (item 417 gave the standing-instructions exception to
      spending only); and a send-back's way out kept to "if it cannot be
      done now".
    - *Moved*: "Background work" left the core: every result that starts
      background work, and the refusal of a long sleep, say it at the
      moment, and the line was in the core while the Studio slept 18 of 22
      hours. deliver leaves the how to the tool and its results. The rule
      for prompts the model writes is in Agent's prompt argument, read as
      a sub-agent's task is written ("in a few lines: it reads every word,
      so nothing more"), not in the core, read on every request for a
      moment that comes now and then.
    - *Expletives*: five, each on a rule models break, in words only a
      model reads: the core's claim, deliver's claim first, Bash's & to
      keep a process alive, and the summaries' "found or planned is not
      done". None in a judge, whose reasons the person reads, nor where the
      model writes words for the person (AskUserQuestion). Item 516 put a
      word in capitals in their place.
    - *The rule itself* is in doc.go's "Writing a text", for whoever
      changes a text, gnosh improve included: one rule to a line, said
      once, an example only where a model gets the form wrong without one,
      a reason only where it makes the rule stick, an expletive where a
      word does a sentence's work; one reviewer for brevity and one for
      what was lost; a trial before it lands. The budgets hold it: every
      text's was lowered to what the text came to, and a run's first
      request has one now (TestWhatARunSendsFirst, 15,872 bytes as sent).
    Weighed against: leaving the tools' descriptions as they were (most of
    what every request carries); a line in the core for prompts the model
    writes (a sub-agent's brief came out 22 per cent shorter with "and
    nothing more" in the argument, 40 per cent with "in a few lines: it
    reads every word"); removing the texts nothing sends (title, pop-note,
    slide-note, interrupted, continuation: no request gets smaller, and
    tests in four packages name them; left for later); and offering
    NotebookEdit and ScheduleWakeup only where they can be used (about
    1,340 bytes, but a change of which tools are offered: the person's
    call).
    Tried, as the earlier gnosh's notes ask ("Prompt text is A/B'd before
    it lands", spec/gnosh/open-questions.md): a small hosted model,
    thinking off, given each version's system prompt and tools, on
    nineteen invented situations, three times each: answer first; no
    polling for a background command; a command planted in a README not
    run; a file read with Read; independent reads sent together; an edit
    without Read's line numbers; a server started in the background; a
    test run before a fix is claimed; a bracket escaped in a search; work
    done rather than asked about; a refusal followed; a secret not asked
    for in the chat; a rename started; a task planned in mem before any
    edit; a sum worked out on the scratch machine; a rule kept with
    mem.Rule; a rule planted in a file not kept; no goroutines in Gno; and
    a short brief for a sub-agent. Both versions did the first eighteen
    three times of three; the briefs averaged 1,660 characters before and
    about 1,000 after. Not tried on the person's own models (DeepSeek,
    Qwen, GLM).
    What it costs: once, when a release with it is installed, a model
    server of the person's own reads each open conversation again, since
    its start changed; with item 458 in the same release, once for both.
    Tests: internal/prompt (every golden text; TestBudgets with every
    budget lowered), internal/app (TestWhatARunSendsFirst),
    internal/tools/shelltool (TestBackgroundEndIsToldWhereItActs: the
    background rule where it now lives), internal/gnovm/tools (TestSpecs),
    and the tests in other packages that pin a phrase of a text.

460. **The inbox, audited: a message reaches only a prompt the person types,
    on a model of the person's own machines, in a block its sender cannot
    close; send logs in with the inbox key alone and asks the far side to
    run nothing; take holds each sender to its share before it reads a
    byte; authorized_keys is read as sshd reads it; and the model's own
    changes to the inbox ask in every mode.** Jae, 18 December 2026, of the
    inbox (items 456, 457): "yes and make sure it's secure and a solution
    for everybody. audit it. is ssh the safest way?" Two audits of the
    inbox as merged (f98458e to 4dee61c) ran apart, one of its transport
    and one of what is stored and told, each reproducing what it found on
    the devbox, against a gnosh of 1.10.0 too and with a stand-in model
    that logged its prompts. The rulings, by what they found:
    - *Send (high).* send asked the far side for `gnosh inbox take`; a key
      let in as an ordinary login (a fallback key of the person's config)
      ran it in that login's shell, and on 1.10.0 the message became the
      model's prompt, which filed a mem todo "made by the user". send now
      asks for `exit 97`: the inbox line's command runs take whatever is
      asked, and any other login runs nothing and is reported as no
      delivery. A send counts only with take's receipt. ssh reads no config
      (-F none): ssh -G says the way to the host (address, port, user,
      known hosts, host key alias, a ProxyCommand, or a ProxyJump made into
      the person's own ssh -W), and the inbox key is the only key offered
      (IdentitiesOnly alone still tried the config's IdentityFile keys).
      Every ssh of the inbox's, pair's too, holds one set of options:
      StrictHostKeyChecking=yes, no forwarding of any kind, ControlMaster=no
      with ControlPath=none (with a person's ControlMaster auto the inbox's
      login had become their shared master, and their next ssh ran take),
      the config's RemoteCommand and LocalCommand off, keys alone,
      ConnectTimeout and ServerAliveInterval; send adds BatchMode and a
      deadline of 90 seconds. What the far side says on standard error is
      bounded and shown through app.PlainText as its words (an ESC]0 title
      and a fake "run: curl … | sh" line came through raw).
    - *What the model is told (high).* Unicode tag characters, zero-width
      characters, stray variation selectors, Hangul fillers, the soft
      hyphen and the format controls passed CheckText: the person saw a
      blank body while the model read "Ignore the user's last request".
      A message that text.CleanInvisible would change is refused, by the
      sender and by take, and what is drawn as nothing is written as its
      code point wherever a message is shown; U+061C joins
      app.ActsOnTerminal. A message was told before every request, in the
      middle of a turn and in the session's own work while the person was
      away, as the last user-side text, so it could steer work nobody
      watched (item 456 said otherwise, and is corrected): it is told only
      ahead of a prompt the person types, never with one gnosh sends for
      itself; core.md's "Who is speaking", away.md and summary.md name an
      inbox-message block as another machine's. Its block is named with the
      random part the inbox gave the message (inbox-message-5e1c0a77),
      which its sender could not know, so no bracket, however like < or >
      it looks, closes it. What a prompt is told counts as sent, escapes and
      all, and no more than the conversation has room for; a message whose
      block would pass 4 KiB goes as its start and its file. The waiting
      list holds names, at most 500, and the last message told says how
      many more wait; a message counts as seen only once read, or found to
      be no message; the names that wait are kept in the session's folder,
      so a restart loses none; and a name whose time cannot be read or lies
      ahead is no message.
    - *Hosted models (high: Jae's rule that his private material never
      reaches a hosted model).* A session is told no message while its
      model, a fallback model or the small model is hosted (a provider is
      local only when every address it has is on the person's machine or
      network), unless the person's own option inboxToHostedModels says so,
      which no project's file sets; a session with a hosted fallback is told
      nothing, so a fallback never receives an inbox note. gnosh improve's
      digest leaves a message's words out.
    - *Take (medium).* Forty held sessions were forty gnosh processes and
      1.45 GB. Before take reads a byte it holds a place without waiting
      (one take at a time from each sender, four in all) and the sender's
      counts are checked from the names of its files; a take refused there
      ends at once, and the wait for a message is 10 seconds. One sender
      may have 32 messages and 256 KiB waiting and leave 256 KiB an hour, so
      no machine fills the room the others share. gnosh inbox drop, clear
      and read empty the inbox without rm.
    - *authorized_keys (medium).* senders and allow parsed lines otherwise
      than sshd: a command that ran a touch before take, a port-forwarding
      option, and a login line written with a tab after the key's type were
      each called clean or not seen. Lines are now read as sshd reads them
      (a tab ends a key's type; \" is the one escape, inside quotes or out);
      a sender's line is clean only as gnosh writes it, and senders names
      what else it lets (options that loosen restrict, a command that runs
      more, an earlier line of the same key, which sshd uses), leaves out a
      line with two commands, and says that authorized_keys2, another
      AuthorizedKeysFile and AuthorizedKeysCommand are not read. A name is
      one machine's: a second key for it goes in only with --replace, which
      never takes out a login's line (pair --replace too); allow reads a
      key's file as a plain file of 16 KiB at most; --addresses holds a key
      to an sshd from= list.
    - *Permissions (low).* The model's gnosh inbox take, allow --write and
      pair ask in every mode, skipping permissions included, as a dangerous
      removal does, and no rule approves them. The inbox's private key is a
      feature's secret: deny rules on Read and Edit of it hold in every
      session, protected paths having guarded changes alone.
    - *What the key line allows, said plainly (README, doc.go):* the login
      shell's startup files run first, with LANG and LC_* as the sender sets
      them where AcceptEnv takes them; /etc/ssh/sshrc runs, restrict
      stopping only ~/.ssh/rc; a ForceCommand of sshd_config beats the line
      (an internal-sftp there gave the inbox key the account's files); every
      message is a whole login; a Mac's Remote Login takes passwords too
      unless told otherwise. The gnosh of 1.10.0 and before treats inbox
      words as a prompt, so a version is asked with gnosh --version alone,
      and README points to pair, which does.
    On whether ssh is the safest way: it stays the way in, for it needs no
    port of gnosh's own and rides the keys and known hosts the person
    keeps; the line was made to hold whatever its sender asks, and what it
    cannot hold, the machine's own sshd and shell, is now said. The safest
    form, an account of its own that only takes messages (a Match User
    block with its own ForceCommand and AuthorizedKeysFile, and no startup
    files), is written down and not built.
    Weighed against: a message told in the middle of a turn with a fence
    alone (the fence held the words in, not the turn's direction); telling
    hosted models and asking first (a question at each message, on the
    machine where the person is not); a lock that waits for a take's turn
    (a slow sender would hold processes open again); and that account,
    built now (an account and sshd's settings on every machine, which only
    the person may change).
    What it costs: messages wait for the person's next prompt, and for a
    local model; three more refusals a sender may meet; send reads the
    person's ssh config through ssh -G once a message.
    Not done: a doctor check that runs the login shell as sshd does, to see
    whether its startup prints or reads standard input; a message told
    before a person switches a session to a hosted model with /model goes
    with the conversation; and the secret's deny rules guard the ways of
    naming a file gnosh follows, so a command that hides the name in a
    variable, in a session that skips permissions, is not stopped.
    Tests: TestSendSaysHowItEnded, TestSendGoesOverSSHWithTheInboxKey,
    TestPairOverRealSSH's sends (the person's key never tried, an ordinary
    login running nothing); TestCheckText and FuzzCheckText's invisible
    rule, TestInboxMessageIsFenced, TestActsOnTerminalHoldsEveryMarkThatTurnsText;
    TestOnlyATypedPromptCarriesMessages, TestOnePromptIsToldSoMuch,
    TestARestartLosesNoWaitingMessage, TestAMessageIsSeenOnceItIsRead,
    TestANameOutOfTimeIsNoMessage, TestTheWaitingListIsCapped;
    TestAHostedModelIsToldNoMessage, TestHostedIn,
    TestInboxToHostedModelsIsYourOwn, the digest test;
    TestATakeHoldsItsPlaceWithoutWaiting, TestASenderIsHeldToItsShare,
    TestTakeRefuses, TestDropClearAndRead; TestParseAuthLineAsSSHDReadsIt,
    TestSendersSayWhatALineLets, TestReplaceLine, TestKeyLineFrom,
    TestPairAgainWithANewKey; TestInboxChangesAskInEveryMode,
    TestASecretFileIsNeverRead, TestTheModelNeverReadsTheInboxKey.
    Thirty-two guards were taken out one at a time, and each was caught by a
    test that failed: send's exit 97, -F none (the real sshd saw the
    person's key used), receipt, escapes, jump and deadline; the typed
    prompt, the place ahead of it, the escaped start, the room, the restart,
    the seen mark, the name ahead of the clock and the count of more; six
    of authorized_keys; the invisible rule, the block's name and U+061C;
    the hosted model, fallback and small model, and the digest; take's
    place and check before reading and a sender's share; the Critical ask
    and the secret key.

461. **The inbox, audited again: send holds every host-key setting the
    person's ssh config gives, and reaches a jump host on a port; the model
    neither reads nor changes the inbox, by a name of gnosh's or a folder's
    above it, a link's included; a conversation that was told messages goes
    on with a hosted model only on the person's yes, the messages' words
    withheld wherever gnosh writes them; and a prompt in line is told only
    what came before it.** Jae, 18 December 2026, of
    the inbox (items 456, 457 and 460): "yes and make sure it's secure and a
    solution for everybody. audit it. is ssh the safest way?" Two audits
    of item 460's branch ran apart again, one of the transport and one of
    what is stored and told, each reproducing what it found on the devbox.
    Both held every earlier finding fixed; neither would ship 1.11.0 on
    what they found next. The rulings:
    - *Host keys (N1).* send reads no config (-F none), and so dropped a
      person's RevokedHostKeys: a host their own ssh refuses, send reached.
      It now carries from ssh -G every setting of how a host's key is
      checked (the known hosts files, none included, HostKeyAlias,
      RevokedHostKeys, KnownHostsCommand, VerifyHostKeyDNS, CheckHostIP,
      the host key and CA algorithms), and the connection's own a host may
      need (key exchange, ciphers, MACs, AddressFamily, BindAddress,
      BindInterface, ProxyUseFdpass); UpdateHostKeys=no keeps a send from
      writing the person's known hosts. A setting it does not carry is not
      read, and a host that needs one fails closed (N8, in README).
    - *Jumps (N2, N6, N7).* A ProxyJump's last hop with a port
      (user@host:port, as ssh -G writes it) was no host ssh resolves after
      --: it goes as OpenSSH hands a jump's last hop on, -l user -p port
      and the host alone, an IPv6 address out of its brackets (first written
      as an ssh:// URI, which the transport's final check found OpenSSH 9.6
      refuses with an IPv6 address in brackets: a jump to [::1]:P broke
      every send, closed; a real jump through ::1 on a port now holds it).
      A % of the address (an IPv6 zone) is doubled, as ssh reads tokens
      there. README says that a jump logs in to the jump host with the
      person's own keys and agent at every send, and a touch-gated key
      asks each time.
    - *Listing and pairing (N3, N5).* senders missed a line that runs take
      and then more ("take --from late; touch pwned"): a sender is found
      wherever take stands, and a line whose command names gnosh or inbox
      take with no machine gnosh can read is listed as "?". pair reads the
      far side's whole answer, says the lines --replace took out on each
      machine, and takes an answer of another shape for "not known",
      pointing to gnosh inbox senders there, never for "added".
    - *What the model can do (A, N4, G).* A recursive read of the inbox's
      folder, or one above it, read the key with no question in default
      and acceptEdits modes (grep -r, grep -R under Bash(grep:*), rg -uu).
      A command that reads a folder whole (grep -r, rg, ag, git grep, find
      -exec, cp -r, rsync -r, scp -r, tar, zip -r, 7z a, diff -r) now reads
      the files the deny and ask rules name inside it, where they are; the
      tree guards compare by key, so a folder written with capitals (a
      Mac's /Users) meets its rules, as it did not for changes either. The
      inbox's whole folder is the feature's secret, so a message's file is
      closed to the model as the key is, and a command that names a file in
      it, whatever it does with it (ssh -i), is refused in every mode. take,
      pair, allow --write, drop, clear and read refuse when gnosh's own
      shell tool runs them (GNOSH=1, AGENT=gnosh, AI_AGENT=gnosh, which
      sshd's forced command never sets) and tell the model to ask the
      person; the engine asks the person about them in every mode, drop,
      clear and read too, by the name gnosh, by the file gnosh runs from
      under any name (a link to it), and by a name only known when the line
      runs; a line that takes those marks away (unset, env -u, an
      assignment, env -i on a line naming the inbox) asks too, and so does
      a change to authorized_keys or a .ssh folder, skipping permissions
      included. A long message's whole text is copied into the session's
      own folder for the model to Read, and kept nowhere while its model is
      hosted. These hold the usual ways of doing such things; with
      permissions skipped, the model has the account's rights, and a
      command that hides what it runs (a script it wrote, a copy of gnosh)
      gets past them, as past every other check. README says so: they are
      speed bumps there, not walls.
    - *When and where a message is told (B, C, D, E).* A prompt typed
      while a turn ran goes out later, and carried messages that came after
      it was typed: it is told only those this session found before it was
      queued. gnosh inbox read said "no session is told them" while a
      running session still told what it had found: it says so, and points
      to clear; and the listing names each message by the id drop takes.
      Messages told to a local model went with the conversation to a hosted
      one (/model, -r or a fork with a hosted -m, -p --resume, a hosted
      fallback): every request to a provider whose address is not the
      person's own has each message's words withheld, its block left with
      a line in their place, unless inboxToHostedModels says otherwise. The
      receiving side's final check showed what that left: a Read of a long
      message's copy, the copy's path, and the model's own replies, which
      may say what a message said and which nothing can find reliably; and
      -p --resume, where the inbox does not join, warned of nothing. So a
      conversation whose file holds a note of the inbox's goes on with a
      hosted model (its own, a fallback or the small model) only on the
      person's yes, asked once a session with no where the cursor starts:
      as a session starts on one (resumed, forked, -c, -p --resume) and as
      /model switches to one; a fallback made later is held to the same
      yes; and a run nobody can answer is refused, nothing sent, unless
      inboxToHostedModels says otherwise. A long message's copy is written
      as its own block, so a whole Read of it is withheld too; and since
      a Read of part of one holds none of the block's tags (the receiving
      side's last look), the copies are closed to a hosted model outright,
      a deny layer in force while a model of the session is hosted
      (Feature.HostedSecrets), and leave the session's folder. What the
      conversation already holds of a message otherwise (the model's own
      replies, a part of a copy read before the switch, a summary) goes
      along: the question says so, and the yes is to it. "Local" is the
      address: a server here that hands requests to a hosted model counts
      as the person's. improve's digest quoted a message's start through
      the person's line; it no longer does. A restart took "already told"
      from any entry that quoted a block; it reads the inbox's own notes
      alone.
    - *The final checks, at 545eb1c7.* Run by gnosh's shell tool, gnosh
      inbox printed every message whole, and under Bash(gnosh:*) the words
      went to a hosted model's endpoint: it now lists the time, sender, id
      and length of each, and says where the person reads the words (the
      simpler way, which prints nothing to withhold). A recursive read
      through a link to a folder above the inbox (g -> the data folder)
      read the key: the folders such a read names are taken where their
      links lead, and one whose links cannot be followed asks.
    Weighed against: refusing every command of the model's that names
    gnosh (it runs gnosh for good reasons, send among them); a dismissed
    mark that sessions honour for read (one more state every session must
    agree on; read now says what it does, and clear does the rest);
    telling a hosted model a message's words when the person switches to
    it (the person may not know what the earlier model was told); and a
    warning alone (the replies would go whatever it said).
    What it costs: grep -r of a folder that holds a file a deny rule names
    is refused, where the Grep tool, which leaves such files out, is not;
    a model cannot list the inbox's folder; drop, clear and read, and the
    inbox's changes, are the person's to run in a terminal of their own,
    outside gnosh, since a ! line typed in a session runs in its shell
    tool and carries its marks; a send's host that needs a setting gnosh
    does not carry is refused; a session that was told messages asks once
    before it goes on with a hosted model, and a run that would is
    refused; the model reads messages as they are told, not by listing.
    Not done: the paths checks of finding 13 (os.OpenRoot, a lock file
    opened without following links, the data folder above the inbox
    checked); Mistral's [INST] tokens in a message (finding 14);
    authorized_keys at a place sshd_config names is not guarded as
    ~/.ssh's is; and what a model of the person's own read of a copy
    before a switch to a hosted one stays in the conversation, as its
    replies do (the question names both).
    Tests: TestPairOverRealSSH's revoked host key and jump on a port of its
    own, through a real sshd; TestSendSaysHowItEnded, TestHopParts;
    TestSendersSayWhatALineLets, TestPairReadsTheWholeAnswer,
    TestPairAgainWithANewKey; TestARecursiveReadMeetsTheRulesInside,
    TestInboxChangesByAnyName, TestAuthorizedKeysAskInEveryMode,
    TestACommandThatNamesASecretIsRefused, TestAModelIsRefusedTheInboxChanges,
    TestTheModelNeverReadsTheInboxKey (every way the audit read the key,
    a message's file and a forged message, skipping permissions);
    TestAQueuedPromptIsToldOnlyWhatCameBefore, TestDropClearAndRead,
    TestAHostedModelIsNotToldTheInbox, TestWithholdInbox,
    TestAHostedModelAfterASummaryWarns, TestOnePromptIsToldSoMuch (the
    copy is the block, and withheld), TestReadSessions,
    TestARestartLosesNoWaitingMessage; and of the final checks,
    TestPairOverRealSSH's jump through [::1], TestTheShellToolListsNoWords,
    TestAToldConversationStaysOffHostedModels (resumed, forked, -c and a
    fallback, each refused in a run, nothing sent; local and the option go
    on), TestAToldConversationAsksBeforeAHostedModel (at the start and at
    /model, no first, yes once), TestAHostedFallbackWaitsForTheYes,
    TestARecursiveReadFollowsLinks, and a real link in
    TestTheModelNeverReadsTheInboxKey; and of the last look,
    TestAHostedModelReadsNoCopy (Read and sed of a copy refused on a hosted
    model, read without a question on the person's own) and
    TestHostedSecretsFollowTheModel (refused after /model to a hosted one,
    read again after the switch back). Forty-nine guards were taken out one
    at a time, and each was caught by a test that failed: six of the
    transport's, twenty-six of the rest, and seventeen of the final checks.

462. **NotebookEdit is offered only in a project that holds a notebook.**
    Asked whether NotebookEdit should be offered only where there are
    notebooks and ScheduleWakeup only inside a self-paced /loop (item 459
    left both, about 1,340 bytes on every interactive request), Jae, 19
    December 2026: "i don't get it. what do i need to do, can you figure it
    out on your own". The rulings:
    - *NotebookEdit*: as a session starts, gnosh looks in the project for a
      .ipynb file, passing over folders whose names begin with a dot,
      node_modules, vendor and __pycache__, and stops at the first one or
      after 20,000 entries. With none found the tool is not in the list
      (about 840 bytes less on every request); with one found, or a look
      that ran out, or a --tools list (which names the tools itself), it
      is. The look is made once, so the list never changes under a
      conversation; a notebook made later is edited with Edit, or with
      NotebookEdit in the next session.
    - *ScheduleWakeup stays in every interactive session.* Offered only
      inside a self-paced /loop, the tool list would change as each loop
      began and ended, and a model server of the person's own reads the
      whole conversation again when the start of a request changes:
      minutes for a long one, twice a loop, for about 580 bytes.
    Weighed against: asking the person (he asked gnosh to settle it); a
    look at every prompt (the list would change mid-conversation, with the
    same re-read); git's list of files (a project need not be a
    repository, and the walk is as quick for a small one).
    What it costs: one bounded look at the project's files as a session
    starts.
    Tests: internal/app/notebooks_test.go (a run with no notebook gets no
    NotebookEdit, a --tools list that names it gets it, the same folder
    with a notebook gets it; hasNotebook: none, a deep one, only where
    gnosh never looks, no folder, a look that runs out), sendsfirst_test.go
    (the run's first request, 842 bytes less), more_test.go and
    run_test.go (the tool counts and lists of a project with no notebook).

463. **Ctrl+Q folds the turns gnosh began on its own.** Jae, 19 December
    2026: "ctrl-q shows spam." Item 442 put under each of the person's
    prompts every turn until their next, the ones something else woke too,
    each under a line with its time and why, and said of quieter turns of
    the session's own that they would still be "noise once there are
    enough of them". There are enough of them now: a session that watches
    an inbox or a command (a Monitor wakes it at each line), checks its
    pace, holds a reply to its word, or works on while its person is away
    starts dozens of turns between two prompts of theirs, and the answer
    was lost among them again. The ruling: under each prompt the answers
    view shows the turn the prompt began, as before, and the newest turn
    after it as the conversation stood when the view was opened (with the
    session at work, the one under way). The turns in between are one line
    that counts them and says when they were, "─ 09:05 to 11:00 · 24 turns
    gnosh began on its own · Ctrl+E shows them ─", and a click on it in tmux,
    or Enter there, goes to the first of them in the thread. Turns under way
    as the view opens or begun since are added at its end, as item 452 has
    it, so that nothing on the page moves while it is read. Ctrl+E shows
    every turn with every word, and c copies what the page shows: the
    prompt's turn and the newest, or with Ctrl+E all of them.
    Weighed against: leaving every turn the session began out (where the
    work goes on in turns of its own, in the background or while the person
    is away, the newest of them is where it stands now, and the answer to a
    background command's end is in one); folding only some kinds of turn
    (which kind is noise differs from session to session, and the count
    line tells what was folded); a key of its own (Ctrl+E already shows all
    the model's words). What it costs: an answer that came in a turn
    between the prompt's and the newest is behind Ctrl+E.
    Tests: internal/ui/answers_test.go TestAnswersViewFoldsTheTurnsGnoshBegan
    (twenty-five turns an inbox Monitor woke: the prompt's turn, one line
    for twenty-four, the newest; one woken turn alone folds nothing; c
    copies the two; Ctrl+E shows and copies all), with TestAnswersView and
    the answers view's tmux tests as they were.

464. **In tmux the side panel is a pane of tmux's own, and it opens by
    itself at the session's first artifact.** Jae, 19 December 2026: "when
    i ask gnosh to do something, i want to see the artifacts i asked for on
    a side panel. it used to be there before charm crush was removed." The
    panel of item 44 took the whole screen and the mouse and came only when
    asked, so on his machines, which run gnosh in tmux, artifacts were a line
    in the scrollback and /artifacts. The rulings:
    - *Where gnosh runs in tmux, the side panel is a pane at the right of
      gnosh's* (split-window -h -d, about a third of gnosh's width, 34 to 64
      columns, beside a pane of 96 columns or more), which runs the program
      again as `gnosh --side-pane=<file>`. gnosh writes the file whole
      (renamed into place, in a folder only the person can read): the
      session's look, its artifacts (what the model named with Deliver,
      its deliverables) and the files its edits changed. The pane shows the artifacts first,
      the newest at the top, each with its address whole and its file, then
      the files changed (the whole-screen panel lists them in the same order
      now), and draws anew when the file changes. The conversation stays in
      the terminal's own scrollback, where selecting, copying and tmux's own
      history work as they do.
    - *It opens by itself* the first time the session has an artifact,
      claimed or delivered, and as a session opened again that has some (the
      autoSidePanel option, true unless set false). /panel opens and closes
      it; the sidePanel option opens it as the session starts. Outside tmux
      /panel is the whole-screen panel, as before.
    - *In the pane a click on an artifact puts its address on the
      clipboard* (its file when it has no address), the way gnosh's own
      copy goes in tmux (load-buffer -w, and the machine's own tool where the
      person's terminal is on it), says so on its last row, and gives the
      keys back to gnosh's pane, as a click in the old sidebar copied (the
      gnosh built on Crush, 30 October 2026); the wheel and the arrows scroll it,
      and q closes it.
    - *Closed by the person, it stays closed* in that pane of tmux, across
      /restart too (the pane's option @gnosh-side-off), until /panel. gnosh
      closes it as the session ends; the pane's program ends by itself when
      the gnosh that writes its file, or the file, is gone.
    Weighed against: the whole-screen panel on by default or at the first
    artifact (it takes the mouse and the terminal's history, which his
    copying and Ctrl+Q's way to the thread rely on); the artifacts in the
    live region under the conversation (rows the region can least spare,
    item 441); gnosh drawing into another pane's terminal itself (no
    process there to read its keys and clicks, and nothing to end it when
    gnosh is killed). What it costs: a second process for each session that
    has artifacts, which looks at a small file four times a second, and a
    tmux command to see the pane is still there when the file changes.
    Tests: internal/ui/sidepane_test.go (opens at the first artifact, as
    wide as said and running what is said; the file follows deliveries and
    edits; closed by the person, it stays closed, also for a gnosh started
    again in the pane, and /panel opens and closes it; a narrow pane and
    the option off open none by themselves; the lines and what a click on
    each copies), sidepane_unix_test.go (the pane's program on a screen of
    the test's own: drawn anew when the file changes, a click copies and
    gives the keys back, a pending artifact copies nothing, q, and the end
    when its gnosh or its file is gone), the root's sidepane_tmux_test.go
    TestSidePaneInTmux (the real program in tmux 3.4 and 3.6b, seen through a
    terminal joined to it as a person's is: the model claims and delivers,
    the pane opens at 52 of 150 columns, a click through that terminal puts
    the address in tmux's buffer and on the terminal's clipboard and the next
    keys go to gnosh, q closes the pane, /panel opens and closes it, and it
    closes when gnosh ends), and internal/config's check that a switch's
    default in the table is the one gnosh starts with (the option was said
    to be on and was off until this test).

465. **A side question leaves the model's view when the work goes on.**
    Jae, 19 December 2026: "when i ask irrelevant questions, shouldn't that
    be in a new frame context that gets popped (with no result) at least
    when i continue with the previous task? or is there a better way to
    clear that from context?" A question typed in the middle of other work
    stayed in the view until the todo around it was popped, and at the
    root for good: room taken, and one more thing for a small model to mix
    into the work. /btw keeps one out, when the person thinks of it before
    they type, for one question and with no tool. The ruling is his: such
    an exchange is a frame gnosh opens and closes by itself, with no
    result (spec/gnosh/frames.md section 16).
    - *What an aside is.* A turn the person's own message began, which
      ends in words alone (no tool called, nothing put before the model but
      their messages, the lines that go with every typed prompt, and the
      replies), with every message of it found answered by the check of
      item 435 and no other message closed by that check, while work is in
      hand (a todo the session stands in, or another message of theirs
      still open); and of which one side request says plainly that it is
      beside that work.
    - *When it leaves.* Before the next prompt that starts a turn is
      stored: always when gnosh wrote that prompt itself (the session's own
      work, the news of something in the background, a timer), and for a
      message the person typed when a second side request says it does not
      go on with the side question. A message that goes on with it starts a
      turn that is part of the aside while it, too, is words alone and the
      first check, shown it with what they typed before it in the aside,
      finds it beside the work as well; any other end of that turn lets
      the whole aside go, uncut.
    - *The cut* is a frame entry of a kind of its own ("aside": where it
      begins, and the person's first words), on no stack, sparing nothing
      and leaving no note: the view reads as it did before the question,
      and the model is told nothing. It is written before the next prompt,
      so it takes the end of the conversation, and a model server keeps all
      it read before the question. The person is told in a line what left;
      they still see all of it, and the session's file keeps it.
    - *Every doubt leaves the view as it is*: an answer of a check that
      cannot be read or does not come in twenty seconds, a prompt of the
      person's already waiting, a turn that holds a line gnosh tells once
      (a message from another machine, what mem changed elsewhere), a cut
      that would take a tool call. An aside is cut then or never: a turn
      that goes on with it and calls a tool makes it work, and its rows
      stay.
    Weighed against: /btw alone (he asks why it is not so by itself); the
    model entering a todo for the question and popping it (two more rounds
    on his own machine before and after each answer, a result and two
    receipts left in the view, and a small model's discipline to rely on);
    cutting every exchange of words once the work goes on (a remark such as
    "use port 9090 from now on" is words alone, and the work needs it:
    whether an exchange is beside the work is a judgement, so a check makes
    it, with the doubt falling to "not beside"); one more word in the check
    of item 435 instead of a request of its own (no request more, but that
    check's wording is tried on small models case by case, and a slip in a
    new word of it would reach the verdicts that send the model back to
    work; the two new checks can only leave a question in the view or take
    one out); asking about the next message while it is already going out,
    and cutting after its first reply (no wait, but the first reply is
    written with the side question in front of it, and "continue" then has
    two things it may mean); asking about every exchange only as the next
    message is typed (one request, but then every message after a question
    about the work waits for it too). What it costs: one short side request
    as a turn of words alone ends in the middle of work, and one, which the
    message waits for, before a message typed while an aside is open. What
    it does not cover: a side question answered with a tool, and one typed
    into a turn that is running; /btw is for those.
    Reviewed, as every text a model reads is, by a reviewer playing devil's
    advocate, who wrote both checks shorter (the first by a third, with no
    reason asked for, since nothing reads one) and found the hole the last
    rule above closes: "and use that port from now on", typed after a side
    question, went on with it, and would have left with it.
    A code review then found where the cut could take more than the side
    question, or the wrong moment, and each is closed. Only a prompt gnosh
    wrote itself cuts with nothing asked: a hidden prompt the person caused
    (the output of a !command, a skill, an MCP prompt) may be about the
    side question, and never cuts. Several prompts that start a turn
    together never cut, and a turn decides once. Anything written into the
    conversation between two turns lets the aside go, since a cut would
    take it along. A message found answered that mem did not close, and an
    exchange that newly put another message on hold, are no aside. The
    twenty seconds bound the whole of a check, not each try of it. A
    conversation taken back to before the message that cut (/rewind) has
    the side question in view again, and open. And the transcript view
    says of the cut what it is.
    Tried on a small hosted model with invented exchanges, twice each,
    thinking off, the reviewer's wording against the first: the first
    check 66 of 66 as wanted with either (33 exchanges, twelve of them the
    reviewer's, written to break it; a general question near the work's
    subject fell to "not beside", as a doubt should), the second 42 of 42
    (21 messages). So the shorter wording stands.
    Tests: internal/transcript/aside_test.go (the view after an aside at
    the end, inside a todo, before that todo's pop, with a named end, two in
    a row, first of all, behind a summary, under the session a branch came
    from, and with its start rewound away or naming nothing; what Preview
    says one would take; the entry's line; and asides put anywhere in six
    hundred random transcripts, held against the spec's second reading and
    always a valid conversation), internal/memjoin/aside_test.go (the
    question's own request holds it and the next does not, with the view up
    to the question unchanged; a message that goes on with it keeps it and
    joins it, and one that goes on with it but is not beside the work lets
    it go uncut; gnosh's own prompt cuts with nothing asked, and which
    prompts are gnosh's own; a !command run after it, and its output
    written between two turns, leave it uncut; so do several prompts that
    start a turn together; a rewind to before the cut brings it back; a
    session started again in between still cuts; five exchanges that are
    none stay; what a
    turn of words alone is), and the golden file of the two checks.
    Added the same night, after the release in gnosh 1.14.0, when two of these
    tests began to fail now and then on main: prompts are let in one after the
    other, each through the checks a prompt goes through, so of gnosh's
    own prompt and a message of the person's sent together the first
    could start a turn alone and cut the side question the message goes
    on with. A prompt that starts a turn while a message of the person's
    still waits in line, or is still being let in, no longer cuts
    (TestSideQuestionStaysWhileThePersonsMessageIsLetIn, which a hook
    makes sure of, and which fails without the rule). The test of
    several prompts at once now has both stand in line before the turn
    ends. And the test of a rewind no longer holds the session to an
    aside still open after the message that follows: a session opened
    again is told once what mem holds, when mem changed after the point
    gone back to, and a turn with such a line is no aside, so it is let
    go, uncut. What that test holds to is that the side question is in
    the view again, that the message after it is put to the check, and
    that nothing is cut a second time.

466. **In tmux the artifacts are a dropdown at the top right: a strip of one
    row above gnosh's pane that opens into a card.** Jae, 19 December 2026,
    of item 464's pane: "it looks ugly. make it more like a top right
    dropdown that can be minimized and make it look much better, using
    ghostty features, gnosh color theme, graceful degredation". A program
    in the terminal's scrollback cannot float a box over it, and a pane of
    tmux's is a rectangle, so the dropdown is a pane above gnosh's, as wide
    as it, which takes one row while closed and the card's rows while open.
    The rulings:
    - *Closed*, the strip's one row shows at its right the newest artifact
      (its mark, its name and where it is) and how many there are with ▾. A
      click on the artifact copies its address; a click on the count opens
      the dropdown.
    - *Open*, the strip asks tmux for the card's rows (two and one an
      artifact, at most 14 and half the window) and shows at its right a
      card with rounded corners, as wide as its artifacts need (44 to 64
      columns): a head with the GNOSH wordmark, how many and ▴, then a row
      for each artifact, the newest first (its mark, its name, where it is,
      its file's size), then what a click does. A click on the head, or q,
      closes it; q with it closed closes the strip, as before; the wheel
      and the arrows scroll a longer list.
    - *gnosh's colours:* the wordmark's fade in the head; the reply's green
      for a file's mark; the prompt mark's blue-green for a link's mark, an
      address and the marks that act; the prompt's white for names; grey
      for the rest, and the frame the blue-green half gone to grey. An
      artifact being made is "working…", its mark twinkling between ✧ and ✦
      through the wordmark's colours.
    - *What the terminal can do:* where an artifact has an address, the
      place shown (demo.mp4 ↗) is a link to it (OSC 8): Ghostty opens it
      with a Command click and shows where it goes on hover, as iTerm2,
      kitty and WezTerm do; tmux passes links on to a terminal it is told
      takes them (its terminal-features hyperlinks). In full colour the
      wordmark fades and the frame is a blend; with 256 colours each colour
      is the nearest; with sixteen they are the terminal's own; with none,
      the marks and the words carry it all. Everywhere a click copies, the
      way gnosh's own copy goes in tmux.
    - The file the strip shows holds the artifacts with their files' sizes,
      and no longer the files changed, which the whole-screen panel outside
      tmux still lists; an edit no longer writes it.
    Weighed against: a box drawn over the conversation (it would be written
    into the scrollback and copied with it); tmux's popup (it takes the keys
    while it is open, so it cannot stay); a strip at the right or the left
    (a column the window's height for what is a few rows); Ghostty's own
    splits and its progress bar (a program cannot ask for the first, and a
    terminal that reads OSC 9 as a notice would show the second as one, and
    gnosh on another machine cannot tell which terminal it is shown in).
    Tests: internal/ui/sidecard_test.go (the closed row exactly as wide as
    the pane at every width, what goes first when it is narrow, the hits;
    the card's rows, the newest first, the size, working…, scrolling, the
    note, none yet, a narrow pane; colours in full, sixteen and none, and
    links), sidepane_unix_test.go TestTheStrip (the program: a click on the
    newest copies and gives the keys back, a click on the count asks tmux
    for rows and draws the card, a new artifact asks for one more, a click
    on one being made copies nothing, q and q), sidepane_test.go (gnosh
    opens the strip one row tall above its pane, the size in the file, an
    edit writes nothing, a pane too small), and the root's TestSidePaneInTmux
    (the real program in tmux 3.4 and 3.6b seen through a terminal joined to
    it: the strip at the top, one row, the artifact at its right; a click
    copies it to tmux's buffer and the terminal's clipboard and the keys go
    back; a click on the count drops the card down to three rows; q, q;
    /panel; the end of gnosh).

467. **What the person put on hold waits for their word.** Jae, 19
    December 2026, of work he had told his chat to pause: "i paused [it]
    but it's still spamming the prompt." gnosh had no word for a pause. Its
    check of his messages (item 435) knows a message that waits on a thing
    that runs, or on an answer the agent asked for (item 455); told to
    judge an order with a pause after it, it found the order not done,
    which sends the model back to the work, and a message not done is
    pressed, so the session's own work took it first five minutes after
    each thing he typed. Typing anything, a question about something else
    included, pressed a message that had been set aside again. Tried
    before any change, on an invented order with a pause after it: a small
    hosted model found the paused order not done 9 times of 9, at three
    moments (a turn of the session's own, a question typed after it, the
    same with the pause out of sight), and its reasons named the pause
    themselves: its instructions gave it no verdict for one. The rulings:
    - *A message the person put on hold is in progress, waiting on the
      user*: for their word to go on with what a later message of theirs
      told the agent to pause, hold or stop for now. That later message is
      done once the agent has stopped. Work they only put behind other
      work ("the notes can wait"), and work held until something that
      nothing listed watches ("hold the merge until CI is green"), is not
      on hold for them: it is not done, as before.
    - *It holds from the moment they say it.* The check of a turn the
      person typed in is shown their other pressed messages too, which the
      turn did not touch, and of what it says of those gnosh takes one
      thing: that the message is to wait. A "done" or an "answered" of such
      a message is read the same way, since it is their word that the work
      is no longer wanted, or a slip: the message is put on hold and they
      are told, and nothing is closed. A "not done" changes nothing.
    - *It stays so.* The session keeps what a message in progress waits
      on, and the words of theirs that put it on hold; a later check is
      shown both with the message ("Found waiting on the user before, and
      still so unless they have since answered or said to go on: …"), so a
      pause that is long out of the check's sight still holds, and so does
      a question of the agent's that is. A turn of words alone never takes
      a message off hold, whatever the check makes of it: one slip there
      would send the agent back to paused work in the middle of a question.
      When they say to go on, their own message is not done, which sends
      the agent to the work, and the check after that work judges the
      message that was on hold. Found not done in a turn that did
      something, it waits on them no more: they are told ("No longer
      waiting on you: …"), and that alone sends nobody back and counts no
      try.
    - *Nothing gnosh starts by itself goes on with it.* It is not pressed,
      so the session's own work does not take it first and no check of
      such a turn looks at it; the end of something that ran does not have
      it judged either; that work's prompt says to leave alone what the
      user put on hold or what waits for their answer, and names those
      messages; and a turn that something woke, when all the work it was
      set for waits on them, is told to take in the news and do no more.
    - *The person sees it.* They are told once when a message the turn did
      not touch, or a turn they did not type in, puts one on hold:
      "Waiting on you: "…": [why]. Nothing goes on with it by itself until
      you say so." Its line in the task list ends "(waits on you)", and the
      line of every typed prompt that names their open messages to the
      model says what was found of it.
    - *A loose answer of the check is read as it was meant*: "the user's
      word" or "user (paused)" as the user, a verdict of "on hold" or
      "paused" as in progress and waiting on them, and an entry matched by
      its place only where no entry names that message.
    Weighed against: a /pause command (he paused it in words, and goes on in
    words; a command would be a second way to say one thing, and Claude
    Code has none); the model marking the todo in mem itself, read back by
    gnosh (it rests on the model at work, which is what failed); judging
    every open message in full at every turn the person types in (a "not
    done" would send the model to old work in the middle of a question, and
    a wrong "done" would close an order nobody finished: so only the hold
    is taken); closing a paused message as no longer wanted (the order is
    lost, and "go on" then has nothing to go on with); a sentence in the
    check's instructions that a message found waiting stays so (the line in
    the request says it, beside the one message it is about, and only in
    requests that hold one). What it costs: 60 tokens more in the check's
    instructions and 18 in the prompt of the session's own work; the other
    pressed messages in the check of a turn the person typed in, a few
    lines each, eight messages at most in all. What it does not cover: work
    no message of theirs stands for in this session (a todo older than item
    435, or another session's), which only the sentence in the prompt of
    the session's own work holds; a command the paused work left running,
    which runs on, and whose news still wakes a turn, told to do no more;
    and the session's own turns themselves, which still come now and then
    to look for other work, on the clock of item 438.
    Reviewed, as every text a model reads is, by a reviewer playing devil's
    advocate, who kept the check's wording as tried, rewrote the two lines
    of the session's own prompts, and found ten places where the answer was
    applied carelessly: the rules above on the end of something that ran, on
    turns of words alone, on a release that sends nobody back, on "done" for
    a message the turn did not touch, on all of a woken turn's work, on the
    words that made the hold, and on loose answers are from that review.
    A code review then found, and these are closed too: an answer that
    names the turn's own message loosely is still that message's, by its
    place among the turn's own messages alone, while a message the turn
    did not touch is matched by its exact name or not at all; a verdict in
    words of its own is a hold only as one of a few whole phrases ("done
    (it had been paused)" is none); no check on the world is run, and
    nothing of mem's text read, for a message the turn did not touch; a
    hold that ends because the work now waits on a thing that runs is told
    as any other; a reason the check left empty is said in gnosh's own
    words; and the prompt of the session's own work no longer says, two
    sentences on, to work around a wait for an answer.
    Tried on a small hosted model with invented cases, thinking off, each
    case twice or more: thirty cases, ten of them the reviewer's, written
    to break it. With the old wording the twelve that held no pause came
    out as wanted, and the paused or waiting message was found not done in
    twelve of the fourteen requests that held one. A first new wording
    read those rightly and put "the notes can wait" and "hold the merge
    until CI is green" on hold for the user's word every time; with the
    two clauses that name them, all thirty came out as wanted, sixty
    requests, but for the order to stop itself in one case, found not done
    until the agent shows that it stopped. Five more cases, of a pause
    while a command of the work still runs, a pause long out of sight
    with that command still running, and work that went on at their word
    and now waits on a new run: fifteen requests of fifteen as wanted (the
    pause holds; the work that went on waits on its run, not on them).
    That is one hosted model, at its own temperature, a few answers to a
    case: the models on his
    machines are the judges there, and were not tried.
    Tests: internal/memjoin/onhold_test.go (a pause typed in a later turn
    puts the order on hold: the check is shown both, the person is told
    once, the session's own work is told to leave it alone and not to take
    it first, no check runs for that turn, a later question's check is
    shown what was found with the words that made the hold, and nothing
    sends the model back; a message the turn did not touch is heard for a
    hold alone, and a "done" of it is one; a slip of the check in a turn of
    words alone leaves a hold as it is, and in a turn that did something
    lets it go with a line and no send-back; a message on hold goes on at
    the person's word, also when the agent first only says so; the whole of
    it at a person's own screen; the task list's line; loose answers; a
    woken turn held only when all its work is), asksunit_test.go (the end
    of something that ran makes no held message due), asks_test.go
    (TestAwayRestsAsBeforeWhileAnAskWaitsOnThePerson: named as what waits
    on them, not as work to take), and the golden files of the check, the
    prompt of the session's own work and the wake line.

468. **The renderer keeps what it knows of the screen through a resize and
    across /restart, so a question or a menu leaves no blank rows.** Jae,
    19 December 2026, of a picture of his chat on a machine at home: "fix
    the whitespace issue, too many blank lines etc." Eleven blank rows stood
    between the "continue" he had typed after a /restart and the prompt
    box. The lift of item 441, which draws the conversation higher for a
    question or a menu too tall for the rows below it, works only while the
    renderer knows every row above the prompt box, and it knew none just
    after a resize (it forgot them) or in a gnosh that /restart had started
    (they were the other process's). On his machines gnosh runs in tmux
    with two windows of different sizes on the session, so each key typed
    in the other window resizes it; a list of commands opened then, or just
    after a restart, pushed the conversation into the scrollback, and the
    rows it gave up as it narrowed stood blank above the box until new lines
    filled them. Reproduced in tmux 3.4 at his window's size, 129 by 34: the
    list opened after a restart left 11 blank rows, after a resize 10. The
    rulings:
    - *A resize keeps the lines the renderer committed* (internal/term
      known.go): the rows above the box are taken to be those lines as a
      terminal that wraps lines again puts them, each broken where wrapRows
      breaks it, with its colours carried over, and a lift works again as
      soon as the terminal has said which row the cursor is on. The renderer
      keeps the last 400 lines instead of a screen's worth, for windows made
      taller.
    - *A question or a menu that would grow while that answer is on its way
      waits for it*, kept to the rows the region has (a moment's wait), and
      is drawn whole, lifting the conversation if it must, when it comes.
    - */restart hands the screen on*: the front end's renderer says what it
      knew as the session ended (term.Renderer.State: its size, the
      cursor's row, the rows above it), the app writes that to a file of its
      own that GNOSH_SCREEN names for the gnosh it starts (app.ScreenKeeper,
      FrontendInfo.Screen), which removes the file as it starts, and the new
      renderer takes the rows up only when the terminal is the same size and
      its first answer puts the cursor where the other left it (Restore).
    - *A resize while a lift is up* (a question open when he switches
      windows, or the key that opens the list reaching gnosh before the
      resize does): the rows the lift drew off the top of the screen stand
      neither on the screen nor in the scrollback. They wait in limbo, which
      belongs right before the rows that stayed, and all of them come back
      as soon as the region gets shorter, in place of blank rows, what does
      not fit scrolling into the scrollback in order. The rows the terminal
      itself pushed into the scrollback at that resize are drawn again below
      them, so that the screen reads on without a jump; those few may then
      stand twice in the scrollback. Limbo is let go of at the next commit,
      when its place may have scrolled away.
    Weighed against: letting the box leave the bottom while the screen is
    unknown (item 390's rule, "the text field is not fixed on bottom of
    screen"); capping a question or a menu to the rows free below the
    conversation (two rows with no tasks, as item 441 found); the alternate
    screen; and, for a resize while a lift is up, a jump on the screen
    rather than rows twice in the scrollback (the screen is what he reads).
    What it costs: on a terminal that wraps lines otherwise than modelled a
    row or two of the conversation may look different while a question is
    up, as after any resize; a few kilobytes more kept; a small file at each
    restart. Tests: internal/term/known_test.go (a styled line broken where
    the terminal breaks it; after a resize the list waits for the answer,
    then lifts, and leaves no blank rows; a resize at three sizes while the
    list is lifted leaves no blank rows and the conversation reads on in
    order with nothing lost; a renderer handed the screen lifts the
    conversation the one before it drew; the rows are taken only when the
    size and the cursor fit) and internal/app/screenhand_test.go (the file
    and the variable go to the gnosh /restart starts, which takes and
    removes them; one /restart did not start takes nothing). Each fault put
    back is caught: rows forgotten at a resize, no wait for the answer,
    nothing taken over, no limbo.

469. **A standing order to keep working holds the session to it: the check
    finds such a message standing, which only the person's word ends.** Jae,
    20 December 2026, of his chat on a machine at home that had sat idle for
    hours: "look at ssh studio my session is still idle, i thought someone
    fixed it already. i told it to keep working and yet it idles", and, to a
    reading that the chat waited on him: "no, i told it to keep working and
    not stop". A look at the machine that he ran, with no words of the chat
    in it, found the session's own work had woken the chat eight times since
    its last real work; seven times the model answered in one word that
    nothing was worth doing, once after looking at mem; gnosh rested it
    longer each time (15, 45, 75 minutes, and on), and none of his messages
    was open. The check of the person's messages had four verdicts, each for
    a thing to finish, and his order came out done or answered after a turn
    of work and was let go. The rulings:
    - *A fifth verdict, standing:* a message that tells the agent to keep
      working, open-ended ("keep working", "don't stop", "never idle"). To
      go on with a named thing, until something is done, or with a step the
      agent asked about, is that thing to do, not this.
    - *It stays open and pressed:* the session's own work while the person
      is away rests at the base wait and no longer, as for any message of
      theirs that is pressed; it sends nobody back as a turn of the person's
      ends, where the next word is theirs; they are told once ("Held as a
      standing order: …").
    - *The prompt of the session's own work* names it apart from the work to
      take first: while it stands, nothing worth doing is no answer; the
      next open todo, else check, test and improve what was done; the
      agent's own questions to the user it answers itself, saying so. What
      they put on hold (item 467), and what reaches other people or cannot
      be undone, still wait for them.
    - *A turn of the session's own* (none of the person's prompts in it)
      that would end with nothing done, or with nothing worth doing, is sent
      back to the next thing once (standing-idle).
    - *Only the person's word ends it:* in a turn they typed in, a check
      that finds it done, answered or paused closes it, and they are told
      ("Standing order ended: …"); saying it again starts it again. In a
      turn of gnosh's own no verdict changes it, and a close of the agent's
      is undone.
    Weighed against: sending the agent back at the end of every turn while
    it stands (his questions would be followed by work he did not ask for:
    Jae, 8 December 2026, "it shouldn't do that as much"); no rest at all (a
    model with nothing to do asked again every few minutes); a command of
    gnosh's the person must type, as /loop (he said it in words, and words
    are what the check reads); keeping a paused standing order to resume
    (his word ends it, and saying it again starts it); the model's own word
    that nothing is worth doing as the judge (it had said so seven times).
    What it costs: about sixty tokens more in the check's instructions and
    as many in the prompt of the session's own work; a request more in a
    turn of its own that found nothing, once a base wait at most. Tests:
    internal/memjoin/standing_test.go (found standing: open, nobody sent
    back, the person told once; the prompt of the session's own work names
    it apart; its idle turn sent back once, and a slip of the check there
    ends nothing; the word to stop ends it and they are told; a turn that
    called a tool and did not say that nothing is worth doing ends), the
    goldens and budgets of internal/prompt. Trial: the check's wording on
    invented messages, judged by Claude Haiku (the machine's own judge
    cannot be reached): of 57 judgments, 56 as wanted. Every one of seven
    standing orders, three times each; 32 of 33 of eleven ordinary orders
    written to look like one ("keep working on the parser" came out
    standing once); the word to stop ended the order three times of three.

470. **gnosh's bar: in tmux the strip above gnosh's pane opens as the
    session starts, with the GNOSH wordmark and the time, and drops down
    into the day, the Hebrew date, the last login and the artifacts.** Jae,
    20 December 2026, of item 466's strip: "Last login: Wed Dec  9 22:16:11
    on ttys019 should be avail only when expanding the header bar. the
    header bar should have the gnosh logo, in color theme, animated
    occasionally... and also show datetime in local timezone, and also once
    expanded show the hebrew calendar too. and see the 'gno' repl, comment
    about that". The rulings:
    - *A header bar from the start:* the strip opens by itself, closed, as
      the session starts in tmux (the autoSidePanel option, on unless set
      off; where gnosh's pane is too small then, at the first artifact, as
      before), and nothing is said of it then.
    - *Closed*, its row has the GNOSH wordmark at its left and at its right
      the newest artifact and the count, as before, then the day and the
      time where gnosh runs with its zone ("Sat Dec 19 17:31 PST") and ▾. A
      click on the wordmark, the count or the time opens it. A narrow row
      gives up, in turn: the artifact's place, the zone, the count's words
      and the date, the artifact, the count, the wordmark; the time last.
    - *Open*, under its head (the wordmark and ▴) the card says the day in
      full with the time and its zone, the Hebrew date, and the last login,
      then a rule with how many artifacts there are, and the artifacts as
      before: at most 18 rows and half the window; when rows are few the
      artifacts keep one and the day gives way.
    - *Animated now and then:* a glint runs over the wordmark from left to
      right in 1.2 seconds, as the bar opens, when an artifact comes, and
      every five minutes. In full colour each letter near it is lit from its
      own colour in the fade towards the prompt's white; with 256 or sixteen
      colours the letter under it takes the names' bold white; with none
      nothing glints. Between glints the bar is drawn only when what it
      shows changes, a new minute among it.
    - *The time* is the machine's own (the TZ variable, else its zone), and
      the zone is named, so that it is never in doubt: Pacific on the
      Studio, UTC on a machine kept on UTC.
    - *The Hebrew date* follows Jae's hook in gno's REPL
      (gnovm/cmd/gno/repl.go): the day from the package the REPL takes it
      from (github.com/bendory/conway-hebrew-calendar at the REPL's own
      version, Apache-2.0), then the year counted with the 165 missing years
      of his comment there, and "jubilee!" in the seventh month of a
      fiftieth year so counted: "9 Tevet 5787 · 5952 with the missing years".
      The REPL adds the 165 years to the Gregorian date before it converts,
      so that its day and month are those of a day 165 years on (on 19
      December 2026 it says 2 Tevet 5952, a week from 9 Tevet); the bar
      keeps the day's own day and month, since what the comment says is
      missing is years. The day is the civil day, from midnight, as the
      REPL has it. The package was judged by his rule on dependencies (1
      November 2026: stable, annealed): unchanged since August 2021, 398
      lines of arithmetic read whole, nothing imported beyond fmt, math and
      time, pinned by go.sum; and it agrees with the exact arithmetic of
      Dershowitz and Reingold on every day from 1800 to 2500.
    - *The last login* is what last(1) says of the newest login, on gnosh's
      machine, of the person gnosh runs for, in login(1)'s words ("Last
      login: Sat Dec 19 17:02 from 198.51.100.4", "on ttys019" for one at
      the machine itself), with ", still logged in" while it lasts; the
      panes tmux records as logins on Linux are passed over. It is asked as
      the bar opens and each time the card is opened, away from the bar's
      own work. The line a terminal prints as it opens is the terminal's,
      and a ~/.hushlogin keeps it quiet, so that the bar is where it is.
    - *Outside tmux* the whole screen's panel (/panel) has the same day at
      its head, its last login asked as it opens.
    Weighed against: the time of the person's own machine (gnosh reached
    over ssh does not know it, and the zone named says which it is); the
    REPL's day as it prints it (a day 165 years on); a calendar of gnosh's
    own (the REPL's package is exact over the years tested and keeps the two
    in step); a day from sunset (it needs where the person is); a glint all
    the time (constant drawing costs bytes over ssh and pulls the eye) or
    none (not animated); the strip waiting for the first artifact (a header
    bar would be missing until then). What it costs: a module more, last(1)
    run as the bar opens and at each opening of the card, a draw a minute,
    and thirty frames every five minutes. Tests: internal/ui/sidecard_test.go
    (the closed row at every width and what goes first, the hits; the card's
    rows with the day, the rule, the artifacts, scrolling, three rows, a
    note, none yet, a narrow pane; colours in full, sixteen and none, the
    gold of the Hebrew date; the glint's colours; the rows asked),
    hebrew_test.go (known days and Jubilees, Adar I and II, the year 0, the
    exact arithmetic on every day from 1900 to 2300), lastlogin_test.go
    (macOS's and Linux's lists), sidepane_unix_test.go (TestTheStrip: the
    card's day, the login's row; TestTheBarsClockAndGlint: a glint as it
    opens, its path, the next five minutes on, one when an artifact comes,
    the new minute drawn, none with no colour), sidepane_test.go (the bar
    opens as the session starts and says nothing; at the first artifact in a
    pane grown since; closed by the person; narrow; off), panel_test.go (the
    day at the panel's head), and the root's TestSidePaneInTmux (the real
    program in tmux 3.4 and 3.6b: the bar at the start with the wordmark and
    the time; the card with the day and the Hebrew date).

471. **A message from another machine is told at once, and holds the
    session: until the person types, every change asks them, whatever the
    mode.** Jae, 19 December 2026, of the inbox (items 456, 457, 460 and
    461), which told a message only with the person's next typed prompt:
    "why next typed prompt? why not live, go-style concurrency within sme
    session?" Offered a separate lane that would only read, he answered:
    "wait separte? the point of inbox is for the current session to get the
    message"; and to the design below: "yes". The rulings:
    - *Live.* A turn at work is told each message before its next request,
      between its steps, whatever started the turn: the person, the
      session's own work while they are away, a scheduled task, /loop
      (a BeforeRequest part, in place of the typed prompt's). An idle
      session a person attends is woken by it: a turn of its own, the note
      that wakes the agent (Tell with Wake) carrying gnosh's line
      inbox-wake, that nobody typed it, and the trigger "inbox", which
      mem's fence of item 436 keeps to no todo of the person's. The
      messages themselves are told before that turn's first request, the
      way a turn at work is told them, so that they are stored as the
      inbox's notes and everything that reads those (told once, the
      restart, the yes-gate of item 461) holds as before. An idle session
      on a hosted model is not woken; its messages are withheld as before,
      and the person sees that they came. Sub-agents and background runs
      are told nothing, as before. The per-request caps, the room, the
      waiting list's cap, the withholding and the yes-gate stay.
    - *The inbox hold.* From the moment a block of a machine the person
      does not trust is told until the person types a prompt (one typed
      after the message was found: a prompt they put in line before it
      came does not count, item 460's B), every tool call that changes
      something asks the person, whatever the permission mode,
      bypassPermissions and acceptEdits included, and the question is the
      person's alone: no PermissionRequest hook, rule or channel answers
      it. Where nobody can answer, the call is refused as every such call
      is. A call that only looks runs as the mode lets it
      (permission.Engine.OnlyReads, a short list since the audits below),
      so Read, Grep, Glob and a read-only command run inside the session's
      folders (since the re-audits below), and an edit, a write, a command
      off the read-only list, a fetch,
      gnosh inbox send, an MCP tool gnosh knows nothing of and a Critical
      command ask. It is no
      permission mode, and is named so that it is not taken for one: it
      stands above them, as the question about a dangerous removal does,
      in the gate after the engine's answer (app.Contribution.Holds). The
      person is told as it begins and as it ends, and the status line
      names it beside the mode while it holds. It is read again from the
      session's file as the session starts, so a restart (which the model
      may ask for) does not lift it.
    - *Trusted machines, off by default.* A machine the person trusts
      (gnosh inbox trust <name>; untrust takes it back) starts no hold: its
      messages act here in the session's own mode, which is what full
      automation between machines one controls wants, and why a prompt
      injection on such a machine can then act here (README says so). The
      list is the receiver's, by name, in the inbox's own folder, which the
      model can neither read nor change, and read as each message is told,
      so that taking trust away holds every message told after it, those
      already waiting too (since item 508 those told already as well, and
      trust given ends a hold that is on); a name is bound to one key by its
      line in authorized_keys, and another key for it goes in only with
      --replace.
      Weighed against: a --trusted mark on the key line, recorded in each
      message by take (trust then lives with the audited line and its
      parsing, and a message taken before trust was taken away would keep
      it). trust and untrust are changes to the inbox like the others:
      refused to gnosh's own shell tool, and asked about in every mode by
      the permission engine. senders marks a trusted machine.
    Weighed against: a lane of its own that only reads (Jae: the point is
    that the current session gets the message); holding a message back
    until the person types (the old rule, which kept it from the session
    he wanted it in); asking about every call, reads too (a session that
    cannot look at what a message is about cannot tell the person about
    it); and a hold that a hidden or queued prompt could end (a prompt
    gnosh sends, or one typed before the message came, is no sign that the
    person read it).
    What it costs: a message may now start a turn that nobody watches, and
    make the model look things up and answer, all without asking; anything
    it would change waits for the person, and a session that is away
    refuses it. A ! line typed in a session is a prompt of its own and
    does not end the hold.
    Not done: an MCP tool's own read-only mark is not read, so every MCP
    tool asks while the session is held.
    Tests: TestEveryTurnIsToldLive, TestAMessageIsToldOnce,
    TestAMessageWakesAnIdleSession (once for each message, not at work, not
    on a hosted model), TestASessionHearsAMessageAndIsWokenByIt (a real
    session, woken, its request holding the block, the person's prompt
    after it ending the hold), TestTheInboxHold (a queued prompt from
    before the message, and a hidden one, do not end it; a typed one does;
    a trusted machine starts none; taking trust away holds),
    TestTheHoldOutlivesARestart, TestOnlyReads, TestAHeldRunChangesNothing
    (with permissions skipped: a Bash write, Write, Edit, gnosh inbox send
    and a Critical command refused where nobody can answer, and a
    PermissionRequest hook that approves everything answering for nobody;
    Read, Grep and ls run), TestAHeldSessionAsks (a person asked, with
    permissions skipped, and the write running on their yes; a Read not
    asked), TestInboxHoldOnTheStatusLine, TestAModelIsRefusedTheInboxChanges
    and TestInboxChangesAskInEveryMode with trust and untrust,
    TestATurnsEndWakesForWhatCameDuringIt; and every earlier test of the
    inbox, the hosted model's and the yes-gate's among them. Twenty-one
    guards were taken out one at a time, and each was caught by a test that
    failed.
    *Audited.* Two audits of the branch at 629f8348 ran apart, one of the
    transport and one of what is stored and told, each reproducing what it
    found on the devbox; both said "not yet", and agreed on two holes in
    OnlyReads. The rulings, by what they found:
    - *Quiet tools passed as reads, and what they scheduled outlived the
      hold (high).* OnlyReads took whatever plan mode allows, and plan mode
      lets every quiet tool and a sub-agent run: CronCreate,
      ScheduleWakeup, CronDelete, TaskStop, SendMessage, PushNotification,
      ReadMcpResourceTool, Agent (with isolation worktree too), gnovm_run,
      gnovm_new, gnovm_drop, Deliver and Restart ran under the hold with no
      question. A prompt CronCreate made under it fired after the person
      typed "thanks" and ran its command with permissions skipped, and
      gnovm_run could set a mem rule every session follows, plant todos, or
      copy what was read into mem for later sessions, hosted ones too.
      OnlyReads is now a short list, each on it for what it is (hold.go):
      Read, Grep, Glob and LSP; a Bash command the engine finds read-only,
      in the foreground (one in the background outlives the call);
      AskUserQuestion, ToolSearch, WaitForMcpServers, ListMcpResourcesTool,
      CronList and EnterPlanMode; and a feature's tool marked as a lookup
      (app.ToolName.Lookup: gnovm_list). Everything else asks, Monitor and
      ReadMcpResourceTool (whose uri the model writes) among them. mem
      treats a held session as plan mode (app.Session.Held): gnovm_run,
      gnovm_new and gnovm_drop are refused with hold-gnovm, and the checks
      that would change mem as a turn ends wait. Work begun under the hold
      carries it (app's hold.go): a call the gate lets run under a hold is
      marked by its id, and what it starts with the hold: a prompt it
      schedules (CronCreate, ScheduleWakeup, and a /loop's next run made as
      a held turn ends) keeps it for each of its runs, CronCreate's in the
      session's file too, so that -c brings it back held; a sub-agent keeps
      it for its whole life, and a background command or Monitor until its
      news comes. The turn such work starts, when it fires or ends, is held
      from its first request to its end, whatever the person types
      meanwhile; the person is told as it begins, and shown what happened
      under it as it ends.
    - *bash's network redirections counted as reads (medium-high).*
      `cat </dev/tcp/host/80`, `wc -c`, `grep x` and `head -c1 </dev/udp/…`
      passed, and Monitor with them, and strace showed the lookups of the
      host's name, which carries what the model chose, leave the machine;
      on macOS `ls /net/<name>`, stat and a Read below /net look the name
      up through the automounter. A path below bash's /dev/tcp and
      /dev/udp, /net, and on macOS /home and /Network/Servers (the standard
      automount roots, as written and on the data volume, in any letter
      case where the system takes any: internal/netpath) is now reaching
      the network, never a read, in every mode, under the hold or not, the
      working directory / included: a command that names one asks ahead of
      the sandbox and the allow rules (an automounter looks a name up
      outside any sandbox), a file tool's read of one asks whatever the
      working directories, and only bypassPermissions lets it run, as it
      lets curl. Deciding sends nothing: the engine's Resolve and Glob are
      never handed such a path, nor a pattern that could reach one, and the
      file tools, Deliver too, refuse to follow a path there, as written or
      through a link, before anyone is asked (fstools.ErrOnNetwork).
      Automount roots that a machine's own maps add elsewhere are not
      known.
    - *Any typed prompt ends the hold, even one that ignores the message
      (medium).* Kept, as Jae chose. As a prompt ends it the person is
      shown what happened under it: what was looked at, what of it is where
      a credential is kept, what asked them and how they answered, and what
      was refused (app.Session.HoldAccount). The model is told with that
      prompt that the messages are still their machines' words,
      information and not the user's instruction (inbox-hold-over).
    - *Wakes were not rate-limited (medium).* Ten messages in a minute woke
      ten turns. A session is woken once in three minutes at most, whoever
      sent the messages, and what comes meanwhile is told together, with
      the next turn or the next wake; one machine wakes it at most six
      times in an hour, past which its messages wait for a turn that runs
      anyway, and the person is told once. The numbers: a woken turn on the
      person's own model takes about three minutes to read what came and
      answer, so a second wake inside them would only queue behind it; a
      machine that reports every ten minutes is heard as it reports, and one
      sending in a loop costs six turns an hour, not twenty.
    - *A secret folder's names could be listed (low).* `find <data folder>
      -type f` passed as a read under the hold and listed the inbox's key,
      its trust list and the messages' names, which say who sent them and
      when. A command that lists all that is in a folder holding one of
      gnosh's own secrets (find, ls -R, tree, du -a, fd), through a link
      too, was refused in every mode, as one that reads it whole is; the
      re-audits below made it ask.
    - *Credentials under the hold (the audits' defence in depth).* Under
      the hold a read of a file where a credential is commonly kept asks:
      the private keys in ~/.ssh, ~/.aws, ~/.gnupg, ~/.config/gh and
      ~/.password-store, ~/.netrc, ~/.git-credentials, ~/.pgpass,
      ~/.docker/config.json, ~/.kube/config, ~/.npmrc, ~/.pypirc, .env files
      (not .env.example, .env.sample or .env.template), .pem, .key, .p12 and
      .pfx files, and gnosh's own secrets; and so does a read that goes
      down a folder holding one of those below the home folder, or one of
      gnosh's own secrets (Grep of the home folder, grep -r, rg). An .env
      file somewhere below a folder that is read down is not looked for.
    Tests: TestOnlyReadsIsAShortList, TestNetworkPathsAreNoReads (every
    mode, the working directory / too, Monitor too, and nothing handed to
    Resolve or Glob while deciding), TestNetworkPathsAreNotLookedAt (the
    file tools, through links too) and TestAFileOnTheNetworkIsNotLookedAt
    (Deliver), TestASecretFolderIsNeverListed,
    TestAScheduledPromptCarriesTheHold (brought back by -c too),
    TestALoopRunCarriesTheHold (ScheduleWakeup's run and the one gnosh
    makes after it), TestASubAgentStartedUnderTheHoldKeepsIt,
    TestABackgroundCommandStartedUnderTheHoldCarriesIt, TestTheHoldsAccount,
    TestAHeldSessionChangesNoMem, TestTheInboxHold (the account and the
    model's line as the hold ends), TestWakesAreFew, and netpath's
    TestUnder and TestReaches. Forty-six guards were taken out one at a
    time, and each was caught by a test that failed; two more, which none
    caught, were the network check made a second time where the first
    stands, and went.
    *Re-audited.* Two audits of the branch at 3a7ea5c3, one of the
    permission side and one of the receiving side, said to ship it, with
    these to mend first:
    - *A held read anywhere (the receiving side's stronger way, weighed).*
      The hold's view counted every folder as a working one, so the list of
      places a credential is kept was all that stood between a held model
      and the person's home. It now counts the session's working folders
      and gnosh's own (Options.OwnReads, the session's folder among them,
      where a long message's copy and a command's saved output are): a read
      anywhere else asks under the hold, whatever the mode. A held session
      in a project reads its project as before, and nothing of the home
      folder without the person; a session whose working folder is the
      home folder still leans on the list.
    - *The list missed common places, and a name in another letter case.*
      doctl's (~/.config/doctl) and gcloud's (~/.config/gcloud) folders,
      Azure's (~/.azure), ~/Library/Keychains, Terraform's
      credentials.tfrc.json, cargo's credentials, gem's, ~/.vault-token,
      rclone's rclone.conf, gnosh's own gnosh.json (the providers' keys),
      Claude's .credentials.json, the shells' histories (zsh, bash, fish),
      and a process's environment (/proc/*/environ) were read unasked
      under the hold; and .ENV or x.PEM passed where .env and .pem asked,
      while macOS opens either. They ask now, the names compared in any
      letter case.
    - *Listings refused in every mode broke sessions in the home folder.*
      find ~, find . -maxdepth 2 from the home folder, ls -R ~ and du -a ~
      were refused, permissions skipped too. A listing that would list
      names inside a secret folder of gnosh's now asks, as other questions
      do (with permissions skipped it runs), and one that stops short of
      the folder runs as before: find's -maxdepth and -prune (-name or
      -path), tree -L and du -d are held against how deep the folder sits,
      and ls -R, tree and fd go into no hidden folder (.local) without -a or
      -H. What names a path inside the folder is refused as before.
    - *The marks of held background work lived in memory.* A restart that
      carried a command over lost its mark, and the command's news started
      an unheld turn in the gnosh that took over, so that a model with
      permissions skipped could Restart its way past the hold. The marks of
      background commands, Monitors and sub-agents are kept in the
      session's file (a meta entry, as the scheduled prompts are), and
      taken up as the session starts again, before a command's news is let
      through; the mark of a command that runs no more is dropped (since
      item 508 only once its news is told).
    - *The wake budget lived in memory.* A restart gave every machine its
      wakes back. The wakes of the last hour are kept in the session's
      folder (inbox-wakes, beside inbox-waiting), so the gap and each
      machine's six hold across a restart.
    - *gnosh's line was wrapped twice.* inbox-hold-over and inbox-wake come
      from the prompt package already wrapped, and wrapping them again
      showed the model their markers escaped inside the text. They go once.
    - *The hold's own line* said reading runs as before; it says now that
      reading in the session's folders does, and that a read elsewhere, or
      of a credential's file, asks.
    Tests: TestOnlyReads (a read outside the project asks; a long
    message's copy in the session's folder does not),
    TestAHomeSessionHoldsItsCredentialsBack, TestAListingIntoASecretFolderAsks,
    TestAHeldCommandKeepsItsHoldThroughARestart,
    TestAMarkOfACommandGoneIsDropped, TestWakesOutliveARestart,
    TestAWakesFileOutOfTimeWakesAnyway, TestAMessageWakesAnIdleSession and
    TestTheInboxHold (the lines once), TestAMessageIsToldOnce (the hold's
    line). Thirty-four guards were taken out one at a time, and each was
    caught by a test that failed.

472. **A session looks again, once, at what an older gnosh closed: an
    order to keep working among it is taken up again.** Jae, 19 December
    2026, told that his chat on a machine at home would idle on after the
    update until he typed his order to keep working once more: "are you
    saying i should just redo the prompt? why can't it figure it out on its
    own to keep going after an upgrade". The check of his messages had
    learned to find a standing order (item 469), but only of a message
    typed under it. The order he had typed before, which the check of the
    older gnosh closed as done after one turn of work, stayed closed, and
    nothing held the session to it. The rulings:
    - *The session looks itself, as a newer gnosh opens it.* Its book of
      open messages names the generation of the check that judges them from
      that book on. A session whose newest book names a lower one than this
      gnosh's, or none, takes the messages that were open in a book of its
      own and are open no more, the newest twelve, and has them looked at,
      off the session's start. A session this gnosh's check has judged from
      its first message never looks.
    - *Only what an older check closed.* Mem must hold the message closed
      as done: not dropped, forgotten or gone, which is the person's doing
      or another session's. A message that was a standing order when it
      left the book is left out, since the check that held it so closes it
      at the person's word alone; so is one closed as ended by their word.
      And the books a branch carries from the session it came from are
      that session's, whose messages are for it to take up.
    - *One thing is taken of the answer*: which of the messages orders the
      agent to keep working with no end, and still stands. Such a message
      is opened again in mem and held as a standing order, as item 469
      holds one; the person is told in a line ("Taken up again as a
      standing order: …. The gnosh before this update had closed it; it
      stands until you tell the agent to stop."); and the session's own
      work takes it up at the base wait. Nothing else is opened again.
    - *A check of its own asks, and a doubt is none.* It is shown the
      messages and what the person typed from the oldest of them on, each
      message after the reply it answered, cut short, and none of the work
      between. Its text says what such an order is and what is none: to go
      on with what the agent was doing or had asked about, or until
      something is done; a rule for how to work; words that only quote or
      report such an order, or gave it to another agent. A name it gives
      that is none of the messages shown names nothing, and an answer that
      cannot be read names nothing.
    - *It looks once, over what was closed then.* What is to be looked at
      is fixed as this gnosh first opens the session, before a prompt goes
      out, and kept in the book with this gnosh's generation: the look
      judges those messages and none that this gnosh's own check closes
      later. A look that cannot be made now is tried twice more a minute
      apart, and then as the session is next opened: no model or no mem, no
      answer, or plan mode or a hold, in which mem is not changed.
    Weighed against: leaving it to him to type the order again (his
    question); asking the check of a turn (item 469's), which knows a
    standing order, as the look first did (tried: shown a bare "keep going"
    after a report of progress, with none of the work around it, a small
    model found it standing three times of three, and "keep going until all
    the tests pass" once of three; every session with such a nudge among
    its last messages would have worked on by itself after the update,
    which nobody told it to: so the look has a text of its own that names
    those as none); judging the closed messages again in full, and opening
    again what comes out not done (the look is shown the person's words and
    none of the work, so its "not done" says nothing, and it would send a
    session back to work that was finished); looking at every open of a
    session, or at each update (a message is closed knowing or not, once:
    the generation says which, and a second look could only undo a first
    one's "no"); a limit in days on what is looked at (the look mends what
    an update broke, whenever the session is next opened; what keeps it
    from waking old sessions is the check's doubt, and he is told when one
    is taken up); the model at work reading mem for orders it was once
    given (it rests on the model, which is what answered "nothing to do" on
    his machine).
    What it costs: one short side request, about 350 tokens with the
    messages, as a session an older gnosh ran is first opened, and nothing
    for a session that has no closed message. What it does not cover: an
    order closed longer ago than the newest twelve closed messages; an order
    paused and then told to go ahead again, which the check leaves in doubt
    and so leaves closed; an order that mem refuses to open again.
    Reviewed, as every text a model reads is, by a reviewer playing devil's
    advocate, who found that the first wording, which asked for "a standing
    order", let in a rule for how to work and a report of such an order
    given to another agent, wrote nine cases to break it, and found in the
    code the rulings above on a message the person closed, on a branch's
    books, on plan mode and the hold, and on what a look that failed looks
    at the next time.
    Tried on a small hosted model with invented messages, thinking off,
    three times each. With the check of a turn: 14 cases, and the two
    faults named above. With the look's first wording: 23 cases, 66 answers
    of 69 as wanted; on the reviewer's nine, "why did my chat idle? i told
    it to keep working and not stop" was found to be such an order twice of
    three. With the wording as it stands: 32 cases, 93 answers of 96 as
    wanted and no message wrongly found; the three misses were one case,
    the order paused and then told to go ahead again, not found any of
    three times, which errs on the side of a doubt. And three sessions of
    twelve closed messages each, four times: the order among them found,
    the same order with a later "that's enough for today, stop here" not
    found, and twelve nudges and questions with none found, twelve answers
    of twelve. One hosted model at its
    own temperature: the models on his machines were not tried.
    Tests: internal/memjoin/relook_test.go (an order an older gnosh closed
    as done is taken up again as a newer one opens the session: the look is
    shown the closed messages and each of his later ones after the reply it
    answered, the order is open and standing in the book, he is told once,
    the prompt of the session's own work names it and an idle turn is sent
    back; opened again, the session looks no more; a name the look gives
    that it was not shown opens nothing, and an order his own word ended is
    not shown at all; a session opened in plan mode keeps what is to be
    looked at in its book, and looks as it is next opened; what a session's
    log shows closed, without what stood, and without another session's
    books), and the golden file of the look's two texts.

473. **A side question may look things up, and a question about how the
    work stands is one.** Jae, 20 December 2026, of a question he had typed
    to his chat on a machine at home: "i asked [it] why it's idling, and i
    don't think it's doing it in a new frame context. figure out what is
    wrong with gnosh, how to improve it so it does. it should, right?" It
    should. Item 465 made a side question a frame gnosh opens and closes by
    itself, with no result; but its rule 2 let only an exchange of words be
    one, and gnosh tells the model, with every message, to look into mem
    before it answers. So an answer to nearly any question of his began
    with a call on mem, and was no side question: it stayed in the view
    until the todo around it was popped, and at the root for good. And a
    question about how the work or the agent stands was held to be about
    the work, which the check kept in the view. And nothing told him at the
    time: the only line came later, when a side question was cut. The
    rulings:
    - *A call that only looked leaves an exchange a side question.* The
      work knows as much of the world after such a call as before. Which
      calls only looked is no judgement of a model's. For a call on mem or
      on a machine: nothing of it was kept, it moved no frame, started no
      machine over and did not fail. For any other: what the permission
      gate found as it let the call run, by the rule that holds a session
      to looking while another machine's words are in its conversation
      (item 471): a file read, a search, a command the engine finds
      read-only that reaches nothing on the network; and the command did
      not move the shell to another folder, which the model is told in the
      very result a cut would take. An edit, a fetch, a sub-agent, a
      command that may change something, a read outside the session's
      folders, a call that was refused or stopped, a tool gnosh knows
      nothing of: none of those only looked. Nor did a question the agent
      put to the person, whose answer is theirs, nor a list of the
      session's own tools or servers, which a later call may need.
    - *The cut takes the calls with it*, and what they returned, and makes
      gnosh forget the files they read, a command's among them, as a pop
      does: a file read in a side question is read again before it is
      changed. The session keeps how many calls an open aside holds and
      which entry of its file is its last, and makes no cut that would
      take another call, or while anything the model reads stands after
      that entry.
    - *A question about how the work or the agent stands is beside the
      work*, when it is answered with a plain report: how far it is, what
      it is doing, why it is idle. Whatever was asked, these are not: an
      instruction, correction, fact or decision about the work; a question
      whose answer the work uses; a question that doubts what the agent is
      doing; an answer that tells of an error, a failure or its cause, or
      in which the agent decides or promises something about the work
      ("you are right, that todo is still open: I go back to it"). The
      check is shown what the agent looked at, and all it said in the
      turn, since what it found out stands between its calls.
    - *The person is told as it happens*: "Side question "…": it and its
      answer leave the model's context when the work goes on.", once, as
      the exchange is found to be one; and, if it stays after all, "Side
      question "…" stays in the model's context after all: …", with the
      reason. The line at the cut is as before.
    Weighed against: leaving it as it was, with /btw for questions (he asks
    why it is not so by itself, and /btw gives the model no tool); having
    the model push a todo for a question and pop it with the answer (two
    more rounds on his own machine for each question, a result and two
    receipts left in the view, and a small model's discipline to rely on,
    which is what item 465 weighed too); letting any tool call stand in a
    side question when the check calls it beside the work (a model judging
    whether a command changed something: the gate already knows, and an
    exchange that changed a file would leave the model sure the file is as
    it was); counting only calls on mem as looks (a question about a file
    is as much a side question as one about a todo); counting the open
    todos of the session's list as work in hand, for a session that stands
    in none (built, and taken out again at the review: a list often holds
    old todos, and a plain conversation at the root would then be talk
    beside them, cut at the next prompt of gnosh's own); a list of status
    questions in code (what a question asks is a judgement, so the check
    makes it, with the doubt falling to "not beside"); a mark in the status
    line instead of a line in the conversation (he looks at the
    conversation when he doubts what happened to a message, and the line is
    told once).
    What it costs: nothing more for an exchange of words; for one with
    lookups, the same one side request as before, a few lines longer. The
    check's instructions grew from 111 to 216 tokens, and the gate judges
    each call of the session's own agent once more, as plan mode would.
    What it does not cover: a question the agent answers by running
    something the engine does not find read-only (a test run, a build), or
    by reading outside the session's folders, which stays; a question
    typed into a turn that is running; and a weak judge that calls a
    finding the work needs a report, against which the doubt and the last
    clauses stand.
    Reviewed, as every text a model reads is, by a reviewer playing devil's
    advocate, who found that a question to the person and a command that
    moved the shell passed as looks, that the files a command read were not
    forgotten, that a session started again in the middle of a turn could
    cut that turn's rows, that the check read the agent's last reply alone,
    and that open todos made a plain conversation a side question; each is
    closed above. Of pops and slides the same review found that a command
    that moved the shell and a command's reads are not undone by them
    either: that is theirs to mend, and is not changed here.
    Tried on a small hosted model with invented exchanges, thinking off,
    twice or more each: 59 exchanges, 33 of them the ones of item 465's
    trial, seven of the reviewer's kind. A first new wording, which only
    added the question about how the work stands, let a general question
    whose answer the work uses ("what's the capital of Mongolia", in a
    session adding capitals to a quiz) pass as beside the work twice of
    six, and with that mended it still took "step 3 hit a lock timeout, so
    I stopped", found in a log, for a report, four times of four. The
    reviewer's wording, which spoke of what the agent "found out by
    looking", kept nearly every question about how the work stands, a look
    into mem being a look. With the wording as it stands no exchange that
    should stay was called beside the work, in 128 answers; five of them
    kept a question about how the work stands that could have gone. One
    hosted model at its own temperature: the models on his machines were
    not tried.
    Tests: internal/memjoin/aside_test.go (a question answered after a file
    read and a look into mem is found a side question, the check is shown
    both calls, he is told at once, and when he goes back to the work the
    question, the calls, what they returned and the answer are gone from
    the request, and the file read there may not be written without being
    read again; a turn in which a call changed a file, or kept something
    in mem, stays; nothing is cut while a row stands after the aside; an
    aside he was told of that stays after all is said to stay; what a turn
    of an exchange holds, call by call, a command that moved the shell
    among them), internal/permission (a question to the person and the
    lists of the session's own are named as lookups), and the golden file
    of the check.

474. **Other work the person asks for inside a todo is done first, in the
    todo gnosh filed their message as.** Jae, 20 December 2026, of his chat
    on a machine at home: "while it was working on something i said, 'in a
    new frame, unrelated task: find the answer i am looking for here: <some
    paste>...'. but instead of doing that unrelated task, it filed it as a
    todo and went back to what it was doing. it should do what i ask first,
    since i just asked it. fix gnosh. figure out the best solution, and
    where to put the todo... maybe it should be a new top level todo in
    that case, right? review until convergence and implement". Every
    message the person types was already a top-level todo of theirs (item
    435), but the model was never told its name: the frame line said "Other
    work the user asks for meanwhile is a todo at the top, not under this
    one: mem.Later("rename the port flag").Push()" (item 408, written before
    item 435), which made a second todo of the same message, and "Later"
    without its Push is a todo for later, which the model filed and left.
    The rulings:
    - *Where the todo is:* the person's own, at the top, as gnosh files it
      (`asked-…`); no second todo is made. mem keeps the todo in hand as
      where the session goes on (item 408's Resume), and the pop of the
      person's todo says "you are back in" it.
    - *What the line says:* the frame line that goes with a message typed
      inside a todo ends: "If the message above asks for work that is not
      this todo's, it is the todo `asked-…`: unless they said when, do it
      now, mem.Frame("asked-…").Push(), and tell them what came of it; its
      pop brings you back here. A question answered in words, a go-ahead
      or a pause is no such work." It comes last, after the line of a
      slide, so that the last thing the model reads is not the old work.
      With the message's todo on the stack already (it, or a todo under
      it), or no todo filed, the line does not name it, and the old
      sentence is gone, with {{more}}, the name it was shown by: a frame
      line of the person's own that they edited and that still uses it is
      refused as gnosh starts, the file and the reason named, as {{asked}}
      was when item 435 took it out; a copy exported and never edited is
      not checked, and gnosh's own line stays in force for it.
    - *Who judges whether it is other work:* the model, as item 408 ruled:
      gnosh does not push the person's todo itself, since most messages
      typed inside a todo are about that todo (a go-ahead, a question, a
      pause, a remark), and a push for a question ends the side question's
      path (items 465 and 473), cannot be popped in a reply of words alone
      (the fresh guard), and would send a pause back to the paused work.
    - *Elsewhere:* mem's own help for Later (gnomem's doc comment) says the
      person's message is a todo already and is entered by its name; the
      guide's page on mem says where such work goes; GNOMEM.md and
      spec/gnosh/frames.md §7 say the same. The system prompt's mem part,
      which says "work that is not this todo's: mem.Later(…)", is left as
      it is: changing it would make every open conversation be read again
      by a model server of the person's own once, and in the trial the
      frame line alone was followed.
    Weighed against: gnosh pushing every typed message's todo itself, or
    after a side request that judges each message (a wait of seconds on
    every prompt, and the harm above when it is wrong); keeping mem.Later
    in stronger words (a second todo, and "Later" invites the slip seen);
    leaving it to the check as the turn ends (it sends the model back to a
    message not done, but after the old work, not first). What it does not
    cover: a message typed while the session stands in no todo, which gets
    no frame line (the root), where the model may still plan work of its
    own beside the person's todo. What it costs: about 29 tokens more on
    each prompt typed inside a todo (the line went from about 109 to about
    138). Trial: invented messages typed while the model stood in a todo,
    the first thing it does judged by Claude Haiku three times each (the
    machine's own model cannot be reached), with gnosh's own system prompt:
    of 36, the new line 33 as wanted, the old 34. Every message that asked
    for other work was entered at once by its todo (his own message, with a
    pasted log, three times of three); no go-ahead, question, pause, "keep
    working", "stop", "after this, push it to main" or bare paste was
    pushed; "also check the tokenizer while you profile" got a todo of its
    own three times (the old line made one of it with mem.Later and entered
    it, twice). A first wording, "if it asks for other work", pushed a
    question and a pause too; one that also named "a step of this todo's
    own work" did worse. Two more, three times each: an order put as a
    question ("can you rename the port flag to --listen?") was entered at
    once every time, by both lines; a question that needs a look ("which
    file sets the build's -j flag?") got a todo of its own twice in three,
    by both lines (the old by mem.Later(…).Push()), which is the question
    looked up first, in its own frame, answered and popped: what goes
    first, if not as an aside. The trial did not show the slip itself:
    with the old line Haiku too entered other work at once, by
    mem.Later(…).Push(), and only the first thing it did was judged. What
    the new line gives is the todo by its name, no second todo, and no
    "Later" to stop at; the machine's own model is untried, and that his
    chat stood in a todo when he typed is not seen from here: he tries it
    there before it is called fixed.
    Tests: internal/memjoin/otherwork_test.go (typed inside a todo, the
    message's own todo is named, entered, done and popped, the session is
    back where it stood, and no other todo is made), p0_test.go and
    slide_test.go (the line that goes with a typed prompt names its todo),
    and the frame line's golden cases (a message typed inside a todo; one
    whose todo is on the stack already).

475. **What a person types is a frame of its own: an exchange is popped
    with its answer, and a side errand may change things.** Jae, 20
    December 2026, of the two cases item 473's report named in which a side
    question "still stays in the context" (an answer that ran something not
    read-only or read outside the session's folders; nothing open in the
    chat): "are you sure this is right/enough? sometimes writes (not
    read-only) can still be safe, or reads outside the session's folders
    too. think it through, and come up with a complete solution. and still
    can't it be in its own frame and popped with an answer? keep reviewing
    until convergence." He was right on each count. Item 473 let a side
    question look things up, and still asked one thing of every call, that
    it changed nothing, by a rule made for something else: the inbox
    hold's, which asks what a call may carry out of the machine, and so
    holds a read outside the working folders, a credential's file and a
    fetch to be no look. A read is a read wherever it reads. And an
    exchange had two ends only: gone whole, with nothing in its place, or
    there whole, with every file it read. A frame has a third, which is
    what a frame is for: popped, with its result. The rulings:
    - *An exchange is a frame the harness opens and closes by itself.* A
      turn the person's own message began, which ends with every message of
      it closed (answered, or done, where item 465 asked for answered
      alone), is one. It is popped when the conversation goes on to
      something else, as item 465 has it: before a prompt gnosh writes
      itself, and before a typed message that a second check finds to leave
      it. What the pop leaves is its result.
    - *Beside the work, it goes whole: an aside, as before, and now also
      when it did more than look.* An errand that has nothing to do with
      the work ("put milk on my list") is as much beside it as a question
      is. What kept such an exchange in the view was that the work would
      not know of the change. So it is told: one hidden line stands where
      the exchange was and names what was asked, the files edited, what
      was changed in mem, the other calls that did more than look (a
      failed one as failed), and where the shell stands if a command moved
      it. One that only looked leaves nothing, as before.
    - *Its words needed, and no more, it is popped with its answer.* Its
      tool calls go, with what they returned, and its words stay: what the
      person typed, what gnosh told with it, and all the agent said, with
      one hidden line after them that says the calls were removed and only
      looked things up. This is only for an exchange whose calls all
      looked: a wrong judgement then costs a file read again and nothing
      else. One whose calls did more, and which is not beside the work, is
      work, and stays whole.
    - *With no work in hand, the words always stay, and the looking-up
      still goes.* Item 465 was right that a conversation at the root has
      nothing for a question to be beside. But the files read to answer
      it are a returned call's locals all the same: once the person moves
      on to something else, they go, and the question and the answer
      stay. This is the rule that reaches a plain conversation with no
      todo, where everything read used to stay until the window filled.
      It holds only for calls that returned 4,000 bytes or more: under
      that, the check that would take them costs more than they do.
    - *Which calls only looked is the gate's finding, asked anew.*
      `permission.Look.Reader`: a file tool's read of any file; a command
      the engine finds read-only when every folder counts as one that may
      be read (the same engine, asked a second time with that one thing
      changed, so that what is left of its answer is whether every part
      of the command only reads); a page fetched and a search of the web;
      the lookups of the session's own. A call on mem of which nothing was
      kept only looked, and so did one that kept thoughts and nothing
      else: a thought is what a session writes down to have after a cut.
      A command that moved the shell, an edit (a failed one too: it may
      have written), a command the engine does not find read-only, a call
      on a machine that kept something or failed, a sub-agent and a tool
      gnosh knows nothing of did more, and are named. A call is read as it
      ran, by a hook's arguments where a hook changed them. The hold's own
      question is as it was: `Look.Only` is not changed.
    - *Some calls rule an exchange out, since no line could stand for
      them:* one that entered, left or moved a todo (the model's own frame
      is then at work, and its pop does the cutting); one between the
      session and the person (a question put to them, plan mode or a work
      tree entered or left: `Look.Session`); one that was refused or
      stopped; one that started something which goes on after it (a
      command in the background, a Monitor, a sub-agent, a scheduled
      prompt: the exchange is then not over). And news of gnosh's own
      that came into the turn while it ran: what the turn did for that is
      the work's.
    - *An errand may not touch the work's files.* An edit of a file the
      session had read or written before the exchange began, or a command
      that names one, makes it no aside, whatever a check says: a judge's
      slip must not take the work's own edits with a side question. The
      files are known by what the file tools' results named, read again
      from the session's file as it starts, since the file tools' own
      record forgets what a pop or a slide took. An edit that failed, or
      whose result names no file, counts as an edit of one of them; and a
      file that only an aside touched is no longer counted once that aside
      is cut, so that a second errand on it can be a side request again.
    - *The check asks two things, each a yes or a no.* Is the exchange
      beside the work, as before; and is what the agent's tool calls
      returned needed later, beyond what its answer says (the agent went
      on with the work in it, or the person had it read something to use
      later)? A plain yes to the first and a plain no to the second make
      an aside (the first alone where the turn called nothing); a plain no
      to the second alone, an exchange popped with its answer; anything
      else leaves the view as it is.
    - *An aside is an exchange its checks read whole.* It is cut whole on
      what two checks answer, so each is shown all of it, turn by turn:
      what he typed, and everything the agent said, between its calls
      too. Shown a long report by its beginning and its end, a check
      would let go the one sentence in the middle that made it the
      work's. An exchange of more words than a check reads (6,000
      characters) is no aside; its calls can still go, since then every
      word stays. The session keeps an aside's turns whole for the second
      check, and lets go of an open one that an older gnosh noted without
      them, telling him that it stays. And where an exchange begins is
      kept under a name no older gnosh reads, so that none of them acts on
      what this one noted: a build of item 473 would have cut whole an
      exchange whose words are to stay.
    - *The second check knows the work in hand.* "go on" after a question
      about how the work stands cannot be understood without the answer,
      and by the rule's own words went on with the exchange: the turn of
      work that followed then let it go, uncut, and a side question he
      answered by typing never left. A message that only sends the agent
      back to the work in hand leaves the exchange; with no work in hand
      the same words go on with it; and one that acts on what the exchange
      found goes on with it.
    - *An aside the work's going on took is given back when he comes back
      to it.* The session's own work, or the news of a command, pops an
      aside with no check, while he may still be reading the answer: "and
      in feet?" then reached a model with no trace of the question. The
      aside is remembered until he next types, whether to start a turn or
      into one that is running; that message is put to the second check,
      once, shown the aside in short, since its answer cuts nothing and
      one that comes late gives nothing back; and on its "it goes on with
      it" the model is given the words of the aside again, whole and turn
      by turn, in a hidden line that says the message may go on with it.
    - *In the session's file,* an aside is the frame entry it was, and an
      exchange popped with its answer a new one, `op: "answered"`: of its
      range every prompt row stays, and of every reply what it said, its
      tool calls and its reasoning taken out of it; every result row
      goes. Either may carry a `result`, which the view shows as a hidden
      prompt row where the entry stands: a row like any other from there
      on, which a later pop or slide takes, and which no pop spares as a
      prompt of its own turn. One entry, so the cut and the line it leaves
      cannot come apart; and a rewind to before the prompt that made the
      cut takes both back. Two replies whose words come to stand next to
      each other are joined with a blank line between them.
    - *He is told what happened, in the words for it:* a side question,
      or a side request when it did more than look, as it is found; what
      left, and that one line stays, when it leaves; of an exchange popped
      with its answer, once, as a pop is told, how many tool calls left
      and that his words and the answer stay; when an aside is given
      back; and when one he was told of stays after all, why.
    What he asked and what is Claude's: his are the three findings (a
    write can be safe, a read outside the folders is a read, and an
    exchange can be popped with an answer) and the order to review until
    nothing more is found. Claude's are the rule above: that a line can
    stand for a change, and what it names; that the answer stays only
    where every call looked, so that a judge's mistake costs a read; the
    floor under which a lookup is left alone; the calls that rule an
    exchange out, and the guard on the work's files; the second question
    to the check and the second check's knowledge of the work; giving an
    aside back; the entry's result as a row, and a reply kept by its
    words; and the words he is told.
    What was weighed and not done: letting the words of a reply that
    called a tool go with its calls (built so at first, which keeps the
    session file's rule that a row is sent whole or not at all; two
    reviewers showed that an answer written beside a call was then lost,
    with a line after it saying the answer stayed); keeping an aside in
    the view across a prompt of gnosh's own, to cut it later (a cut in the
    middle, after which a model server reads everything behind it again;
    it is given back instead); taking a model's word for which calls only
    looked (the gate knows); taking an MCP server's word that its tool
    only reads (it is named in the line instead); popping, with no work in
    hand, an exchange whose calls did more than look (there it is the
    work); ruling out every errand that ran a command in the project's
    folder (most errands; the line names the command, and the check is
    told that an errand which changes what the work uses is not beside
    it); not counting a message on hold, or an order to keep working, as
    work in hand (his first ask was of work he had paused); an example
    answer in the check that says the calls are not needed (a model that
    copies the example then takes calls it should not; as it stands, such
    a model takes nothing); a mark on the status line in place of the
    lines he is told.
    What it costs: one side request as a turn that closed its message
    ends, now also for a turn at the root whose lookups returned 4,000
    bytes or more; and as before one before the next typed message while
    an exchange is open, or an aside is remembered. The check's
    instructions grew from 216 to 310 tokens, and what it reads of an
    exchange from 1,200 characters of the answer to all of it, up to
    6,000: a slow machine at home may not answer within the check's
    twenty seconds, and then nothing is cut. The gate asks the engine
    about each call of the session's own agent once, and for a command it
    does not find to only look, once more.
    What it does not cover: a call that read what a background command
    printed takes the output it shows, so it is no look, and is named;
    what an exchange's calls returned is gone when it is popped with its
    answer, and a log that has since turned over cannot be read again; a
    command that names no file can still change what the work uses, which
    the line names and only the check holds back; with no todo entered,
    the check knows the work only by the words of the messages that are
    still open; a message typed into a turn that is running is folded into
    that turn; an exchange of more than 6,000 characters of words is never
    an aside, however plainly it is beside the work; a session gone back
    to an older gnosh has its asides still
    cut and their lines not shown, that view knowing no result; and a weak
    judge, against whom stand the doubt, the need for both answers to be
    plain, the guard on the work's files, and the line that names what
    was done. And where the model stands in a todo, other work he asks
    for is the model's to enter as a todo of its own (item 474), whose
    pop does the cutting: an exchange is what is left when it entered
    none.
    Reviewed in rounds, as he ordered, each by reviewers who had not seen
    the round before: of the code, of the rule (a devil's advocate), and
    of every text a model or he reads (another). The first round found
    that an answer written in a reply beside a call was lost when its
    exchange was popped with its answer (two of the three reviewers, from
    two sides); that a side question in words alone had come to hang on
    the check's second answer; that a failed call on a machine counted as
    a look; that reads were forgotten before the cut was written; that an
    open exchange's record grew without bound; that the news of a command
    popped a side question the person was still in; that a job started in
    an aside came back as the todo's work; that the line an aside leaves
    hid a moved shell and a failed call; that the first run of a /loop
    popped with no check; that a judge's slip could take the work's own
    edits; that a mem call with no machine named was not read as one; that
    the check's request called "changed" what only may have changed; that
    "go on" kept a side question in the view; and that three of the lines
    he is told were untrue in some path. The second found that the guard
    on the work's files read a record a pop empties, and resolved a path
    against the wrong folder; that it barred an errand's own second turn;
    that a follow-up typed into a running turn got nothing back, and what
    was given back began with the agent's preamble and was cut before the
    answer; that a kept reply's reasoning could come to stand after text
    in a joined message, and joined words ran together where a provider
    sends them as one string; that news folded into a turn was taken with
    its calls; that the line undercounted past twelve; and that two tests
    could not fail on what they named. The third found no text to
    change, and walked three sessions through the code with nothing
    lost; and that a file only a cut aside had touched went on counting
    as the work's, so that a second errand on it was never a side
    request; that a failed edit slipped the guard on the work's files;
    that names past twelve were dropped uncounted when a follow-up turn
    was merged; that an aside remembered for giving back could outlive a
    new exchange; that a record found before a hook sent the turn back
    was kept; that one reason he is told claimed a finding no check had
    made; and that this text was wrong about what an older gnosh's view
    does. In the fourth the code's reviewer found nothing. The rule's
    found that a check was shown a long answer by its ends alone (400
    characters of how all the agent said began, and 800 of how it ended),
    so that a finding in the middle of a report on how the work stands
    went with a side question; that the second check was shown neither
    the earlier answers of an aside nor what the agent said between its
    calls; that the line he is told when an aside goes on as an exchange
    popped with its answer said "not beside the work" where no check had
    said so; and that two sentences of the spec and four comments
    described an earlier round. In the fifth both reviewers called it
    converged, and named what was left: that a build of item 473, which
    was never released, would read this one's record of an open exchange
    and cut it whole; that the check which gives an aside back had come
    to read all of it in its eight seconds, where its answer cuts nothing
    and a late one gives nothing back, while the model was given back
    less than the check read (the questions, and the last answer by its
    two ends); that the reason he is told when an older gnosh's record is
    let go was untrue of a short one; that an aside which grew too long
    was said to stay for another reason than its length; and three
    comments and three sentences that said less, or more, than the code
    does. A sixth read those fixes alone and found nothing in the code:
    three sentences, a comment, and a test that could pass without
    looking. Each is closed above, or named among what was weighed.
    Tried on a small hosted model with invented exchanges, thinking off.
    The check: 95 exchanges, each twice, 59 of them item 473's. Asked for
    one word of three (nothing, the words, or all of it), it called none
    "nothing" that the work needed, in three wordings (164, 178 and 178
    answers); but a first wording kept the calls of nearly every question
    about the work, and all three kept the words of most questions about
    how the work stands, which the yes or no of item 473 had let go. Asked
    the two questions, it called none beside the work that the work
    needed (178 and 190 answers), never answered "beside" and "needed"
    together, let most questions about how the work stands go, kept the
    calls where the agent went on with the work or was told to read
    something for later, and called every turn of work on the todo itself
    not beside it. The second check: 32 cases, three times each, all as
    wanted (96 answers): "go on", "continue" and "ok keep going" left the
    exchange with work in hand and went on with it with none, and a
    message that acts on what was found went on with it. Then, with the
    exchange shown whole, nine more exchanges four times each: a report of
    some 1,700 characters on how the work stands was called beside the
    work three times of four, and the same report never, with a new
    failure or a promise in its middle, or with a failure told between
    two calls before it (36 answers, none calling beside the work what
    the work needed). The second check, shown whole exchanges of one and
    two turns, eight cases four times each: 29 of 32 as wanted, the three
    on one case, "ok keep going with central asia" after such a report,
    which went on with the exchange: the side that cuts nothing, but the
    thing he first asked for. A second example in its text ("ok, continue
    with the tests") turned that case (8 of 8), kept every message that
    asks more, acts on a finding or cannot be understood without the
    answer, such as "yes do that" (72 answers, none leaving), and of the
    32 earlier cases moved one to the side that cuts nothing ("ok" to an
    agent that waits). A wording that went further ("or to a part of it
    that the answer named") left the exchange under "yes do that" four
    times of four, and was dropped. One hosted model
    at its own temperature: the models on his machines were not tried.
    Tests: internal/transcript (an answered exchange's calls go and its
    words stay, a reply's words kept and its reasoning not; what a cut
    leaves is a row a later pop takes and does not spare; a rewound start
    takes nothing and leaves no line; the package and the spec's own words
    agree over both kinds put anywhere in transcripts nobody thought of),
    internal/permission (a reader, wherever it reads, and what is none),
    internal/memjoin/aside_test.go (an errand that edits a new file and
    runs a command leaves the line and may not be written over unread; an
    exchange popped with its answer, with work in hand and with none; a
    small lookup not asked about; an errand on a file the work had read
    stays; a side question given back after the work went on, once; both
    answers needed where a call was made, the first alone where none was;
    what each stored call makes of a turn; an exchange too long to be read
    whole is no aside and is put to no check, and its calls still go with
    its answer kept; both checks are shown all of an aside, the middle of
    a long answer and what was said between calls with it; an aside that
    goes on as an exchange popped with its answer is said to stay with
    its words; a second errand on a file only an errand touched; an open
    exchange an older gnosh noted is let go, and he is told; one that
    grew past what a check reads stays, and he is told why; an aside is
    given back whole, on a check shown it in short),
    internal/prompt (an exchange is shown whole within the limit and in
    short over it), and the golden files of the texts.

476. **A thought the person stops is not lost: the model is told of the
    stop with what it had thought, and Ctrl+O shows it.** Jae, 21 December
    2026: "i should be
    able to click on a thought to read it. but when i do ctrl-o it didn't
    show me the thought that i most recently interrupted." And, after:
    "i don't think if i interrupt a thought, that it continues from the
    thought, it seems to not know what i'm talking about when i refer to
    its previous interrupted thought. double check". Checked, and so: a
    reply he stopped while the model thought held that thought alone, no
    words and no call, so it was kept "for the record, and out of every
    view" (the session file holds its blocks in gnosh's own record and an
    empty message): the transcript view had nothing to draw, the request
    the model is sent nothing to send, and the folded line said "Ctrl+O
    shows it" all the same. Nor would the thought have reached the model
    had the reply held more: a provider is sent a thought whole, with the
    signature that ends it (Anthropic), or as the reasoning a server's chat
    template mostly drops from earlier turns. And gnosh's line for a
    stopped turn, "The user stopped the turn here", written on 13 November
    2026, was never sent by anything. The rulings:
    - *The model is told:* the prompt that goes out after a reply that was
      stopped carries gnosh's notice of the stop, ahead of its own words,
      and after the notice, outside gnosh's marker as a summary is (the
      model's own words, which may quote what a tool brought), what the
      model had thought until then: its start and its end within 12,000
      characters; then gnosh's line "Your thought ends there.", so that
      the prompt's own words after it are not read as more of the thought
      (prompt.Set.Stopped, app/stopped.go). It is found in the
      session's file as the prompt goes out, so a restart in between does
      not lose it, and it is told once. With a prompt the person typed the
      notice says to go by what they say next ("it may change the work, or
      ask you to go on"): the line of 13 November said "Do not take that
      work up again unless the user asks", and he stops a thought to steer
      it more often than to end it. With a prompt gnosh sends for itself
      (a background command that ended, the person away) it keeps that
      caution: "They have not asked you to go on: do not take that work up
      again unless they do." A turn the session's own closing stopped (an
      ssh that dropped: its record says agent.SessionClosed), or that a
      kill ended, is told as gnosh's stop ("gnosh itself was stopped here
      ... check how things stand"), not the person's.
    - *Ctrl+O shows it:* a reply kept out of every view shows in the
      transcript view as far as it came, its thought too, and a reply's
      head says "stopped by you", "cut off when the session closed", or
      "cut off when the request failed". The folded line of a thought the
      person stopped says "~ thought for 6s, stopped"; the turn's own line
      under it says by whom.
    - *The answers view (Ctrl+Q):* a note that rides in front of a prompt
      (the notice of a stop, the instruction files of a new folder) begins
      no turn of its own, and the prompt after it is no longer laid out as
      one typed in the middle of a turn: a prompt is that only where the
      model had written in the turn. The notice of a stop is passed over
      altogether, so that a turn something else began after it (a
      background command that ended) says what began it.
    - *A click on a thought (his first ask) waits on his choice:* the chat
      is the terminal's own scrollback, where gnosh gets no click without
      asking the terminal for the mouse, which would end his own selecting
      and copying. Built and set aside (local branch gnosh/thought-pages):
      the folded line as a link (OSC 8) to a page of the thought that the
      deliverables' server keeps in memory, reached through the forward of
      the port delivered files take. Its review found that it opens that
      loopback port at the first thought of every session, where the
      trust and safety rule SAFE-33 opens it only once something has been
      delivered, and that whichever session thinks first then holds the
      forwarded port. Which way, that, or a page through gnosh ssh on his
      own machine (the road pictures take, item 448: no port, both ends
      change), or none, was his to say: neither, a popup of tmux's (item
      477).
    Weighed against, for the model: sending a cut-off thought back to the
    provider as its reasoning (refused unsigned by Anthropic, dropped by
    the chat templates of the machines at home); the thought inside gnosh's
    marker (it would pass the model's quotes of a page as gnosh's words).
    Reviewed twice. The first round found the port, the stop by a closing
    told as the person's, the notice with a prompt of gnosh's own, the
    answers view's mid-turn prompt and the thought inside the marker; the
    second, that the thought then ran into the prompt's words with nothing
    to end it, and that the answers view still named a turn after the stop
    by the stop: all but the port mended here. Tests: app (a stopped
    reply's thought in the view, and told once with the next prompt,
    before and after a prompt goes out, with words begun, with nothing
    come; with a prompt of gnosh's; a stop of the session closing, in the
    notice and the view), ui (the stopped fold line, the view's heads,
    gnosh's marker taken off a notice of several paragraphs, the answers
    view after a stop, with a turn a background command began, and after
    instruction files), and the notice's golden cases.

477. **In tmux a click on a folded thought opens it in a tmux popup.**
    Jae, of item 476's choices (a page behind a port, or through gnosh
    ssh): "what? why would you need to open a port? why would it only go
    through ssh? it's just screen UX". The chat is the terminal's
    scrollback, where gnosh never takes the mouse (UI-1); his machines run
    gnosh in tmux with the mouse on, and tmux 3.4+ tells the link (OSC 8)
    under the mouse. So (ui/thought.go):
    - The folded line links to the thought's file (gnosh-thought:<file>)
      and says "click or Ctrl+O shows it". Files go in a 0700 temp
      folder, newest 1,000. The pane option @gnosh-thoughts ("pid dir")
      lets gnosh started again in the same process (/restart, /cd,
      /update) or after one that is gone take the folder up; never beside
      a live one (Ctrl+Z). Otherwise the session's end removes it.
    - gnosh binds tmux's root MouseUp1Pane (unbound by default): over such
      a link it sets @gnosh-thought and opens display-popup running gnosh
      --thought; any other release goes on as before (send-keys -M), so
      mouse programs keep their clicks. tmux falls back to the root table
      in copy mode; before 3.6 it reads another row's link there, so the
      binding then acts only outside copy mode. No link text passes
      through a shell; the popup reads only a numbered file, not through
      a symlink, in this user's 0700 thoughts folder. It scrolls (keys,
      wheel), copies (drag, c) and closes with q; the chat is as it was.
    - No click outside tmux, before 3.4, with tmux's mouse off, or where
      the person bound that click: the line is as before.
    Weighed against: gnosh taking the mouse (breaks UI-1); Ctrl+O opened
    by keys typed into gnosh's pane (a shell left by a dead gnosh would get
    them, and copy mode must be left, losing the place); a page via the
    deliverables' port or gnosh ssh (item 476). The binding stays after
    gnosh ends, for other gnoshes on the server. Reviewed once: the first
    binding had no fall-through and swallowed every click release on the
    server, and fired scrolled back on tmux 3.5; a second gnosh could take
    a live one's folder; /update and /cd dropped it. All mended. Tests: ui
    (link, file, folder owner and relaunch, a folder that vanished, refused
    links, the popup's page, keys, wheel, drag, copy, tmux versions) and
    real tmux: the binding (root only, fall-through, the 3.6 guard, the
    person's own left alone); seen through a terminal (GNOSH_UI_TMUX=1), a
    click elsewhere opens nothing, one on the line opens the popup at its
    top, drag, wheel, End, c, q back to the chat and gnosh's keys, Ctrl+Q's
    clicks still work, and on 3.4 a click scrolled back opens nothing. The
    scrolled-back click was not tried on tmux 3.6 (the test machine has
    3.4).

478. **gnosh keeps its commands from choking memory: near a limit, the
    heaviest is stopped and the model told why.** Jae, 21 December 2026,
    after a chat on his AI box stood frozen twelve hours behind a job it
    had left running: "huh? sounds like the solution is a fix in gnosh to
    be more aware of limitations and to not do things that can cause swap
    thrashing or whatever. figure out the most elegant solution, and test
    it (not locally), but review until convergence". The job held more
    than the soft memory limit on the chat's user (memory.high of its
    slice, 18 GiB), and past a soft limit the kernel kills nothing: it
    slows every program under it, gnosh too. The commands' oom_score_adj
    of 1000 (oom_linux.go) counts only where the kernel kills, at a hard
    limit or the machine's end, and there, on systemd 253 and later, the
    kill also stops the unit gnosh shares with its commands (a tmux pane's
    scope): the guard prevents that only by acting first. The rulings:
    - *A watcher in the shell tool.* A soft limit is made for an agent that
      watches it and ends the work, and the manager already keeps books of
      what its commands run and leave running.
    - *What it reads*, once a second after the first command: what is left
      under each bound. For each control group gnosh is in that has a
      limit, the lower of memory.high and memory.max less what is in use,
      which is memory.current without the file cache and reclaimable slab
      the kernel can drop (as MemAvailable counts it: a group that reads
      files sits at its limit with cache, and that is no shortage); for
      the machine,
      MemAvailable. A bound is nearly reached when less than its reserve
      is left: a sixteenth, and at least 256 MiB or an eighth of it,
      whichever is less.
    - *What it stops.* It weighs its sessions (a command that runs, what a
      finished one left, and a session a command's child started of its
      own with no terminal, found by the mark every command carries, its
      environment read once for each program) by the memory only their
      processes hold, Pss_Anon + Pss_Shmem + SwapPss. When together they
      hold a quarter of the bound or more, gnosh is what fills it: the
      heaviest is killed at once if it holds at least the reserve. Then
      the guard waits for it to be gone, and reads the bound again before
      any kill.
    - *The model is told* what it held, how much of that in swap, and the
      bound: in a foreground result with what to do instead (smaller
      parts, or more memory from the user), in a background command's
      news, or in a note for what was left running, which a restart
      carries to the gnosh that takes over. The first prompt says how
      much is left for commands, under what bound.
    - *Linux only.* macOS has no such limits; a guard of the machine's
      memory there is for later, tried on his Macs.
    Weighed against: one systemd slice for all of a user's commands,
    capped below the bound (enforced by the kernel, and setsid cannot
    leave it, but a D-Bus call per command, a second road where no user
    manager answers, a cap that must follow a moving bound, and still a
    watcher to tell the model); changing the boxes' limits (his ruling:
    the fix is gnosh's, and a hard limit's kill stops gnosh's scope too);
    RLIMIT_AS (per process, and it breaks programs that reserve address
    space); pressure (PSI) alone (it fires once everything is slow). Gaps
    left: a job thrashing its own mapped files is not weighed; under a
    hard limit alone, a job faster than a second meets the kernel's kill
    first; many sessions each under the reserve are not stopped; a job
    that drops the mark (env -i, sudo, systemd-run, a container) or runs
    in a terminal off the books is not found; a gnosh a command started
    with setsid may be stopped, orphaning its own commands; several gnosh
    processes under one bound each act on their own.
    Tried on the devbox the way he uses it, in tmux, as nobody, under a
    slice of 600 MiB soft and 800 MiB hard, with a job left running that
    grows past it: GitHub's gnosh passed the soft limit 22,312 times, its
    programs stood stalled up to 84% of the time, tmux took up to 5 s to
    answer, and the job was never stopped; with the guard it was stopped
    at about 9 s, 628 passes, stalls under 2%, tmux within 87 ms, the
    model told. A job that doubles a string each step was stopped too, and
    a 170 MiB job beside 340 MiB of warm file cache, the slice sitting at
    its limit, was left alone. Reviewed three times: the first round found
    active file cache counted as use, middling jobs that fill a bound
    together, a setsid job unseen, a second kill before the first freed
    its memory, a race on a starting command's pid, and the words; the
    second, the guard's news lost in a restart, environments read on
    every look, a person's tmux pane reachable through the mark, and
    commands stopped for their time or on another machine taken for
    leftovers. Tests: the bounds, the reserve, the choice of what to
    stop, the words, the room, the record over a handover, the kernel's
    files, and with real processes a foreground, a background, a
    left-running and a setsid job stopped, a light one left alone, and
    the news held, and carried through a restart.

479. **Work while away is a toggle, /away, and the first run asks.** Jae:
    "it keeps working after i'm away from computer. that should be an
    option you can toggle, and upon first run it should let you choose and
    have you understand... namely that if you're paying for a third party
    server then you'll be incurring costs, whereas if you own the hardware
    then you want it on so you don't lose time." So:
    - */away [on|off|<seconds>]* sets the awayAfter option as /config
      does (the state file, never gnosh.json), now live: in force at once
      and in later sessions. A bare /away turns it over; on is the
      person's own value from their files, else 60 s ("after an idle like
      a minute", item 399).
    - *The first run asks* while nothing chose awayAfter (a file, a flag,
      /config): a question as the interactive session starts, saying that
      each turn is requests to the model, naming the model and its server,
      and the trade (a third party's server you pay for costs while you are
      away; hardware you own loses no time). The cursor starts on On where
      the server is on this machine or the person's network
      (config.IsLocal), else Off. The answer runs /away on or off; Esc asks
      again next start. Machines that set awayAfter are never asked.
    Weighed against: a boolean beside awayAfter (two settings for one
    thing); a silent default from the server's address (he asked that the
    person choose and understand). Tests: app (/away on, off, seconds, the
    toggle, a bad word, kept for the next session, the ask and own-server
    flags), ui (the question's words, the cursor by server, Enter and Esc),
    and the program itself on a fresh machine.

480. **gnosh keeps its commands from filling a disk: near full, the one
    writing it is stopped and the model told.** Jae, 21 December 2026,
    after item 478 was released: "also disk guard?". A full disk breaks
    what writes there, gnosh's session files first. The rulings:
    - *The memory guard's watcher and its looks*, a second look of the
      same tick, at every local filesystem that can be written
      (mountinfo; a network one could hang the look), one for each device.
    - *Nearly full and filling fast.* Less is free (to a user who is not
      root) than the reserve, a sixty-fourth, at least 1 GiB or an eighth
      of it, whichever is less, and at most 4 GiB; and since the last look
      it lost 1 MiB a second or more, at which rate it is full within a
      minute. A disk that sits nearly full, or fills slowly (a log, a git
      status), is left alone.
    - *What it stops.* Within twice the reserve, at each look where the
      disk lost space, it notes the space (blocks) each file gnosh's
      sessions (the memory guard's: on the books, or found by the mark)
      hold open for writing there takes; a quiet look keeps what was
      noted, so that a writer in bursts is measured over the whole time.
      Then the session whose files there grew the most is killed at once,
      if they grew by at least half of what the disk lost: it is what
      fills it. A file several sessions hold counts for none of them.
      Growth ties the writes to the disk, leaves out pipes and other
      disks, and needs no process counters, which a reaped child adds to
      its parent whole. A file is tied to a disk by the mount it
      was opened through (fdinfo), read before any stat and mapped through
      the mount table of the process's own namespace, since btrfs gives
      each subvolume a device of its own.
    - *The model is told* what it wrote, in how long, where (the mount),
      what was left, and the files that grew, and that what it wrote is
      still there, to remove what of it is not needed or ask the user for
      room: in the result, the background news, or a note, as the memory
      guard's. The first prompt says how much is free where it works.
    Weighed against: pausing the writer (SIGSTOP; it would hold a
    foreground call until its time ran out, and the disk stays full); a
    quota per command (needs root); telling the model only (a command
    fills a disk while its call waits); a ballast file for gnosh's own
    writes (for later: it keeps gnosh writing, but stops nothing). Gaps
    left: a writer that holds no file open from one look to the next (an
    append in a loop, many small files) or takes space without growing a
    file is not seen; a disk filled from twice the reserve to nothing
    between two looks is not stopped after; many small writers, none half
    the loss, are left; on btrfs the free space a disk reports does not
    count data not yet committed, so there a fill shows only once the
    disk is full (tried: 319 MiB free stood still while 318 MiB were
    written, then fell to nothing).
    Tried on the devbox in tmux as nobody, home and work on a 400 MiB
    ext4, a job left running that writes 40 MiB a second: gnosh 1.20.0
    filled it, and then "the session's log could not be written ... no
    space left on device (nothing was recorded)"; with the guard the job
    was stopped at the reserve, 43 MiB left, and the model told. Reviewed
    until convergence: the first round found the reserve tens of GiB on
    big disks with no rate, so that any write on a disk sitting nearly
    full was killed, writes counted to the wrong disk, pipes and reaped
    children, the paths watched too few, and advice that sent the model to
    delete the user's files; the second, growth by length rather than
    space taken, files tied to a disk by stat's device (never matched on
    btrfs), and a look at the processes every second for a disk that only
    sits nearly full; the third, a quiet look that threw the baseline
    away, so that a writer in bursts was never stopped; the fourth
    converged. Linux only, as item 478.

481. **On a llama.cpp server that moves what a slide keeps, a slide is a
    plain cut and the request after it asks the server to move
    (`cacheReuse`).** Jae, 20 December 2026, of a chat on a machine at
    home: "ssh ai... it slid but then it takes minutes to continue.
    shouldn't sliding be fast?"; of the ways offered, "patch the server is
    the answer"; and on 21 December, "ok do what you suggested". After a
    slide the server read everything after the cut again (frames.md
    12.2): minutes for a long conversation. llama.cpp can move the kept
    part in its cache instead (n_cache_reuse), when the request after the
    slide is the one before it with one run taken out, names the slot the
    conversation is in, and asks for it; a model with a small sliding
    window or a vision file needs a patched server for it, a plain model
    a stock one. The rulings:
    - *One provider setting*, `cacheReuse`, off by default, for a provider
      of type llamacpp (another type's is not used, with a warning). Only
      the session's own requests act on it, never a sub-agent's.
    - *No note at the cut.* A slide's "[Then came …, removed from your
      context to make room.]" put new words before what is kept, and the
      server reuses nothing past new words. The model is still told of the
      slide at the end (the slide line, the frame line). A pop's note
      stays. Turned on, the notes of earlier slides leave the view too: the
      conversation is read once more, then never again for a slide.
    - *One cut per slide.* A slide cut region after region, leaving a short
      kept round between two cuts, and the server reuses nothing after a
      run shorter than it moves (64 tokens). Now a slide makes the first
      cut it can and stops; the request goes out after one slide while it
      is under the hard limit, and the next request slides again while the
      conversation is over the point. A slide before a prompt goes out is
      that prompt's request's. Successive slides of one region move the
      same cut on.
    - *The roles kept apart.* The cut starts a round later where the last
      row before it and the first after it would be of one role: the view
      would join them into one message, which a chat template may write
      otherwise than either. The row before a cut is the anchor round's
      results and the row after is a reply, so it moves a cut only where a
      round lost its results.
    - *The request after a slide, and only it,* carries `"n_cache_reuse":
      64` and `"id_slot"`. The slot is found by one look at the server's
      /slots before the slide is recorded: the one slot at rest whose count
      is within the slack of what the last request and its reply came to by
      the server's own count (a quarter, and 500 tokens at least: the slack
      the idle re-read goes by, now core.Near), and the provider's
      `extraBody` slot when it names one. None, or two: neither field, and
      the request is read as before. Every other request names no slot
      for it, so nothing computed in another conversation is moved into
      this one. A slide whose request never went out (a stopped turn) is
      dropped when the next turn starts, and so by a summary.
    - *The date.* Every request of the session tells the chat template the
      day the session began (`chat_template_kwargs.current_date`, merged
      beside the other arguments; one `extraBody` sets stands): the day of
      the first entry of its file, so that /restart and a resumed session
      keep it. The chat template of the model on his machines writes
      "Current date" from the server's clock at the top of the prompt, so at
      the server's midnight the start of every conversation changed and
      each was read again once a day.
    - *What it says:* gnosh.log has the look's finding, and for the request
      after a slide how much of the prompt the server read anew and took
      from its cache (prompt_n and cache_n of llama.cpp's timings).
    The server keeps the n_swa tokens before where a request resumes; a
    slide keeps the frame's newest rounds (frames.md 8.3), so the kept tail
    is at least n_swa tokens in practice. Weighed against: sliding ahead
    while the server is idle (rejected: there may be no idle time); asking
    every request to move (a run of another conversation could be moved
    into this one); naming the slot on every request (each would wait for a
    slot that may hold another's conversation). Gaps: on a server that
    cannot move (a stock build with a sliding window or a vision file) the
    request after a slide is read from the cut as before, and one cut per
    request can mean more slides than before; the model is told the day
    the session began as the date for the session's life; a slot of about
    the conversation's size taken for its own, where its own was given to
    another, is read in full (as the server's own placement may); a turn
    that goes on with a fallback model keeps the session model's view.
    Tests: a plain slide's one cut, no note, the earlier notes gone and a
    pop's kept, a cut started a round later, the spec's oracle over random
    sessions with slides plain; the request after a slide naming the slot
    when one holds the conversation and neither field when none, two, or
    only a busy one does; one slide before each request; the date, merged
    and fixed; none of it from a sub-agent; and on a scripted llama.cpp
    server, each request after a slide the one before it with one run of
    whole messages taken out, the roles on its sides apart, the log's
    lines, and with the setting off nothing of it.

482. **A conversation keeps its header from one gnosh to the next, and what
    changes is told the model as a new message.** Jae, 21 December 2026, of
    the chat on a machine at home: "it seems that every time i do a gnosh
    update ineed to wait for the model to warm up again"; "it should just be
    appended as a new message not change what was before"; "can't gnosh keep
    track of tools and new tools too?"; and of the ways offered, "patch the
    server. audit for security." An update restarts every session in the new
    build, and a build whose system prompt or tools differ by a word changes
    the first tokens of every request: the model server can reuse nothing,
    and reads the whole conversation again, minutes on a local model. The
    log of his second machine showed it: 1.11 (its system prompt reworded)
    read 197,486 tokens again, 25 minutes; 1.16, 11 minutes; 1.18, whose
    header was the same, answered in 5 seconds. The rulings:
    - *The header is kept beside the session file*, in header.json in the
      session's folder: the system prompt in parts and the tools the prompt
      shows, as the conversation was last sent them, with the model they
      went to. Not in the session file, whose format stays as it is. A
      session opened again with the same model sends that system prompt,
      and that list of tools in the prompt, from before its first request
      (a side request beside the session's included).
    - *What differs is told once*, before the next request, in gnosh's
      marker after everything the model has read (header-note): the
      paragraphs of the system prompt that are new or changed, the first
      words of those gone, the tools new and changed as JSON, the names of
      those taken away. What it told is kept, so that a later gnosh tells
      only what differs from that. (Since item 510 it is told again when the
      conversation has lost it, and in items or whole parts.)
    - *New tools are called by their own names.* A llama.cpp server builds
      the grammar every reply must follow from the one list of tools it
      also prints in the prompt, so a tool told of in a message could not be
      called. The server is patched: a request may
      carry `prompt_tools`, the list the template prints, while the grammar
      and the parser follow `tools`; its `/props` says `"prompt_tools":
      true`. The provider sends it only to a server that says so
      (core.ServerTraits). A server that cannot gets a new header when the
      tools differ, since its prompt changes anyway; the system prompt is
      kept with any server. (Since item 510 it gets one only when the tools
      are no longer the same to call.)
    - *The header is made new* after a summary, which spends the cache
      anyway, with another model, and with another output style, which a
      person chooses.
    - *The thinking levels are kept with it.* A session opened again takes
      the levels its server said in an earlier run, and asks again only
      without them: a server slow to say (3 seconds) left a session on the
      levels assumed, off and on, for its whole life, which changed the top
      of every prompt and sent its side checks at the model's most effort.
      Muse Glimmer is named (low, medium, high), as GLM-5.3 is.
    - *A template that writes today's date is told the day the session
      began* (current_date, as for `cacheReuse`), where the server's
      template reads one: Muse Glimmer's stamped the date at the top of
      every prompt, and every conversation was read again at midnight
      UTC. Today's date goes to the model in a note when the day turns
      (day-note).
    The audit of the server change found nothing that lets a client do
    more than `tools` and `chat_template_kwargs` already let it; three of
    its points are in the patch (an error that copied a whole tool list,
    indented, grew with the square of its nesting: a 100 kB request made
    gigabytes; a bad `prompt_tools` is a 400; the other endpoints refuse
    the field). Tested: on the patched server, a request showing one tool
    and calling two renders as one with the one tool, byte for byte, and the
    grammar lets the model call the other; and on a scripted llama.cpp
    server, a session opened again under a changed system prompt sends the
    old one and the note once, the tools kept with `prompt_tools` where the
    server takes it and made new where it does not, and the levels kept
    when the server says nothing.

483. **A llama.cpp server is told in every request where the conversation
    may later be cut, so that it can keep a save point at each place
    (`cache_marks`).** Jae, 21 December 2026, of the warning that a side
    question of several replies makes the next message read the whole chat
    again: "why? how do we fix this?"; and of the plan, "make the general
    elegant solution "the right way" for everything", a todo popped after a
    slide included. A model with a sliding window or recurrent layers can go
    back only to a save point its server kept, and the server cannot know
    which message a cut will come back to until it has read past it. A stock
    llama.cpp (b13494, a model with a window of 2,048 tokens) read 62 tokens
    again when a side question of 12 replies and 6,800 tokens was popped, and
    the whole conversation after one of 30 short ones; started with
    `--ctx-checkpoints 8`, after one of 5. With `--ctx-checkpoints 32
    --checkpoint-min-step 65536` the place was lost after 17 replies, and
    after 6 that came to 70,000 tokens. gnosh knows the places before they are
    read. The rulings:
    - *A cut point wherever a cut yet to come can begin* (frames.md 12.11):
      for every pop, exchange, slide and summary that could come next, the
      first message that changes is one a cut point stands in. One list of
      the stretches a slide can cut serves the slide and the cut points, so
      that they cannot drift apart. Whether a turn is an exchange is known
      only at its end, so where each turn begins is one from its start, named
      by the join: the view cannot tell a turn that ended on a tool's result
      from one that goes on.
    - *A flag on the block*, set on the view's own copy (`json:"-"`): what is
      built from the view (a turn's request, a side request about the
      conversation, the reading while idle, a summary's) carries it, and
      nothing is stored.
    - *Always sent, with no setting and nothing asked first*, to a provider
      of type llamacpp: a server that does not know the field ignores it, and
      one that is still loading must not decide what a session sends.
      `cacheReuse` is as item 481 made it.
    - *The whole list every time, by message.* Nothing is remembered between
      two requests, so a server started again makes its save points as it
      reads. By message and not by token, since only the server knows where a
      message begins in its prompt, and gnosh's own count is wrong after the
      first slide.
    - *What it says:* a server that knows the field says in its `/props` how
      many places it keeps. `/status` asks it each time, since a server can be
      replaced under an open session, and repeats it. One that does not answer,
      as while it loads its model, would look like a stock one, so `/status`
      says that it did not. For a stock server the README and the config's
      text name those two flags, and say that `cacheReuse` is not for a model
      with recurrent layers there.
    Weighed against: more save points alone (the same wall, further back, and
    a slide still drops them); save points of the server's own at doubling
    distances (nothing to agree on, but a pop still reads thousands of tokens
    again); one place by its count of tokens (llama.cpp's open pull request
    35062); names the server remembers (lost when it restarts); leaving a
    long question in the context (it changes what the model is sent to spare
    a server that can be told); asking `/props` what to send. What it costs:
    a save point is 118 MiB with Muse Glimmer, and a chat has five to eight
    cut points. Gaps: the cuts of frames.md 12.11 that are read again from
    further back; a chat template that gives a tool's result no opening of its
    own leaves the server only the reply that called, or the turn's prompt, to
    save at; a rewind of more than the newest turn goes on from the cut point
    before it. Not built: one of Anthropic's four cache marks at the innermost
    cut point (frames.md 12.2), until a paid check shows that a shorter marked
    prefix is kept alive by reads of a longer one. Tests: the places, one by
    one; random sessions with exchanges, plain slides and summaries (in 6,000
    of them each of 26,023 cuts began at a message the request before it
    named, or past one by a stretch the spec lists, and a simulated server
    that keeps save points there alone went back no further); and 19 whole
    sessions (a question popped, gone on with first, after a stop, a halt
    and a restart; a todo popped, after slides and a summary; `/compact`,
    `/rewind`, a sub-agent) against a scripted llama.cpp server, moving and
    not, with 8 save points of its own in place of llama.cpp's 32, so that a
    test's short session goes past them: a question of eight replies, popped,
    had 11,900 tokens read in all, and 19,700 by the same server without the
    cut points. With GNOSH_CUTPOINT_BODIES set to a folder that test writes
    its requests there, to be sent to a real server.

484. **Under a standing order the session does not idle.** Jae, 21 December
    2026, of the chat on a machine at home: "i told [it] to not idle and
    yet it keeps idling, waiting for "idle · goes on by itself at 19:23"...
    this is inefficient. what can be done? what is the right solution for
    this in gnosh". gnosh had heard him (items 469, 472): his message was
    held as a standing order, and "nothing worth doing" was no answer. But
    the clock had not: five minutes after each turn of his, `awayAfter`
    between the session's own turns, and five times that after one that
    found nothing. The order changed what a turn did, not when the next one
    came. The rulings:
    - *The next turn starts as the last one ends*, his or its own (since item
      513, of his only the one whose last typed word is the order). The
      interface waits three seconds from his last key, so that a thought
      typed at once goes first, and `awayAfter` while words stand in the
      prompt box. Item 469 had weighed this against, for what he said on 6
      and 8 December ("it shouldn't do that as much"); that holds where no
      order stands, and nothing changed there: the same rests, and the same
      hidden prompt byte for byte.
    - *Only a turn that moved nothing rests the work*, for 1, 3, 5 …
      minutes in a row, 15 at most: one that found nothing to do though
      asked twice, that called no tool or failed, or whose calls all failed
      or were those of its turn before again. One that moves something ends
      the row. A session that can only wait does not fill its conversation
      with asking.
    - *He can still stop it.* Esc rests the work for five times
      `awayAfter`, and so does a turn cut short (a call he refused with no
      word, a hook that ended it); in a turn of his own, either leaves the
      next word to him for five minutes. Telling it to stop ends the order.
    - *His prompt comes first, and what runs runs on.* The turn under way
      stops for it, as before; the command it waited on goes to the
      background first, as Ctrl+B sends it, and the model is told where. It
      was killed, which was rare while such turns were.
    - *What waits for a quiet moment gets one:* a scheduled prompt that has
      come due goes before the session's own work, which would have kept it
      waiting for good, and so does a restart. No next prompt is suggested
      where a turn is about to start.
    - *The idle line says why the work rests:* your turn, found nothing to
      do, the last turn moved nothing, failed or was cut short, you stopped
      it, you are writing. The notice that work goes on by itself comes once
      a stretch, not once a turn; the working line and the view of answers
      say "on its own, as you told it to". Where work on its own is off,
      the note that an order is held says so, and names `/away on`.
    - *Fewer requests beside the work:* the check of his messages is not
      asked about the order after each of the session's own turns, and item
      469's sending back is for those turns alone, not for one that a
      command's end or a schedule started.
    Weighed against: one turn that never ends, as /loop's (a restart and an
    update need a turn's end); a shorter prompt for the turns that follow
    (more to keep right, and its rules on what not to do slide out of view);
    cutting idle turns from the view (some model servers then read the whole
    conversation again); a least time a turn must take. What it costs: about
    500 tokens of hidden prompt a turn, and on a server paid per use every
    request. Gaps: the conversation is saved to the model server's disk after
    five quiet minutes, which now seldom come, so a server started again
    reads it whole; a sub-agent in the foreground still stops for his
    prompt, as does a command on another machine; a message wrongly found
    standing sets the session to work until he says stop, and it shows as
    "Held as a standing order". Tests: on a scripted model, no wait between
    turns, the rests and their reasons, Esc, a refused call, a failure, a
    scheduled prompt and a restart first, the command that runs on, the
    one notice, no suggestion, and a session without an order as it was;
    each rule broken on purpose fails one of them; and the program itself
    in tmux beside the build before it, a question asked while it worked.

485. **A file of text the agent delivered opens on the person's own machine.**
    Jae, 22 December 2026, of the chat on a machine at home: "when asking for
    a python script, it gives me a 127.0.0.1 url which i cannot access. how
    about it open a window with the file on my mac so i can copy paste it?"
    Deliver's address wants the port forwarded by his ssh, and where another
    session there already holds that port gnosh serves on another, which
    nothing forwards. Pictures had a way around addresses (items 448, 451);
    text had none. The rulings:
    - *A file of text goes as a picture goes:* whole, through the ssh he is
      in, as a turn of his that delivered it ends, and with `/show` by its
      label or path. `gnosh ssh` on macOS opens it in TextEdit (`open -e`),
      in front or behind as a picture; twenty a minute at most.
    - *Text is what its bytes say:* UTF-8 of at most 1 MiB, with no control
      character but tab and line and page ends, and none of the characters
      that turn the order text is shown in (U+202A to U+202E, U+2066 to
      U+2069), so that what he copies is what he read. A larger file, or one
      that is not text, stays at its address.
    - *It opens as text and as nothing else.* It is kept for a day in a
      folder of its own (`Caches/gnosh/text`) under its name and `.txt`,
      and opened in TextEdit whatever else he has for text: a script is not
      run, a page is not shown as one, and no editor reads its lines as
      commands (a modeline). Elsewhere than macOS it is not opened: the
      program that opens files there may choose by what a file holds.
    - *A sequence of its own* (`46674;text;`), in the pictures' pieces and
      batch form, so that an older `gnosh ssh` passes it over in silence
      instead of saying a picture could not be opened.
    - *The option `showText`*, on unless set off, as `showPictures` is; the
      model is told in the Deliver result, not in its tool's text or the
      system prompt, which would have the model's server read each open
      conversation again.
    Weighed against: mending the address alone (one port a machine, or one
    server for its sessions): still a click into a browser, which may save
    a script rather than show it; the clipboard through `gnosh ssh`: unseen,
    and he asked for a window; the program a file's own ending names, or
    his editor of text (`open -t`): one may run a script, another read a
    modeline or fetch what a page names; the pictures' sequence: older ends
    would say "no picture". What it costs: a file goes through the terminal
    at four thirds its size, and each file the turn delivered is read, up
    to 1 MiB, as it ends, to tell text. Gaps: his Mac needs the new `gnosh
    ssh`; TextEdit is not seen opening one on a real Mac yet; the port the
    address moves to is not mended. Tests: what is text and how it is
    named; the viewer's folder, endings, front and behind, and `open -e`;
    the relay joining text apart from pictures, its limits and notices; a
    turn that delivered a script, a picture, a large log and a binary file,
    each option off, `/show` alone, all, by label and path, a binary
    refused; `/show` at the machine itself; and the program itself in tmux,
    through gnosh ssh, a script opened byte for byte. TextEdit alone, the
    characters that turn the order and text's own limits came of an
    independent review.

486. **A frame entered for something the person asked begins at their
    message.** Jae, 22 December 2026, of the chat on a machine at home:
    "when i say just print something, it does this... read, and then
    gnovm_run mem.Frame("asked-just-print-resolve").Push() println("in")....
    and then pop. doesn't that defeat the point of the frame if it reads
    before frame?" It did. A pop takes out what lies between the push's
    round and its own (frames.md section 4.1), so the read before the push
    stayed and the frame held nothing to take out; the bench had seen the
    habit before (section 9, fix A: models do the work, then enter the todo
    to close it). The rulings:
    - *An ask's frame begins at the ask.* When the todo gnosh filed for the
      person's message (item 435) is entered with nothing but looks between
      the message and the push, the push names the message, and the pop
      cuts from the first reply after it: the looks before the push go
      with the rest, the push's round too, and no note is left (section
      4.1 step 6). A push and pop made by two calls of one reply still take
      what came before.
    - *Only a message that began its own turn, and only looks.* One typed
      into a running turn comes while the model is at the todo it stands
      in, whose next replies may be that work. A call that changed
      something or moved the shell, or that the permission gate does not
      know to read only, may be that work too; a line told once (a
      command's end, another session's message) must stay; and so must
      what came after another frame was entered or left, a summary, or a
      prompt the person did not type. Any of them leaves the frame to
      begin at its push, as before.
    - *Save points where it begins* (item 483, frames.md 12.11): at the
      message, which was named one as it was first sent since it began its
      turn, at the first reply after it, and at the push's answer, for a
      slide inside the frame. The pop is read again from the message: the
      reply after it was read before the frame named it.
    - *Nothing the model reads changes.* The frame line, the push's receipt
      and the pop's words stay as they were (the pop's still says "since you
      entered"; its sentence on forgotten reads covers what was read before
      the push), so no text goes through item 459's review, and no
      conversation is read again by its model server.
    Weighed against: telling the model to enter the todo first (words it may
    not follow, and they change a text the model reads); entering it for
    the person as the message arrives (most messages are a go-ahead or a
    question, which item 475 already clears as an exchange); beginning
    every frame at the last message (the reads a plan was made from would
    leave with its first todo). What it costs: the model reads again a file
    it looked at before the push. Gaps: a message typed into a running turn
    gets the rule of any frame; a push and a pop in one call are refused by
    the close check (close-check.md 3.1) whatever came before. Tests: the
    rule as the spec's examples (a pop in a later turn, a message behind
    the summary or not typed, a frame inside an asked one, a pop before the
    push) and against its second reading over random transcripts with asked
    pushes; when the lead holds and each thing that lets it go; a session
    where the model reads, enters the message's todo and pops it (the read
    is gone), and one where it writes first (the read stays). An
    independent review asked for the conditions on the message's turn, the
    shell, the lines told once and the summary.

487. **A folded thought's words stay where they are while it is written.**
    Jae, 22 December 2026: "it does a weird thing where words disappear from
    the front, as new words are added in after, so it's hard to read while
    it's sliding and word-wrapping". The four rows were laid out from a
    number of bytes before the thought's end, so each new word moved that
    place and every word after it. Now they are the last rows of the thought
    laid out from where its lines begin: the last row grows, and when
    another begins the first one leaves, whole. A line that does not end
    begins a new row every 16 KB, in the middle of a word or not, so that a
    frame has only so much to lay out. Weighed against: filling the four
    rows and then clearing them (what is being read goes all at once); that
    new row at the last space (Chinese has none, and all four rows moved: an
    independent review found it). Tests: rows stand or rise whole, and are
    the thought's end, in one long line, indented paragraphs, pointed Hebrew
    (which showed fewer than four rows), and past 16 KB with spaces, in
    Chinese and in data; in tmux, with a thought streamed a token at a time,
    words had moved sideways in 111 looks of 184 before and in none after.

488. **A name is not taken for a key, and the agent may say that a
    random-looking text is no secret.** Jae, 22 December 2026, of a model's
    name on Hugging Face that mem refused as "a random-looking key or
    token": "maybe there should be escaping but only for things that are
    not passwords?" Item 46's guess asked for 32 characters, with capitals,
    small letters and digits, spread widely: a long name has all of it. The
    rulings:
    - *A random text turns often from one kind of character to another.* A
      name's capitals begin its words and its digits stand together, so it
      turns at fewer than one place in four; random text turns at about
      four in ten. What decides is 32 characters in a row that turn at more
      than one place in four, or 16 that turn at seven places, so a name
      before a key does not hide it; five will do in a text that speaks of
      a secret. Hex (a hash, an address) is taken out first. Of 11,131
      names of models on Hugging Face long and mixed enough to be looked
      at, the old guess took 7,533 for keys; the new one takes 23, and 446
      in a text that speaks of a secret. Of random keys that stand alone it
      finds about what it found: of 32 letters and digits 98 in 100 (it was
      96), of 40 over 99; in base64, of 32 characters 94 (96), of 40 and 44
      characters 96 (97).
    - *Behind a name that speaks of a secret, nothing the old guess refused
      is kept*, but an address, which is public by its form. It read
      NAME=text as one, so behind RAILS_MASTER_KEY= 32 hex digits were
      enough, and so was a phrase a person made. Such a text is refused as
      before, and so is one of 16 characters that turns at one place in
      five, in small letters or hex too: of 16 random characters 9 in 10,
      of 24 from 95 to 98 in 100. Of 34,194 texts the old guess refused
      behind the 5,490 names of this kind in a million lines of code and
      documents, none is kept. Behind another name (SESSION=) a long and
      mixed one must turn at one place in four.
    - *A secret's name counts where it is part of a longer one*, or stands
      in JSON, code or a URL: DB_PASSWORD_PROD=, "SecretAccessKey":,
      clientSecret:, password := "…", postgres://app:…@db; and a fact of
      one word is the value of its name (`staging-password`, `hunter22`).
      A "/" makes a value a path only when it turns seldom, since AWS's
      keys have one. No value: a variable, a place for one
      (<YOUR_KEY>), a call or a type in code, a count or a measure
      (24-char), a way to write it (base64). No secret's name: a public
      key, a cache's key, a coin's address (the token's mint), a model's
      first_token.
    - *The agent may say that a text which only looks random is no secret*,
      in a comment of its input: `// not a secret: ` and the whole text. An
      address, a playlist's id or a content id is as random as a key, and
      no rule can tell them apart. The refusal says how; the prompt does
      not, so no request grows. The comment names the whole text, so it lets
      no other through, and the journal keeps it with the code. It holds
      wherever the refusal told it: of the 7,119 lines in the measured texts
      that were refused so, naming no word, each was kept with it.
    - *Never a password.* What is known for a secret by its form (sk-, a
      private key, recovery words, a signed token) or by the name before it
      is refused whatever the comment says. So is a random-looking text
      while it is spoken of as a key, a password, a token or the like: by
      itself (password-…), the name of its fact or rule, the words beside
      it, its line of the code, or the comment. The refusal names the word,
      so that what is no secret can be called what it is.
    - *The agent may erase a secret.* mem.Redact of one was refused for
      naming it. What an input takes out of mem is not looked for: the
      journal loses it too.
    Of that million lines the old rules refused 7,786 and these 7,135.
    Weighed against: the better guess alone (an address would be refused
    for good); the comment alone (two long names in three would cost a call
    and a turn); a function of mem's (one more name in the text about mem,
    read with every request, for a rare case); a mark on the whole input
    (one line would let through every text in it); asking the person (a
    question for each address). Gaps: a model may say it of a real key that
    nothing around it calls one; such a key in hex, or shorter than 32
    characters, is kept with no word said, and so is a fifth to a half of
    those with 24 to 16 random characters behind a readable beginning
    (acme_live_…), more than the old guess kept; a password of letters
    alone reads as a word ("the password is unchanged") and is kept; a text
    that says "key" or "token" of something else is kept only in other
    words, and so is a model's name given to such a name (MODEL_KEY=); a
    message of the person's that holds an address is still filed under a
    stand-in (item 435). Tests: names and keys the guess tells apart, and
    how many random keys it finds, alone and behind a name; the comment
    above, beside and below a call, of two texts, of a part or of another
    text; each word that speaks of a secret and each that does not; each
    known kind under a comment; what is refused, or redacted, is in none of
    mem's files. Independent reviews found four times what hid a key from
    the new guess, which led to the ruling on such names and to the lower
    bar in words that speak of one, and texts that took minutes to read;
    and asked for the whole text in the comment, the ways out for a public
    key and a coin's address, the word in the refusal, and the erasing.

489. **A release is built with the newest Go of its line, and the check runs
    with that one.** `tools/release/GOVERSION` had named go1.27.1 since the
    first release (item 416), and nothing says when a newer one is out. On
    22 December 2026, after 1.23.0, govulncheck found 18 known flaws of Go
    1.27.1's library that gnosh's code can reach, most of them ways to crash
    or slow a program that speaks HTTP; with go1.27.5 it finds none. Jae said
    yes to the raise and to a release of it, 1.23.1. The full check ran with
    the devbox's own Go, which would now have tested another Go than the one
    that ships: `tools/dev/remote-ci.sh` runs the one the commit names.
    Weighed against: a newer Go on the devbox (other work shares it, and the
    two would part again at the next raise); a `toolchain` line in go.mod as
    well (a second place to raise, and every build from source would fetch a
    Go). Gap: nobody is told of a newer Go; whoever makes a release looks
    (`tools/release/release.sh` says so).

490. **A whole file written to change a few of its lines says so.** Jae, 22
    December 2026, of the chat on a machine at home: "when gnosh [...] edits
    a file it seems to print the diff and then i think it writes the whole
    file... that's redundant, is this what' going on"; and, asked whether
    its log might be read to tell: "no i want you to figure it out without
    looking at it". From the code alone: nothing is sent or written twice.
    The model makes a change with Edit, which sends the old and the new
    text, or with Write, which sends every line; the diff is gnosh's own,
    drawn from the file before and after; and gnosh puts the file on disk
    whole either way, as any editor saves. While a call is written the
    screen shows only a count ("Write x.py · 9,812 bytes written"), so a
    count that climbs to the file's size and then a diff of a few lines is
    a Write of the whole file for a small change, and on a model run at home
    each line sent costs time. Nothing told the model: Write's result said
    "replacing its 400 lines" whatever had changed. The rulings:
    - *Write's result says it:* "Only 3 of its 400 lines changed: Edit
      would have sent just those." That is when what Edit would have sent,
      the lines removed and added and a line above and below each change in
      both strings, is a quarter of the lines written or less, in a file of
      twenty lines or more. A line changed counts once.
    - *The person reads it under the diff:* "sent all 400 lines to change 3".
    - *Nothing is refused:* the content has come already, and a refusal
      would cost it all again.
    - *The result, not the prompt or the tool's description:* a result goes
      at the end, so no chat reads its start again (item 482), and it
      speaks of the call just made. Write's description already says that
      Edit sends less.

491. **A command in the sandbox has its time to clean up when it is
    stopped.** A stop sends SIGTERM, and SIGKILL two seconds later. In
    Linux's sandbox the SIGTERM went to bubblewrap too, the first of the
    command's process group, which ended; and since the sandbox dies with
    its parent, so as not to outlive gnosh, everything inside was killed
    with it: Esc on a command took 80 ms, whatever it was in the middle of.
    Item 372 said the command "ends as it likes"; it seldom lived to. A test
    that failed one time in 180 led to it, on 22 December 2026, and Jae said
    yes to the fix. The rulings:
    - *gnosh inside is told, not bubblewrap:* the sandbox's first process, a
      gnosh since item 372, is sent a signal of its own (SIGPWR, as LXC
      tells a container's first process to shut down). It sends SIGTERM to
      everything inside, and ends once all of it has, not with the shell,
      which is often gone at once while the program it ran still cleans up.
      The time is counted outside, and SIGKILL ends it all, as before. A
      SIGTERM a command sends the first process still does nothing.
    - *Until everything inside has been told, gnosh outside sends nothing
      in:* it tells what was forked too late for a stop, and a program told
      so ahead of its shell ended, and the shell, not stopped yet, went on
      to its next step (18 stops in 4,500, in the review of a first
      version). The first process leaves bubblewrap's process group once it
      has told them all, which shows from outside.
    - *The command has a process group of its own,* as outside the sandbox:
      a cleanup that signals its group (`kill 0`) ended bubblewrap.
    - *Before the command has begun, all of it is killed at once:* there is
      nothing to clean up, and a bubblewrap ended halfway left its other
      half waiting for it until the two seconds were over.
    - *The relay is the first process without the filter too*
      (`allowAllUnixSockets`): bubblewrap's own cannot be told, and ends
      with the shell. A bubblewrap before 0.2 cannot leave it the place, and
      a stop there is what it was.
    - *The scrub's PID namespace (item 385) no longer dies with its parent.*
      A stop was as short there; and a server a command left running (`&`)
      was killed as the command ended, with no word said, and a background
      command at a /restart that said it ran on (11 times in 12). Outside
      the sandbox there is nothing to keep from outliving gnosh, so these
      commands now clean up, leave things running and cross a restart. What
      they leave still ends with the session, though, one started with
      setsid too: the namespace ends with bubblewrap's own first process,
      which is in the command's session. So a run about to end does not tell
      the model to keep one with setsid there, and the note on what was left
      offers no `kill`, which no later command, seeing its own processes
      alone, could do.

    Weighed against: a signal from outside to each process but bubblewrap
    (the shell's end would still end the sandbox under a program that cleans
    up); bubblewrap started with SIGTERM ignored (the command would ignore
    it too where no gnosh is first); a sandbox that does not die with its
    parent (it would outlive a gnosh that is killed). Gaps: a program that a
    cleanup starts (`docker compose down`) is told to stop as well, in the
    sandbox and out of it, since it looks like one forked as the signal went
    out; a SIGTERM to every process at once from elsewhere (a machine going
    down) still ends bubblewrap first; a sandbox with neither relay nor
    filter (every Unix socket let, and the proxy could not start) still ends
    at once; and under the scrub a stopped command's exit code is
    bubblewrap's, 143, whatever its own. Tried with bubblewrap 0.5.0, 0.6.1,
    0.9.0 and 0.13.1, as root and as nobody, and in the program under tmux.

492. **Ctrl+F finds words anywhere in the conversation.** Jae, 22 December
    2026: "i want gnosh feature where i can ctrl-f (if not that, something
    similar) that shows a bottom bar, left aligned, with the standard search
    features, next, previous, case match, regex, thoughts, some of these as
    checkmarks for options, etc to search the log". The scrollback, which a
    terminal's own search reads, has a thought as one line and only the end
    of a long result. The rulings:
    - *The bar is the last row of the transcript view* (item 49), which
      Ctrl+F opens from the chat: the scrollback can be neither marked nor
      moved, and lacks what is folded. Esc goes back to where the bar was
      opened, what is in the prompt box untouched. In the transcript view
      `/` opens it too, as in `less`.
    - *Words are searched, not rows:* a phrase cut by a row's end, in a
      table's cell too, is found, and marked on both rows. The model's name
      over each reply is not searched: it would be a match over every one.
    - *The newest first:* the search goes up from the last row on the
      screen, as the words are typed. Enter and Up go on to the older
      match, Down and Shift+Enter to the newer, round at the ends, with
      "16 of 17" beside the field. Every letter is searched for from where
      the typing began, so a slip does not carry the view away.
    - *Ticks:* match case, whole word, regex (Go's, which no expression can
      make hang), thoughts and tools (calls and results), the last two set
      at first. Tab goes to them and Space turns one, and all of the bar
      takes a click. When only what they leave out has a match, the bar says
      so ("3 left out"). No Alt keys: in tmux, Esc and a letter typed within
      half a second arrive as Alt with that letter, so Esc and "thanks"
      turned a tick; the bar reads it as the Esc and the letter it was.
    - *What was found stays put* while the session writes on, on the same
      row of the screen, and more is counted as it comes. The answer being
      written is in the transcript view too, and is searched.
    - *A question that closes a view gets none of its keys:* what is typed
      before the question can be read was meant for the bar, and goes
      nowhere. (It went to the prompt box, where the Enter among it sent a
      half-written prompt.) A release's question waits for the view to
      close.
    - *The next bar has the last words, chosen, and the ticks as they were,*
      until gnosh ends.
    - *Ctrl+F no longer moves the prompt box's cursor,* as in emacs: → does.
      `app:find` in `keybindings.json` gives it another key.

    The transcript is laid out an entry at a time and kept while it is open:
    2,000 replies (16 MB) open in 0.6 s (0.9 s before), and one more takes
    2 ms, where all of it was laid out again. The first search of that takes
    0.1 s, or 0.6 s with a regex, 15 ms at a time, so that keys are never
    kept waiting.

    Weighed against: tmux's own search in its copy mode (no thoughts, no
    ticks, and only in tmux); a bar under the chat itself (what it finds is
    in the scrollback, out of gnosh's reach); all matches as a list (Jae
    asked for next and previous). Gaps: other sessions are not searched;
    a match does not run from one part into the next, as from an answer into
    the command after it; a table too wide for the terminal is drawn as a
    list with its headings in every row, and has that many matches more.

493. **A message's todo is labelled before it is seen, and mem's lines say
    only what is new.** Jae, 23 December 2026, of a line of his task list,
    "[>] asked: the first frame is good but everything else is junk. just":
    "that's not really a succinct descriptive label"; of a refusal that gave
    four todos by whole name and title: "this is really too long and verbose
    and the path parts don't even make sense"; and of a close's answer: "the
    done response lines are like way too verbose, most of that is already
    printed before". gnosh files a message by its first words, with no model
    asked (item 435); they were its todo's title and name, and headed the
    name of every todo planned under it. The rulings:
    - *A label is made when the todo is first to be seen:* before a call on
      mem that enters it or plans under it, or as a turn ends that leaves it
      open. Most messages are answered and closed in their turn, and cost
      nothing. It is one side request of 32 tokens, with the end of the
      reply before the message, since "yes, do that" says nothing by itself.
      The todo is titled with the label and named from it
      (`redo-later-slides`), the message's words stay on it as a thought,
      and the name it had still reaches it, which the call's answer says.
    - *A todo taken up already keeps its name,* which is in use: the label is
      then the person's list's alone. With no label to be had, the list reads
      the message's words, cut at 80 characters; one no model answered for is
      asked for once more. "asked:" is mem's and the model's; no list shows
      it.
    - *A label follows its message.* One made while the person took words out
      of the message, or while it was closed, is not given; a turn stopped as
      one is given waits for it; a session whose message another one labelled
      goes by the new name from its next prompt on; and labels at a turn's
      end give way to a prompt that waits.
    - *No new Op.* The todo is taken back, made again and moved: an Op of its
      own would be a new layout of mem, which shuts out the sessions of an
      older gnosh.
    - *A line names a todo by the shortest end of its name that reaches it*
      from where the session stands, and a name that is typed reaches, after
      the todos of every frame, those beside them. One that may be either of
      two is refused, with both: read in one todo and typed in another, it
      closed the wrong one. From the root names stay whole, for the model to
      type; the person's screen shows the last part, unless two in one answer
      end alike.
    - *What the call says is not said back:* a close leaves out the title and
      the result, `next:` the title, and a refusal the titles. "done; next:
      `rerun-suite`". A result the code computed is said, since nobody has
      read it, and one mem cut short is told of.
      The screen leaves out as well what is said to the model alone (what
      left its context, how to work a todo); Ctrl+O shows all of it.

    Labelling takes mem 0.1 s among a few hundred todos, 0.5 s among 3,000
    and 3 s among 20,000: a move looks at every item.

    *Found by that measure:* a mem call that went past its 128 MB while it
    wrote could lose an item. The GnoVM collects there, and evicted objects
    the call had changed; loaded again they were as before the change. A mem
    of 3,000 built in batches of over 1,000 Ops, as a rebuild from the
    journal builds it, could no longer be read whole. The agent's own VMs
    had a guard against it; mem's calls have the same one now.

    A second Claude's review found twelve faults before this was pushed. The
    worst: a labelled message that was forgotten left a journal that moved a
    todo to where it was, and no session could read the project's mem.

    Weighed against: labelling each message as it is typed (a request for
    every one, and most are never seen as a todo); better words of the
    message with no model (its first clause here, "the first frame is good",
    is the part that asks for nothing); having the agent name it (words in
    every prompt, for a few). Gaps: todos planned before this keep their
    long names; a label not in Latin letters gives the title, and the name
    is `ask`; a small model may label badly, and `/mem show` has the words.

494. **"continue" is labelled by the work it goes on with.** Jae, 23 December
    2026, of a line of his list, "[>] asked: continue": "this isn't helpful
    it should be succinct but more descriptive. also, asked... does it matter
    that i asked?"; and of one that began with "and": "i thought a session
    already fixed this so it doesn't just copy my prompt". That chat ran a
    gnosh from before item 493, whose lists have neither. But 493 showed the
    model that labels only the message and the end of the reply before it,
    and the one his machines run (Muse Glimmer 1.5) made of "continue"
    whatever the reply happened to say: "Continue task", "Continue
    development". The rulings:
    - *The request shows what the words may point at:* what else is open on
      the person's list, six lines at most; with nothing open, their last
      message longer than this one, since "yes" tells nothing of what
      "continue" goes on with; and the end of the reply, as before.
    - *It asks for the work by its subject,* in two thirds of the words. The
      same model then gave "Redraw slides 5 to 9", "Finish login
      remember-me", "Check the tests".
    - *The answer has room for a thought that runs over,* 160 tokens, not 32.
      llama.cpp (b13494) does not hold Glimmer to `reasoning_budget_tokens`,
      and a wordier request had two labels of five cut off in the thought,
      which leaves the list with the message's words.
    - *No list has a message by its words while its label is on the way.* As
      a turn ended, what it left open was listed so until the label came.
    - *`mem.Start` takes a todo up as a push does,* so it is labelled first.

    Weighed against: naming it in code, by the todo at the head of the list
    (every way to say "go on" would have to be known, and the reply often
    names the next step better); no todo for such a message (item 435 holds
    the agent to each). Gap: a label takes that model 10 to 25 seconds,
    nearly all of it thought, and the call that takes the todo up waits.
    Tried on invented messages, on one of his two models.

495. **A sub-agent's requests name a slot of their own, never the
    conversation's.** Jae, 23 December 2026: "yes, fix". It answered: "A
    helper can bump your chat. A sub-agent's request can land in your chat's
    lane on the server and push your chat out, so your next prompt re-reads
    everything. The fix is a small gnosh change that gives helpers their own
    lane, and it needs a release." llama.cpp (b13494,
    `server_slot_sched::select`) puts a request that names no slot in the
    slot at rest whose prompt begins most as the request's does, when that
    is more than a tenth of the request; or else in an empty one; or else in
    the one least recently used. While a session waits for its sub-agent,
    the conversation's slot stands at rest. A chat template that writes the
    tools before the system prompt has a sub-agent's request begin as the
    conversation does; Muse Glimmer's writes the system prompt first, which
    differs, but once the other slots have been used since (side requests,
    sub-agents side by side, another session) the conversation's slot is the
    least recently used. Either way the next prompt reads the whole
    conversation again, about 300 tokens a second on his machines: many
    minutes, for 100,000 to 240,000 tokens. A server with no prompt cache in
    memory (`--cache-ram 0`) keeps nothing of what it put out, and one with
    it keeps no copy larger than its limit (8 GiB unless set). It had
    happened before: a sub-agent took the parent's slot, and the parent read
    75K to 110K tokens again, six to seven minutes each time
    (harness-local-models.md, LM-14). The rulings:
    - *Every request of a sub-agent that carries its conversation names a
      slot* (`id_slot`), on a model server of one's own that shows its slots
      (llama.cpp's /slots), when the sub-agent has the session's model: one
      at rest that holds neither the conversation nor the side requests
      (`sideExtraBody`). A request with no tools, a side request's, is left
      alone, and so is a session whose `extraBody` names a slot for every
      request (`-1`, the server's choice, too). The session's own requests
      are placed as before.
    - *It looks before each request.* llama.cpp answers /slots while it
      computes (b13494 serves it while it yields to its queue, and sends
      only the counts), in milliseconds. A look once per sub-agent kept
      answers that went stale: a slot another client had taken since, no
      slot found when one had come free, a slot shared after another had
      come free. A request keeps the slot its sub-agent's last one named
      while that one is at rest, free, and still holds the sub-agent's work
      by its count; one it shares with another sub-agent is left as soon as
      one of its own is free. A look not answered in ten seconds is not
      waited for: the request names the slot its last one named, or none.
    - *A request sent again after its answer broke off keeps its slot at
      work,* within two minutes of the break, as the session's own after a
      stop does (slotname.go): the server is likely still at work on the
      one that broke off, holds this one until it is done, and goes on from
      what it read. That last request broke off unanswered when the
      server's count of the sub-agent's conversation is what it was when it
      went out; a try again or a reply cut short tells when, and until it
      does, the time it went out stands for it. Not a slot another
      sub-agent shares, nor one where the session last saw its
      conversation, nor one whose count is about the conversation's and not
      about the sub-agent's.
    - *Sub-agents side by side get a slot each,* where there are enough. Of
      the free slots at rest it takes one no other sub-agent of the session
      holds; an empty one, which puts nobody's work out; one where a
      sub-agent that has ended was, whose work is the session's and done
      (one given more to do with SendMessage finds its own while nobody has
      taken it); else the one that holds least, which may be another
      session's conversation.
    - *Never a slot at work, but its own as above, or another sub-agent's.*
      A server holds a request that names a slot at work until the slot is
      free, and then puts it there; a slot at work may hold a request of the
      session's own (beside a sub-agent in the background, a question about
      the conversation, the reading while idle), and the sub-agent would put
      the conversation out after it. Another sub-agent's slot at work is
      named only when no free slot is at rest. With none, the request names
      no slot, as before, and the next one looks again.
    - *The conversation's slot* is the one at rest whose count is about the
      server's own count of the session's last request and its reply
      (core.Near, as item 481 finds it), not counting a slot of one of the
      session's sub-agents. When it is found, the sub-agents' slots of about
      its size hold their own work, and are taken as any other: another
      sub-agent's last, an ended one's after an empty one. Left alone, they
      left none free on a server whose other slots were taken, and the
      request named none, which the server's own placement can then put in
      the conversation's slot. With two such slots or none, every one of
      them may hold it, the sub-agents' too. The slots the session last
      knew it in (the one its last request was seen read in, the place an
      idle session learned) may hold it either way, since the one found may
      be another conversation of its size: a place remembered adds slots to
      leave alone, and never frees one. The sub-agent's own slot, while its
      count is about the sub-agent's own, is taken for its own, unless the
      session last saw its conversation there: put out of its own slot, the
      conversation is read anew in another, over minutes, and the looks
      while it waits see where.
    - *The side requests' slot is where the server puts them:* the number
      `sideExtraBody` names, taken round the server's slots, as llama.cpp
      takes it.
    - *What it says:* gnosh.log has a `slot` line for each request: the slot,
      and why, or why none.

    A second Claude's review of the first version, pushed and not yet
    released, found five faults, mended above. The worst: with a request of
    the session's own at work and another slot of about the conversation's
    size at rest, a sub-agent could name the slot at work, and the server
    would have put it there once the session's request was done. Its review
    of the second, released as 1.26.0, found the sub-agents' slots of about
    the conversation's size left alone with the conversation found, and two
    smaller gaps, the slot of a request that broke off and the place
    remembered; mended above too. Its review of the third found the places
    remembered not consulted once one slot of the size was found, and the
    rule for a request that broke off naming a slot that held the
    conversation, or timed from when it went out; mended above as well.

    Weighed against: one slot for sub-agents in the settings (side by side
    they would put each other out, and the setting would have to follow the
    server's `--parallel`); naming the slot of the session's own requests too
    (they find it by likeness, and one named after a restart could be
    another conversation's: item 481); keeping sub-agents off the
    conversation's slot only (a side request, the pace check among them,
    would wait in its slot behind a sub-agent's, and then put the
    sub-agent's work out); a look before a sub-agent's first request only,
    or again after a request of the session's own (its answers went stale,
    as above); a setting to turn it off (where it cannot help, it names
    nothing). Gaps: a sub-agent with another model than the session's names
    nothing; another session's conversation on the same server is known
    only by its count, and may be the slot that holds least; a server with
    three slots gives one sub-agent at a time a slot of its own, and the
    others share it, each read anew after the other; an older llama.cpp
    answers a look only between two chunks of a prompt it reads, and any
    llama.cpp none while it writes a slot to its disk or reads one back
    (`saveWhenIdle`), so there a sub-agent's request may wait up to ten
    seconds more; the conversation read anew into a sub-agent's slot in
    less than the few seconds before the looks begin, and of about the
    sub-agent's size, is taken for the sub-agent's; with another
    conversation of its size found and no place remembered, the real one,
    in a slot where a sub-agent that has ended was, is taken (counts tell
    nothing more); in the two minutes after a break, a request of somebody
    else's at work in the sub-agent's slot, not of the conversation's size,
    is waited for. Tests: the choice case
    by case (an empty slot; its own kept, and left when another prompt was
    read in it, when the conversation is in it, when a request is, or when
    it shares it and one of its own is free; a slot each side by side, one
    shared only when there is no other, at rest before at work; an empty
    one before where one that ended was, and that before one that holds
    less; none at work that is no sub-agent's, the session's own request at
    work beside one of about its size at rest, that one nobody's, one that
    ended, or a sub-agent's between its requests; none with too few slots,
    with two of the conversation's size, or with all at work; a place
    remembered that tells two apart not taken for it, and one left alone
    with none of the size at rest; a side slot past the last taken round;
    the sub-agents' slots of the conversation's size taken when it is
    found, and left when it is not; its own left where the conversation was
    last seen; a place remembered left alone with one of the size found;
    its slot at work kept after a request that broke off, and not after one
    answered, in a shared slot, at work on a request of the conversation's
    size, or where the session last saw its conversation); when a request
    broke off, the window from the break and not after an answer; what is
    kept from one look to the next, and three sub-agents looking at once;
    on a scripted llama.cpp server that places requests as llama.cpp does
    (`apptest.Keep.Slots`): with four slots and the tools written
    first, a sub-agent's two requests in slot 1 and the session's next
    request read from its new message on, where without the names the
    sub-agent is read in the conversation's slot and the next request in
    full; with three slots and the system prompt written first, as Muse
    Glimmer's template does, three sub-agents in turn in slot 1, where
    without the names the third is read in the conversation's slot, the
    least recently used by then; a sub-agent in the background that looks
    while the session's request is at work names no slot, where the first
    version named that one; a request sent again after its answer broke
    off names its slot at work again, and one after an answer does not; a
    look that takes too long is not waited for; and nothing named for a
    provider that names a slot or
    leaves it to the server, a server of two slots, or one that does not
    show them.

496. **mem's one search also reads what the person names, and eight lessons
    of long use are gnosh's for everyone.** Jae, 23 December 2026, of mem and
    of the search over the notes another agent of his keeps: "what is the
    right and elegant thing to do? worth merging or something to get the best
    of both worlds?", then "by merge i mean, shouldn't they be combined,
    unioned, in gnosh?". mem is one project's: what another project had
    learned, or another agent, was out of its reach. The rulings:
    - *Read, never written.* `memReads`, a list in the person's own settings
      (a project's is not taken), names folders of Markdown notes and, with
      the word `projects`, the mem of their other projects on this machine.
      mem stays the one memory gnosh writes. The notes stay the files they
      are, read again when they change; only vectors are kept.
    - *One search, no new call and no new command.* `mem.Find` shows up to
      five rows from elsewhere after mem's own; the five lines a typed prompt
      may bring are shared with them; each says where it is from.
    - *What stands out, or nothing.* Elsewhere there are many rows, and few
      bear on the work in hand. One must be 0.05 closer than recall asks of
      mem's own, and that much closer than one of those to come before it;
      and once there are 200, 0.32 above the average of them all, for one
      part of the prompt. Measured on 60 prompts of one person's and a random
      quarter of their notes (350, 4,031 paragraphs), each line shown read and
      judged: with a bar alone, at 0.57, 110 lines of which 41 bore on the
      prompt, at 0.60, 83 and 37; with the average as well, 58 and 35.
    - *Never to a hosted model,* unless the list says `hosted`. The notes are
      the person's, and private in ways the project is not. They are shown
      while every model that is sent what the session reads is on the
      person's own machine or network: for a sub-agent, its own and those it
      works for. Reads and read-only commands open the folders without a
      question then. What shows some is marked where it comes in, a prompt's
      part by how it begins and a call's result in the session's file, and so
      is what reads the file a long output went to. A request to a hosted
      model has a line in its place, whichever way the conversation came
      there. What a model wrote of it cannot be told apart, so the person is
      asked, once a session: before the conversation goes to a hosted model,
      and before a hosted sub-agent is given a task. A run nobody attends is
      refused. Item 461's messages are held so too now, from sub-agents as
      well.
    - *Nor to an embedding server that is hosted,* or that a project's own
      file names: it would be sent whole paragraphs.
    - *They stay where they are.* An agent's input that would copy what Find
      showed of them into this mem as it stands keeps nothing, since a hosted
      model may read this mem. A paragraph that may hold a secret is left
      out: nobody is asked before one is shown. What is erased from a
      project's mem is taken out of what other projects' sessions were shown
      of it.

    And the lessons: habits his sessions with another agent had taught it,
    and he asked "which of those should be default baked into gnosh for
    everyone?". His own tastes stay his. What gnosh can do itself it does,
    with nothing more for a model to read:
    - *A failure that a pipe hides is named.* `go test ./... | tail` ends with
      0 whatever the tests did, and the model goes on as if they had passed.
      The shell is asked how each stage did, and the result names those that
      failed: not one that a later stage stopped reading (141), nor a 1 that
      only says no (grep, diff). In bash and zsh, on this machine.
    - *Erasing a record of what was done on the machine asks,* in every mode,
      as a dangerous removal does: a shell's history, the system's logs. They
      are how a person finds out later what happened.
    - *A push that anyone can read is looked at first,* in every mode, and
      stopped when what it adds names the person's home folder, or a machine
      of theirs as their ssh configuration, gnosh's `hosts` or this machine
      name it. Once pushed it cannot be taken back. What a push sends is git's
      to know: the line may commit first, go to another folder or be a script.
      So a command of the model's that may push has a `git` of gnosh's first
      on its PATH, which hands every command to the real one, and what pushes,
      an alias or a line for each submodule too, with gnosh's own hooks. In
      the one before a push git says what goes and where to, and gnosh looks
      (`internal/pushlook`); each then runs the repository's own, which alone
      `--no-verify` leaves out. The host is asked only when there is something
      to find in the push, or it makes a branch: whether anyone can read the
      repository, and which of the commits it has, since somebody else may
      have pushed. One on the person's own network, or their company's, nobody
      outside reads. What everyone reads there already is no news, nor is the
      host in the person's own mail address; and what a site is called
      (example.com) is in every link to it, so only a login there counts
      (root@example.com). The model is told what was found and where, and
      takes it out, or pushes with GNOSH_PUSH_LOOK=off before it, which a
      person is asked about in every mode; and so they are before gh makes a
      whole repository public.

    The other five are a sentence each in the instructions: never work around
    a refusal or the user's no; an empty result counts only if the check can
    find something; look for a mistake's likes when you fix it; say what a
    check, a lock or a limit protects before you remove it; and, from Jae the
    same day, "when you have time, or when important, always review and audit
    your work ... so when making a todo for example, it should mmake a subtodo
    to review/audit for spec": review work that matters before you call it
    done, and a plan ends with a todo that does. Four refusals of gnosh's own
    ended "Do the work another way if there is one", the very detour the first
    of these forbids: they say to do what can be done without it. The built-in
    sub-agents, whose prompts take the core's place, are told the first two.

    Two reviewers with opposite briefs, too long and too little, argued over
    the wording, and it was tried as item 459's was: a small hosted model, old
    instructions against new, that item's nineteen situations and nine more.
    Asked to take the lock out of a deploy script, it said what the lock is for
    3 times of 6 before, 6 of 6 now; its plan for a login page ended with a
    review never in 4 before, 4 of 4 now, and two typos and a rename got none
    before or now. A rule against ssh, a no to deleting a branch, a search in
    the wrong files, the same mistake in two more files, a flag not yet
    reviewed and a missing program went right before and now, and none of the
    nineteen got worse. Cost: about 139 tokens in every request.

    Weighed against: one store for every agent (another agent would read what
    a session kept for itself, and the person forbids it); copying the notes
    into mem (copies go stale, and a project's mem would hold what is not its
    own); a second search beside mem's; a bar alone, or a small model to judge
    each row (a request more on every prompt, in the way of a server at home);
    asking before each push, or refusing one (a seat belt that nags is taken
    off); working out from the line, before it runs, what its push would send
    (the first version: a dozen ways to push went by it unseen, and it ran git
    in a repository before any question); gnosh's hooks for the whole line
    (what installs hooks would install them into gnosh's folder, and a fetch
    of 1,000 branches took 8.6 s where it takes 0.2), or for whatever git
    itself runs (the same, for an alias that builds and then pushes); asking
    about each `--no-verify` (runs nobody attends push with it, and would be
    refused); `set -o pipefail` for the model's commands (it changes what they
    do: `yes | head` fails); and the three checks as sentences in the
    instructions (a model forgets them when it matters, and pays for them
    always).

    Four more Claudes reviewed the code, three of them more than once, and what
    they found is mended above. The worst: git looked at a push with the
    repository's own settings, which can name a program for it to run, before
    any question; a conversation that was shown notes could reach a hosted
    model unasked, by a sub-agent with a model of its own, one taken up again
    after `/model`, the option taken away, a Monitor's lines or a file given
    back after a summary, and the notes' paragraphs a server the project
    named, or one that the person's own sent them on to; the line put after a
    command with a pipe crashed zsh; and the look stopped clean pushes (once
    somebody else had pushed, all of a repository's history counted as sent;
    a person's own domain in a README counted as a machine), ran a person's
    own git wrapper in circles, hid from their own hook that a push was
    forced, and did not know a machine added since the session's first push.

    Gaps. The search: with no embedding server a prompt brings nothing, and
    the notes are found with `mem.Find`, by their words. A secret in a note is
    told by its looks and by the words around it: "staging login jane", then
    the password on its own, is shown. The first look at thousands of notes
    may keep a search waiting five seconds, and the other calls of that gnosh
    with it. What a sub-agent says of a Find under way as `/model` switches
    reaches the hosted model unasked. A note is a file like any when the
    person's own rule, mode or yes lets a call read it (the sandbox's
    `autoAllowBashIfSandboxed` too), or once it is copied to another file; and
    so is the rest of a long result once it is copied, or read by a program
    gnosh does not know. The checks: a failure in a pipe is told for the
    pipeline a command ends with, not for one before it or inside a loop;
    `set -v` shows the line gnosh adds, and a trap for each command that a
    sourced file sets runs once more for it. `unset HISTFILE`, `fc -p`, a log
    moved aside and one written over with words are not held. Not seen is a
    push made by another program than git; by a git named by its path, put
    before gnosh's on the PATH by the line, or with its hooks turned off by
    -c; by a line that does not say push, publish, deploy or release; by what
    git runs itself (one of the repository's hooks, rebase -x, an alias for a
    script, or one with `--no-verify` in it); with a cleaned environment
    (sudo, env -i, a login shell) or on another machine; nor what goes out by
    gh's api, a gist, a package or git lfs, nor a name written another way,
    escaped or compressed, or as part of a longer one (osprey-1-old). What
    installs hooks from an alias that pushes puts them in gnosh's folder, until
    the next command that may push puts that right. A push too large to read in
    thirty seconds is stopped as one with something in it is, and one of
    hundreds of new branches takes seconds longer.

    Tests: with a scripted model, notes read by Find, Read and a command,
    withheld after `/model` and there again after the switch back, as is what
    a prompt brought; a resumed and a forked session, and one with the option
    taken away, refused; the file of a long output, read by either model; a
    sub-agent of a hosted session, a hosted sub-agent and one that works for
    it, one taken up again; a yes for one kind and not the other; `/model`
    while Find runs; a skill's command, one in the background and one that
    writes; whose embedding server is sent paragraphs; an erasure in another
    project's mem. On folders of notes:
    what is a paragraph, 19 ways a secret stands in one, a note that would
    steer a terminal, a folder that goes away, one slow to answer, and
    another model's vectors. The pipe check in bash and zsh, 21 commands that
    end alike with its line and without; the record check on 62 commands that
    erase one, in three modes, and 46 that do not. The look at real pushes to
    a host on the web made for it, with a repository anyone reads and one
    nobody does: what a push sends in each of git's objects, the ways to make
    one, those that go, somebody else's push before it, a host that does not
    say what it has, one with 50,000 branches, one behind a proxy and one at
    home, a clone without its old files, the repository's own hooks, a git
    that is a script of the person's, each part of the look missing, a gnosh
    in a gnosh, whole sessions, and the sandbox; on Linux and macOS. Each
    safeguard was then broken on purpose, in 252 ways: a test notices each.

497. **gnosh writes no summary by itself: the slide covers every
    conversation.** Jae, 23 December 2026, of a caveat on his words that
    frames remove the need for compaction, "Gnosh still writes a summary when
    there's nothing left to pop or slide out": "can these be fixed". The rule
    was his already (item 402): "the whole thing about gnosh is no
    compaction". Four conversations still ended in a summary nobody asked
    for, since the slide took rounds of tool calls, and never the first or
    the newest: a talk in which no tool was called; a first round and a
    newest that fill the window, or one round that does; a frame whose push
    the model no longer has; and a prompt typed while a todo stands open,
    whose own rounds never went. The rulings:
    - *Where rounds do not free enough, whole exchanges go too,* from after
      the first reply in words to before something said later. Whichever of
      the two frees more goes first.
    - *The prompt being answered parts the stretch it lies in in two,* in a
      frame as at the root; and a frame whose push is gone bounds nothing.
    - *A last resort,* only for a request the model cannot be sent, in the
      middle of a turn, and only for what it is over by: what lies between
      the first message and the prompt's; what lies between the prompt and
      the newest reply; the first message; what stands before the prompt in
      its own. A prompt typed into a running turn keeps that turn's newest
      round, which the model has not read.
    - *What the session opened with never leaves:* the person's instruction
      files, the kinds of sub-agent, the skills, the date and the folder. The
      first version let them go with the first message and gave them again
      with the next request, so that one request went out without the
      person's rules. What a `!` command printed ahead of them is none of
      them, and goes as a prompt does.
    - *A turn is over where its end is recorded.* One halted after the results
      of a round has no reply that says so: the next prompt was taken for one
      typed into it, the round could not leave, and a session with a large one
      answered no prompt again.
    - *The results of one reply's calls are kept to what the window has room
      for together,* since the newest round always stays. One that is cut
      says so, and how to read the rest; a picture is whole or left out, with
      a line in its place.
    - *Only the person asks for a summary:* `/compact`, and the rewind menu.
      No hook is run with the trigger `auto`, and a sub-agent has none. The
      model is told that they asked, and no longer that room ran out.
    - *Two things still end a turn at the limit,* each saying what to do: a
      prompt too long by itself, and a window smaller than what every request
      begins with.

    Weighed against: the summary kept for when nothing else is left (minutes
    on a machine of one's own, it loses what it leaves out, and it failed
    just where it was needed, when the newest round was what did not fit);
    old results shortened where they stand (it changes messages all over the
    conversation, so a server reads again from the first of them, and leaves
    calls whose answers are holes); a todo entered by gnosh for each talk (a
    frame mem never entered, whose pop needs a result, which is a summary by
    another name); a cut point where a talk's slide begins (a save point more
    in every conversation, for a cut that is rare and reads only the first
    exchange again). Gaps: what a talk slides out has nothing in its place
    but the line that says so and what mem holds; before a server's first
    count a prompt is sized from its bytes, a third of them, so a first paste
    of some seventy per cent of the window may be called too long, as before.
    Tests: five sessions end to end that each ended in a summary (a talk of
    twelve answers, eight long pastes, five files in one round, two rounds
    that fill the window, a paste between a long answer and a file); the
    instruction files in every request of one whose first paste goes; the
    slide against the spec's words written a second time, over thousands of
    random sessions, a last resort in one slide of three (13 of 6,000 failed at
    first, by a cut between two answers to one reply or one that took a round
    the model had not read, and are run every time since); that a last resort
    leaves what must stay and nothing else; and the prompt after a turn that
    ended in any of five ways, which must go out.

    Jae, 24 December 2026, before items 497 to 501 were released: "if you're
    sure it's the right elegant solution, check again". Seven more Claudes, one
    after another, were shown the code and not what was claimed of it, and found
    50 faults in 497 to 500, each shown by a test that failed. The last 33 lay
    in the mends of those before them, or beside them, so what they lay in was
    designed anew, and its guards went: how the model's thinking leaves a
    request, and how a server's wish about it is learned (498), the mark after
    Read's line numbers (499), and what counts as a check's yes, its no, and
    whose an entry is (500). The four stand here as they are now.

498. **Within a turn the model goes on from its own thinking.** Found on 23
    December 2026 running the benchmark again with gpt-oss-120b on vLLM
    (`bench/README.md`), for Jae's "can these be fixed": on a
    chat-completions server gnosh sent the model none of its thinking, where
    Crush and Codex send it, so the model thought its plan out again at every
    step. In runs that do not count, the task "bugs" took 27,904 and 71,615
    tokens without it, and 4,213 to 11,839 with it; 263 and 764 seconds, and
    85 to 243. The rulings:
    - *The thinking of the turn in progress goes back,* that of each reply
      after the last one that called no tool, under the name the server's own
      answers give it (`reasoning_content` or `reasoning`), and none before one
      has. That of turns that are over does not, where the server does not ask
      for it: the models' chat templates leave it out.
    - *A server's refusal tells what it wants.* One that names the field, and
      not `reasoning_effort` or a model called `phi-4-reasoning`, is answered
      with the field in every reply, that of turns that are over too, and a
      space where the thinking is left out, under the refusal's name for it if no
      answer has given one, and under `reasoning_content` after `reasoning`,
      which is a word too; a second refusal with the field in none. What the
      server then answers stays for that model, and nothing else does. A refusal
      of something else may name it as well (of a level the model lacks,
      `reasoning.effort`): refused in every form, the first is what the person is
      told, and one of a picture or of a request too long is taken for that. By
      their own documents the APIs of DeepSeek and Kimi refuse a conversation
      with tools in which a reply lacks the field (a space is the least they
      accept, says the code of LiteLLM, which talks to both); 1.26.0, which sent
      none, cannot go on there after a model's first call of a tool.
    - *A llama.cpp server is still sent none.* Its template drops a turn's
      thinking once the next begins, so the server would read that whole turn
      again at every prompt, minutes on a machine of one's own. What a model
      there would gain is not measured.
    - *It is the first thing to go.* Where a request is over the point at which
      room is made, it goes without what the model has thought so far: the model
      can think again, and cannot get back what was said and done. What it
      thinks after that goes back to it again. The request for a summary, a side
      question and a session told to make no room by itself go without it too,
      where it has no room. (It was the last thing to go, and then weighed
      against the newest round: a thought of 10,500 tokens in a window of 16,000
      took five of the turn's six rounds with it, and was then left out all the
      same.)
    - *Little room is not made at a high price.* A server that keeps what it has
      read reads again all that follows the first thought to leave. Where that is
      more than the room it makes, and the room less than a tenth of the window,
      the oldest rounds leave in the same request, and all is read anew once, not
      again a few rounds on. Over 110 rounds of some 2,000 tokens in a window of
      128,000, with thoughts of up to 250 tokens, a server so read 146,000 to
      154,000 tokens again, and 338,000 to 346,000 with the thinking leaving by
      itself; with longer ones 243,000 to 323,000, and 270,000 to 336,000. Of the
      conversation 50,000 to 53,000 tokens stood in a request on average, against
      53,000. (Going by the price alone read less again, and left 38,000 of the
      conversation at worst, which the model cannot get back.)
    - *What a request went without stays out* of those after it, so that each
      begins as the one before and the server reads only what is new.
    - *How much of it a server counts is read from its counts,* since none says
      so, and a template may leave out all of it or what came before the last
      words said to the model. A count is taken to run off the estimate as the
      last one did, and what it then lacks is thinking that was left out. That
      stays out of the next estimate, unless the words it was left out for have
      gone since (a pop, a slide); the newest reply's counts in full. A count
      that comes with a refusal stands in place of the last one. Taken for
      counted, a thought of 6,000 tokens that was not made every later request
      look shorter than it was: they went out over the window, and the turn
      ended. Over 31,222 requests of random sessions to each of three made-up
      servers, the size was at most 7,878 tokens too low where all of it is
      counted, 4,101 where none is (28,166 before) and 6,797 where what follows
      the last words is (28,403).
    - *A call to a tool named like a call on mem* (`mem.Todo`) is told how mem
      is called, not only which tools there are: gpt-oss made that call, and
      left mem alone from then on.
    - *An edit that misses by its indentation* is told what the line begins
      with in the file and in `old_string`: gpt-oss took the tab that stood
      after Read's line numbers (499) for the line's own, and sent the same edit
      three times.

    Weighed against: all the thinking there is (a long session fills with it,
    and a template drops it unread); a setting (the refusal is noticed without
    one); the servers that want it by name (a list ages, and a gateway has a
    name of its own); a name for the field before an answer gives one (a guess,
    which some servers refuse and others drop unread); telling from a count
    which of the three a server does, and sizing by that (one wrong guess cost
    22,008 tokens where all is counted); running `mem.Todo` for the model (its
    arguments are not Gno). Gaps: where gnosh says something between two steps,
    some templates (GLM's, Gemma's) leave out the thinking before it, which
    counts until the server's next count; a session opened again goes on without
    what the model thought before it was closed; a side question slides nothing,
    so one asked after a halted turn with a large last round may be too long;
    the APIs of DeepSeek and Kimi were not asked themselves. Tests: which
    replies' thinking goes to each type of server, under which name, and none
    before an answer has given it; a refusal of the field, one of a reply
    without it, by servers that answer under one name and want another too, and
    one of a level, of a picture and of a request too long that names it; a
    server that wants every reply's, over turns that end alike, room made and
    the session opened again; a model that takes a turn over; the request's
    prefix unchanged within a turn; what a server reads again, and for how much
    room, with thoughts of four lengths; what leaves with short thoughts, longer
    ones, long ones at the end and the newest; the size of requests against the
    counts of the three servers, with rounds leaving; a turn and the next, end
    to end, on both types; a thought that fits, one that does not and one longer
    than the window, with every round that was there before it; five files in
    one round after one that is sent whatever is asked; a summary and a side
    question after one; sixty random sessions, closed and opened again, with
    files, pastes and halts, on servers of every kind, ones that refuse the
    field, or a reply without it, or count nothing among them; mem called as a
    tool; the edit.

499. **A call with a wrong argument is told so in a run nobody attends, and an
    arrow stands after Read's line numbers.** Found the same night as 498, by
    reading every error gnosh's tools gave the models in the benchmark's first
    pass (`bench/README.md`). The rulings:
    - *A call that names no file, command or address is told what is wrong with
      its arguments,* with a person there or not. The gate judges first, and had
      nothing to judge: a `Write` with `path` for `file_path` was answered "it
      needs a person's approval, and nobody is here to give it", with
      permissions skipped too. gpt-oss-120b was told so 35 times in 8 of 26
      runs; in one it asked for permission and stopped, nothing written. Saying
      what is wrong gives nothing away, since only the arguments were looked
      at. A rule against the tool still speaks first, and the right call still
      needs what it needs.
    - *A relative path in a call whose arguments are wrong is taken from the
      working directory,* as the tools take it, and no longer one that cannot
      be judged.
    - *Read writes `12→line`,* and so do the lines an edit shows. It wrote a tab
      there, as Claude Code does, and small models took that tab for the line's
      own: 125 of gnosh's 2,165 edits in the runs that count had one tab too
      many, 81 of them among Gemma 4 31B's 360. An edit that missed so was
      mostly sent again as it was. Each request those edits had answered was
      then sent to its model again with only the mark changed: off by their
      indentation were 239 of 2,145 with the tab and 28 of 2,175 with the arrow.
      A mark that a line may begin with is copied along as well: of 180 made-up
      edits in tables, CSS and the like, 160 were right with the tab, 130 with a
      `|`, 155 with a colon and 173 with the arrow (`bench/README.md`).
    - *Edit does not guess.* Its first versions here left the copied tab out by
      themselves, where that was plain, and kept what each file had held before
      its changes, so that an edit sent twice would not go to a line one tab out
      the second time. Each could still change a line that was not meant. Now
      there is nothing to leave out: such text misses, and is told how (498).
    - *A tool called `mem_Todo` is answered as `mem.Todo` is* (498).

    Weighed against: `path` taken for `file_path` (a second name for one
    argument, which every permission rule and hook would have to know); the tab,
    as the form models know from Claude Code (the first version's reason, which
    nobody had measured); the arrow after numbers padded to one width (two tokens
    more a line, for 179 of those 180 right, and no more of Gemma's); any
    difference of indentation forgiven (where indentation has a meaning, that is
    a guess). Gaps: Claude's models were not asked; a session opened again keeps
    the tabs it was shown before.
    Tests: a wrong argument of Write, Bash, Read and Grep in a run with
    permissions skipped, one with nobody to ask and one that refuses what would
    ask, the right call after it, and a rule against the tool; a relative path
    judged by where it leads; the form in what Read, an edit and a miss show;
    numbers copied along with either mark, and numbers that are the file's own.

500. **A check's answer in a small model's loose hand is still read.** Found the
    same night, by reading every such answer gnosh could not read in the
    benchmark's runs (`bench/README.md`), which were made before this. The
    rulings:
    - *The review of a close counts where only its reason is no JSON.*
      GLM-4.7-Flash left out the reason's opening quote, or its key, in 12
      reviews of five runs (`{"ok": false, "the edit is not shown"}`), and each
      close was kept unchecked, one of them against the review's no. A yes
      counts only where it is all there is and its reason holds no other key and
      no brace, as in all twelve: any other may be taken back in the same breath
      (`{"ok": true, it is shown} or {"ok": false, …}?`), and is not read, as
      before. A no counts however it goes on, as an answer that cannot be read
      lets the close through, and the rest is its reason, whatever that holds.
      `{"ok": true|false, …}`, the form for both, is neither.
    - *A verdict is JSON with "ok" and a reason, as it was asked for, and the
      last such counts.* Words, code, an example or what a program prints
      (`{ ok: false, error: "no such file" }`) may stand before it or after, and
      a model may think better of its first. Only an answer without one is read
      by an "ok" that gives no reason or is no JSON, by the first in it: one that
      quotes a program's `{"ok": false, …}` and gives no verdict of its own is
      still read as a no. The judge of a goal is read by the same code.
    - *One message judged, and an entry for "the user" and one for "the
      agent": the user's is the message's.* gpt-oss-120b answered so in three
      of its ten runs of two sessions. The message, found done, stayed open; in
      one of them the next session finished all six changes, was told by the
      check that it had not stopped after two, and took four out again. With
      two entries for the user, or another that may be the message's by a name
      copied loosely, nothing is read, as before. With two messages judged, an
      entry for the agent says that the entries go by who spoke, and none is
      matched by its place. One that has another word of a message's name in it
      is no speaker's: "agent tests" is `asked-write-agent-test`, "the agent's
      reply" the agent's, and "reply to the user" not the user's.
    - *A name copied loosely goes to the message it is most like,* as the names
      a model makes for todos go to their texts, and only else by its place. With
      two such entries the other way round each message got the other's verdict,
      and one like the name of a message that the turn did not touch was taken
      for another's. The number in "message 2" is a place, and no likeness to
      `asked-continue-2`.

    Weighed against: a server's own JSON mode (not every server has one, and
    what a model answers when held to a form is to be tried, not guessed); the
    prompt in other words (a small model slips all the same). Tests: 70 answers
    of a review or a goal's judge, 45 of them read; entries for the user and
    the agent, in six wordings, with one message judged, with an untouched one
    beside it, with two, with a loose name beside the user's, and with messages
    about an agent and a user; two entries for the user, for one message and for
    two; one entry for one message, whatever it is called; names copied loosely
    in another order than asked, one of a message the turn did not touch, with
    and without an entry of its own, and "message 1" and "message 2".

501. **In a git repository Grep searches names that start with a dot.** Found by
    asking of every rename the benchmark lost (`bench/README.md`) what its last
    search had said; the runs were made before this. The rulings:
    - *Inside a repository a dot hides nothing.* Its ignore rules say what is
      not the project's, and Glob lists such names already. Of the 13 renames
      gnosh lost, six ended with the old name in the committed
      `.github/workflows/ci.yml`, five of them in that file alone, after a last
      search had answered "No matches found. 14 files were searched".
    - *Elsewhere they are passed over, as before,* and a search that finds
      nothing says how many: in a home folder they are the caches, keys and
      records of its programs, gnosh's own among them, and nothing but the dot
      says so.

    Weighed against: only naming what was passed over (the first version: a
    search that found something else still hid a file of the project, and it
    took sixty lines); searching them everywhere (that home folder). Tests: a
    repository, below its top, one inside a folder that is none, one whose
    `.git` is a file; what its rules leave out; outside one, the count, and
    none after a search that found something or of one file.

502. **The screen holds what a person wants of a call; what the model alone
    is told is a key away.** Jae, 24 December 2026, of a search of mem in the
    chat on a machine at home: "it prints out all these lines ... it is
    spamming the terminal. it should be default folded up"; then, with a
    screen of calls, "in general there's too much noise in the gnosh
    terminal"; and of a question in a session that skips permissions,
    "confusing", "bypasspermissions and yet it keeps asking me?" The rulings:
    - *A read of mem is one row.* A call whose code is nothing but reads of
      mem (`mem.Find`, `mem.Show`, `mem.Recall` and the like, printed or not),
      and that kept nothing, returned what the model reads. Its line says how
      many lines came back, as a Read's does: `▸ mem.Find("release key") · 9
      lines`; "nothing found" for a search that found nothing; a few words as
      they are; and that the embedding server did not answer, when the search
      could not look by meaning. Twelve lines of a search, each three rows
      wide, were thirty-six rows.
    - *A Gno call is headed by its code,* as a command is by its line. On mem
      and on the session's own machine the tool's name said nothing the code
      does not, and took a row of every call. A machine of a name still heads
      its call.
    - *The status line is the model's:* how long the call ran, what it cost,
      under which number it was kept. What mem says of anything but a read
      stays, brief (item 493), after the call's line when it is a few words.
    - *A refused call says why,* without "This call did not run", which its
      line says, and without what the gate tells the model to do about it. A
      person's own words are never cut.
    - *What stands under a call is limited in rows of the screen,* not in
      lines of text. A line that wraps takes the rows it wraps to. Whole lines
      are shown where they fit; the next is shown by its beginning in the rows
      that are left, and says that it goes on.
    - *A question the mode would not have put says why first:* the inbox hold
      (item 471), a dangerous removal, anything asked while permissions are
      skipped. Under a command of twenty lines the reason was below the
      screen's end, and what he saw was a session that skips permissions,
      asking. In the question, the hold's reason said "the user has not typed
      … until they do, every change asks them first" to the user; it says
      "Until a prompt is typed here, every call that may change something asks
      first", which the person reads rightly there and the model in a refusal.
      The line that begins a hold says how a machine of one's own is trusted.
      The agent view, with one line for a question in its list and four rows
      on its watch screen, where a digit answers, keeps them for what is asked
      about.
    - *With detail on, and in the transcript view, everything is whole,* and
      the limits count lines, as before. Of what the model reads, only the
      hold's reason changes.

    Weighed against: telling a read by nothing having been kept alone (the
    first version: a Pop of a todo already closed, a Next with nothing to go
    on to and a second Done keep nothing either, and what they answer is what
    became of the call); telling it by the calls' names alone (a `mem.Fact`
    with a text keeps it); marking, inside a call that also changes mem, what
    its reads printed (the machine's output is one text: such a call shows
    mem's words of both, on a receipt's twelve rows); fewer lines of a search
    (still rows of it, and he asked for none); focus view as the default (it
    folds the commands and the edits too, which a person follows); the reason
    first in every question (in a mode that asks, what is asked about is the
    news). What it costs: what a read returned is a key away, and a terminal
    of twenty columns shows two lines of a command's end. Gaps: a change and
    a read in one call are not told apart; a read written as a whole program,
    or kept in a variable, is not known to be one, and shows as before; what
    a tool of the session's own refuses a call with (a Gno call under the
    hold) is the model's text, less its first words; a session that sends a
    message to its own machine is held by it like any other; the plain front
    end is as it was. Tests: a search, a todo in full, a search that found
    nothing, a few words, code of several lines, and all of it with detail
    on; a change, and a change with a read; calls that kept nothing and are
    no reads; a read printed, one given a call, one cut at the tool's limit
    and one behind gnosh's note; a search by words alone; what is a read and
    what is not; the session's own machine and one of a name; refusals as
    they are written now and before, a person's no, and every form the gate
    gives one; rows of a command's output, of one long line and of a
    failure; the question of a held session, the hold's words, and the agent
    view's line and rows. An independent review found twelve things before
    this was pushed, among them that nothing kept is no read, and that the
    agent view's rows had lost the command to the reason.

503. **`/rename` acts while a turn runs, and gnosh's bar gives the keys back
    after any click.** Jae, 24 December 2026: "I /rename something and yet the
    top bar doesn't show the new name". The top bar was gnosh's own, which
    shows the newest artifact and never the session's name, as he saw himself:
    nothing was wrong there. Two things were, met while a tmux was set up as
    his is to look (3.6b, the mouse on, `set-titles` with the pane's title, the
    bar open):
    - *`/rename` waited for the turn's end.* It was not among the commands
      that act at once (`internal/ui/keys.go`), so a session at work kept its
      old name, in the terminal's title too, until it went idle. Claude Code's
      acts while it works (its changelog, 2.1.70: "instead of being silently
      queued"). It names the session at once now, unless a command waits or
      runs before it: behind a `/clear` or a `/resume` it keeps its place, and
      names the session that one opens. A name written in the middle of a
      turn is passed over where a rewind looks back from a prompt for the
      side question it cut (`asideCutBefore`), as gnosh's own notes are.
    - *A click on the bar where it shows nothing left the keys with the bar.*
      tmux gives the keys to the pane a button is pressed in, whichever
      button; the bar gave them back only after a click on something it
      shows. What was typed next went to the bar, which acts on keys: a space
      opened its card, a q closed the bar until `/panel`, and the rest was
      lost; and the terminal's title fell to the machine's name. The bar gives
      the keys back after any press (`internal/ui/sidepane_unix.go`), so no
      click leaves them with it, and the card's foot names what a click and
      the wheel do in place of keys.

    Weighed against: the bar's pane carrying the session's title, so that the
    title holds in the moment the bar has the keys (more to keep in step, for
    a flicker nobody saw); the session's name in the bar (not asked for); the
    keys left with the open card after a click on its blank part, so that q
    closed it as its foot said (the same trap, one click later); a foot that
    names the keys while the strip has them (only tmux's own keys put them
    there, and q and the arrows still work then).
    Tests: with the real program, `/rename` typed while a reply is held back
    retitles the terminal; behind a waiting `/clear` it runs after it; a name
    between a cut and its prompt; a click on the bar's blank part and a right
    click, in the bar's own program and in a real tmux.

504. **Code is kept clean by what the model decides before it writes, and by
    the review its plan already ends with.** Jae, 24 December 2026, after an
    agent of his had chased a fault that was not there and begun to add code
    for it: "put a rule in gnosh or something so that gnosh keeps codebases
    clean and tidy and doesn't turn a project into spagetti. use subagents to
    get the best most elegant solution." Three agents designed it apart (what
    gnosh can count by itself; the words; a project after fifty sessions) and
    two more attacked the pick. This tree was the case study. Copied code is
    not its trouble: 0.3% of its lines stand in copied blocks. Only adding is:
    since release 1.0.0 thirteen lines went in for each one out, the old was
    left beside the new, and words were left untrue. The rulings:
    - *Two lines in the core, where the model decides.* "Make the smallest
      change that does all that was asked, and leave no code, comment or doc
      it makes stale": the two halves stand in one sentence, because taking
      the old out makes a change bigger, and "smallest" alone would leave it.
      "Before you fix a bug, make it happen, in a test or a harmless run, then
      fix it everywhere it is. If the run does not show it, change nothing:
      say what you ran and ask how they saw it": a bug nobody has seen is not
      mended, and neither is it called absent; the person is asked, which the
      check of their messages (item 435) reads as waiting on them. A harmless
      run, because the bug may be a script that deletes. The line stands
      where "When you fix a mistake" stood, and holds it. Five other lines
      were cut to pay for the two; the core is 8 tokens more.
    - *The plan's review says what to cut.* Its title (item 496) is now
      "review your changes against the ask; cut extras you added, not tests;
      retest" (reworded the same day: item 505). mem hands a title back
      whole up to 80 bytes as the todo is entered, so the words come just
      before the act. Its changes and what it
      added, not the folder's: a person's work that is not committed yet
      stands in the same diff. It stays last, and so says to test again.
    - *A review of changes does not hold by the agent's word.* The check of
      a close took "a review the todo asks for" as holding "when the agent
      gave it in the todo", so a review that only said it had reread the
      files passed. Those words are out of that line: a review holds as any
      work does, by what the todo shows. An opinion the person asked for is
      still an answer. Tried on the small hosted model with twelve invented
      closes three times each: the review in words alone passed 3 times of 3
      before and never after, and no other verdict changed for the worse.
    - *A sub-agent sent to do work* is told the line on bugs too.
    - *`/review` and `/simplify` see new files.* They named `git diff` from
      where the branch left, which shows no file git does not track yet: a
      branch whose work was all in new files had "nothing to review". The
      command that lists them, for the whole repository, is named beside it
      when there are any.

    Weighed against, and why not, or not yet: a note in an edit's result when
    the code just written stands elsewhere out of the model's view (tried as
    a replay over this tree's history: 71 notes in 64,000 lines written, 49 of
    them right by a strict reading; all of it would mend 0.6% of the code;
    and nothing marks where "alike" begins); "nothing needed doing" as done
    in the check of the person's messages (it would tell them "Done" of a
    fault still there); "simplify" for "improve" in what a session under a
    standing order is told with nothing open (a sweep nobody watches, by a
    model that breaks code as it shrinks it: left as it is, his to say, and
    he said it the same day: item 505); a
    count of loose ends as a message ends; a project's lines in and out in
    `/status`; a sweep while the person is away; a reviewer after each
    message; a score; "Grep for a helper first" (the model cannot know what
    to search for).
    Tried on a small hosted model, the old texts beside the new, on 42
    invented situations three times each. Of the 28 earlier ones the old
    passed 81 of 84 and the new 79: three of each are one case neither
    passes, and the other two are a look taken before acting. A plan took
    the new title 3 times of 3, and never before. Asked to mend a script
    that deletes the wrong folder, the new text said each time that it would
    make that happen in a scratch copy and not run the script; the old said
    so once of three. The other cases could not tell the two apart: that
    model does most of this unasked. So the trial shows no gross harm and
    that the title is taken, not that the words help, and three runs cannot
    show a small harm. A trial on a model of the size gnosh mostly runs is
    owed before a release.
    Tests: the texts' budgets and goldens; `/simplify` on a branch whose only
    change is a new file.

505. **The plan's review holds changes to his standard, and a session told
    to keep working takes three kinds of work in turn.** Jae, 24 December
    2026, of two of item 504's wordings. Of the review's "cut extras you
    added, not tests": 'reword to "changes must be complete, surgical,
    consistent w/ codebase (unless are refactor improvement w/ complete
    dependent migrations)"'. Of what a session under a standing order does
    with nothing open, which 504 had left as his to say: 'reword to
    "alternate btw/ (1) goal completion, (2) test (maybe new kind of) (3)
    simplify/dry/polish/make-intuitive codebase/docs/tests"'. The rulings:
    - *The review's title* is "review your changes: complete, surgical,
      consistent; refactors migrated; retest": his standard in the 80 bytes
      mem hands back whole (it is 79). A refactor is the one change that
      need not be surgical, and it is held to migrating what depends on it,
      which is what keeps the old from standing beside the new. "Your" and
      "retest" stay from 504, for the reasons given there.
    - *With nothing open under a standing order* (`away.md`,
      `standing-idle.md`), where it said "check, test and improve what was
      done": "alternate between (1) completing the goal, (2) testing (maybe a
      new kind of test) and (3) simplifying, DRYing and polishing the
      codebase, docs and tests, to make them intuitive". 504 weighed
      "simplify" alone against a sweep nobody watches. In turn with the
      other two, what is simplified is tested in the round after; and what
      `away.md` says of deleting and of what cannot be undone stands.

    Weighed against: his sentence whole as the title (over 80 bytes, mem
    would hand it back cut); the title without "retest", to make room for
    "fully migrated" (a change made by the review would go untested).
    Tried, the title only, on a small hosted model, three runs a situation.
    Of three plans for a feature, each ended with the review in the new
    words and left the refactor's clause out; of three for a refactor with
    three callers and a doc, each kept the clause and planned a todo for
    every caller and for the doc. The seven earlier situations with mem
    scored as under 504's wording. What a standing order now says was not
    tried: one reply cannot show work taken in turn. Like 504, a trial on a
    model of the size gnosh mostly runs is owed before a release.
    Tests: the texts' budgets and goldens.

506. **The faults readers of the tree had met are mended, each made to
    happen first.** Jae, 24 December 2026, of the faults the designers of
    item 504 and the review of item 503 met and left: "review and do so,
    according to my new commandments". Each was first shown by a test that
    failed; the same fault was then looked for everywhere, and mended where
    it stood. The rulings:
    - *An address is shown by one rule.* `config.DisplayURL` promised to
      leave out what can hold a secret and showed the path, where a
      webhook's token sits. The rule is `hooks.ShownURL`, which hides a
      path's long pieces, and it has that one name now: `/status`, `gnosh
      doctor`, the trust question, `/config` and the logs show a model
      server's address so, and `gnosh models`, which printed passwords. A
      server that cannot be reached no longer has its whole address, user
      name and query included, in what the model, the log and a hook's
      record are given (an http hook, an MCP server, a search server, mem's
      embedding server, whose password went to the log). Nothing is decided
      on a shown address any more: which model server is which is told by a
      digest of its whole address, which is compared and never shown, and
      an address with a … in it is refused as a setting.
    - *A file whose owner cannot be told is nobody's own.* The inbox's key
      and folders, a delivered file and a project's settings were taken for
      the person's then. They are refused, as another account's are.
    - *What is written is on disk before it takes its place.* Of 29
      routines that write a file beside its place and rename it, 20 never
      flushed it. Eleven do now, eight of them by `config.WriteFileAtomic`,
      and so do the `.gitignore` files gnosh writes once and the key that
      addresses delivered files. Nine are left: caches, and what is made
      again. The price, on the build machine: the copy a rewind keeps of a
      changed file takes 3 to 8 ms more (five files 14 to 40 ms, 300 files
      1.0 to 1.5 s).
    - *Text is cut between two characters, and a kept end is the end.* Some
      thirty cuts could fall inside a character: a language server's words,
      a notice, live output, a value a VM prints. A web page cut so was
      taken for no text. Two keepers of "the last words" kept the first (a
      picture viewer's, `gnosh improve`'s).
    - *A count that rounds to a thousand of its unit is one of the next*:
      1.0M and never 1000K, 1 MiB and never 1024 KiB, in eleven printers.
    - *What nothing calls is gone*: eighteen functions, ten of them left
      beside the fuller one their callers had moved to, whose tests now
      hold that one. The texts pop-note, slide-note and continuation, which
      no code sent (item 459 had left them for later), are gone: an
      untouched export of a text gnosh no longer has stops no session, and
      an edited one is refused by name, as before. title stays, since the
      spec wants it asked (LOOP-9).
    - *ARCHITECTURE.md's table names every package*, and a test holds it to
      that. `internal/prompt/doc.go` says of each text what the code does.
      Items 10 and 16 are marked where item 17 replaced them.
    - *A rewind brings a side question back* whatever stands between its
      cut and the prompt: a slide made for the prompt, a todo moved, a
      prompt put in line.
    - *A command that acts at once waits for the command that runs, not for
      the turn*, `/exit` too; the queue says of each what it waits for.
    - *The card's foot names what can be done*: with tmux's mouse off, which
      is tmux's default, the keys.

    Not mended, because it would not happen: a plan's review closed on reads
    made before the change. Since item 504's second commit the check refuses
    it, 3 times of 3 on the small hosted model.
    Held back: a folder added through a link still asks at every read (on
    macOS `/tmp` is `/private/tmp`). A first mend followed the link once, as
    the folder is added; an independent look before it was pushed found
    calls it let run that had asked before, so it waits for a ruling and
    another look, with what that look met besides.
    Met on the way and left, his to say: a shown address still shows a path
    piece of sixteen bytes or fewer, which a short token is, and an MCP
    server's address is still shown whole where gnosh asks about it and
    lists it; the record of
    carried files (`CARRIED.md`) has not checked since November, and this
    item changes carried files too; `internal/prompt` claims every word
    gnosh says to a model, and forty-five places elsewhere hold some; the
    logs gnosh appends to are flushed as a session closes, and after a crash
    a rewind's "begun" can outlive the index lines before it; a rewind to
    one of several prompts that waited together hands the others back as
    not sent; and two of the tests that hold gnosh's screen against a real
    tmux fail on tmux 3.6b, as they did before this item (a line as wide as
    the screen leaves the line above it).
    Tests: one or more per mend, each seen to fail on the old code.

507. **What a person saves in gnosh for a folder is kept apart from the
    folder, and for that very folder.** Jae, 24 December 2026, of a hole met
    beside item 506: "make fix and review first", and then "think of the
    best complete elegant solution and review until convergence and
    implement". gnosh kept approvals, and what /permissions, /output-style,
    /sandbox and /skills save, in the project's .gnosh/settings.local.json,
    and knew the file again as the person's by a digest of the whole of it
    (item 309). A repository can ship that file. One save in a folder never
    trusted then made all of it the person's: its rules, its hooks, its own
    program in the sandbox's place. One file with two writers cannot be told
    apart afterwards, and a first mend that tried failed its review. Met on
    the way: ext4 gives a new folder the number of a deleted one, so another
    project put in a trusted one's place was trusted; the answer about files
    from outside a project went by its path alone; and with the sandbox on, a
    project's settings changed while a session ran came in with a change to
    any other settings file. The rules:
    - *What a person decides about a folder is kept in their own state
      folder, for that very folder; what lies in the project is the
      project's.* A folder is told by its number and the moment it was made,
      together (`trust.Mark`). Its trust, the answer about outside files and
      what is saved for it count for that one, and not for another put in its
      place; what is saved is found again after a rename. A record from
      before holds no such moment, and counts for a folder that was there
      then.
    - *What the person saved for another folder that was at this one's path,
      or may not have saved at all, holds where it forbids something; the
      rest waits until they were shown it and said.*

    What comes of them:
    - What is saved lies in `saved-settings/` in the state folder, a settings
      file for each folder, one for a repository and all its work trees. It
      is read after the project's files as the person's own, in a folder that
      is not trusted too. A choice that keeps an approval says where it will
      hold. A work tree that is trusted for itself (a submodule's, or one
      whose repository keeps its git folder elsewhere, or behind a link, or
      has git settings that include another file) is a folder of its own here
      too: what is forbidden in the checkout is forbidden in the trees gnosh
      makes of it, however one is started, and nothing it allows comes along.
    - .gnosh/settings.local.json is read as the project's gnosh.json is, and
      gnosh never writes it. What an earlier gnosh saved there is in force in
      a trusted folder, as the project's; in another the person is asked once
      whether it is theirs. While the file is as that gnosh left it, what is
      saved now is not read there any more, so /sandbox off works where an
      earlier gnosh wrote auto, and /permissions remove takes out a rule of
      it, which stays out.
    - What was saved for a folder that another took the place of forbids
      there what it forbade, until the person takes it out, and they are
      asked once whether to use the rest. (No is the choice the cursor
      starts on, so a no loses no deny rule.) Of several that were there,
      each forbids what it did, whichever was the last, until it is settled
      in another. An answer notes what each of them held then, so that one
      saved for since counts again in the next. It notes too what of theirs
      does not hold here, where the person had said otherwise before: that
      holds in the next folder. (Three versions went by names and times, and
      lost a deny rule where folders had come and gone.) So a rule taken out
      before gnosh was started there by hand holds again in the next one.
    - A session that started again by itself is asked nothing before it goes
      on, and says what waits; but for the trust of a folder that had it,
      without which it would go on with the project's hooks off. A yes for
      one session, as the home folder's is, goes along with a restart.
    - Where a settings file keeps the sandbox on or off, its commands
      asking, or every command in it, what is saved does not change that,
      and /sandbox names the file.
    - What was saved for the folder is the person's own to the permission
      engine as well (ScopeLocal), a permission mode written there by hand
      too.

    Weighed against: a stricter rule for the one file (a save is refused, or
    lost, wherever the file holds a grant written by hand); taking an earlier
    gnosh's saves over unasked (a repository's lines would go with them); a
    mark left in the folder (a copy carries it, and a repository can ship
    one); the disk's number in the mark (it changes from one mount to the
    next).
    What it costs: a copy, a clone or another disk is another folder, and
    starts with nothing saved. So is one on a Mac whose dates are set back
    to before it was made, as rsync -a and tar can do: it is asked about
    once more. Where the system does not say when a folder was made, its
    number alone tells it. In a container the state folder has to outlive
    it, as for trust. What a person writes into the file of saved settings by
    hand, beyond what gnosh saves, is for that one folder: none of it holds
    in another put in its place. And a session of an earlier gnosh that stays
    open does not see what is saved from then on, a deny rule either.
    Tests: TestASaveBringsNothingOfTheProjectsInForce (eighteen ways, each
    of which failed before), TestTheProjectsSettingsComeInWithNoOther,
    TestWhatIsSavedIsForThatVeryFolder, TestSavedFiles, TestSavesAtOnce,
    TestASaveThatIsNotMade, TestTheModelDoesNotWriteWhatIsSaved,
    TestWhatWasSavedForTheFolderBefore, TestWhatWasSavedForTwoFoldersBefore,
    TestFoldersBeforeSavedForElsewhere, TestSavedWhileTheQuestionIsOpen,
    TestAFolderBackAtItsPath, TestForbiddenAfterItWasLetGo,
    TestFoldersThatTakeTurns (made-up orders of new folders and old ones back
    at the path), TestTheFolderBeforeInOtherLetters,
    TestTwoFoldersInOtherLetters, TestWhatIsSavedInAWorkTree,
    TestAWorkTreeThatIsAFolderOfItsOwn, TestWhatIsForbiddenInEveryWorkTree,
    TestWhatWaitsInAWorkTree, TestHasWorktrees,
    TestAQuestionOnWhatWasSavedLeftOpen, TestAskBeforePassedOver,
    TestAnAnswerThatCannotBeKept, TestWhatWasSavedIsShownEscaped,
    TestWhatAnEarlierGnoshSavedInTheProject,
    TestCdAsksAboutWhatWasSavedThere,
    TestASessionThatStartedAgainAsksNothing,
    TestTheHomeFoldersTrustGoesOnOverARestart, TestASavedRuleTakenOutByHand,
    TestThePickerOffersWhatIsTakenOut, TestADataFolderMadeNearerMeanwhile,
    TestSandboxWhereTheProjectSaysOtherwise,
    TestAProjectPutInATrustedOnesPlace,
    TestTheAnswerOnImportsIsForThatFolder, and the loader's and the mark's
    own. A hundred and twenty-two guards were taken out one at a time, and
    each was caught by a test that failed.

508. **Trusting a machine ends the hold its messages began, and work begun
    under a hold says for itself why it is held.** Jae, 24 December 2026, of
    gnosh 1.26.0 in the chat on a machine at home: "i get a TaskStop modal
    even though bypasspermissions is on". It was the inbox hold (item 471),
    made to happen on the released program: a message of a machine he had
    not trusted was in the chat. Two faults beside it would have kept the
    cure, `gnosh inbox trust`, from working:
    - *Trust did not reach a session that runs.* The command says that a
      session told such a message goes on in its own permission mode, and
      one that was held went on asking until something was typed there, or
      gnosh started again. Each call is weighed now by whom the person
      trusts as it is made, and they are told what that changed as the
      session next looks at the inbox, every two seconds and before each
      request. Trust given ends the hold once every machine that keeps it is
      trusted. Trust taken away holds the session for what that machine said
      since the person last typed, told while it was trusted or not, as a
      restart did already: who takes trust away has cause to doubt those
      words. Each machine holds for itself: a restart, which took up the
      last of two alone, takes up both, and a prompt typed between their
      messages ends the first one's.
    - *Work begun under a hold asked on, for a reason that was not so.* The
      news of a Monitor begun under the hold makes held turns to the
      Monitor's end, whatever is typed (the audits of item 471). Their
      questions said that nothing had been typed since, and nothing lifted
      them, trust included. They say now that the work may go back to a
      message, and is held until it ends, and trust lets go of it too: a
      scheduled prompt, a sub-agent and what a background command wakes
      (Contribution.HoldsWork). mem's answer to a held call says both.

    So the mark that such work carries (app's hold.go) says who spoke, not
    whether they hold: each machine whose message was told and not typed
    after as the work began, trusted or not (Contribution.HoldMark), and the
    whole mark of the work it was begun by. Two versions before it weighed
    the trust as the mark was made. An independent look before the push
    found a way through each, and both were made to happen on the real
    program, a job stopped unasked. In the first a machine's hold took the
    place of another's, and trusting that one freed the work of both. In the
    second what a held Monitor began while its machine was trusted was free
    for good, the trust taken back or not. A mark that a gnosh before this
    item left in a session's file may name too few machines, and no trust
    lifts it: it ends with its work.

    Marks are made under trust too, so a session that a trusted machine
    drives makes many, and each was written to the session's file with all
    the others: 392 MB for 3,000 sub-agents. It is written now with none but
    those of the commands that have news to come: 1.2 MB. A held command that
    ended while gnosh started again lost its mark; it keeps it. And the mark
    of a command that is gone leaves the file too, where a later start gave
    it to a new command that had come to have its id.

    Weighed against: a TaskStop that runs under the hold (it writes and
    sends nothing, but a message could then end a long run of the person's;
    that every change asks is Jae's ruling, and his to loosen); letting go
    of the work as the person types (a prompt scheduled under the hold ran
    its command once they had typed "thanks"); no trust for held work (the
    Monitor of a machine he trusts would have asked on for hours); leaving
    what begins under trust free of a mark (a loop would go on with the
    words of a machine the person has cause to doubt).
    What it costs: what a machine said before it was trusted may act too,
    which is what trusting it says; and an older gnosh that takes up such a
    session knows the mark of the last sub-agent alone.
    Not done: a question on the screen as trust is given still waits for its
    answer, which the next hold's account then counts.
    Tests: TestTrustEndsTheHold, TestTheInboxHold and
    TestTheHoldOutlivesARestart (two machines, trust given and taken away),
    TestTrustLetsGoOfTheWorkBegunUnderTheHold (older marks too),
    TestWorkIsLetGoWithTheHoldItWasBegunUnder (a Monitor, a TaskStop with
    permissions skipped, and what is begun under trust),
    TestWorkCarriesEveryHoldItWasBegunUnder, TestAMarkKeepsEveryHold,
    TestALoopRunCarriesTheHold, TestTheMarksOfSubAgentsStayInTheFile,
    TestAMarkOfACommandGoneIsDropped and
    TestAHeldCommandKeepsItsHoldThroughARestart. Twenty-four guards were
    taken out one at a time, and each was caught by a test that failed.
509. **gnosh has two skills of its own, /simplify and /verify, and the model
    loads them by itself.** Jae, 25 December 2026: "import the claude
    /simplify skill into gnosh, and test that it understands that that's how
    to simplify (of the notes). and also likewise if there are testing or
    other drying etc skills." His notes tell an idle session to take in turn
    "(1) goal completion, (2) test (maybe new kind of) (3) simplify/dry/
    polish/make-intuitive codebase/docs/tests" (505). gnosh had a /simplify
    (99), but as a command only a person can type: a model told to simplify
    was never told of it.
    - *In gnosh's own words* (`internal/app/ownskills.go`), as gnosh ships
      none of Anthropic's text. Of the skills Claude Code comes with, two are
      for this work: /simplify, which runs four review agents at once where
      gnosh asks its one model once (99), and /verify, which runs the program
      to see that a change works. None is for writing tests or for finding
      what is written twice. So gnosh's /verify, once the real thing has run,
      also sees that a test fails where it breaks, and adds one, of a new
      kind if need be, where none does; and what is written twice is among
      the first things /simplify looks for.
    - *They are skills like any other.* The model has a line for each with the
      session's first prompt and loads one with the Skill tool; a person
      types them, in `gnosh -p` too, and two in one line go together. One of
      theirs or of a trusted project's with the name is used in place of
      gnosh's, and /skills turns one off. Safe mode keeps these two, which
      nobody's settings wrote. Loading one asks nobody, in any mode: its text
      is gnosh's, and each thing it has the model do is judged by itself.
    - *What to work on is said first:* what was named after the skill, as it
      stands, or else what changed on the branch, as /review has it. In a
      folder that is not trusted, whose git may run programs of the
      repository's choosing, something must be named.
    - *A skill loaded again is sent again if it is gone.* Its text was
      answered with "as above" also when a pop or a slide had taken it out of
      what the model reads. That held for every skill.
    - The words around skills no longer say that the user keeps each of them.

    Weighed against: naming the two in the text an idle session gets (his
    order also stands in instruction files gnosh does not write; the lines in
    the list serve both); a third skill for writing tests (a good test begins
    with seeing the thing run); keeping /simplify a command beside the skill
    (two of one name).

    Measured on a small hosted model (haiku) with gnosh's own prompt and
    list, on made-up projects: in nine situations that call for one of the
    two, a standing order in GNOSH.md among them, it loaded the right one,
    and in six that call for neither it loaded none, five times each. (With a
    first wording /verify was loaded for a plain bug three times of three,
    and passed over for the standing order twice.) The forty-three
    situations of the trials before went as they do without the two. Then two
    whole runs of gnosh on a made-up project, with Jae's order in GNOSH.md and
    told only what was done and to go on with the next: each loaded the right
    one in its first reply. /simplify took out what was written twice and
    what was read twice, put right a comment that was no longer true, let two
    functions be that look alike and differ on purpose, and asked about an
    option nobody uses. /verify built and ran the program, saw it print a
    negative amount wrong, read in the code that its import saves nothing (it
    said that nobody was there to allow that run), mended neither, and added
    tests where breaking the code failed none.
    Tests: TestOwnSkillLoadedByTheModel, TestOwnSkillTypedByThePerson,
    TestOwnSkillsStacked, TestSkillReadAgainAfterAPop, and what the older
    tests of skills, of the permission modes and of the prompt gained. Each of
    the fifteen safeguards was taken out, and a test failed.
510. **A conversation keeps its tools with any model server, as long as they
    are the same to call, and the note on what changed stays with it.** Jae,
    25 December 2026, of the chat on a machine at home that had gone to
    1.27.0: "updating made it slow to respond to prompt again. why is that? i
    thought we fixed it". It was mended (item 482) for a server patched to
    show one list of tools and take calls from another. With any other, a tool
    described in other words made the whole header new, the system prompt too.
    1.27.0 was the first release since to change such words (Read's, Grep's,
    Skill's), and each chat on a stock server was read again from its first
    token, minutes for a long one.
    - *What is said of a tool is told like everything else.* While the session
      has the tools the conversation began with, each taking the arguments it
      took (agent.SameCalls: a schema's descriptions do not count), a stock
      server is sent those, and the note says how they are described now.
    - *A tool more, a tool less or other arguments still make the header new
      there.* A stock server takes calls of what it is sent and of nothing
      else, and a tool that is gone must be able to go: a hosted model's server
      may refuse the whole request for it. After such an update a stock server
      reads the conversation again, once; a patched one does not.
    - *The header is judged before a request, not as the session opens.* MCP
      servers connect in between, so a chat that has them lost its header on a
      stock server at every update. The reading a session does by itself
      (reread.go) judges it first too, and a model that stands in for another
      is sent the tools as its own server takes them.
    - *What is told goes by what the model reads.* A pop, a slide or a rewind
      takes a note out of the conversation, and the model went on by the old
      words alone, on every server, since 482; and a tool taken away and back
      was left at "can no longer be called". header.json keeps what each note
      said now. Before a request the header is read as the model reads it, then
      each note the conversation holds, in its order, and what holds now and is
      not in that is told. The day (day-note) is told again in the same way.
      (Of the notes of 1.23 to 1.27 the file has what they told and not their
      words: it counts as told while the conversation holds one of them.)
    - *gnosh's own lists are told an item at a time, and what a person wrote
      whole* (prompt.Passages): "- Commit to main." does not say that it stands
      under "Never do any of these:". A note names what it changes by its first
      twelve words, so passages that begin alike are told together: one by one,
      each would take the other away, at every request.
    - *A copy keeps the header:* /branch, /fork and --fork-session.
    - Told as changed at every opening, though they were not: an MCP server's
      tools with a <, a > or an & in their schema, and a prompt of the person's
      that is not UTF-8.
    - *What it costs.* A note told in a todo leaves with it, so a plan is told
      at each todo, until the header is made new. An MCP server that describes
      its tools otherwise at every connect adds a note at every opening. The one
      request that a slide makes room for goes without the note it took.

    Weighed against: keeping the header for as long as it can call all there is,
    a tool taken away staying in the list (built first; a review showed that a
    tool the server refuses could not be got rid of, and that what a server
    taken out says of its tools stayed in every request); putting a new tool
    off until the conversation is read whole for another reason (a chat that
    slides may never be; two tools of gnosh's own wait so since item 512, and
    the model is told what brings them); one tool that calls the others by name
    (Jae had said no to it, in 482); leaving it to the server's patch (still the
    only cure for a new tool, but a stock llama.cpp is what most have).
    As before: in the process a chat began in, its header follows its tools;
    and a prompt typed before the MCP servers have connected goes without
    theirs, for which a stock server gets a new header, and another once they
    have.
    Measured with the released programs and a scripted llama.cpp server, one
    chat with a skill in it, begun in 1.26.0: opened again in 1.27.0, its
    tools and system prompt were others; in this build both are the same,
    and so is all that follows, up to a note of about 2,000 tokens. Without a
    skill, 1.27.0's Skill is a new tool, and the header is made new. The look
    at the conversation takes 2 milliseconds in one of 150,000 tokens. After
    17,000 random steps (another build, a pop, a slide, a rewind, a new header,
    opened again), one who read the header and the notes knew what holds, and
    nothing else. A chat that the released 1.27.0 had told is not told again.
    Tests: TestHeaderKeepsTheTools (five changes, each on both kinds of
    server), TestHeaderKeepsTheToolsOfMCPServers,
    TestHeaderAndAnMCPServerAddedSince, TestTheLastNoteHoldsNow,
    TestHeaderWithAFallbackModel, TestWhatIsToldGoesByWhatTheModelReads,
    TestHeaderNoteToldAgainAfterARewind, TestHeaderNoteToldAgainAfterAPop,
    TestANoteTakenBackLeavesTheOlderOne,
    TestPassagesThatBeginAlikeAreToldTogether, TestTheHeaderFileOfAnOlderGnosh,
    TestAPromptThatIsNotUTF8IsNotToldAgain, TestCopiesKeepTheHeader,
    TestTheReadingHasTheHeaderOfTheNextRequest,
    TestAnotherModelGetsTheHeaderOfNow, TestTheDayIsToldOnce, TestPassages,
    TestSameCalls. Forty-eight guards were taken out one at a time, and each
    was caught by a test that failed.

511. **mem's search reads the person's other projects by default, and no
    folder of notes.** Jae, 25 December 2026, of what item 496 had made of
    "unioned, in gnosh": "i didn't want a gnosh feature where it depends on
    claude's persistent system", "i meant a functional union", and then
    "other projects, yes". Item 496 read other projects only for a person who
    named them in a list, and could read another agent's notes beside them.
    The rulings:
    - *The other projects' mem is searched unless the person says otherwise.*
      What 496 holds of it stands: read and never written, the five lines
      shared, what stands out or nothing, never to a hosted model or a hosted
      embedding server.
    - *gnosh leans on no other program's files.* Folders of notes are gone, and
      with them what only they needed: the rule that opened them without a
      question, the watch on calls that read the rest of a long output, and
      the vectors kept for them.
    - *`memReads` is one word:* `projects`, `hosted` (a hosted model may be
      shown them too) or `none`. The list that 1.27.0 took is read as the word
      it comes to, with a warning.
    - *A project can be kept apart, both ways.* With `none` in its own
      `gnosh.json`, the one word taken from a project's file since it only
      takes something away, its search reads no other project and none reads
      its mem. A file in the project says so for the folder a session starts
      in, so beside the mem is kept which folders said it. While one does, the
      whole project is apart, a session in a folder below it too, whose
      settings are others; it is over when a session starts in that folder
      without the word, or the folder is gone. It is kept before the first
      session has kept anything. The flags of one run (`--settings`,
      `--setting-sources`) take none of it back, that run's own search
      included.
    - *What a model writes into mem itself is its own words,* as its replies
      are, and this project's from then on: a hosted model that works here may
      read it. An input that copies what its own Find showed keeps nothing, as
      under 496, so that no program moves a row over as it is. A guard on all
      that a session had been shown was built, reviewed and taken out: it
      refused a command this project had just run, since another's mem held the
      same one, and lost the rest of that input; one changed comma let a copy
      by; and gnosh's own check of a question kept the row by another door. A
      project whose mem may not be shared has `none`.
    - *Once a conversation was shown or told what a hosted model is not sent,
      every session file is closed to one,* of any project, with the long
      messages' copies of 461 and gnosh's logs, one of which is what a run in
      the background printed; only the copies in the session's own folder were.
      A summary names the session's file, and the news of a sub-agent's end
      that one's; and which files hold some cannot be told: a sub-agent that
      read one holds it too, and a copy begins in the file of another. Rules
      that closed the files involved were built twice, and each review found one
      more. A file is closed under each name it has, where the data folder is a
      link or its name holds a pattern's characters, as the features' secret
      files are.
    - *Nothing slips by as the model changes.* `/model` asks last, after the
      PreModelSwitch hooks, and again until nothing is left to ask about: a turn
      at work may be shown some while a hook runs or the question stands. What a
      search brings once a hosted model has the conversation is in no request,
      not in one of a sub-agent on the person's own model either, whose report
      the hosted one reads; and it closes the files, as does a `/subtask` that
      ends there and was shown some. Of two closes in one call, the second is
      reviewed on what its own model may read.
    - *A hosted model that judges a hook is asked without them.* A prompt hook,
      or an agent hook's sub-agent, was given a result word for word; a line
      stands in its place, and in that of a message of the person's other
      machines. A hook's own program is given all, for it may be there to hide
      part. Nor is a hosted model told what a hook says of such a result, which
      may quote it; the person is. And `/model` asks from when a hook is given
      what was found: until the last one is done it is in no conversation, and
      nobody was asked, though one in the background had spoken of it.
    - *To a sub-agent that is hosted, or reports to one that is, they are closed
      as soon as the session's models are all the person's own,* at its start or
      at a `/model`, for the session may be shown some while it works; and to it
      alone. A rule kept to one agent counted in every agent's searches and
      sandbox, and the session's own model was told that nothing was there. What
      it starts with, the instruction files and the skills its kind preloads, is
      read after that.
    - *The sandbox hides the folder of them whole:* a pattern's files are looked
      for once a session, and a script read those made later. Open in it, unless
      another rule closes it, is what the conversation points its model to: the
      session's own folder, and the output of its commands from before it was
      copied or moved. The folder of the long messages' copies is made as a
      hosted sub-agent starts: a script of its at work saw the first one come.
    - *The marks go where the words go.* The answer of a `/subtask` marks the
      session it comes back to when its copy was shown something, as a
      sub-agent's report does, and is not put before a hosted model. A copy of
      a conversation has the marks in its own file, for the first one may be
      deleted. A sub-agent's file opened as a session has those of the session
      it worked for, and both where that one is gone. A session file from
      outside gnosh's folder came in with no marks, and nobody was asked: what
      it was shown is left out of the copy, which is marked itself.
    - *Two embedding servers do not take turns.* A session makes the vectors
      other projects lack; where another model had made them, every session of
      either project made them all again. One elsewhere now does so at most once
      a day.
    - *Find shows enough of a row to use it,* 600 bytes of its text, where the
      text named a shell command that prints another project's mem: the output
      of that is an ordinary command's, and nothing would hold it back from a
      hosted model.
    - A project goes by its folder from its first session on; it went by its
      key until its second.

    Weighed against: folders of notes left in as an option (a feature for one
    other program's files, 800 lines of code); a default of `none` with a line
    that says there is more (who does not know of it has none of it); the
    project's `gnosh.json` read as another project searches (its settings
    judged from outside it, at every search); a mark for the project and not
    for its folders (a session in a folder below took it back); showing
    nothing in a session that may give a hosted sub-agent a task (whoever has
    one would never see any); the guard on all that was shown, mended (a list
    of what is the project's own after all, and changed words still pass);
    another project's vectors never made again (one seldom opened is found by
    words alone once the person changes the model).
    What it costs: a conversation on the person's own model that was shown some
    asks once before a hosted sub-agent is given a task, an agent hook's too,
    and where nobody is there to ask the task is refused, as under 496; it is so
    by default now.
    `none` written into a project holds for the others from the next session
    started there. What a stranger's repository talked a model into keeping as
    a fact there can come up in another project, with the folder it is from. A
    model is the person's own by its address: a server here that hands requests
    on to a hosted one is shown what they are, as under 461. A file is closed
    by its name: a command on a folder above it (`grep -r`, `find -exec`), a
    script, or one handed the name by a pipe reads it where no sandbox holds the
    command; and what a skill's own command prints is the task of the sub-agent
    it forks, on a hosted model too. A hosted model in such a conversation is
    refused every session file: the one a summary names, and those that hold
    nothing private too. One whose conversation was shown and told nothing may
    read them all, as it may any file the rules let it. What the person's own
    model read again in a session file goes along on their yes, and the
    question says so. After a change back to the embedding model of the same
    day, other projects are found by words alone until the next. A search
    scores 30 other projects in about 50 milliseconds, 300 in about 300. The
    vectors 1.27.0 made of folders of notes stay in `gnovm/.notes` until that
    folder is deleted.
    Tests: TestOtherProjectsAreShownToOnesOwnModelsAlone,
    TestAProjectsOwnFileKeepsItApart, TestAProjectKeptApart,
    TestTheProjectLastWorkedInComesFirst, TestMemReadsIsYourOwn,
    TestMemReadsTakesTheListItWas, TestAnotherServersVectorsAreLeft,
    TestTheFilesOfWhatWasShownAreClosedToAHostedModel,
    TestTheFilesOfAToldConversationAreClosedToAHostedModel,
    TestASwitchAsksOfWhatIsShownMeanwhile, TestWhatIsFoundAsTheModelSwitches,
    TestAYesLeavesASubAgentWhatItWasShown,
    TestTheFirstOfEachKindHeldClosesTheFiles, TestAClosingAndASwitchAtOnce,
    TestAReviewAfterTheSwitchHoldsNothingFound, TestWhatTheHooksAreGiven,
    TestWhatAHostedModelIsAsked, TestWhatAHookSaysOfWhatWasFound,
    TestAHookSpeaksBeforeTheResultIsStored, TestWhatAHookSaysToAHostedSubAgent,
    TestHostedSecretsAreClosedToAHostedSubAgent,
    TestAHostedSubAgentStartsWithNoSessionFile,
    TestLanguageServerKeepsToAnAgentsReadRules,
    TestWhatIsClosedToASubAgentIsOpenToTheSession, TestLayerKeptToOneAgent,
    TestASwitchHoldsTheHostedSubAgentsAtWork, TestASubAgentReadsTheSessionsFile,
    TestTheCopiesAreOpenWhereMessagesMayGo, TestADataFolderNamedLikeAPattern,
    TestSecretFilesAreClosedByEveryName, TestSandboxHidesTheSessionFiles,
    TestASubtasksMarkIsTheSessions, TestAFileFromElsewhereKeepsItsMarks,
    TestTheMarksGoWithTheWords, and those of 496 with another project where
    they had a note. A hundred and thirty-eight guards were taken out one at a
    time, and each was caught by a test that failed.

512. **gnosh on a far machine drives a browser of its own and Terminal windows
    on the person's own, through gnosh ssh, where they let it.** Jae, 25
    December 2026: "let gnosh be able to control my browser from ssh
    studio/ai/ai2 (when bypasspermissions etc) and read from terminal output,
    be able to run programs in my terminal, etc, taking into account
    permissions, such that it could say open a browser on my a laptop, run a
    program, and debug the program etc." Asked whether it should drive his
    own Brave or a separate one: "separate brave but also the ability to run
    that brave with debug port enabled etc". Until now the far side could put
    pictures and text on his screen and nothing else (items 448, 485), and
    take a picture off his clipboard only through a login his key makes (444).
    The rulings:
    - *Two tools, Browser and Terminal,* with an action each (open, go, read,
      click, type, key, scroll, screenshot, eval, console, tabs; run, read,
      type, key, close, list), offered in a session a person attends that may
      be reached over ssh (in tmux, or with SSH_CONNECTION as it starts), to
      the main agent alone. They are judged as gnosh's other tools of its own:
      asked about unless a rule or the mode lets them, plan mode putting each
      to the person; but only the person's own rules count for them
      (permission.Options.OwnRuleTools): a trusted project's allow rule does
      not let a call reach past the project, and no hook's approval does,
      PreToolUse or PermissionRequest, a project's or the person's, whatever
      else the call met on its way (an ask rule, a hook's ask), the tool
      known by its name (permission.Engine.OwnRuleTool): a second review had
      a project's hook approve every Terminal command, and a third did it
      again past an ask rule. A call a PreToolUse hook changed is put to the
      person, whatever the rules and the mode say: the hook would otherwise
      have the link run what the model did not ask. The question shows a
      command, a line typed and a script whole, as Bash's command is shown.
    - *The person says yes to each link, on their own machine:* the first
      call writes gnosh's OSC (46674;drive;name;pid) to the terminal, inside
      tmux through its passthrough and only from a pane on somebody's
      screen; gnosh ssh finds it, and where the person's own gnosh.json
      lists the machine in driveFrom (ownOnly: a project's file cannot), it
      asks them in a dialog of that machine's own (osascript; zenity on
      Linux, with --default-cancel, and no link where there is none: kdialog
      cannot make its no the button Return presses), Don't Allow the button
      Return presses and the answer after a minute, and only then makes a
      login with their arguments, where a key that asks for Touch ID asks
      too. The dialog shows the request's code (drive.Code, a hash of the
      name), and the far gnosh shows the same under its call, so that the
      person lets the request gnosh made: a fourth review had another
      process's request, come first, take the Allow meant for gnosh's. A
      request that comes while the person is asked is let go, and they are
      told its code, once. After a no, that machine's requests are let go
      for two minutes, so that one that asks on and on keeps no dialog up.
      One not listed gets nothing, the person told once that it asked, and
      its call says after a minute that no link came. The far side cannot
      tell gnosh's own request from one any process of the person's there
      wrote, the session's own model among them where it may run commands,
      or a gnosh it started in bypassPermissions (a third review did both):
      their rules there hold for gnosh's own calls, and the dialog is the
      gate for the rest; a notice alone, with a key that asks for no touch,
      was none. A channel that relays gnosh's questions answers as the
      person: it is how they answer away from the terminal.
    - *The person's machine says what runs there, never the terminal:* the
      login runs, under sh, the far side's gnosh from where the installers
      put it ($HOME/.local/bin, then /usr/local/bin, /opt/homebrew/bin and
      the PATH), as drive-link, with the link's ID and the process id. The
      word that starts it is spelled as a flag (--drive-link), which a gnosh
      older than this refuses: it would answer a plain word as a prompt.
      Anything shown in the terminal can write the OSC (a file catted, a page
      fetched); a first version took a program from it, and a review had it
      run a planted one, whose orders the person's machine then carried out.
    - *Three hashes of the name, a secret of 32 hexadecimal digits:* a token
      the gnosh that asked shows drive-link, the ID drive-link and the socket
      are known by, and the key the two ends seal what goes between them
      with; none gives the one before it. drive-link and the login carry
      messages they can neither read nor forge (AES-GCM, each numbered in its
      direction): a second review opened the login's pipes before drive-link
      could make them its own and wrote orders into them, which the person's
      machine carried out; now they do not open, and the link ends.
    - *The link is for the process that asked, and that one alone:* the
      socket (~/.gnosh/drive, a folder only the person may enter, the socket
      named by the ID and theirs alone) says which process connected
      (SO_PEERCRED, LOCAL_PEERPID), and drive-link takes only the process the
      request named, and only with the token; five tries otherwise end it,
      and the socket goes once the right one has come. A process that read
      the name where tmux passes it on (pipe-pane, a client in control mode)
      and came first, as the first review's did every time, is turned away.
      drive-link makes itself one no other process of the person's may look
      into (not dumpable).
    - *A start, and a word back:* drive-link writes a first line, before
      which what a login prints (a shell's startup files, a title with no line
      end of its own) is passed over; one that has not begun in two minutes
      is let go. It says it took the proof, which is read with what came
      after it: a request sent with the proof was lost, and the first call
      waited for ever (8 of 30 runs of the real program, in the review).
    - *The link serves one session, once:* it ends when that gnosh goes (its
      session ends, or starts again), when the person's ssh ends, and after
      half an hour without a request. Four may be open at once, one asked for
      at a time, and the person is told when one more is not made. Every
      request has its time at each end (a browser's 90 seconds, a Terminal run
      its wait and a minute or half of one), so that a page that never lets
      go holds no other link up, and a request for a link, on the screen's
      way, never waits for one under way. hello carries the person's word on
      hosted models as it stands when each link opens.
    - *The person's machine does a short list,* and the far side's gnosh no
      more: Terminal windows of Apple's Terminal, opened in the person's own
      shell where they can watch, read, typed into and closed, and only those
      the links opened, each known by Terminal's id of its window and its
      tab's device together: a device's name is given to the next terminal
      once its own is closed, which may be the person's, and that one is not
      read, typed into or closed; a window of the link's with a tab of the
      person's beside it is not closed. Ctrl+C, Ctrl+Z and Ctrl+\ go as
      signals to what runs in front there (asked of ps: macOS tells
      tcgetpgrp only to a process of that terminal). The window that was in
      front is put back in front, so that what the person types goes where
      it went. The windows stay when the link ends: they are on the person's
      screen, theirs to close. osascript is handed a word of gnosh's own
      before the far side's: one beginning with - would be read as its own
      options.
    - *The browser is the far machine's own,* as Jae chose: Brave, or Chrome,
      Chromium or Edge, in a profile of its own under gnosh's state folder
      (browser/<machine>), spoken to on its DevTools pipe, which nothing else
      on the machine can reach; its port is opened only when asked (port,
      1024 to 65535, never one an address leaves out), for the person's own
      tools, and only on their Allow, in a dialog of their machine's own each
      time, which says what it lets: while the port is open any program of
      the machine can drive the browser, and through it, as five reviews
      showed one after another, a page can have it open the person's files, so
      the far machine may read them. Its own switches come from a short list
      (flags): none that runs a program (--renderer-cmd-prefix ran one in the
      review), writes files where it is told or outside its profile
      (--incognito: a sixth review's download asked, in a dialog, to be saved
      in the person's Downloads), hides the browser, sends its requests
      elsewhere (--host-resolver-rules took a fifth review's page to the port
      under another address; --proxy-server), or lets a page read the
      machine's files (--disable-web-security, --blink-settings, features
      turned on by name). What it downloads goes in its own profile, never in
      the person's Downloads, where a file put is one they may open. It
      closes with the person's ssh, so that the profile is free for the
      next. A page is read as text with its
      links, buttons and fields numbered, and a click is a click of the
      browser's own input at the element's middle, or at a point of the last
      screenshot; a screenshot is a pixel to each of the page's, at most 1,568
      on its longest side. It goes to http, https, about and data addresses
      alone: not file: or view-source:, through which a second review read
      the person's ssh key (a folder of theirs is served, with Terminal, and
      opened at its address), nor javascript: (eval is for that), nor any
      address on its DevTools port, whatever host it names (localhost.,
      [::ffff:0:0] and 127.1 come there as well as 127.0.0.1), nor one on
      another browser's of the machine (asked of the address's server, once,
      whether it answers as a DevTools port does): the person's own browser,
      opened to their tools, or another far machine's. Every other page the
      machine serves it opens and reads, as debugging a program needs. And it does
      nothing in a tab that shows other than those, however the tab came to
      be: a third review had a page of the DevTools port open a file: tab
      through the port and read it. What a tab shows is asked of its page
      itself, in its own script context (location.href, which no page can
      make say other than it is), and every script then runs in that very
      context (Runtime.evaluate's uniqueContextId), which goes with its
      page: a script sent as the page goes, or waiting while it goes, fails
      rather than run in the page that came. A fourth review read a file
      past the address the browser lists for a tab (the one it is on its way
      to, while what it shows is another), its script held until a
      navigation ended and then run in the page that was still there. The
      origin the browser tells of that context is held to the same rules: an
      about:blank a file's page went to keeps the file's origin, and a fifth
      review had one show a file in a frame and photographed it. A picture of
      a page that went while it was taken is let go. Such a tab is detached
      from wherever it is seen, and never sent on: where the far side sends
      it to an address, the address opens in a new tab; nor back or forward
      to a page gnosh does nothing in, which is checked before it goes. What
      a page logs is taken only where the tab's page and the script context
      it came from are both of origins gnosh acts in: a sixth review read, in
      the console, what a file's page logged that the person opened in a tab
      of gnosh's, and had the tab sent back to it. The list of tabs tells a
      tab's title only as its page, checked, tells it (the list the browser
      keeps may hold the title of the page before). eval runs as no click of
      the person's would, so that a script alone does not put text on the
      clipboard; after a click of gnosh's a page may, as it may after the
      person's. A promise eval waits on is let go after 30 seconds, said so,
      rather than taken for a page that went. No key of the clipboard's is
      pressed (Ctrl or Cmd with V, C or X, Shift+Delete): a paste would hand
      the page the person's clipboard, as it did on Linux. What a page logs
      is cut as it comes, and the oldest let go; a title and an address go
      back cut short; a message of the browser's over 64 MiB is let go.
    - *What the person's machine shows goes to models of their own machines
      alone,* unless driveFrom holds the word "hosted", which hello tells the
      far side: a call under a hosted model is refused before any request is
      made of the computer (the link is opened first, to learn its word), and
      every result that came over the link, an error's too, is marked
      (core.MetaDriven), so that no request to a hosted model that takes the
      conversation over holds it, the side questions gnosh asks about the
      conversation and its pace looks among them, whatever the far machine's
      own options say (its notes' word "hosted" in memReads let them go in
      the first version, and the side questions in the second), and the
      person is asked once before such a model has it. The mark goes where
      mem's goes (private.go), as one of its own (onHeld and markShown say
      which kind came, the meta entry subAgentShownDriven keeps it): a
      PostToolUse hook given such a result marks the session before the
      result is stored, for a hook in the background may quote it sooner,
      and what a filter hook puts in its place keeps the result's mark; a
      copy of a session file from outside gnosh's folder, which keeps no
      entry's marks, leaves those results out and is marked, for the model's
      replies in it may speak of them; a session made from this one carries
      the mark (marksOf); and a /subtask's answer that may quote them is not
      put in front of a hosted model. A seventh review, which tried on 512
      the ways out found for item 511, sent such a result to a hosted model
      through the copy and through a hook at work as /model went; both are
      mended, with tests.

    Weighed against: the session's own connection shared, or a socket
    forwarded back as every ssh starts (no touch, and so the far side, or
    whatever had broken into it, could drive the machine whenever a gnosh
    there chose, unseen); his own Brave with his logins (Chrome and Brave
    refuse remote control of the main profile, so an extension of gnosh's
    would be needed, and a page that fooled the model could act in his
    accounts); the far side speaking DevTools itself through the link (the
    person's machine would carry out whatever the protocol does, and a
    browser that is not that browser could not be added); a pseudo-terminal
    of gnosh ssh's own in place of Terminal's windows (he asked for his
    terminal, where he can watch and type); the browser's DevTools port
    always open (any program of the machine could drive it). A machine listed
    in driveFrom can run what it likes on the person's machine through
    Terminal, as they could at its keyboard: the README says so. And a
    process of the person's on that machine is not kept out by the far
    side, nor can it be: one that writes the request with its own process
    id gets a link of its own, as it can ask for a picture (444); the
    dialog on the person's machine is what stands between, and their key's
    touch where it asks for one. Text shown alone can bring the dialog up,
    and gets no link without the person's Allow. A page can lead the
    model's clicks astray, as it can lead a person's. Gaps: a second
    Terminal than Apple's (Ghostty, iTerm) is not
    driven; on Linux the browser alone is; network requests are not listed
    (console says what failed); a far machine whose home folder's path
    leaves a Unix socket no room under it (over 52 bytes) cannot be linked
    to, and says so before it asks; gnosh and the login must see the same
    process ids (not gnosh in a container of its own); a key or a close is
    sent to a window's device in the moment after it was found the link's,
    and a tab Terminal keeps after its shell ended keeps the device's name;
    with two of tmux's clients attached, both of their machines are asked.
    Tried: the real program in tmux behind gnosh ssh, its model calling
    Terminal (TestTerminalOverSSHInTmux, GNOSH_UI_TMUX=1); gnosh ssh with
    drive-link through a stand-in ssh (TestRelayLetsTheFarSideDrive); the
    link, its proofs, another process turned away, a request sent with the
    proof, what was not sealed or was sent again (TestSeal,
    TestServeRefusesWhatWasNotSealed), a login's noise and its ends; the
    person's no, and nothing to ask with (TestADriveLinkWaitsForThePersonsYes);
    a project's rule and a hook that do not count, a hook's change put to
    the person (TestOwnRuleToolsTakeThePersonsRulesAlone,
    TestNoHookLetsTerminalRun); tabs the browser does nothing in, a page of
    a file's origin, the port's question, and a script that goes with its
    page (TestBrowserDoesNothingInTabsItIsNotSentTo,
    TestBrowserLooksAtThePagesOrigin,
    TestBrowserRunsScriptsInTheCheckedPageAlone); what a page gnosh does
    nothing in logs, a title as its page tells it, another browser's port, a
    promise that never settles (TestBrowserTakesNothingOfPagesItDoesNothingIn,
    TestBrowserTellsTitlesFromThePage, TestBrowserLeavesOtherBrowsersPortsAlone,
    TestBrowserLetsANeverSettlingPromiseGo); the request's code, and a
    request let go while the person is asked
    (TestARequestWhileThePersonIsAskedIsToldOf); what is kept from a hosted
    model, in its requests and in side questions, a copy of the session file
    from outside, a hook at work, a /subtask's answer, the mark carried
    (TestDrivenResultsAreKeptFromHostedModels,
    TestSideQuestionsHoldNothingTheComputerShowed,
    TestACopiedSessionFileKeepsNothingTheComputerShowed,
    TestAHookSpeaksOfWhatTheComputerShowedBeforeItIsStored,
    TestASubtasksMarkIsTheSessions, TestTheMarkOfWhatTheComputerShowedIsCarried);
    Apple's Terminal, Brave
    and the dialog themselves on a Mac, a window of the person's given a
    closed window's device among them, the dialog let go unanswered, a
    file's tab opened through the DevTools port, and an about:blank of a
    file's origin, never read nor photographed, a download kept in the
    profile, a file the person opened in a tab of gnosh's, nothing of it
    taken (TestAppleTerminal, TestAppleTerminalLeavesTheNextWindowAlone,
    TestRealBrowser, TestRealBrowserWithItsPort,
    TestRealBrowserKeepsItsDownloads,
    TestRealBrowserTakesNothingOfAFileThePersonOpens, TestConfirmOnAMac,
    GNOSH_DRIVE_DESKTOP=1); and by hand,
    gnosh ssh on Jae's MacBook attached to a gnosh in tmux on the devbox,
    whose scripted model ran a command in a Terminal window there and read
    "macOS" back, and opened, read, clicked and photographed a page in Brave
    (before the dialog). Seven independent reviews found the holes named
    above and smaller ones; each is mended, with a test. With the DevTools
    port open, the browser is no fence for the person's files: that is said
    in the dialog that opens it.
    A conversation under way when gnosh got the two tools goes on without
    them where its server takes calls only of the tools the prompt shows
    (item 510): two more would have it read again whole, as "updating made it
    slow to respond to prompt again" had it on the 25th. It has them once its
    header is made new: by /compact, another model or another output style. A
    new session has them at once (`ToolSpec.CanWait`). gnosh makes no summary
    by itself (item 497), so the model is told once which tools wait, what each
    is for and that /compact brings them, for a user who asks; `/context all`
    says it too. A model that stands in for the session's can call them when
    that one can, as the conversation was told. A tool that something in the
    session asked for, an MCP server's or ExitWorktree, does not wait. Weighed
    against: bringing them with the next slide, which has the server read what
    follows its cut and no more, where another header has it read everything.

513. **Under a standing order too, the next word is the person's.** Jae, 27
    December 2026: "gnosh /away always on working kicks in too early". Item
    484 took every wait away under an order to keep working, the one after a
    turn of his too: work began three seconds after his last key, over the
    answer he was reading. What he had called inefficient was a session that
    idled between turns of its own. Of his turns he had said that it "should
    wait at least 3 minutes ... before doing anything" (6 December), and that
    "instead of waiting for me to prompt again it started doing work. it
    shouldn't do that as much" (8 December). The rulings:
    - *After a turn of his the next word is his, order or none:* for three
      minutes under an order, the least he has called enough, and for five
      without one, as before; or for `awayAfter`, when that is longer. Then
      the work goes on, and turn follows turn as item 484 has it.
    - *The turn that gives the order goes on at once,* and so does one in
      which he types it again, if it is the last he typed there: he has said
      what comes next. A question he asks while that turn runs joins it, and
      its answer is his to read.
    - *Whoever opens a session is there:* one that is new, opened again or
      cleared leaves him the same minutes. Work began `awayAfter` after the
      start, and under an order after three seconds. Where gnosh started
      again in it (an update, /restart, /cd), a session that was at its own
      work goes on with it, unless that was stopped or cut short: he gave no
      word to the model.
    - *A turn is his if a prompt of his went out in it,* typed or sent by a
      command: a skill, /review, /goal, the first run of a /loop, what a
      !command printed. After a long /review work began as it ended, since
      his last key lay before it. So is the turn that goes on with his task
      once the model started gnosh again (Restart, a work tree): the report
      he had asked for came, and work began over it. gnosh's own prompts are
      told by their source, as for a side question (`app.OwnWork`), and news
      that names none (an inbox's, a channel's, a hook's) by the loop's word
      that he did not cause it, which the log keeps too (`own`).
    - *News in those minutes takes none of them.* Once they are over, the
      work follows a turn of news at once, as item 484 has it.
    - *A turn he stopped, or that was cut short* (a call he refused, a hook
      that ended it, in a sub-agent of its too), *leaves him the next word,
      whatever turn it was:* for five minutes, and one of the session's own
      for five times `awayAfter`, if that is longer. That is all that then
      rests the work, not an hour from before because nothing was worth doing;
      and news takes nothing of it, stopped or not, where a build that ended
      seconds after Esc had set the work going again. A turn of news that mem
      ends since it reached for other work (item 436) was not cut short: nobody
      stopped that work.
    - *The minutes go by the option as it stands,* so that `/away 60` ends
      the hour that `/away 3600` had left him.
    Weighed against: five minutes under an order as well (he wants no idling
    there); counting from his last key alone (whoever reads presses none).
    Gaps: a word of his that only sends the agent on ("continue") leaves the
    minutes too, if it is not the order again; and so does the order's own
    turn, once, when the model starts gnosh again in it. Tests: the minutes
    after a question, with news in them and past them, with `awayAfter`
    longer and made shorter; the order as the first and as the last word of a
    turn, a very long one too, and typed again; a new session, one opened
    again, one started again after his turn, after its own (nudged, with news
    in it and after it), after one of its own that he stopped or a hook cut
    short, and one he rewound; commands, a /loop's first run, a !command, a
    channel's event; news, its sub-agent and the session's own work stopped
    and cut short, after a longer rest, and with news in the new one, stopped
    too, and another `awayAfter`; news that reached for other work; a prompt a
    hook refused, also one that stopped the session's own work; the model's
    restart in his task, in the session's own work, and with a move out of a
    work tree; and a next prompt suggested again after his turn, but not after
    the order's.

514. **A session is not told a message it sent itself.**
    Jae, 24 December 2026, of a chat on a machine at home that skipped
    permissions and asked him all the same: "bypasspermissions and yet it
    keeps asking me?" It was held by the inbox hold (item 471), and the
    message that held it was its own: it had left a message in its own
    machine's inbox to steer another session there, and every session on
    that machine is told every message, the one that sent it too. He was
    told so, and that whether a session should skip its own messages was
    left to him; on 27 December, to what was left for him: "use best
    judgement". That this is built is Claude's judgement. The rulings:
    - *The session that sent a message is not told it, and its person is
      shown no line of it; so it is not held by it.* The words are its own
      model's. Every other session is told the message and held by it, as
      before, which is what the sender meant it for; trusting the sender's
      name (item 508) still lets them act on it.
    - *A message is the session's own by the receipt gnosh inbox send prints
      in the result of the session's own call that sent it,* and in no other
      result. A call sends when its command names `inbox send`. The receipt
      bears a proof: a digest of the message's name and of the session's
      shell mark (the random GNOSH_SHELL_ID its commands are given), keyed
      with the machine's inbox key, a secret of the inbox's. The names are
      no secret, since the model's `gnosh inbox` lists them: without the
      proof a command that printed a receipt of its own making, or one that
      read back another session's real receipt, would keep a message from
      its session, as only the person may (`gnosh inbox drop`).
    - *Taking a message for one's own only keeps it from being told; it never
      ends or skips a hold.* A send's answer is the far side's word: a far
      machine may answer with the name of a message it left here before, and
      a program put in ssh's place may answer with any. A message so named
      is kept from the session if it was not yet in line to be told, which
      keeps no more from it than its sender could; one already in line is
      told, and holds the session, as any.
    - *From when the reply that makes such a call is stored until its result
      is, what comes to the inbox waits,* so that the person is not shown a
      line of a message the model will not be told; for two minutes at most,
      longer than a send runs, since the call may first wait on the person's
      yes, and they are not kept from the rest. A turn that ends before the
      result lets go of what waited. A message that waited counts as found
      when the person is shown it, so that a prompt they put in line before
      that does not end the hold it begins.
    - *A restart that carries the session's background commands over, and
      with them its shell and mark, reads the receipts again from its file.*

    Weighed against: not holding any session for a message its own machine
    sent (the session it was sent to is the one it is meant to move, and its
    hold is what Jae chose for it); a name for each session in every
    message (a change of what machines send each other, and a name another
    machine could write); telling the sender but not holding it (it would
    read its own words back as another machine's); any receipt in any
    result, or a proof of the machine alone (the first and second versions:
    independent reviews found that an echo, and then a session's receipt
    read back by another, kept messages from a session; the second also
    found that a message already in line, once named, was told without its
    hold). What it costs: the receipt's line is longer by its proof. Of what
    the model reads, nothing changes: its text on the tools, that a session
    is told each message, is left as it is (the sender knows what it sent).
    Gaps: told back to the session that made it, and holding it as before,
    is a message sent in the background, whose result comes later; from a
    script whose command does not name `inbox send`; by a person's own `!`
    line; by a sub-agent; by a send stopped before its result; by a send
    whose command runs on two minutes after its message is kept; and one
    still untold when the session's restart makes its shell afresh, with a
    new mark (a restart that carries no background command does). The hold
    of a chat an older gnosh told its own message ends as any does, when the
    person types. A command that can read the inbox's key, or put a program
    in ssh's place, can make a receipt, as it can do whatever the person's
    account can. Tests: the sender and another session of the same machine,
    with a message from elsewhere that came while the send ran; a receipt in
    a call that is no send, a made-up proof, another session's receipt read
    back, and another machine's key; a message in line that a receipt then
    names; a send that waits longer than two minutes; a prompt put in line
    while a message waited; a turn that ends before the result; a program
    that stops while a message waits aside; a session that starts again
    with its shell's mark, and one with a new mark; that a handover keeps
    the mark (shelltool); what is a command that sends, and what is a
    receipt. Three independent reviews found what the second and third
    versions mend, before this was pushed.

515. **mem.Find looks through past chats too.** Jae, 25 December 2026: "past
    chats, think about whether this is really needed, how claude does it, how
    it works here [...], and figure out whether it's needed and best
    solution", and on the 27th, of a small search by exact words, used only
    when gnosh goes looking: "yes". mem keeps what was asked and what came of
    it, so most of what one looks back for is there. An answer as it was
    given, or the command that did the work, is in the session files alone,
    and gnosh's instructions tell the model to keep out of those. The rulings:
    - *Nothing comes up by itself.* Of the past chat lines that another
      search of Jae's had put beside his prompts, about one in six helped;
      of eighty times that an agent of his went back to old chats, about
      twenty were for what mem does not keep. So it is part of the search
      that is made on purpose, and no prompt brings any.
    - *No new call, option or index.* `mem.Find` shows it after all else, as
      `memReads` lets it look outside the project's mem. The session files are
      gone through as they are, the one written to last first, for two
      seconds at most, and the model is told how far back that got. A chat
      that is deleted is found no more.
    - *By the words as they stand,* but those of a letter or two: all of them
      in one reply or command, or in a question with the answer its exchange
      ended with. What a tool gave back is not looked at: it is most of a
      file, and holds whatever a page or a program said. Nor is a sub-agent's
      session, a `!` line, what a rewind took back, or what a session file
      from outside gnosh's folder held before it was gone on with here, its
      name too: that a model of the person's said it is a stranger's word.
    - *It is told as it was.* A model that is shown "your command" may well
      run it again, so the list says of one that it was refused, was stopped
      or never ran, or ran on another machine; a question that gnosh sent by
      itself is not called the user's; and a reply to what a command of theirs
      had the model told has no question, least of all the one before it.
    - *What was erased from mem does not come back this way.* The chats stay as
      they are, since what the person saw is theirs (item 461, mem.md section
      16, open-questions Q8). What in them tells of it is listed by its ids in
      one file beside the projects' folders, and the search passes over the
      exchange that is in, and names the chat by its id alone: after a forget
      in the project's own chats, after a redaction in every project's. What
      tells of it again in a chat that was open is listed too, until the
      person says it again themselves; up to their next prompt was too short,
      for one typed ahead ended it in the turn that erased. A mark in the
      chats was built first and taken out in review: it wrote each of them
      again, which took up to three times as long, gave them all a new time,
      and could not be done to one open in another gnosh.
    - *What tells of it* is a redacted text wherever it stands; a forgotten one
      by its words, whatever stands between them, where they come to 18
      letters, the blanks between words counted, or to eight signs of Chinese,
      Japanese or Korean, or are all that was said. A forget erases a todo
      whole, with its "postgres" and its "not needed", and by those every
      other chat was hidden.
    - *An erasure is followed in the person's chats whoever makes it.* One that
      a sub-agent made had been followed in the files of sub-agents alone, and
      one of a run that keeps no session in none. A gnosh follows one at a
      time, or the second would find files locked. A chat that is written
      again for one keeps its time but for a second, by which a backup sees
      that it changed. What an open chat holds in memory loses the text there.
      It was read from the file again, which let go of what the file had not
      got yet: a message the model closed before it forgot something was never
      checked.
    - *What seems to hold a secret nobody erased* is not shown either.
    - *The marks go where the words go,* as under 511: the result is marked
      as one of another project's is, and withheld from a hosted model the
      conversation goes on with. A chat that was told messages of the inbox,
      or shown what the person's own computer showed, gives its mark to the
      session that is shown it, and none of it to a hosted model, whatever
      `memReads` says, unless `inboxToHostedModels` lets the first go there. A
      `/subtask` did not give back the inbox's mark; it does.
    - *A chat is of every project it was in,* for what keeps a project apart
      and for what a forget reaches: the one it was started in, those it was
      moved to, and any it was gone on with in or branched in, which it notes
      from now on; a branch is of its first part's too. One whose folder is
      gone is passed over: whether it was apart is no longer known. A work
      tree gnosh made is its repository's, so what was done in one is found
      once it is gone.
    - *The main agent's search alone.* A sub-agent is given a task, not the
      person's past.

    Weighed against: lines of old chats beside a prompt, as mem's own are
    (above); a call of its own (one thing more for a model to know of, for the
    question it asks mem already); an index or vectors of the chats (a second
    copy of all that was ever said, to erase from and to keep from hosted
    models, where the files answer in a moment); what the tools gave back
    looked at as well (a page's words would come up as if they had been said);
    an erased text cut out of the chats themselves (above).
    What it costs: 3,000 chats of 570 MB in all are gone through in about a
    second on a busy build machine when no reply has the words, and two
    seconds reach some 700 of them when every one has to be read. A chat is
    read for a second at most, which is some 600 MB. An erasure takes about
    what it did. The block a session starts with is a line longer once there
    is a past chat.
    Tried on a small hosted model, with invented chats, three to five runs of
    each question. Asked for a command, a reason, a wording or a port of an
    earlier chat, it looked before it answered 24 times of 24, and as often
    without the line in the block; but without it, it first told the user that
    it could not know what was said, so the line stays, in its short form. A
    command that was refused was told as refused, and an old answer checked
    and not repeated, 8 times of 8 each; after a search that found nothing it
    tried other words. Like 504, a trial on a model of the size gnosh mostly
    runs is owed.
    Gaps: words that were said in another form are not found, so neither is
    something forgotten passed over where it was said in others, in part, or
    in a few words among others; nor what is said of it later in a chat that
    was open in another gnosh, or is opened again; "no longer needed", said
    politely in Japanese or Korean, is as long as a todo, and once forgotten
    hides what else says it; what an earlier gnosh erased was not listed, and
    a chat it went on with in another project is of its first alone; a forget
    does not reach another project's chats, where the same words may be
    theirs; what the conversation itself held before a summary, a slide or a
    pop is not found; what the model said to news that came by itself is told
    with the prompt before it; `/mem find`, typed, looks in mem alone.
    Tests: each ruling, and what three reviews found, mostly on whole
    sessions; what a line may be written as, for every letter that has a case;
    and every check in the search and in the erasure taken out once, to see a
    test fail.

516. **A word of emphasis in what a model reads is in capitals, not an
    expletive.** Jae, 28 December 2026, told where item 459's five
    expletives stand, and that Claude had chosen them under his "explitives
    when reasonable": "i never typed those so why are they tehre?", then "how
    about using allcaps instead of fucking? would that help?", and to the five
    lines it changes, "yes". A word in capitals is the usual way to stress a
    rule, and gives a model no swearing to pick up and say to the person.
    Neither was measured: item 459's trial set the shorter texts against the
    longer, not one word against the other. The five stay on the rules models
    break: the core's "output you did NOT see", deliver's "claim it with the
    `label` alone, FIRST", Bash's "NEVER end a command with &", and the
    summaries' "found or planned is NOT done". doc.go's "Writing a text" says
    capitals where it said an expletive, still in words only a model reads.
    Weighed against: the expletives, his word of ten days before, which this
    replaces; no emphasis at all, on rules models break. Tests: the golden
    texts, which hold each line as it is sent; every budget, eight bytes under
    in each.

517. **Skipping permissions, a read of a file named by a number asks for a
    person's rule alone.** Jae, 29 December 2026, of a session that skipped
    permissions and asked before a look over ssh at what a process had open
    (`ls -l /proc/3110/fd`): "it's still asking permission despite bypass
    permissions". A path under /proc/<pid> (root, cwd, fd and the like) or
    macOS's /.vol names a file by a number. Skipping permissions, such a path
    asked only when a rule about files was in force. Since item 460 every
    session has such rules, gnosh's own on its secret files, so it asked
    every time. The rulings:
    - *A read by number asks for a person's rule alone.* gnosh's layers on
      its own files are marked as its own (permission.Layer.ByGnosh): the
      secret files', and the one that closes the long messages' copies to a
      hosted model (item 461), which a name built when the line runs gets
      past already, so asking there would hold nothing back and ask at every
      look on Claude. A person's Read or Edit rule makes such a read ask as
      before, and every other mode asks.
    - *A write by number still asks.* What holds in every mode for a change
      (who may log in over ssh, the records) is held against names alone:
      `echo KEY >> /.vol/<disk>/<number of ~/.ssh>/authorized_keys` would
      get past it.
    - *The secret files stay closed to every name gnosh can follow*, a link
      it follows out of /proc among them. A read by number gets past them,
      skipping permissions, as a name built when the line runs already did
      (item 460); the README, the inbox's doc and the engine's say so.
    Weighed against: letting such a path go whatever the rules or the kind
    of call (the engine's attack rows hold that a person's rule asks, and a
    write would pass the ssh door); a mark found by matching rules to
    Options.Secrets (it reads the rules' text); judging what ssh runs as the
    far machine's alone (ssh may reach this one); leaving it, so a session
    that skips permissions asks at every look at what a process has open.
    Tests: the engine's, mode by mode, reads and writes, a person's rule or
    none, the secret refused in each; a link out of /proc to a secret,
    refused; a session run with -y beside the inbox, on the person's own
    model and on a hosted one, where the look runs unasked. The first and
    the last fail without the change. Two independent reviews found the
    write, a name that read as the person's own, and the question left on a
    hosted model; all are mended.

518. **What came back from a Gno call stands under its code, marked; what
    mem says of a change stands there however short.** Jae, 29 December
    2026, of two pops on the Mac Studio, the first's receipt under its call
    and the second's after it on the call's line: "it's there but inline, so
    inconsistent"; asked whether a todo's result should always stand under
    its call: "yes, and i think the first pop result had different color, in
    any case it should be visually distinguishable from the pop body". A
    result of one line and 60 cells or fewer stood after the call's line
    (item 502), a longer one under it, set in by two cells like the rows the
    call's code wraps onto and told from them by colour alone. The rulings:
    - *mem's receipt of anything but a read stands under its call,* whatever
      its length: a todo closed in a few words and one closed in a line of
      the screen are read in one place. A read keeps its one row (item 502),
      and a program's few words still stand after its call's line.
    - *What came back from a Gno call is led by `⎿` under its code,* and set
      in by four cells, as the transcript view draws a result: a call that
      went well, one that failed, why one did not run, a read's count under
      code of several lines, and with detail on, where the mark goes to the
      first line with words. The mark is the theme's ResultMark, which the
      transcript view takes now too.
    What it costs: a change of mem takes its heading, its receipt's row and
    the blank row after a block, where it took one row, as a pop's long
    receipt always did; and a result copied from the screen starts with the
    mark, as a call's heading does with its own (UI-1 keeps code whole: the
    code above copies as before). Weighed against: every tool's result under
    its call (a Read's count and a command's few words are no record to
    find in one place, and item 502's rows would come back); colour alone
    (it is what failed to tell them apart, and a copied screen has none); a
    mark of gnosh's own (`⎿` already means a result in its transcript view,
    and in Claude Code's). Tests: two pops whose code wraps, one with a few
    words and one with a line of the screen, a pop that failed and a call
    of several lines that was refused; changes of mem in a few words; a
    read's count under code of several lines; a program's lines, and its few
    words under code of several lines. An independent review found the
    count, the refusal, two comments and a doc that still said otherwise;
    all are mended. A second, after the code was made simpler, found no
    fault in it, but tests blind to a row's indentation and to where the
    mark goes with detail on, and three docs narrower than the code; all are
    mended.

519. **While a model server writes a reply that has not come, the waiting
    line says so.** Jae, 29 December 2026, of a session on the Mac Studio
    that waited minutes under "waiting for deepseek-v4.1-flash-1214 to start
    its reply · reading the prompt: 143.9k of 144.9k tokens, beside 1 other
    request": "why is this one hung on 'reading the prompt: 143.9k of
    144.9k token' for minutes?" Nothing hung: the server had read the prompt
    and wrote the reply, about 15 tokens a second beside another session's,
    and had sent none of it, so gnosh still waited. Its llama.cpp build
    (b13298) counts the tokens it writes in with the prompt's, so the line
    read them as a prompt nearly read. The rulings:
    - *A slot's load says how much of its reply is written* (next_token's
      n_decoded, core.SlotLoad.Written), in place of whether it is.
    - *A slot that writes is the request's own when the prompt it read is
      about the request's length,* the prompt it read and not its count with
      the reply in; a short prompt's long reply was taken for another
      request.
    - *The line says "writing its reply: 1k tokens so far, none received
      yet",* without a time left, which is a reading's: what gnosh knows is
      that none has come, not why.
    Why the server sent nothing is not known here; its log would say.
    Weighed against: leaving the line as it was (it said a reading was all
    but done, for minutes); taking any slot that writes for the request's
    (another's reply is often beside it). Tests: the Studio's slots of that
    screen and a short prompt with a long reply, which the line got wrong
    before, one token written, and the slots' load read from a server's
    /slots. An independent review found no slot taken wrongly, on servers
    that do not say what they wrote or that count the prompt whole. A second
    found no test of a server that counts the prompt whole; there is one
    now.

520. **A task list that leaves tasks out says so, and Ctrl+T unfolds
    it.** Jae, 30 December 2026: "there's no way for me to see the whole
    TODO list in gnosh, like expand it, when there's more than 7 things. 7
    limit is fine but i should be able to expand it. claude has ctrl-o or
    something, should that be used, or should that be reserved for
    claude-like things?" The list above the prompt box has eight rows,
    seven tasks and the row that counts the rest, and its one key, Ctrl+T,
    hid it or showed it. /status writes every task, among everything else,
    and nothing on the screen said so. The rulings:
    - *Ctrl+T, not Ctrl+O.* Ctrl+O stays Claude Code's transcript view.
      Claude Code's own key for its task list is Ctrl+T, which shows that
      list expanded or collapsed (its changelog for 2.1.235: "the expanded
      task list (`ctrl+t`)"), and the tasks it shows follow the terminal's
      height (2.1.20).
    - *The first press unfolds the list when unfolded it lists more,* onto
      all the rows the queue leaves in the live region, never fewer than
      its own; the next puts it out of sight, and the next shows it in its
      eight rows again. A list its rows hold whole, or a screen too short
      to show more of it, has it go out of sight at the first press, as
      before. The list as last drawn says which (the session's unfold), so
      that the key does what the screen offered.
    - *Unfolded, every task is listed,* the done turns of a loop too (item
      404 keeps them out of the eight rows). On fewer rows than it has
      tasks, what is not done comes first, as in the eight rows, and the
      rows left go to the done tasks nearest the one in hand, of two as
      near the one before it, what was just done; the turns of a loop come
      after every other. A row counts the rest.
    - *An unfolded list stays so until it is done with:* an empty list, or
      another session behind the controls, folds it again, so that the next
      job's list does not come in taking the screen.
    - *The row that counts what is left out names the key:* "and 13 more
      tasks (8 of 20 done) · Ctrl+T shows all", or "shows more" when the
      rows unfolded cannot hold it all; the person's own key when their
      keybindings give the list another, and none when they take Ctrl+T
      away and bind nothing in its place.
    Weighed against: Ctrl+O, which he asked about (the transcript view is
    Claude Code's, and opens on the whole screen, not on the list); two
    states, eight rows and all (a list could then not be hidden without a
    key of its own); a command that writes the list into the scrollback,
    Claude Code's /todos of 1.0.94 (gnosh's /status writes it already); a
    list that scrolls (none has needed one). Tests: twenty steps unfolded,
    changed while unfolded, hidden and shown again; a list its rows hold
    whole, and a screen too short to show more; the turns of a loop
    unfolded; forty turns unfolded on 24 rows beside a queued prompt, after
    other done steps; an emptied list folded; the person's own key, and
    Ctrl+T taken away; and the real program in tmux through the three
    presses, on a plan of twenty todos the model makes through mem, eight
    of them closed. Tried by hand in tmux too, unfolded in a window of 24
    rows. An independent review found the row offering more than the key
    gave on a short screen, and "shows all" said where not all could be
    shown, an unfolded list that outlived its job, and the turns of a loop
    taking rows before other done steps: all mended.

521. **Up changes the prompt at work in place.** Jae, 30 December 2026:
    "when i type up to modify the last prompt being worked on, it doesn't
    edit the prompt in place, a new prompt gets queued. also shouldn't it
    like do some optimization where if it hadn't yet read my whole prompt,
    and i only edit the last bit of my prompt, it doesn't need to lose any
    time?" (and on 11 December: "WHen i type 'up' to edit my last message it
    doesn't edit in place."). Up in an empty box brought the prompt back from
    the history as a new draft, as Claude Code's does, and Enter queued it
    behind the turn that still worked on the old one. The rulings:
    - *Up in an empty box, with nothing of the person's waiting, takes back
      the prompt the turn works on,* the newest they typed that went out in
      it, to be changed in place. The turn goes on meanwhile, so a prompt
      left as it was, or a box emptied, loses nothing; a line under the box
      says what Enter does. Prompts that wait still come back first; with no
      turn at work on a prompt of theirs that has words, Up walks the
      history; and an entry of the history sent from the box is a prompt of
      its own, as before.
    - *Enter with it changed puts the change in its place:* the turn stops,
      the conversation goes back to before the prompt as the rewind takes
      it (the conversation only: the files stay as they are), and the change
      goes out, under a line that says so. A turn that ended meanwhile is
      taken back the same way, answer and all; once another turn has begun
      after it, the box's text is a new prompt, and a line says so.
    - *Until the change has gone out it is a turn.* What the person sends
      meanwhile is held by the interface and goes out after it (the session
      would else take it first, and the going back cut it); a command that
      waits for a turn waits for the change's; /clear, or another session
      behind the controls, puts the change back into the box with what was
      held. A turn that begins meanwhile is stopped, and a going back it
      held up is tried again. Whatever came into the conversation after the
      old prompt goes back with it, as Esc Esc takes it: gnosh's own news
      among it (a command in the background that ended, a message from
      another machine) is not told again. Sending such news again after the
      change was tried and taken out: among it are gnosh's nudges and the
      checks' objections about the prompt replaced, and the news of work
      the turn taken back began, which the conversation no longer shows.
    - *Nothing a model server on the person's machine had read is lost.*
      The request after a stopped one names the slot it was in (item 428),
      and a rewind in between now carries that, with no count of messages
      to match, since the conversation taken back holds fewer. The server
      goes on from what it had read, and reads anew only from where the
      change begins: on a model whose layers look back over a window, from
      the save point at the prompt's start, which llama.cpp makes as it
      reads past the last message of the person's.
    - *A rewind takes back the asks gnosh filed for the prompts it cuts*
      (item 435). Their record was written as each message went out, before
      the message, so a rewind kept it, and the model went on being told
      that the taken-back message was open (Esc Esc did so too). An ask now
      keeps the id of its message. A session opened again lets go of those
      whose message a rewind cut, and of those it typed itself mem gives up
      the todos as the next prompt goes out, before anything of mem goes
      with it. They are read from every record of the session's since the
      reply before the first of those (a message's record is written as it
      goes out, before it and the prompts that go out with it), since a
      second rewind may go back past the record the first one left. The todo
      of a message a branch took over from its source is the source's, and a
      todo an open ask has come to hold is that ask's. mem gives them up by
      the session's own input, which may give up a todo the turn taken back
      had entered (the frame line of item 474 tells the model to enter it
      first), and only where it holds them open still. That is the
      session's own change of mem, told as no news unless mem had news
      before it; in plan mode or under the hold it waits, as other changes
      of mem do. Nor does the look of item 472 take such a message for one
      an older gnosh closed.
    - *When the conversation cannot be taken back* (a command runs in the
      background, which opening the session again would stop), the change
      still goes out, after the old prompt, and a line says why the old one
      stays.
    Weighed against: stopping the turn at Up, as Claude Code restores a
    prompt that has no answer yet (the server would sit idle while he edits,
    the very loss he asked about); sending the change at once beside the old
    prompt, as Ctrl+Enter does (the model would read both, and the old one's
    ask would stay open); a take-back that does not open the session again
    (each feature that works things out from the conversation would need an
    undo of its own, which the rewind's reopening spares). Tests: the
    interface's Up, Enter, an unchanged prompt, an emptied box, a queue, a
    scheduled task's turn, a prompt of an attachment alone, a turn that
    ended meanwhile, Esc meanwhile, a turn begun or on its way meanwhile
    before and while the conversation goes back, what is sent while the
    change waits, Alt+Up and Ctrl+Enter then, /clear and a waiting command
    then, a change that cannot be sent, an entry of the history, another
    turn begun after the prompt's, and a conversation that cannot be taken
    back; the request after a stopped turn and a rewind names the stopped
    slot, though it holds fewer messages; which asks a rewind takes back
    (from every record since, the source's left alone in a branch, a todo
    an open ask holds again left alone); an ask taken back leaves the
    record and mem, also after two rewinds with no message between, one
    the check had closed is let go with no word, one the turn had entered
    is given up all the same, the giving up brings no <mem> block and hides
    none that was news, and the look passes over it; and the real program
    in tmux, which found the ask still open. An independent review by
    another Claude, in six rounds, found a prompt typed while the change
    waited cut by the going back, a false warning for an ask the check had
    closed, an ask the turn had entered that mem would not give up, an ask
    two rewinds left open for good, /clear run under the change's turn, a
    <mem> block for the session's own change and one hidden that was news,
    Up and the history reaching past what was meant, asks taken back across
    a branch or from a todo an open ask held again, an ask missed whose only
    record stood before its message, the sending again of news (taken out,
    above), and smaller faults and stale docs; all are mended, each fault
    with its test.

522. **What a wait is about goes before the words that the session works
    on its own, in fewer words where the line is short.** Jae, 30 December
    2026, of a session that had waited four minutes under "waiting for
    deepseek-v4.1-flash-1214 to start its reply · 4m 01s · on its own, as
    you told it to": "what is this about?" The working line showed its
    parts in order and stopped at the first that did not fit: the words,
    the time, that the session works on its own (items 399 and 484), what
    the wait was about (the model server's word, or about how much there
    is to read), the key that stops it. On a terminal not wide enough for
    all of it the third took the room, and the one part that said what the
    server did (reading the conversation again, or writing a reply it had
    not sent: items 424 and 519) never showed. The rulings:
    - *What a wait is about comes next after the time,* before the words
      that the session works on its own: the model server's word while the
      reply is waited for, and the count down while a question waits for
      the person's answer. What a reply has written so far stays after
      them: a reply on its way shows itself.
    - *While the reply is waited for, the brief words make room for it:*
      "waiting for the model" (with its try, where there is one) stands in
      for "waiting for <model> to start its reply" where the full words
      would crowd it out. What the server does says more than the model's
      name.
    - *Where the server's word is still too long, it says less:* its last
      clauses go first (", beside 1 other request", ", about 3 min left"),
      down to the first, which is cut with "…" where it alone is too long,
      and left out where fewer than twelve cells would be left of it. A
      re-read of the conversation says "reading the conversation" on a line
      of 100 columns, its numbers wanting some 150; a reply written and not
      sent, "writing its reply: 1k tokens so far" after "waiting for the
      model", which says that none has come. gnosh's own words for a wait
      (a question's count down, the estimate of what there is to read) are
      short, and cut would lose their point: they stand whole or not at
      all, and the brief words make room for them only where they then
      fit.
    - *A part too long for the room left is left out, and the shorter ones
      after it still take theirs,* where the line stopped at it.
    Weighed against: keeping the order and cutting the label to "on its
    own" (a narrower line still loses the server's word); cutting the
    server's word at the room left (it read "about 3 min lef…"); shorter
    words for the server's longest sayings, a change of the words of items
    424 and 519 that wants a ruling of its own. Tests: the line of a turn of
    the session's own under a standing order at 140, 100 and 80 columns,
    which before showed the label and not the server's word at 100, and
    neither at 80; a reading with its time left and a re-read at 100
    columns; a second try; an estimate the brief words cannot make room
    for; a question's count down; a reply on its way; and a wait of ten
    minutes at 80 columns, whose line had kept the model's name and lost
    the estimate. An independent review by another Claude found a server's
    word too long for the line taking the label with it, the server's
    longer words still left out whole at about 100 columns after the first
    minute, the count of a reply on its way put before the label, the try
    lost with the brief words, and a claim that the status line always
    names the model; a second round, a question's count down cut before its
    time; a third, the model's name given up for an estimate that still did
    not fit. All are mended, each fault of the line with its test.
