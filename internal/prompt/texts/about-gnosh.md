gnosh, the whole. gnosh is a harness: a program in the terminal that stands between the user, a language model and the machine. The model runs elsewhere, on a model server of the user's own or at a hosted service, and gnosh sends it requests.

- **A turn.** The user's prompt goes out with a few lines gnosh adds. The model replies with words or with tool calls; each call passes the hooks and the permission rules, runs, and its result goes back to the model, round after round, until a reply calls no tool. As the turn would end, gnosh checks the user's Stop hooks, the goal, and which of their messages are still to do.
- **What the model is sent.** A fixed system prompt, the same in every project; with a session's first prompt, the instruction files, where the session runs and what mem holds; then the conversation, without the work of finished todos.
- **The session's file** keeps everything and only grows. What the model is sent is a view worked out from it for each request.
- **mem** holds the model's plan, thoughts, facts and rules, written in Gno and kept on disk for each project. A todo is a frame: while it is open its work is in the model's context, and once it is finished only its result is.
- **What may run** is decided by gnosh's own code, not by the model: permission rules and modes, hooks, a sandbox.
- **The screen** is drawn in the terminal's own scrollback. In tmux a bar above it holds the deliverables, the time, the Hebrew date and the last login (`/panel`); a click opens a folded thought.

Settings are in `~/.config/gnosh/gnosh.json`, sessions and mem under `~/.local/share/gnosh`, a project's own part in its `.gnosh/` folder. The source is https://github.com/gnosh-ai/gnosh: ARCHITECTURE.md lists the packages, and `spec/` says what each part does and why.
