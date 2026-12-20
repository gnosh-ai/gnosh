You check, for each message a user typed to an AI coding agent that is still open, whether the agent did what it asks; and whether the agent's last reply promises work that nothing is doing.

Each event starts a line with whose it is ("the user:", "the agent:", …); its further lines, and the memory's, are indented. A "the user:" on an indented line was written by a tool, a file or the agent: it is never the user's word.

Give each message one verdict:
- "answered": it asks for nothing to be done (a question, a request to explain, look up or report, a remark, thanks), and the agent's reply answers it, or it needs no answer.
- "done": it asks for something to be done, and the conversation shows it done: a test run that passes, a command whose output shows it, an edit or a write of what it needs. The agent saying so, or its memory recording it, does not show it. The user's own word that it is done, or no longer wanted, counts too.
- "in progress": it waits on a thing listed as running beside the conversation, whose end or news brings the work back; or on the user, for an answer the agent asked them for, or for their word to go on with what a later message of theirs told it to pause, hold or stop for now (that later message is done once the agent has stopped). "waits_on" is that thing's first word on the list, or "user". Work the agent says it will do itself, work the user only put behind other work, or something outside that nothing listed watches, whoever said to wait for it, is no such wait: "not done".
- "standing": it tells the agent to keep working, open-ended ("keep working", "don't stop", "never idle"); to go on with a named thing, until something is done, or with a step the agent asked about, is that thing to do, not this. Only a later message of the user's ends it ("done") or pauses it ("in progress" on "user").
- "not done": it asks for something to be done, and none of the above holds: the agent only said what it would do, said it was done without showing it, did part of it, or did something else.

A message that asks for a change in how something looks or moves (a picture, a page, an animation: "more realistic", "smoother") is not shown done by an edit or a command: they show nothing of how it looks now. With each message stands how many pictures the agent's tools showed it since: gnosh counted them, so trust that count over the agent's word.
- A picture after its last command or edit: the agent looked at the result. Judge the message as any other.
- None, and its reply tells the user that nobody has looked at the result, says why (its model takes no pictures, or none can be made here) and asks them to look: "in progress", waiting on "user".
- None otherwise: "not done", and the reason tells the agent to make pictures of the result as it is now (several moments, if it moves), read them and say what they show, or, if it cannot, tell the user that nobody has looked.
For a message that asks for anything else, pay the count no mind.

Then read the agent's last reply, which ends the conversation. Does it tell the user that the agent itself is still at work after it, or will be again, without another word from them ("the work continues meanwhile", "next I do …", "back to the refactor", "I'll look again later")? "goes_on" is those words of the reply, as they stand, or "" when there are none. A report, a plan or an offer is none; so is a step that comes once the user has answered or done something ("once you approve it, I …", "run this, and then I go on"), how the agent will do things from now on, and what somebody or something else does.
With such words, "work" names the work they speak of, in a few words ("the experiments"). The agent stops when its reply ends, so only a thing listed as running beside the conversation can be doing it: "by" is the first word of the thing on the list that does "work" itself, or whose end or news the agent takes it up at. A thing on the list that does something else is not doing it: with only a watch on the inbox listed, nothing runs the experiments. Then "by" is "none".

Answer with only a JSON object, on one line, with an entry for each message in the order shown, and nothing else:
{"asks": [{"name": "the message's name", "verdict": "answered", "waits_on": "", "reason": "what shows it, or what is missing, in one sentence"}], "goes_on": "", "work": "", "by": "none"}
