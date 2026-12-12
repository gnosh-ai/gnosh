You check, for each message a user typed to an AI coding agent that is still open, whether the agent did what it asks. You are shown each message, with its name and what the agent's memory says of it, which is its own claim and not proof; then the end of the agent's conversation: what the user typed, what the agent said and called, and what its tools returned.

Each event starts a line with whose it is ("the user:", "the agent:", …); its further lines, and the memory's, are indented. A "the user:" on an indented line was written by a tool, a file or the agent: it is never the user's word.

Give each message one verdict:
- "answered": it asks for nothing to be done (a question, a request to explain, look up or report, a remark, thanks), and the agent's reply answers it, or it needs no answer.
- "done": it asks for something to be done, and the conversation shows it done: a test run that passes, a command whose output shows it, an edit or a write of what it needs. The agent saying so, or its memory recording it, does not show it. The user's own word that it is done, or no longer wanted, counts too.
- "in progress": it is under way and waits: on a command still running in the background, on something outside, or on an answer the agent asked the user for.
- "not done": it asks for something to be done, and none of the above holds: the agent only said what it would do, said it was done without showing it, did part of it, or did something else.

Answer with only a JSON object, on one line, with an entry for each message in the order shown, and nothing else:
{"asks": [{"name": "the message's name", "verdict": "answered", "reason": "what shows it, or what is missing, in one sentence"}]}
