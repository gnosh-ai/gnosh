Speed and the model. The wait for an answer is made of these, and the line under the prompt says which one it is.

- **Reading the prompt.** A model server on the user's own machine keeps what it has read of a conversation and reads only what is new, which takes seconds. It reads everything again, minutes for a long one, when the server restarted, when another conversation took its slot, or when the start of the conversation changed: after a slide (unless `cacheReuse` moves what stays), or a new system prompt or tool list.
- **Thinking.** The model reasons before each reply, up to a budget: 4,096 tokens on a llama.cpp server unless the model's `thinkingBudget` says otherwise, which is about a minute and a half at 45 tokens a second. `/effort` sets how much it thinks, and Alt+T turns it on and off.
- **Rounds.** Every tool call means one more reply, with thinking of its own. A question that needs three look-ups takes four replies.
- **Side requests** (names for todos, the review of a close, the pace check) wait their turn on a server with one slot; `sideExtraBody` in the provider's settings gives them a slot of their own. They ask for the least thinking the model has: its lowest effort, with room for a short thought, when it cannot stop.

What gnosh does about it: the work of finished todos leaves the context, so there is less to read. A question about gnosh itself comes with a page of this guide, and its answer is thought about only briefly. A session that sits idle has a server that was started again load the conversation from its disk, or reads it to the server, before the next prompt. `fallbackModel` names models to go on with when the model's server does not answer.

Servers and models are declared in gnosh.json under `providers` and `models`. `/model` switches.
