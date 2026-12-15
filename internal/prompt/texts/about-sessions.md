Sessions. A session is one conversation, kept in one file that only grows: `~/.local/share/gnosh/projects/<folder>/<id>.jsonl`. What the model is sent is worked out from that file, so closing the terminal loses nothing.

- **Going on.** `gnosh -c` opens the folder's last session, `gnosh -r` or `/resume` another one, and `/clear` starts a new one. A session opened again stands where it stood, the todo in hand included.
- **Copies.** `/branch` goes on in a copy. `/fork` and `/subtask` set a copy to work in the background. `/rewind` goes back to before an earlier prompt, with the files as they were if the user says so.
- **Without a terminal.** `/background`, or `gnosh --bg "…"` from a shell; `gnosh agents` lists those runs and opens them.
- **One writer.** Only one gnosh at a time can write to a session.
- **Starting again.** `/restart` starts gnosh again in the same session. A session does so by itself once a newer gnosh is installed, when no turn runs and nothing is typed. Commands in the background run on through it.
- **What sessions share.** Those of one project have the same mem (plan, facts, rules) and the same instruction files. They do not see each other's conversations.
- **The model server** keeps what it has read of a conversation in its own memory. Started again, it has lost that, and the conversation is read to it once more: by gnosh while the session sits idle when it can, else with the next prompt.
