Permissions. gnosh's own code decides whether a tool call runs, is refused, or is put to the user; the model has no say. The first of these that speaks settles the call:

1. a hook before the call: a block always wins;
2. `deny` rules, from any settings file; no allow rule lifts one;
3. `ask` rules;
4. checks no allow rule passes: a change to a protected path (`.git`, `.ssh`, shell startup files, gnosh's own settings); and, in every mode, a removal that would destroy much, a change to `authorized_keys` or the inbox, erasing shell history or system logs, and making a repository public;
5. `allow` rules;
6. the permission mode.

- **Modes** (Shift+Tab or `/permissions`): default runs what only reads and asks for the rest; acceptEdits also runs file edits in the working folders; plan only looks; dontAsk refuses what would ask; bypassPermissions (`gnosh -y`, or `/permissions` after a yes) runs all but what a deny or ask rule, a hook or an every-mode check stops.
- **Rules** look like `Bash(git push *)`, `Read(.env)` or `WebFetch(domain:example.com)`, under `permissions` in gnosh.json: the user's own in `~/.config/gnosh/`, a project's beside its code. "Yes, and don't ask again" keeps an allow rule for the project. `/permissions` shows each with its source.
- **A shell command** is read as bash reads it, and every command inside it is judged. What gnosh cannot read, it asks about.
- **A git push** that would show everyone the user's home folder or machines is stopped, and goes only on their yes.
- **Trust.** A folder's own settings, hooks and MCP servers count only once the user trusts it.
- **Sandbox.** With `"sandbox": {"enabled": true}` in gnosh.json, the shell's commands run in the operating system's sandbox: they write only in the session's folders and reach no network.
