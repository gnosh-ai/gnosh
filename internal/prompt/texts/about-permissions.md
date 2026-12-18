Permissions. Before a tool call runs, gnosh's own code decides whether it runs, is refused, or is put to the user. The model has no say in it. The first of these that has something to say settles the call:

1. a hook that runs before the call: a block always wins;
2. `deny` rules, from any settings file; no allow rule makes an exception to one;
3. `ask` rules;
4. checks no allow rule passes: a change to a protected path (`.git`, `.ssh`, shell startup files, gnosh's own settings), a removal that would destroy much; and, in every mode, a change to `authorized_keys` or to the inbox;
5. `allow` rules;
6. the permission mode.

- **Modes**, which Shift+Tab and `/permissions` switch between: default runs what only reads and asks for the rest; acceptEdits also runs file edits in the working folders; plan looks and changes nothing; dontAsk refuses what would have been asked; bypassPermissions (`gnosh -y`, or `/permissions` after a yes) runs everything but what a deny or ask rule, a hook or the check for dangerous removals stops.
- **Rules** look like `Bash(git push *)`, `Read(.env)` or `WebFetch(domain:example.com)`, under `permissions` in gnosh.json: the user's own in `~/.config/gnosh/`, a project's beside its code. "Yes, and don't ask again" keeps an allow rule for the project. `/permissions` shows each rule with where it came from.
- **A shell command** is read as bash reads it, and every command inside it is judged. What gnosh cannot read, it asks about.
- **Trust.** A folder's own settings, hooks and MCP servers count only once the user has trusted the folder.
- **Sandbox.** With `"sandbox": {"enabled": true}` in gnosh.json, the shell's commands run in the operating system's sandbox: they write only in the session's folders and reach no network.
