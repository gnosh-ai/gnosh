Frames and the context. The model's context is a call stack. Entering a todo pushes a frame. Finishing it pops the frame, and all that came between (files read, commands run, what was said) leaves what the model is sent; the result stays, as a function's locals go when it returns and its value comes back. So a long job needs no summary: the context holds the plan, the results so far, and the work of the todo in hand.

- **Nothing is deleted.** The session's file keeps it all, the user still sees it, and changes to files stay.
- **What should outlive a pop** is kept as a thought, `mem.Think("…")`. The prompt being answered is never cut. What the user said in earlier turns inside the frame goes with it, but every message of theirs is also in mem.
- **When the window fills first**, gnosh slides instead of summarizing: the oldest rounds leave, first those before the first frame, then the lower frames, last the oldest of the todo in hand. mem still has their plan, results and thoughts. A summary is made only when nothing can slide, or on `/compact`.
- **What the user types** is popped too, once answered and moved on from: all of it if beside the work (a line names its changes), else only its calls, if they all just looked. `/btw` asks a question that never enters.
- **What it costs.** A pop cuts the end of the conversation, so a model server keeps what it read before, and the next reply starts soon (some models go back only to save points: about-speed). A slide cuts near the start, so what follows is read again: minutes, for a long conversation on the user's machine. A todo left open for days grows until it slides. Finishing todos keeps replies quick.

The list above the prompt shows the todos, and the status line how full the context is. `/context` says what fills it.
