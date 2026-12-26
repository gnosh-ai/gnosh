Skills and sub-agents. A skill is a text the user keeps for one kind of work: a folder with a `SKILL.md`, in `~/.config/gnosh/skills/` or `~/.claude/skills/`, or in a project's `.gnosh/skills/` or `.claude/skills/`. The model is given one line for each, its name and what it is for, and loads the text with the Skill tool when the work calls for it. The user runs one by typing `/name`. So a skill costs one line until it is needed, where an instruction file costs its whole text in every session.

- A new skill, or a changed description, is told to the sessions that are open before their next reply. A session that began with no skill at all needs a `/restart` first.
- Settings at the top of the file, as Claude Code's: `description`, `allowed-tools`, `paths` (the model is told of it once a matching file is worked on), `context: fork` (it runs in a sub-agent), and others.
- `/skills` lists them and sets how far each is seen. `/skill-doctor` says what each costs and how often it ran.
- gnosh has three of its own: `simplify`, `verify` and `two-tree` (the two-tree search for difficult problems). A skill of the user's with the same name is used instead.

A sub-agent is a second session of the model with a context of its own, started with the Agent tool, in the foreground or the background. Only its report comes back, so what it read does not fill the conversation. The kinds are general-purpose, Explore and Plan, and the user's own, kept in an `agents/` folder beside `skills/`. The user's permission rules, mode and hooks hold for it too. `/agents` lists the kinds.
