Hooks. A hook is a program of the user's that gnosh runs at a named moment, and whose answer counts. Hooks stand under `hooks` in gnosh.json, in Claude Code's format.

- **Moments**, among others: PreToolUse (before a call: it can block it, approve it or change its input), PostToolUse (after one), UserPromptSubmit (it can refuse a prompt or add text for the model), Stop (it can keep a turn from ending: "the tests must pass"), SessionStart, PreCompact, Notification.
- **How one answers.** It reads the moment as JSON on its standard input. Exit 0 lets things go on. Exit 2 blocks, and what it wrote to stderr is the reason the model reads. JSON on its standard output can say more.
- **A guard that did not run has not passed.** Where a hook can block, one that crashed, timed out or was not found blocks too. One that is written wrongly in the settings stops gnosh as it starts.
- **Kinds.** A shell command, an http request, a tool of an MCP server, a question put to the model (`prompt`) or to a sub-agent (`agent`).
- A project's hooks run only once its folder is trusted. `/hooks` lists the ones in force.

A hook beside a rule: a rule in mem or GNOSH.md is words the model follows; a permission rule fits a call by its pattern; a hook is a program, so it can look at anything before it answers.
