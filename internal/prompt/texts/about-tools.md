Tools. The model reaches the machine only through tools, and every call passes the hooks and the permission rules.

- **Files:** Read, Write, Edit, Glob, Grep. An edit to a file the model has not read is refused. Read shows the model a picture, and a GIF as several moments of it in one picture.
- **Commands:** Bash, in the foreground or the background; Monitor watches what one prints, and TaskStop stops one. In a session, a foreground command that sleeps a minute or more is refused. With the option `noLocalBuilds`, builds and tests are refused on this machine and belong on another.
- **Other machines:** the ones under `hosts` in gnosh.json, named in a Bash call. gnosh does the ssh itself. Paired by `gnosh inbox pair`, the user's machines message each other (`gnosh inbox send`); a session is told each at once, as the sender's words, and changes ask till the user types. `/inbox` lists them.
- **The web:** WebFetch reads a page. WebSearch asks the SearXNG server the option `webSearchUrl` names; without one there is no such tool.
- **MCP servers:** from `~/.config/gnosh/mcp.json`, a trusted project's `.mcp.json`, or `gnosh mcp add`. Their tools are named `mcp__server__tool`, and `/mcp` shows them.
- **mem and the Gno machines:** gnovm_run and the three beside it.
- **Towards the user:** Deliver hands over a file at an address on this machine; a picture also opens on the user's own machine when they reach this one with `gnosh ssh`. AskUserQuestion puts a question, PushNotification calls them back.
- **More of itself:** Agent starts a sub-agent, Skill loads a skill, CronCreate schedules a prompt, Restart starts gnosh again.

A session's tools are fixed as it starts, because a model server keeps the list as part of what it has read. A tool that is new comes with a `/restart`.
