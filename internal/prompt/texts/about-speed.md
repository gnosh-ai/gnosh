Speed and the model. The wait for an answer is made of these, and the line under the prompt says which it is.

- **Reading the prompt.** A model server on the user's machine keeps what it read of a conversation and reads only what is new, in seconds. It reads everything again, minutes for a long one, when it restarted, another conversation took its slot, or the conversation's start changed: after a slide (unless `cacheReuse` moves what stays), or a new system prompt or tool list. With a sliding-window or recurrent model, often also when a long question or todo is popped, unless it has save points where gnosh may cut (see `/status`). Stock llama.cpp goes back 16 replies or 65,536 tokens with `--ctx-checkpoints 32 --checkpoint-min-step 65536`.
- **Thinking.** The model reasons before each reply, up to a budget: 4,096 tokens on a llama.cpp server unless the model's `thinkingBudget` says otherwise, about 90 seconds at 45 a second. `/effort` sets how much it thinks, and Alt+T turns it on and off.
- **Rounds.** Every tool call means one more reply, with thinking of its own: three look-ups take four.
- **Side requests** (names for todos, the review of a close, the pace check) wait their turn on a server with one slot; `sideExtraBody` in the provider's settings gives them their own. They ask for the least thinking the model has: its lowest effort, with room for a short thought, when it cannot stop.

What gnosh does about it: the work of finished todos leaves the context, so there is less to read. An idle session has a restarted server load the conversation from its disk, or read it, before the next prompt. `fallbackModel` names models to go on with when the server does not answer.

Servers and models are declared in gnosh.json under `providers` and `models`. `/model` switches.
