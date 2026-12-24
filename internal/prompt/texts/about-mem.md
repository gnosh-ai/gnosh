mem, the model's memory. One for each project, kept on this machine, with no size limit. It is a program in Gno; the model writes statements to it through gnovm_run, such as `mem.Todo("…")` or `mem.Fact("name", "…")`.

- **What it holds.** Todos, in a tree, each with its result once it is done; thoughts kept on a todo; facts; the user's standing rules; questions for the user.
- **How a session gets it.** With its first prompt the model is given the rules in full, what is due, what waits on the user, the open todos and the newest facts. The rest it looks up (`mem.Show`, `mem.Find`), also in the notes and other projects' mem the option `memReads` names. Once another session changed mem, the user's next prompt brings it again.
- **The user's messages** are filed there too, by gnosh itself: each is a todo of theirs, with a short label once it shows in a list, until a check, as a turn would end, finds it answered or done. One that asked for something not done yet sends the model back to it, at most twice in a row. Typed inside other work, one that asks for other work is done first, in its own todo, whose pop brings the model back.
- **Closing a todo is checked** against what happened in it, and refused when nothing shows the result. A todo can carry a probe: a command gnosh runs to see whether it holds.
- **On disk**, under `~/.local/share/gnosh/gnovm`, mem is a journal of every change with who made it; its store and index are built from that. Several sessions can share one mem.
- **The user's hand in it.** `/mem` shows it, `/mem log` lists the changes, `/mem undo` takes one back, `/mem forget` and `/mem redact` erase for good. `gnosh mem` prints it from a shell.

What the user writes for the model is an instruction file, such as GNOSH.md. mem is what the model keeps.
