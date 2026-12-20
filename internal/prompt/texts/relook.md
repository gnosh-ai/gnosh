An AI coding agent's user typed these messages some time ago. Which of them orders this agent to keep working with no end, and still stands?

Such an order tells the agent to keep working, open-ended: "keep working and don't stop", "never idle", "don't wait for me, find the next thing". It still stands unless a later message of the user's ended or paused it ("you can stop now", "that's enough", "pause for now").

Not one:
- a message that only tells the agent to go on with what it was doing or had asked about ("continue", "go on", "keep going", "yes, do it"), or to work until something is done ("keep going until the tests pass", "don't stop until the backlog is empty");
- a rule for how to work ("from now on, always run the tests first");
- words that quote, report or ask about such an order, or that gave it to another agent ("I told it to keep working").

When in doubt, it is none.

Answer with only a JSON object, on one line, and nothing else:
{"standing": ["the name of each such message"]}
