# frames.md — the context as a call stack: exactly what the model is sent

What this file is: the precise rule for what goes into each request once the
model works in frames. Where a frame begins and ends, what a pop removes and
what replaces it, nested frames, the slide when one frame outgrows the
window, the exchanges the harness pops by itself (asides and answered
exchanges), the token accounting, summaries, sub-agents, resumed sessions,
peers, the provider's prompt cache, and every edge case the design reviews
and QA runs settled. With worked examples and the measured numbers.

**All of this was built on the harness side and must be rebuilt from these
words.** mem (carried over) only reports that a push or a pop happened; the
harness does the rest. Sources: FRAMES.md draft 15 with its dated change
notes (the design, after six review rounds and Jae's rulings), HOLD.md and
HOLD-reviews.md (the mechanics that carried over and every ruling), the
memory notes on the frames implementation and its slide, QA-FRAMES.md and
IMPROVEMENTS.md (the QA runs of 2026-11-04/05), BENCH.md, and, for behaviour
documented nowhere else, a reading of the fork's own harness-side frames
code (its wording is quoted as [F]; its structure is not described).

---

## 1. The model in one paragraph

"A Frame is a piece of work in mem, a todo (what mem used to call a goal or
a step), seen through a stack. Entering one marks where the context will be
cut; leaving it with a result cuts everything since. A thought is a labelled
line logged where the model stands: it costs nothing, cuts nothing, and is
how anything worth keeping survives a pop." [D]

"At any moment the conversation the model is sent is the prompt, the pushes
of the frames it is inside, the pushes and pops of the steps already
finished (each a push line and a pop line with its result), and the work of
the present frame […]. It is a program's stack: locals die on return, and only
the return value comes back; what a frame should remember it writes down as
thoughts, which live in mem under the frame, popped or not." [D]

Jae's rulings that fix the shape (2026-10-30/31, HOLD-reviews.md):

- The original ask: "mem.PushFrame(*Frame), mem.NewFrame(name, purpose?),
  mem.PopFrame(result), mem.Frame(); … the trampoline is
  mem.PushFrame(mem.Frame().NextTodo())". (The spellings changed; the shape
  stood.)
- **A pop removes everything**, the user's words and the model's replies
  included; "what matters is kept as a thought".
- **"Nobody can trim for you … my thoughts are my own"**: only a session's
  own pops change its stack.
- **No folding or dimming of popped rows** in the chat in v1.
- "that way compaction is no longer necessary": only a person asks for one
  (§8.1).
- The slide: "what if instead of compaction we do the context sliding thing
  instead and 'pop' the first frame so to speak?"

---

## 2. Words used in this file

The rule is stated over the session's stored conversation, as a list of
**rows** in order. However the new harness stores messages, these four
kinds must be told apart:

| Row | What it is |
|---|---|
| **prompt row** | user-side text: a prompt the user typed; a prompt folded into a running turn; a *hidden* prompt the harness wrote (a goal continuation, a stop-hook verdict, a send-back); a hidden reminder or notice the harness inserted |
| **assistant row** | one model reply: its text, reasoning, and zero or more tool calls |
| **result row** | the results that answer an assistant row's tool calls |
| **summary row** | a compaction summary |

If the new store carries tool results and prompt text in one user-role
message, treat the results and the text as separate rows for this rule.

- A **round** is an assistant row that has at least one tool call, together
  with the result rows that answer its calls. "A cut between rounds never
  splits a call from its result."
- A **turn** begins at a prompt the user typed and runs until the session
  goes idle, hidden continuations included (§4.3 gives the exact start).
- A session's **stack** is the list of frames it has entered and not left,
  bottom to top.
- The **push round** of a frame is the round holding the `gnovm_run` call
  that entered it. The **pop round** is the round holding the call that left
  it.
- **Model-facing list**: what is sent to the model. **Human-facing list**:
  what the chat, export and transcript show.

---

## 3. Where the stack lives: it is derived

**The harness keeps no stack store.** [D] A session's stack is derived from
its own rows.

1. **Events.** Every kept `gnovm_run` call on mem returns the pushes and
   pops it made, in order (`RunResult.Frames`):

   ```go
   type MemFrame struct {
       Kind     string // "push" or "pop"
       Id       string // the frame: `fix-flaky`, `fix-flaky/find-cause`
       Purpose  string // its title, for the frame line and the task list
       Result   string // a pop's result
       Thoughts int    // how many thoughts the frame holds when popped
       Session  string // the session that made it
   }
   ```

   A pop event is made by `mem.Pop`, by `mem.Done` or `mem.Drop` of the
   present frame (a drop's result reads "dropped: why"), by `mem.Leave`
   ("left open: why"), and when a frame mem already holds closed is taken
   off the stack (§12.6). `mem.Drop` of the todo taken up last inside
   another, and `mem.Frame(name).Leave` of it, make one pop for each frame
   they take off, the topmost first (§4.6). `mem.Start` is **not** a push.

2. **Kept with the result.** The tool stores those events as metadata of the
   call's result row (key `frames`). The metadata must be **persisted with
   the row and copied with it**. A refused input records no event; a
   cancelled call never ran.

3. **Derivation.** Walk the session's result rows in order. For each
   non-error `gnovm_run` result with frame events, take the events **whose
   `Session` is this session's id** and apply them: a push appends a frame
   (with the id of the call that pushed it); a pop removes the topmost frame
   with that id and records a **range** (frame id, push call id, pop call
   id). The stack is "the pushes without a matching pop, in order".

   - A pop naming a frame that is not on the stack records nothing. (It
     cannot arise while rule 6 holds: mem pops only what the harness told it
     is on the stack.)
   - A **move** is the third event (2026-12-07; mem.md §5.1 `f.Top()`, §8.8):
     a todo was moved, with the todos under it, so their ids changed. It
     gives the frames of the stack that are that todo, or under it, their new
     ids, and cuts nothing: the pops that follow name them by the new ids,
     and each cuts from where its frame was entered under the id it had. It
     is recorded as a frame entry of its own (`op: "move"`, `frame` the id
     it had, `to` the one it has): by the call that moved the todo, or, when
     somebody else moved it, by the session's next call, whose result begins
     with it.
   - Each distinct slide mark found on a row (§8.6) puts that slide's range
     and its frame back, so "a record derived again from the rows cuts the
     same".
   - When the walk is done, each pop's range gets its count of spared
     prompts (§4.2) and its note (§4.4), both worked out from the rows.

4. **Why the session stamp.** A branched or rewound copy carries the rows,
   but their events are stamped with the old session. So "a /branch and the
   rewind copy start at the root: only pushes made under their own session
   id count".

5. **Caching.** Derive once per session, keep it in memory, update it as
   calls happen. Drop the cached record whenever rows are removed from under
   it (a rewind), so it is derived again from what remains. Before deriving,
   make sure pending row writes are flushed.

6. **Told to mem on every call.** Before each mem call the harness passes
   the stack, bottom to top (`RunRequest.Frames`). mem checks every
   statement against it ("already on your stack", "you are still in `x`").

**The stack persists across turns and restarts.** "A question to the user,
Esc, a crash or a new day leave the model inside the frame it was in, and
the next prompt's mem block says so." A frame is never auto-popped at a
turn's end: "a frame spans turns by design".

**Only its own session pops it.** While a frame is on a session's stack,
nobody else closes, drops, forgets or takes it (the realm refuses, from the
hold). The soft-hold exception for a todo with todos under it is in
`close-check.md` §6 and `peers.md` §3.

---

## 4. The cut: what a pop removes

### 4.1 The rule

**A pop removes from the model-facing list every row after the frame's push
round and before the pop's round**, except the prompt rows of the turn the
pop is made in.

- The **push round stays whole**: its assistant row, every other call it
  made, and their results. The design's edge case 7 [D]: "Parallel sibling
  of the push: its result stays in the push's tool message."
- The **pop round stays whole**: the assistant row with the pop call, any
  text beside it, every other call that reply made (an edit sent in the
  same reply as the pop), and their results. "The pop call, with the result
  in its arguments, is the record."
- So a call and its result are never on opposite sides of a cut. Calls made
  in the same reply as the push, or as the pop, always stay; everything in
  replies strictly between goes.
- Between them go: the model's rounds, its replies and questions, reasoning,
  what the user said in **earlier** turns while the model stood in the
  frame, prompts the harness folded into those turns, notices and reminders.
- **Nothing is rewritten and nothing synthetic is inserted** in place of the
  removed stretch, with one exception: a short note appended to the push's
  answer (§4.4).

Precisely, given the push call id and the pop call id:

1. Find the assistant row holding the pop call. If it is not among the rows,
   nothing is removed.
2. Find the assistant row holding the push call. If it is the same row
   (pushed and popped in one input), nothing is removed.
3. The range starts **after the last result row that answers any call of the
   push's assistant row**, and ends **before the pop's assistant row**.
4. A summary row inside the range is never removed. After a summary row,
   the rows that continue the summary stay: removal resumes at the model's
   first own (assistant) row after it. So for a push older than the
   session's summary, what leaves the model's context is [D]: "A pop whose
   push is older than the session's summary (the context filled inside the
   frame) removes everything after the summary message; the summary and its
   continuation prompt stay." (The rows between that push and the summary
   are flagged with the rest. The model was not being sent them, so they
   free nothing and are not counted, §10.)
5. If the push call is not known, or its row is not among the rows, the
   range starts after the last summary row before the pop, or at the first
   row when there is none; either way removal begins at the first assistant
   row from there, as in step 4. Such a range carries no note (§4.4).
6. **An asked frame begins at the message that asked for it** (DECISIONS
   486). A todo gnosh filed for the person's message (an ask, §7), entered
   for a message that began a turn of its own, with nothing but looks
   between that message and the push, is pushed with the message named
   (its entry's `anchor`). Its range starts at the first assistant row
   after the message, not after the push round: what the model looked at
   for the message before entering the todo goes with the rest, the push
   round with it, and the range carries no note. Step 3 does not apply,
   nor step 2 when the pop's reply is the push's: a push and a pop made by
   two calls of one reply still take what lay between the message and that
   reply. A pop whose reply comes before the push's takes nothing (step
   2). A name that is not a prompt row the person typed, before the push's
   reply and not behind the summary, in a run of prompt rows that starts a
   turn (§4.3), is not followed, and the frame is cut by steps 1 to 5. (A
   message that began its turn was named a cut point as it was first sent,
   §12.11, so a server that keeps save points there can go back to it.) Why (Jae, 22 December 2026): "read, and then gnovm_run
   mem.Frame("asked-just-print-resolve").Push() println("in").... and then
   pop. doesn't that defeat the point of the frame if it reads before
   frame?" A model told to do the ask first (item 474) often looks first,
   so the frame held nothing and its pop took nothing out. Only looks: a
   change before the push, or a command that moved the shell, may be the
   work of the todo the session stood in, which must not leave with the
   ask; and so may what follows a message typed into a running turn, a
   line told once (a command's end, another session's message), a summary,
   another frame entered or left, or a prompt the person did not type.
   The pop's own words (§5) are not changed: they still say "since you
   entered", and its sentence on forgotten reads covers what was read
   before the push.

Where a pop would begin to cut is known from the push on: it is a cut point
(§12.11).

### 4.2 What stays of the user's words (changed 2026-11-04)

**A pop spares the prompt rows of the turn it is made in:** the prompt the
model is answering, prompts folded into that turn, and its hidden
continuations and reminders. What the user said in *earlier* turns while the
model stood in the frame is cut as §4.1 says; it "was to be kept as a
thought".

Why (QA finding A18, seen seven times, once with thinking on): a frame
entered in an earlier turn spans the current prompt whenever the user speaks
while the model stands in it. With the turn's own prompt cut, a model "left
with an earlier turn's 'do only (1) now' re-planned finished work", went
round a Drop/Reopen loop for 12 minutes, or never answered the question it
was asked. After the fix the same scenario "went clean in 4 minutes".

### 4.3 Where a turn starts

Needed for §4.2. Scan back from the pop's row for a **visible** (not hidden)
prompt row. Take the whole run of consecutive prompt rows that ends at it.
That run starts a turn if what precedes it is:

- nothing (the start of the conversation), or
- a summary row, or
- an assistant row with **no tool call** (the model's answer to the turn
  before), or
- anything else, when the **nearest assistant row before the run ended
  cancelled or failed** (result rows may lie between it and the run): "A
  cancelled turn ends where it stopped. The next prompt starts a new turn,
  so the cancelled turn's prompt is not spared." [D] Or when **a turn's end
  is recorded** between that row and the run (DECISIONS 497): one halted
  after the results of a round, by a hook or the limit on rounds, has no
  reply that says so.

Otherwise that prompt was folded into a running turn: keep scanning back. If
no such run is found, the turn starts at the first row.

The spared rows are every prompt row in the range at or after the turn's
start.

### 4.4 The note on the push's answer (2026-11-01; revised 2026-11-06)

Once a range is cut, the push's result in the model-facing list gets one
line appended to its text [D][F]:

```
[Then came the work in it, 7 tool calls (bash 3, edit 1, view 3), removed from your context when you popped it.]
```

- The count is the tool calls of the removed assistant rows; the tools are
  listed by name, sorted, each with its count. One call reads "1 tool call".
- Rows an inner pop or a slide had removed already are counted with the
  rest: the note tells of all the work between the two rounds. Only the
  spared prompt rows are left out of the count.
- With no tool call among the removed rows: `[Then came N messages of work
  in it, removed from your context when you popped it.]`
- When every row of the range was spared, the push is not among the rows,
  or the frame was asked (§4.1 step 6): no note.

Why: a pop cuts everything between the push's round and the pop's, so "a
long session's visible history is a row of mem.Next() answers each followed
at once by a mem.Pop, and the model copies the row". One single session
"popped" a todo right after entering it without doing it ten times in one
run; with the note and the fresh guard (§9) that stopped.

Rules for the note:

- It is **worked out once**, from the session's rows, when the pop is made
  (and again whenever the record is derived from rows), **never from the
  list a request happens to send**.
- It is **said in every request after the pop**: the pop's own turn, every
  later turn, and a summary's request alike. So what one request sent, the
  next sends again, and "the prefix a provider cached holds from one request
  to the next".
- It changes only the model-facing copy of the push's result; the stored row
  is not edited.
- One answer carries one note. When several ranges begin at the same push
  (a slide, then the pop), the pop's note wins over a slide's; between two
  of the same kind, the one whose range reaches furthest.

### 4.5 Nested frames

"Stacks nest. An inner pop removes its own range at once; an outer pop later
removes what is left between its push and its pop, the inner push and pop
rounds included, so a finished goal leaves its push and its pop." [D] The
model-facing list is cut by the **union** of all ranges.

### 4.6 Other spellings that pop

- `mem.Done(id, result)` on the present frame is a pop (a result is
  required).
- `mem.Drop(id, why)` on the present frame drops its open todos, pops with
  "dropped: why", and cuts, "since the work is given up".
- `mem.Leave(why)` leaves the todo open and cuts the same way.
- **The way back** (DECISIONS 525). The todo the session took up last
  inside another is the topmost frame that is not under the frame below
  it (other work the person asked for, §7: mem keeps that frame below as
  where the session goes on, `Resume`); every frame above it is under it.
  `mem.Drop` of that todo, or of a todo above it that is on no stack, from
  a frame under it, pops every frame of it the session stands in, the
  topmost first, each with "dropped: why", and drops it; `mem.Frame(name)
  .Leave(why)` of it leaves them all open. Either is one call, and the
  session lands where it took the work up, whose context is as it was
  before the work was entered: each pop cuts from its own push, and the
  outer cut holds the inner. (Jae, 1 January 2027, after telling his chat
  to "drop the new thing and work on the old thing again": "it seems to
  take forever thinking about how to get there". Until then mem refused a
  drop of the new work from inside it, and a push of the old.) It is not
  one call when another session holds a todo of the work: the Drop is
  refused, as any drop of a todo another session holds.
- Any other Done or Drop of a frame below the top, or of an ancestor of a
  frame on the stack, is refused by mem, naming the frame the session is
  in, and the way back when the work taken up last stands above the todo
  named. Done of the bound root is a plain call with no cut. A plain
  `mem.Done(name, …)` of a todo not on the stack cuts nothing.

### 4.7 Reopen and undo

"Reopen of a popped frame does not bring its rows back, and undo of the
entry that popped it leaves them removed." [D]

### 4.8 The cut is all-or-nothing with the call

"mem keeps an input's changes only if the whole input succeeds, and only
then is the context cut." A refused or failed input returns no events, so
nothing is cut.

---

## 5. What the pop tells the model

The pop's tool result is built in this order (`machines.md` §9.5):

1. **mem's own lines** [K]: `done `id``, whose result is in the pop itself,
   which stays, and follows as ` → <result>` only when the pop's code computed
   it (`spec/DECISIONS.md` item 493); `its thoughts,
   kept: `name`: text; …` (word for word, five at most); then either the
   push receipt of the next frame (when a Next follows in the same input),
   or the `next: …` hint; and, when the pop closes a top-level todo, the
   "That closes …, the whole plan" line.
2. **The harness's clauses**, returned by the frames callback [D][F]:

   ```
   Everything since you entered `fix-flaky/find-cause` was removed from your context: this result stays, and so do its 2 thoughts, listed above and kept in mem; the user still sees all of it. In it you edited internal/net/listen_test.go. In it you also changed mem: Fact `port`. Your reads inside it are forgotten: view a file before you edit it.
   ```

   - After "removed from your context", when prompt rows were spared: ", but
     for what the user said in this turn".
   - The thoughts clause: none for 0; "and so does its thought, listed above
     and kept in mem" for 1; "and so do its N thoughts, …" for more.
   - **Files edited**: the files the file-changing tools changed in the
     removed rows (successful calls only), each once, relative to the working
     directory where under it. Left out when none.
   - **Other changes to mem**: the mem calls in the removed rows that changed
     mem, by first word and name ("Fact `port`", "Done `x/y`"), not counting
     Think and the frame calls themselves, reads, or calls mem refused. Four
     at most, then "and N more". Left out when none. Precisely, in the code
     of each `gnovm_run` call on mem among the removed rows whose result is
     not an error and has no line starting `failed · `:
     - every line that starts with `mem.Word(` is listed as `Word`, followed
       by its first argument in backquotes when that is a string literal;
     - except the words Think, Thought, Push, Pop, Leave, Frame, Recall,
       Show, Find, Next, JSON, Check, String, Bind, Apply and Help, and a
       `mem.Fact("name")` given one name and nothing else (a read);
     - and every line that starts with `mem.Frame("x").Verb(`, for the verbs
       Done, Drop, Reopen, Note, Wait, Ask, Todo and Parallel, is listed as
       ``Verb `x` ``.
   - **The reads sentence**, when any read was forgotten (§6).
   - When nothing came between the push and the pop: `nothing came between,
     so nothing was removed from your context.`
   - After the last pop of the input, the plan of the todo the model is back
     in, under "your plan so far:", when a slide, a last resort or a summary
     took part of its work and what gave it back went with what this input
     popped, or nothing did (§8.11).
3. The status line, then notes.

One line per pop when an input pops more than once.

The vocabulary is fixed: **"removed from your context"**, never "left"
("nothing left your context" reads as "nothing is left in your context").
**No token number is given to the model.**

---

## 6. What survives, and what is forgotten

**What survives** "is everything the frame did to the world: files edited,
commands run, mem changed, background commands started, and in mem the
frame's result and thoughts." [D]

**What is forgotten**, "because the model no longer has what it vouches
for":

1. **Reads, by path.** The edit and write tools require a file to have been
   read, unchanged, before it is changed. The harness forgets the reads of
   every path the removed rows touched: the `file_path` arguments of the
   view, edit, multi-edit and write tools, and the file a shell command
   showed (so `cat foo.go` counts, using the same shell-command parser the
   harness uses to record reads). "An edit to such a file is refused until
   it is read again."
2. **Views.** If the view tool answers a repeat view of an unchanged range
   with "refer to your earlier result", it must forget the removed rows'
   views, so the next view returns the file.
3. **Subdirectory context files** given in the removed rows are forgotten
   too, so they are given again on the next touch.

Without (2) "the model would be told to read before editing and then told it
already had" (the first blocking finding of the first review).

`priorart.md` states the point of it: "when a todo's work leaves the context,
so do the files the agent read inside it: before it edits one again it must
read it again, so it never edits a file from a copy it can no longer see."

Cost seen (24K-window run): "edits were refused after a slide cut the file's
view, costing a re-view round each time"; that is why the slide's line says
the reads are forgotten too.

---

## 7. What the prompt tells the model: the frame line

While the stack is not empty, every **typed** prompt that carries the mem
line (`mem.md` §14.2) also carries, as a second system reminder after it
[D]:

```
You are in `fix-flaky/find-cause` "find why TestFlaky fails": pop it with its result when done; the pop removes everything since you entered it from your context, the user's words too, so keep what matters as a thought. Under it on your stack, from the bottom: `fix-flaky` "fix the flaky test". If the message above asks for work that is not this todo's, it is the todo `asked-rename-port-flag`: unless they said when, do it now, mem.Frame("asked-rename-port-flag").Push(), and tell them what came of it; its pop brings you back here. A question answered in words, a go-ahead or a pause is no such work.
```

- The todos under it appear only when the stack holds more than one frame.
- With a todo on the stack taken up inside another (§4.6, the way back), a
  sentence after them says how to go back there, should the person ask:
  "If the user asks to go back to `build-feature/write-code/parser`:
  mem.Drop("asked-fix-login-page", "why") if they give it up, else
  mem.Frame("asked-fix-login-page").Leave("why") to leave it open.", and
  a word to go back there joins what is no such work as the message's own
  todo would stand for: "A question answered in words, a go-ahead, a word
  to go back to `build-feature/write-code/parser` or a pause is no such
  work." (DECISIONS 525: told to go back, the model was told to push the
  message's todo over the work it should have left, whose pop "brings you
  back here", into that work; and a drop of that work from inside it, or a
  push of the old, was refused.) Every refusal and receipt of mem that
  leads back says it in the same words (mem.md §5.2). Without such a todo
  the line reads word for word as before.
- Its last sentences name the todo gnosh filed the typed message as (an
  ask, `asked-…`, item 435), to be entered at once when the message asks
  for other work (item 474; Jae, 20 December 2026: "it should do what i
  ask first, since i just asked it"). Until then the line said "Other work
  the user asks for meanwhile is a todo at the top, not under this one:
  mem.Later("rename the port flag").Push()", which made a second todo of a
  message gnosh had filed already, and a model that left out the Push filed
  it for later and went back to its work. With the message's todo on the
  stack already, or none filed, the line does not name it.
- After a slide that concerns a frame still on the stack, the slide's line
  (§8.6) is appended.
- It is computed **as the prompt goes out**, whether it starts a turn or is
  folded into one from the queue, "so a prompt queued behind a turn that
  pushed or popped tells of the stack as it then stands".
- It is stored with the prompt as a hidden part, like the mem line.
- Hidden prompts carry no frame line.
- The wording predates §4.2: it still says "what the user says included",
  though what the user says in the pop's own turn now stays. mem's push
  receipt says the same ("what you were told included"). Neither was
  reworded; erring on the side of "keep it as a thought" costs nothing.

Evidence that it is read (QA, words1): the user's detail for a later todo
arrived while the model stood in a frame, and "its first call of the turn
was mem.Think("readme-14", "user: README must say --shout was added in
version 1.4 …"), before any work".

The mem reminder (`mem.md` §14.3), when it falls due inside a frame, adds the
line's first sentence (through "…keep what matters as a thought.") and the
todos under it on the stack, not the way back, the slides or the message's
todo.

---

## 8. The slide: when the window fills anyway

### 8.1 What it is

Where another harness writes a summary, gnosh cuts. [D] The oldest part of
the conversation leaves the model's context, "since mem holds the plan, the
results and the thoughts", and the model is told so. **No summary is written
and no model call is made**, whatever the conversation is made of (DECISIONS
497): gnosh makes one only when the person asks (`/compact`, the rewind
menu).

**The root is a frame too** (DECISIONS 402). Jae, 2026-11-28, after the Mac
Studio's session had grown for hours outside any todo and was summarized:
"the whole thing about gnosh is no compaction. why is it compacting", and
"it should always operate in a frame." A session that stands in no frame,
having entered none or left the last, slides the oldest rounds of its
root (§8.3).

### 8.2 When it is tried

Before every request the session makes:

1. **Before a prompt goes out**, with what goes out with it counted.
2. **Before each request of a turn.**

With

- `T` = the session's running token total (prompt + completion tokens of the
  last usage report),
- `E` = the pending estimate of what pops and slides removed since then
  (§10),
- `P` = the point where room is made **as asked** (with any user overrides
  for an earlier one),
- `W` = the model's context window (the harness's fallback window when the
  model's is not known),
- `H` = the most a request may be: `W` less a little for the reply
  (LOOP-50),

if `T − E > P`, room is made for `need = (T − E) − P + W/10`: the model's own
thinking leaves the request, and where that is not enough (LOOP-50) the rest
slides, in the frames the session stands in or, standing in none, in the root.
"The slide frees what is over the point as asked and a tenth of the window
besides, so the rounds that follow have room." (An eighth of `P` where that is
less, as with an earlier point of the person's.) It is tried again until the
request is under `P` or nothing more goes.

A request still over `P` then is sent while it is under `H`. Over `H`, in the
middle of a turn, comes the last resort (§8.10); before a prompt goes out it
is no error yet, since the prompt that follows lets everything before it go.

With making room by itself turned off (`autoCompactEnabled`), nothing
slides: a request over `H` ends its turn, saying so.

A point the person set is given up for the session, with a notice, when what
every request begins with (the instructions and the tools) comes to more than
seven eighths of it: every request would be over it, and would slide what the
model has only just read.

### 8.3 What goes, in order

Only rows **the model still has** are counted or cut: rows not already
removed by a pop or slide, and not at or before the last summary row. They
are in **stretches**, parted by what stays whatever goes: the round that
entered each frame on the stack, and the prompt being answered.

**(a) First: the rounds before the first frame.** A model that "explores
first and pushes later had its big rounds outside any frame, with nothing to
slide inside". So the stretch from the last summary (or the session's start)
up to the bottom frame's push goes first.

- The stretch's **first round stays**: it "anchors the cut as a push's round
  does".
- The cut runs from after that anchor round to just before a later assistant
  row that has a tool call, **the bottom frame's push row at the latest**.

**(b) Then each frame from the bottom of the stack.** A frame with a frame
above it: its **whole body** goes, "from its push's round to the next frame's
push". A body with nothing left to cut is passed over.

**(c) Last: the oldest rounds of the top frame**, from after its push round
to just before a later assistant row that has a tool call. Its newest round
stays.

**The prompt.** The prompt the turn is answering stays. The prompt parts the
stretch it lies in in two, tried in order: what came before it, cut as (a)
cuts its stretch or, in a frame, from the push's round on, up to a round
before the prompt; then the turn's own rounds after it, anchored by the first
of them. (Changed 2026-11-06 for (a): before, a mid-turn slide started at the
turn's prompt, so the turns before it were never cut and a lower frame's body
went first. DECISIONS 497 has it in every frame: the rounds of a prompt typed
while a todo stood open never went, and the session was summarized.)

**A push the model no longer has** (it is behind a summary, another cut took
it, or its call is not known). A frame whose push row is not among the rows
bounds nothing: its rows are of the stretch they lie in. With no push before
them, that stretch is the body of the topmost such frame. (Until DECISIONS
497 the walk stopped at such a frame, and with nothing to slide the session
was summarized.)

**Exchanges.** In a talk there are no rounds, or few. Where the rounds that
can go do not free the need, whole exchanges go too, in the same stretches
and the same order: from after the stretch's first reply that is words to just
before something that was said to the model later (a prompt, typed or gnosh's
own, with those that went out with it), the prompt being answered at the
latest, and never between the answers to one reply's calls. Whichever of the
two frees more goes first.

**(r) At the root, with no frame on the stack**, the whole conversation from
the last summary (or the session's start) is the root's, and it is cut as (a)
cuts what comes before a first frame: its first round stays as the anchor.
Where the stretch runs to the end, its newest round stays as the top frame's
does in (c). The slide entry names no frame (§8.6), and a recorded one stays
the root's when a frame is entered later. No frame line names the root, so
the model is told of its slide by a note of its own at every moment, before a
typed prompt too: "An earlier part of this conversation left your context to
make room; what you kept in mem is still there (mem.Show()). Your reads there
are forgotten: read a file again before you edit it." The person reads "slid
the oldest part of the conversation: about N tokens out of the model's
context, instead of compacting".

### 8.4 How much a partial cut takes

For a cut "to a row of the agent's choosing" ((a), (c) and exchanges): let
`body` be the tokens of the still-present rows from after the anchor to the
end of the stretch. Walk the candidate end rows oldest first. Take **the
shortest cut that frees at least `max(need, body / 2)`**; if none does, the
longest. A cut that frees nothing is no cut.

So: "the shortest cut that frees what is over the point plus a tenth of the
window, at least half of the body, ending at an assistant row with a tool
call so the rest stays whole."

### 8.5 What is never cut

- **The prompt the model is answering**: the row of the newest prompt of the
  turn, typed, folded in or hidden, held **by id**. Before a new prompt goes
  out nothing is protected (the new prompt is not among the rows yet).
- Summary rows and the rows behind them (they are not in the context).
- The anchor of each cut, with the round it begins.
- The newest round of the stretch that runs to the end. Unless the talk went
  on after it: then it is the newest exchange that stays.
- What the view opens with: the lines the harness wrote ahead of the first
  prompt, or ahead of the first after a summary (the instruction files, the
  kinds of sub-agent, the skills, the date and the folder). The person's
  rules are in every request. What a `!` command printed before them is none
  of these lines: it stands by itself, and goes as a prompt does.

A last resort (§8.10) takes anchors too, and all the rounds but the newest
reply's.

A slide does **not** spare other prompt rows inside its range; that is the
pop's rule only.

### 8.6 What a slide does to the rows, and what the model is told

A slide's cut is recorded and applied exactly as a pop's range (§11): the
rows are flagged, the reads and views in them forgotten (§6), their tokens
added to the estimate (§10), and the range joins the session's ranges so
every later request leaves them out. Its note on the anchor's answer says
`…, removed from your context to make room.]` (with no calls: `[Then came N
messages, removed from your context to make room.]`). A plain slide puts
no note (§8.9).

The flag on a slid row is `slide:<frame>:<push call id>:<pop call id>`,
where `<frame>` is the frame whose body was cut (empty for the rounds before
the first frame, and for the root's own, §8.3 (r)), `<push call id>` is the first call of the anchor round's
assistant row (the frame's push call for a frame), and `<pop call id>` is
the first call of the row the cut ends before (the next frame's push call
for a whole body). So "a record
derived again from the rows cuts the same".

The session's file records it as an entry that names the frame, the row the
cut begins after (its anchor: a reply, whose round then stays, or, in a last
resort, a line of words, right after which it begins) and the row it ends
before. One without an anchor begins where the view does. One whose bounds
are not in the conversation takes nothing.

The model is told [D]:

```
The start of `x` left your context to make room; mem.Show("x") has the plan, the results so far and the thoughts. Your reads there are forgotten: view a file before you edit it.
```

For the rounds before the first frame: "Your rounds before `x` left your
context to make room; …" (`x` the bottom frame). Several are joined with
"and". Where it is said:

- A slide **before a typed prompt**: as a hidden system-reminder row before
  it, for the prompt's frame line was made before the slide (the loop
  prepares a prompt before it makes room for it; until DECISIONS 526 that
  slide was told nowhere in its turn).
- A slide **before a hidden prompt** (which carries no frame line), or
  **after a step in the middle of a turn**: as a hidden system-reminder row
  before the model's next reply.
- After the line, once the loop has let go of its log, the plan of the todo
  in hand where the slide took the model's hold of it (§8.11), as a note of
  its own that tells of the slide as the line does. The line then points at
  no mem.Show: in a trial a model read the pointer as what to do next, with
  the plan before it.
- A slide after a turn's last step: by the next prompt's frame line.

The line is repeated in frame lines only while the frame it names is still
on the stack. A pop takes its frame out of the slid list ("pushed again
under the same id, it is a new frame, with nothing cut from it"); a pop that
empties the stack clears the list.

The user is told too: "slid `x`: about N tokens of its start out of the
model's context, instead of compacting" [F].

### 8.7 The "this step is large" line

Well before the point where room is made, once per frame: when the
session's total has grown by more than **half that point** since the frame
was pushed, the model gets one hidden system reminder before its next reply
[D][F]:

```
this step is large: pop it with what you have, or split it into sub-steps (you are in `x`, and about 12K tokens came in since you entered it).
```

The total it reads is measured as the request goes out (§10's `T − E`),
so a pop or a slide made since the last request counts. (Read from the
last request's count, a pop in the round between left the todo it
returned to looking as if it had just taken in all the pop removed: told
then that it was large, its one telling, a todo on a Mac Studio grew large
on its own work days later with no word, and slid. DECISIONS 393.)

Not given when making room by itself is turned off.

### 8.8 Measured (rename task, two sessions, Qwen3.8-27B, 2026-10-31)

| Window | Build | Result |
|---|---|---|
| 24,576 | first slide build | 15 slides, 2 pops, no summary; rename done (5/6 checks) but both turns hit the 40-minute cap. The fixed prefix (system prompt, tools, reminders) was about 15K of the 24K, so the session "slid almost every round, re-reading the kept half each time". |
| 24,576 | after review fixes | 0 slides, 3 summaries, ended over the window: the model read six files at the root before pushing anything, so there was nothing to slide in a frame (fixed by §8.3 (a) and §8.2's last rule). |
| 24,576 | landed | **6/6 checks in 19 min**, 1 slide (the rounds before the first frame, 692 tokens, told once), 4 pops, **0 summaries**; sessions ended at 18,319 and 18,788 of a 19,661 point. |
| 32,768 | landed | **6/6 in 27 min**, 1 slide (5K tokens of exploration), 6 pops, **0 summaries**; ended at 21,681 and 19,853 of a 26,214 point. |

"The model's exploration before it pushes is what slides, pops do the rest,
and compaction does not happen." "24K is a stress setting, not a real one:
for the intended regime run 32K or more."

Bench (2026-11-07, nine Go packages at a 32K window): Crush failed twice, 0/9
at the one-hour limit, with one summary that alone took 20 minutes; gnosh
with fix A passed 9/9 in 54:10 with **6 slides and no summary**. One run
each. "So the frames claim holds only past the window, and it is not yet
measured twice."

**An open defect**: in the same bench, stock gnosh "ran its prompt to 40.5K
at a 32K window, after four slides". Not diagnosed: "either the slide
threshold is tuned for big windows, or the window it discovered was not
32K". Jae: "make note to fix it later". See `open-questions.md` Q3.

### 8.9 A server that moves what a slide keeps (DECISIONS 481)

Jae, 20 December 2026: "it slid but then it takes minutes to continue.
shouldn't sliding be fast?", and "patch the server is the answer". A
llama.cpp server can move the part of its cache a slide keeps to where the
next request has it (n_cache_reuse) instead of reading it again. It can
when the request is the one before with one run of whole messages taken
out, and it is told to and in which slot. With the provider's
`cacheReuse` (a llama.cpp server that moves; off by default; the session's
own requests only, never a sub-agent's), slides are **plain**:

- **No note at the cut**, a recorded slide's included: new words before
  what is kept stop the move. The model is told at the end, by the slide
  line or the frame line (§8.6). A pop's note stays. Turned on, the notes
  of earlier slides leave the view: the conversation is read once more.
- **One cut per slide**: the first cut §8.3 would make, and no more. The
  request goes out after one slide while it is under the hard limit; the
  next request slides again while the conversation is over the point. A
  slide made before a prompt goes out is that prompt's request's.
- **The roles kept apart**: where the last row before the cut and the
  first after it would be of one role, which the view joins into one
  message, the cut starts a round later.
- **The request after a slide, and only it,** carries `"n_cache_reuse":
  64` and `"id_slot"` (DECISIONS 481, 523): the slot the session's own
  work gives way in (a request the person stopped a moment ago, or the
  session's reading of the conversation), whatever one look at the
  server's slots before the slide is recorded finds there, since the
  server may still be at work in it or too busy to answer, and holds the
  request until it is free; else the one slot at rest the look found
  holding about what the last request and its reply came to; either among
  the provider's own slots, when its `extraBody` names one. None, or two:
  neither field from the slide, and the request is read from the cut as
  before.
- **The date**: every request tells the chat template the day the session
  began (`chat_template_kwargs.current_date`), so that a template that
  writes the date at the top of the prompt does not change its start at
  the server's midnight.

The server keeps the n_swa tokens before where it resumes; a slide keeps
the newest rounds, so the kept tail is at least n_swa tokens in practice.
What a later pop then reads again is in §12.11. A stock llama.cpp that moves
what a model with recurrent layers has read can go on from a state that holds
what was cut: `cacheReuse` is not for one.

### 8.10 The last resort (DECISIONS 497)

A slide by these rules leaves the anchors, the prompt and the newest round,
and they can be too much by themselves: a large paste as the first message, a
round of large results behind a new one, a prompt that was itself too long
and failed. With nothing left to cut and the request still too big to send,
in the middle of a turn, the rules give way, in this order, until it fits:

1. what lies between the view's first message, which holds the task, and the
   message the prompt is in;
2. what lies between the prompt being answered and the newest reply;
3. what stands ahead of what the view opens with, and then the rest of the
   view's first message, but for a summary and those lines;
4. what stands in front of the prompt in its own message, such as a prompt
   whose turn failed.

What the view opens with (§8.5) stays. So what is left is that, the prompt and
all from the newest reply on, which must fit: the results of one reply's
calls are kept to what the window has room for beside them (LOOP-50). A
prompt typed into a running turn leaves that turn's newest round with it, which
the model has not read; one that lies between two answers to a reply leaves the
round whole. A cut ends before a whole round, as every slide does. It is
recorded as a slide of no frame, whose anchor is the line of words it begins
right after (§8.6).

It is only made for a request that is over `H` (§8.2), it frees only what
that is over by, and the model is told of it as of a slide of the root.

A prompt that does not fit with nothing before it ends its turn at once: "Put
the long part in a file and ask about that, or switch to a model with a
larger window (/model)." It is kept, and the prompt after it lets it go.

### 8.11 The plan given back (DECISIONS 526)

The model holds the plan of the todo it is in: from its top-level todo
down, each todo's title and thoughts, and at each level the todos closed,
with what came of them, or begun; those not begun are counted (`mem.md`
§6.2). A frame entered from the frame below has it by the stack's own
working: that push's answer and every pop's result since are in the
context. gnosh gives it, once, only where the model lacks it, and never in
every prompt:

- **A push** of a todo whose parent was not on the stack gives the todos
  above it (mem's answer, `mem.md` §6.2), as another session taking up a
  todo inside a tree needs; any push gives what was closed or begun under
  the todo before.
- **A frame of the active tree** (the frames from the way back, §4.6, or
  from the bottom, to the top, with the session's `/goal` under them while
  that tree is the goal's) **needs its level** once part of its work is out
  of the view: a slide took rows of its body (the `/goal`'s: a slide of the
  root or of the rounds before the first frame), or a last resort or a
  summary took its push round (the `/goal`'s: any summary). **It has it**
  while the row that last gave it is in the view and stands after the
  newest row that cut took. A frame that needs its level and lacks it gets
  it at the moment at hand:
  - after a slide's line, as a note that tells of the slide as the line
    does, once the loop has let go of its log (a read of mem may wait,
    which making room may not);
  - after the pop receipt of a call that lands it there, when the pop took
    what gave it back (a note in the popped frame's body) or nothing did;
  - after a summary's digest, in the rows that continue the summary.
- One run of levels is given at a time, from the lowest frame owed to the
  highest, under "your plan so far:"; from the top of its tree when the
  lowest is the active tree's bottom frame and its push round went, which
  alone gave the todos above it that are on no stack.
- The row that gives it is marked beside it in the session's file
  (`mem.said` = `level:` and the frame's push entry, or `level:goal:` and
  the goal's name), so a session opened again reads the same; a row that a
  pop spares stays in the view, and gives nothing twice. Where the room cut
  a level down to its own line, the frame counts as given all the same:
  the cut line says where the rest is. A summary of part of the
  conversation stands where what it covers ends.
- The old tree is not the active one while other work runs on top of it: a
  slide of it then gives nothing, and its levels come when the way back
  lands there.
- A plain slide (§8.9) changes no row it keeps: the note is appended at the
  end, so the server's cache of the rest stands.

Not done: a partial summary (the rewind menu's) gives its levels at the
next cut, not at once; an unbound session's slid root rounds have no todo
in hand, and give nothing.

---

## 9. The fresh guard: a pop straight after the push

A frame is **fresh** when no work came between the round that entered it and
the round now trying to close it. mem refuses to pop a fresh frame [K]:

```
not popped: nothing came between your entering `x` "…" and this pop, so it is not done. Do it, or check that it is done, then pop it.
```

The harness computes it and passes it with the call (`RunRequest.Fresh`,
the top frame's id or ""). It is asked only when the session stands in a
frame and the call's code contains `Pop(` or `Done(`.

The top frame is fresh unless one of these holds:

1. It was entered by this same call (that case is the close check's
   "entered here", `close-check.md` §3.1); or its push call is not known;
   or its push row is not among the rows before this call's row. None of
   these is refused by this guard.
2. **Work came between** the push round and this call's round: in the rows
   §4.1 would take for a pop made by this call, the rows inner pops removed
   already included ("the rounds of the frame's own todos, popped already,
   count"). Work is:
   - a call to a tool other than mem **that did not fail**, a failed call
     being one whose result is an error (it "never ran, or did nothing: two
     failed renames let a todo be closed 'done'");
   - a call to mem that changed it and was not refused (its result is not
     an error and has no line starting `failed · `). The code counts as a
     change when it holds any of: `mem.Think(`, `mem.Note(`, `mem.Rule(`,
     `mem.Todo(`, `mem.Later(`, `mem.Wait(`, `mem.Ask(`, `mem.Done(`,
     `mem.Drop(`, `mem.Reopen(`, `mem.Forget(`, `mem.Redact(`,
     `mem.Start(`; a method call `.Todo(`, `.Wait(`, `.Ask(`, `.Parallel(`,
     `.Done(`, `.Drop(`, `.Reopen(`, `.Note(` or `.Think(`; or a
     `mem.Fact(` or `mem.Thought(` given anything but one name alone (one
     name alone reads it);
   - an answer the model gave the user (an assistant row with text and no
     tool call): "a todo asking for an explanation is done by giving it".
     **But not once a close of this frame has been refused** earlier in
     those rows: "an answer after that is the claim".
   - **Not work**: a prompt; a read of mem (Show, Find, Recall, a fact or
     thought read by name); stepping in or out by itself (a Push of a todo
     planned earlier, a Next, a Pop, a Leave); a pop or close that mem
     refused.
3. **Work came since the plan was made** (fix A, Jae 2026-11-11 "do it"):
   when the frame at the bottom of the stack is another frame, work between
   *its* push and now counts too. "Every model on the bench (Qwen, gpt-oss,
   GLM, Gemma) did a plan's work first and entered each todo only to close
   it, and was refused for nothing done in it."
4. (In mem) the todo has todos under it that are all closed, some done: "its
   work was done in them".

History of the definition (each step from a real false close):

- 2026-11-01: any row between counted. A model refused once ran `mem.Show()`
  and retried; the pop went through.
- 2026-11-04 (A20): only non-mem tool calls and mem changes count; a refused
  pop does not. "Counted over 40 runs, 17 of 90 accepted pops had no work in
  their todo with thinking off, and none of 9 with it on."
- 2026-11-05: a failed tool call is no work.
- 2026-11-11: work since the plan was made counts.

The guard is cheap and deterministic but not enough alone: "a view counts as
work", so a model "viewed README.md and popped 'README.md:3 now says Get'
with no edit". That is what the close check adds (`close-check.md`).

---

## 10. Token accounting

"The check and the room left for tool results read the session's prompt and
completion counts, which the server's usage sets each round. The Run keeps a
pop's estimate beside those counts, and the check and the room read the pair
until the next usage report." [D]

1. When rows are removed (pop or slide), estimate their tokens with the
   harness's usual estimator, counting only rows the model still had (not
   already removed by an inner pop, not behind the summary), and add it to
   the session's pending estimate `E`. The model's own thinking counts for
   nothing there where it is not sent back (DECISIONS 498).
2. Wherever the harness decides about compaction or about room (the two
   slide points, the large-step line, how much a big read may bring in), use
   `T − E`.
3. When a usage report arrives **for a request that was sent with the cut
   applied**, subtract from `E` the amount that was pending when that
   request was built ("that much of the estimate is spent; a pop made since
   stays held"). A report with no usage does not count.
4. The counts shown to the user (header, sidebar, status) change at the next
   usage report, "as after /rewind".

The user is told what a pop took out: "popped `fix-flaky/find-cause`: about
44K tokens out of the model's context" [D] (as a notice in the UI, on
stderr in a non-interactive run). Numbers read 850, 44K, 1.2M.

---

## 11. Persisting the cut

**The flag.** "The removal is a flag on the rows, so every list built for
the model skips them, now and later." Each stored row has a `popped` marker:
empty; or the id of the frame whose pop removed it; or a slide mark (§8.6).
It is set by explicit row ids, for every row inside the range and never the
summary row, and each change is published so an open chat can react. A copy
of a row (branch, rewind copy) carries its marker.

(The unlanded frames-on-chain branch of 2026-11-06 found that a row's marker
names only the *outermost* frame that removed it; code that needs each
frame's own rows derives them from the push and pop call ids.)

**Model-facing readers skip flagged rows:** the history of each later
request; the input of every later summary and the transcript file a summary
points the model to; the reminder counters; the context breakdown; a resumed
session.

**Human-facing readers keep them:** the chat, export, the rewind scan of
changed files, erasure scans. **The goal judge, though a model, reads the
full list**: "a frame popped inside a goal has its evidence there."

**Each request re-applies the ranges.** Within a turn the request list is
rebuilt for every step, so the cut is applied on every step: put back
anything earlier steps of the turn injected (folded prompts, reminders) at
its recorded position, then drop the messages inside every range (keeping
the spared prompt messages), then append the notes. The provider's cache
marks and any prefix handling run on the cut list.

**The list stays valid for every provider**: no tool call is split from its
result, and what follows the push's results is either the pop's assistant
message or, when prompts were spared (§4.2), those prompts and then the
pop's assistant message. In a store where results and prompts are both
user-side, a spared prompt then sits directly after the push's results: if
the provider needs strict alternation, send them as one user-side message,
results first. The note of §4.4 is appended to the text of the result that
answers the push call itself, not to a sibling call's result.

**A summary's request is cut the same way**, with the same notes, "so the
cached prefix still holds".

**Flush first.** `gnovm_run` runs alone and in order, so every row of the
removed rounds exists when the pop runs; flush pending row writes before
reading them.

**Applied even on Esc.** The frame events of a kept call are applied with a
context that cancellation does not reach: "Esc after a call kept its pop or
push must not lose them." The same for a call whose reply was lost to a
worker death and found kept (`machines.md` §9.5).

---

## 12. How it meets the rest of the harness

### 12.1 Summaries

- gnosh makes none by itself (§8.1). The person has one made with
  `/compact`, or of part of the conversation from the rewind menu.
- **The stack survives a summary.** Of a frame still open then: "the stack
  survives it […], and its next pop removes everything after the summary
  […]."
- Rows at and before the last summary are neither counted nor cut by a later
  pop or slide (they were not in the context).
- After a summary the session is given the mem digest again, and mem is told
  of the summary first so that recall may repeat what it gave before. The
  plan of the todo in hand follows the digest (§8.11).
- The view begins anew at the summary: the server goes on from the end of the
  system prompt and the tools (§12.11).
- One wording to settle: a summary tells the model where the "full
  transcript" is; after pops that file holds the model's list, not the full
  one.

### 12.2 The provider's prompt cache

"The model has no memory but the message list gnosh sends each round, and
the server's prompt cache keeps the computed state of every prefix. A pop
removes everything after one point and keeps the pop there, so the prefix is
intact through the push and the next request reads the pop and what
follows." [D]

- **A push costs nothing on the server.** "It is a marker gnosh keeps."
- **A pop keeps the prefix** through the push's call. The note is appended at
  the end of the push's answer, so "the cache loses only a few tokens".
- Measured (the earlier gnosh's README, llama.cpp log of a real run): "the
  request after a 3K-token pop re-read 2,572 tokens instead of the whole
  20K-token conversation, and the requests after it were back to a few
  hundred each".
- A model that looks back over all of its prompt re-reads nothing. One with a
  sliding window or recurrent layers goes back only to a **save point** its
  server kept (llama.cpp's context checkpoint), and reads on from there. A
  stock llama.cpp (b13494) makes one or two a reply, keeps 32 unless told
  otherwise, the oldest going first, and drops nearly all that are more than
  8,192 tokens back: a pop of more than that, or of more than 16 replies (some
  more when each reads little), can have the whole conversation read again. A
  server that is told where gnosh may cut keeps one at each place (§12.11).
- **A slide cuts early rounds**, so "everything after the cut is re-read".
  That is why it cuts enough (at least half the body) to be rare. On a
  server that moves what a slide keeps (`cacheReuse`, §8.9) the request
  after a slide reads about its own new round instead.
- On a provider with explicit cache breakpoints, a hit on the prefix through
  the push "needs a cache breakpoint set at or before it and still live".
  gnosh sets none there yet; a cut point (§12.11) says where. A
  prefix-cache test for each provider family is in the design's test list.
- A hidden prompt row inserted mid-turn (the mem reminder, the slide line,
  the large-step line) breaks the prefix cache on some chat templates
  (`mem.md` §14.3). Not fixed.

Contrast (HOLD.md): another agent's automatic clearing of old tool results
"from the middle of the conversation … invalidates the prompt cache from the
first cleared result on". A pop cuts at the end.

Why the cut matters on a home GPU (measured on the AI box, 2026-11-01): a
real summary there is a median 4,504 tokens (24 summaries; 39 to 13,786) and
takes about 5.6 minutes to write at 13.3 tokens/s. Reading new tokens runs
at 267–291 tokens/s under 10K of context and 53–70 above 120K. Of the
box's requests with over 50K of context, summary writes were 40% of the GPU
time; a frames counterfactual for the same requests came to about 2.3× less.
"The honest realistic figure for a home GPU is about 2× on sessions that
grow big."

### 12.3 Sub-agents

- A sub-agent is a session of its own with its own (empty) stack. The stock
  sub-agent has no `gnovm_run`, so no frames.
- A sub-agent given the tool pushes and pops in its own conversation; its
  mem requests are marked as a sub-agent's, and its Next never waits
  (`peers.md` §4).
- It gets no frame line, mem line, mem reminder or goal driver. (The slide
  and the large-step line follow the stack, so they would reach a sub-agent
  standing in a frame; unconfirmed whether that was meant.)
- For the close review, a sub-agent's report "counts as a tool's output".

### 12.4 Resumed sessions and restarts

The stack is derived again from the rows; the model stands where it stood;
the next typed prompt's frame line says so. Flagged rows stay out of the
model-facing list.

### 12.5 Branch and rewind

- **A branch, and a rewind copy, start at the root** (§3.4); they carry the
  flags.
- **Rewind** itself is unchanged: its points are the user's prompts; one
  inside a popped range is still a point; after a rewind the stack is
  derived again from what remains. It leaves mem alone, but for the todos
  gnosh filed for the prompts it took back (the user's asks): mem gives
  them up as the next prompt goes out (DECISIONS 521).

### 12.6 A frame mem already holds closed

After a rewind into a popped range, or an undo, the session can stand in a
frame mem holds closed. Then Pop, Done or Leave on it takes it off the stack
with no change in mem: "`x` was already done → result: it is off your stack
now" [K]. (Next only says so: "`x` is done already …: mem.Pop("…") takes it
off your stack.") The harness applies that pop event like any other.

### 12.7 Peers

Each session has its own stack and its own cut. A session that takes up a
todo inside another's tree is given its plan at the push (§8.11). What peers
add: a session's
stack is also written to its peers record under mem's lock by each of its
calls, so mem can tell who works on what (`peers.md` §6). A frame on a
session's stack that another session has since taken (a soft hold that
lapsed) is refused at the pop, with "mem.Leave() steps out of it".

### 12.8 Erasure

`mem.Redact` reaches the frame's kept result and the journal's statement;
"the pop call's own text in the session is not, and gnosh names the session
as still holding it". A Redact that would rename a frame on the stack is
refused until the frame is popped.

### 12.9 Output streams

A non-interactive run that streams messages must not print rows again when a
pop flags them (each flagged row arrives as an update). Before the fix a
turn's stream "holds turn 1's ls, grep, view … in the middle of turn 3", so
a report showed work that never happened.

### 12.10 The user's view

- "The pop's tool result in the chat, which is the notice; no second row and
  no change to the removed rows in v1."
- The task list is the task in hand as a tree: every frame of the stack
  has a line, each under the line of the one it was entered from and two
  columns to the right of it, and the innermost is the line in hand. A
  todo the session entered from outside it (other work the user asked for,
  §7) is followed by the way back, nearest first: the tree of the task the
  session goes back to, drawn as it stood in hand, with nothing in
  progress, and in it "then back to `id` "purpose"" for the todo it goes
  on with; a todo filed under the one in hand is a line under its line
  (`mem.md` §15), and the todos under a todo off the way down are folded
  lines, which the person opens walking the list with Ctrl+T (DECISIONS
  528). A list folded to its rows keeps the way back next in sight. Until
  2026-12-07 the stack was one line that read "in `id` "purpose"", the
  whole name of the innermost frame; until 2027-01-01 the way back was
  that one "then back to" line, with no tree (DECISIONS 525).
- `/mem log` lists each push and pop with the entry that made them.
- The header's context figure drops at the next answer.
- "Nothing is deleted: you still see all of it, the transcript keeps it, and
  nothing the agent did is undone. Only the model's context shrinks." [G]

### 12.11 Cut points (DECISIONS 483)

Jae, 21 December 2026, on a side question whose answers made the next
message read a whole chat again: "why? how do we fix this?"

A model with a sliding window or recurrent layers goes back in what it has
read only to a save point (§12.2), and only gnosh knows, before the server
reads a message, whether a cut may come back to it. So it says so. A **cut
point** is a block of the view at which a cut yet to come can begin. The
rule: **for every pop, exchange, slide and summary that could come next, the
first message that changes is one a cut point stands in.** They stand at

1. the first message: a summary begins the view anew, and a last resort can
   change it (§8.10);
2. for each frame on the stack, the answer to its push, where the pop's note
   goes (§4.4). Where the view has no such answer: the first row from where
   the pop would begin (after the push's round, or at the first reply after a
   summary the push is behind), and the first reply from there on, since a
   pop spares the prompts of its own turn. An asked frame's pop begins at the
   first reply after the person's message (§4.1 step 6): that reply, the
   message, which what the pop spares joins, and the push's place, which
   serves a slide inside it (DECISIONS 486);
3. where a slide that takes rounds begins (§8.3), in each stretch whose first
   round stays (what comes before the first frame, and what follows the
   prompt being answered): the answer that takes its note, also where its
   anchor will be the round that entered the bottom frame, once that frame
   is popped; or, when slides are plain (§8.9), what follows its anchor's
   round (one inside a frame begins in the push's round, which 2 serves);
4. the first entry of the newest turn, which may turn out an exchange, and
   of the exchange that is open (§16). The join names both to the view,
   which cannot tell a turn that ended on a tool's result from one that goes
   on.

The view flags the block on its own copy (`core.Block.CutPoint`); nothing is
stored. How a server is told, and what it does then, is LM-17
(`harness-local-models.md`): it reads the next request again from the first
message that changed.

Eight cuts are read again from further back:

- an answered exchange (§16.4), from where it began: its own words stay;
- an asked frame's pop (§4.1 step 6), from the person's message: the first
  reply after it was read before the frame named it, one message on;
- a plain slide that begins a round later (§8.9), from the round before;
- a slide that puts no line on its anchor's answer (a plain one in a frame, or
  after the round of a frame whose pop took nothing; one where a pop's line
  stands): from that answer;
- a cut that begins at a row the view no longer has (a slide took it, or the
  push or its answer is lost), where what it leaves joins the user's message
  in front: from the cut point before that message;
- a slide that takes whole exchanges (§8.3), which is rare: from the cut
  point before the first reply that is words, in a talk the first message;
- a last resort that begins at a reply (§8.10): from the message in front;
- after a slide on a server that moves (§8.9), a pop to a cut point nearer
  to the slide's cut than the model's window: from where the slide began.

A cut that changes the summary's own message (a prompt a pop spares joins it)
reads the summary again.

---

## 13. Worked examples

### 13.1 The walkthrough the docs show [G]

```go
mem.Todo("rename the project").Push()   // stack: rename-project · tree: rename-project
mem.Todo("rename it in the code")       // stack: rename-project · tree: rename-project › rename-code
mem.Todo("rename it in the tests")      // stack: rename-project · tree: rename-project › rename-code, rename-tests
mem.Next()                              // stack: rename-project › rename-code
mem.Pop("go.mod and main.go say gnosh") // stack: rename-project · rename-code is done; its work leaves the context
mem.Next()                              // stack: rename-project › rename-tests
```

Or the plan in one call: `mem.Todo("rename the project", "rename it in the
code", "rename it in the tests").Push()`.

### 13.2 The list before and after a pop [D, respelled]

Inside `fix-flaky/find-cause` (`fix-flaky/reproduce` already popped):

```
… [user] [assistant: Todo(...).Push()] [result: in `fix-flaky`]
[assistant: Next()] [result: in `fix-flaky/reproduce`]
[assistant: Pop + Next] [result: done `fix-flaky/reproduce` …; in `fix-flaky/find-cause`]
[assistant: view] [result: 900 lines] [assistant: "which port?"] [user: "8080"] [assistant: bash] [result: 12 runs] …
```

After `mem.Pop("…")` and `mem.Next()` in a later turn:

```
… [user] [assistant: Todo(...).Push()] [result: in `fix-flaky`]
[assistant: Next()] [result: in `fix-flaky/reproduce` + note]
[assistant: Pop + Next] [result: done `fix-flaky/reproduce` …; in `fix-flaky/find-cause` + note]
[assistant: Pop + Next] [result: done `fix-flaky/find-cause` …; in `fix-flaky/rerun`]
[assistant: carries on]
```

"The '8080' is gone from the model's context with the question; if the rerun
needs it, the model wrote mem.Think("port", "the user says the shared port is
8080") before popping, or put it in the result." Had "8080" been said in the
same turn as the pop, it would stay (§4.2).

### 13.3 A real pop (rename run, session two, 2026-10-31) [G]

```go
mem.Frame("klash-to-gnosh-rename/gnosh-readme-rename").Push()
// in `klash-to-gnosh-rename/gnosh-readme-rename` "rename klash to gnosh in README.md": do it now, …
// … the README read, edited and searched; then
mem.Pop("README.md fully renamed klash→gnosh (title, prose, build/usage snippet, config file mentions incl. gnosh.toml and gnosh.example.toml); case-insensitive grep for klash finds nothing")
// done `klash-to-gnosh-rename/gnosh-readme-rename` "rename klash to gnosh in README.md" → README.md fully renamed …
// next: `klash-to-gnosh-rename/gnosh-build-output-rename` "…": mem.Frame("klash-to-gnosh-rename/gnosh-build-output-rename").Push()
// Everything since you entered `klash-to-gnosh-rename/gnosh-readme-rename` was removed from your context: this result stays; the user still sees all of it. In it you edited README.md. Your reads inside it are forgotten: view a file before you edit it.
```

### 13.4 Numbers from real runs

- Eight functions, one todo each, thinking off: "the eight pops freed about
  11.6K tokens, and the session's last request was ~17K tokens where ~29K
  would have piled up."
- Per-pop sizes seen: 346 tokens to 11K.
- What a pop leaves in the context: the model's pop line (~80 tokens) and
  mem's reply (210–270 tokens), in place of the frame's work.
- The head-to-head explainer replays a real rename run in a shrunken window:
  the ordinary agent finishes at 16:13 of GPU time (12:22 of it stopped for
  two summaries), gnosh at 4:20. The window and the two summaries are
  illustrative; the calls are real.

---

## 14. Edge cases settled, and still open

**Settled** (each has a test in the earlier tree's suite; write the same):

1. Trampoline: a task with three todos, entered and popped in turn; after
   each pop the list is the pushes, the pops and the present todo's work;
   the last Next is the kept no-op whose text says to pop the task.
2. Nested: pop the task after its todos; its push and its pop remain.
3. A side quest: a new todo pushed inside a todo, popped, carry on. (Since
   2026-12-07 other work the user asks for is filed at the top, or where it
   belongs, not under the todo in hand: it is still pushed from inside that
   todo and popped back into it, and mem keeps the way back as `Resume`.)
4. Words inside a frame across turns: the model asks, the turn ends, the
   user answers, a prompt is folded in, a notice arrives; the stack is the
   same across the turns; the pop removes earlier turns' words and spares
   this turn's; a thought written before the pop is found by name after.
5. Resume and restart inside a frame: the stack is derived again.
6. Compaction inside a frame: the next pop removes everything after the
   summary; the summary and its continuation stay.
7. A parallel sibling of the push: its result stays in the push's round.
8. Pop then Next in one input: both applied in order, two events; a refusal
   later in the same input discards the pop too.
9. Done and Drop on the present frame pop and cut; Leave cuts and leaves it
   open. Drop of the todo taken up last inside another, or Leave of it
   through Frame, from under it, pops each frame of it, topmost first
   (§4.6).
10. Branch and rewind copies carry the flags and start at the root; a rewind
    into a popped range derives the stack from what remains.
11. Reads and views: `cat` and view inside a popped frame; the next edit is
    refused until a view, which returns the file.
12. A pop on the round that crosses the compaction point: the subtraction
    keeps it under the point.
13. No round between push and pop: the "nothing came between" text, nothing
    flagged, nothing forgotten.
14. Prefix cache: the request after a pop shares the prefix through the
    push's call, and changes first in a message the request before it named
    as a cut point (§12.11).
15. The slide: instead of compaction; lower frame first; before the prompt;
    before a hidden prompt; the rounds before the first frame go first; rows
    behind a summary neither counted nor cut; a frame popped and pushed
    again is not "slid"; whole exchanges; the last resort.
16. The fresh guard: counts work since the plan; a refused pop, a mem read
    and a failed call are no work.
17. The pop spares this turn's prompts; a cancelled turn ends where it
    stopped.
18. The note is the same in the pop's turn, later turns and a summary.
19. Frame events survive Esc and a lost reply.
20. An aside (section 16): at the end of the conversation it leaves the
    list as it was before it, or one line when it changed something;
    inside a frame, before a frame's pop, behind a summary, after a
    rewind that took its start, under the session a branch came from.
    An answered exchange: its calls go and its words stay, with a line
    after them, which a later pop takes with the rest. An exchange that
    is none (a message not closed, a call that rules one out, all of it
    needed, a check that does not say less) stays.

**Known and left** (each minor unless said):

- "A spared count can disagree with the list until the next run", when the
  turn has a row from a user-run shell command or a row a slide cut.
- "A spared prompt's frame line still names the frame that was popped."
- A pop's sparing covers only its own turn. "The pop's sparing should cover
  every prompt that arrived while the model stood in the frame" was argued
  in QA and not adopted; Jae's ruling stands that earlier words are a
  thought's job. See `open-questions.md` Q2.
- The 32K overflow (§8.8).
- Mid-turn hidden rows and the prefix cache (§12.2).
- A model may still write a result before the work; the guards catch it but
  cost rounds. On short tasks gnosh was 1.3–4× slower than Crush at a 64K
  window where nothing needed cutting: "one step per reply", the
  verification discipline, and a larger fixed prompt (`open-questions.md`
  Q4).
- Not built from the design's phase 4: folding or marking popped rows in the
  chat; self-trimming of a stack; compacting only the present frame's
  range; suggesting a frame when a tool result is very large.

---

## 15. Record: Hold and Release (superseded 2026-10-30)

Before frames, the design was two calls: `mem.Hold("label")` then
`mem.Release("result")`: a side quest whose steps are cut from the model's
context, keeping only the release text. Four drafts, three review rounds;
nothing built. Jae replaced it the same evening with the frame stack: "one
model, not two" (the plan is the context's shape).

What carried over into frames, and is in this file: the cut applied on every
request by call ids; a flag on rows; reads and views forgotten; state in the
harness with mem only journaling; no length refusal and an empty result
refused; the estimate shown to the user, not the model; the compaction
transcript being the model's list while the goal judge reads the full list;
no "pop now" line before compaction; the vocabulary "removed from your
context".

What did not: one hold at a time (frames nest); a hold ending with its turn
(a frame spans turns); a hold never auto-released on the user's words
(replaced by the pop's rule on words).

Rejected alternatives recorded there, still rejected: rewriting the push's
tool result with the result text; moving removed rows to a side session; a
dedicated tool pair instead of mem calls ("two more tools, no journal");
auto-popping at a turn's end; an exact token figure for the model; push and
pop as journal Ops; a stack kept as its own store; `Start` as a push;
refusing a Next with nothing to enter; one push or pop per input.

---

## 16. Exchanges: what a person types is a frame of its own

Added 2026-12-19 (DECISIONS 465) as the aside; made general 2026-12-20
(DECISIONS 473, 475). Jae: "when i ask irrelevant questions, shouldn't that
be in a new frame context that gets popped (with no result) at least when i
continue with the previous task? or is there a better way to clear that
from context?" And, of the first rule, under which such a question stayed
when its answer took a call that did more than read: "sometimes writes (not
read-only) can still be safe, or reads outside the session's folders too.
think it through, and come up with a complete solution. and still can't it
be in its own frame and popped with an answer?"

### 16.1 What it is

An **exchange** is a message the person typed that began a turn, and all
the session did and said until that turn ended **with the message closed**:
answered, or done. It is a frame the harness opens and closes by itself. It
is on no stack, in mem or in the session, and the model is told nothing of
it until it is popped.

It is popped **when the conversation goes on to something else** (16.3).
What the pop leaves is the frame's result, and there are two kinds:

- An **aside** is an exchange **beside the work in hand**: a side question,
  or an errand that has nothing to do with the work. Nothing in it is
  needed later, so **all of it goes**: what the person typed, the calls
  and what they returned, the answers. If its calls **did more than look**,
  one hidden line stands where it was and names what (16.5); one that only
  looked leaves nothing, and the model's list reads as it did before the
  person's words.
- An **answered exchange** is one the work needs **the words of, and no
  more**: it is popped with its answer. Its **calls go**, with what they
  returned, and **its words stay**: what the person typed, what the
  harness told with it, and all the model said (of each reply its text:
  its reasoning goes with its calls). One hidden line after them
  says so (16.5).

An exchange of which **all is needed** (the agent went on with the work in
it, or read what it is to know from now on) is not popped: its rows stay
until the frame around them is popped, as before.

Other work the person asks for while the model stands in a todo is the
model's to enter as a todo of its own (section 7; DECISIONS 474), and then
that todo's pop does the cutting: a call that enters a todo rules an
exchange out (16.2). An exchange is what is left to the harness when the
model entered none: a question, which needs no todo; an errand at the root
beside a message that is still open; and a model that did the work
without entering anything.

`/btw` already keeps a side question out of the conversation. It needs the
person to think of it before they type, takes one question, and gives the
model no tool.

### 16.2 When a turn is an exchange, and of which kind

As a turn would end, after the check of the person's messages
(`mem.md`, the asks):

1. The turn was **begun by a prompt the person typed**, and it ends there,
   as turns do (not stopped, failed or halted).
2. The check found **every message of the turn closed**: answered, or done.
   A message that is still open is work, and its turn is no exchange.
3. **No call in it rules an exchange out.** One does when no line could
   stand for what it did: a call on mem that **entered, left or moved a
   todo** (the model's own frame is then at work, and the stack is not
   what it was); a call **between the session and the person** (a question
   put to them, whose answer is theirs; plan mode or a work tree entered or
   left); a call that was **refused or stopped**; and a call that
   **started something which goes on after it** (a command in the
   background, a Monitor, a sub-agent, a scheduled prompt): the exchange
   is then not over, and its news is heard of again. Nor does the turn
   hold a summary, or news of the harness's own that came into it while
   it ran (a background command that ended, a Monitor's lines): what the
   turn did for that is the work's.

Each other call is one of two things, as its result is stored:

- It **only looked** when it changed nothing, so that the work knows as
  much of the world after it as before: a file read, a search, a page
  fetched, a search of the web, a command the permission engine finds
  read-only **wherever it reads** (the engine is asked with every folder
  counted as one that may be read: `permission.Look.Reader`), a lookup of
  the session's own (its servers, its scheduled prompts), a call on mem of
  which nothing was kept, and a call on mem that kept **thoughts and
  nothing else** (a thought is what a session writes down to have after a
  cut). A call is read as it ran: when a hook changed its arguments, by
  those.
- It **did more** otherwise: an edit, and an edit that failed (it may have
  written before it failed); a command the engine does not find read-only,
  or one that moved the shell to another folder; a call on mem or on a
  machine of which something was kept, and a call on a machine that
  failed (a machine may keep what a failed call did); a sub-agent; and a
  call of a tool the harness knows nothing of (an MCP server's: the
  harness takes no server's word that its tool only reads). These are
  counted, and named for the line an aside leaves: the files edited, what
  was changed in mem (as a pop's receipt names it, section 5), and the
  others each in short, a failed one marked as failed.

Then the kind:

4. It **can be an aside** when
   - the model was put nothing in the turn but the person's own prompts,
     the lines that go with every typed prompt (the mem line, the frame
     line, what mem recalls for the prompt, a side question given back:
     16.3), its replies, and its calls with their results. A hidden line
     told once (a message from another machine, a changed setting, what
     mem changed elsewhere, a send-back) would leave with the aside, so a
     turn that holds one is none;
   - the check closed **no other** message of the person's, nor found
     another one newly waiting on them: a word of theirs that closes
     another message, or puts one on hold, is about the work;
   - **no edit in it touched a file the session had read or written before
     the exchange began**, and no command in it named one: such a file is
     the work's, whatever a check says of the exchange. (The harness
     keeps the files by what the file tools' results named, read again
     from the session's file when it starts: the file tools' own record
     forgets what a pop or a slide took. An edit that failed, or whose
     result names no file, counts as an edit of one of them. A file that
     only an aside touched is no longer counted once that aside is cut,
     so that a second errand on it can be a side request again.);
   - **its checks can read all of it**: all its words, what the person
     typed and everything the agent said in every turn of it, are within
     6,000 characters. An aside is cut whole on what its checks answer,
     and a check shown a part of a longer one would let the rest go
     unread. (Its calls can still go, as an answered exchange's: then
     all its words stay.);
   - there is **work in hand** for it to be beside: the session stands in
     a frame, or another message of the person's is still open. With
     none, the conversation is the work, and nothing typed is beside it.
     (Open todos of the session's list are not counted: a list often holds
     old ones, and a plain conversation at the root would be taken for
     talk beside them.)
5. It **can be an answered exchange** when none of its calls did more than
   look, and they returned enough to be worth taking: 4,000 bytes. Under
   that the calls stay, since the check that would take them costs more
   than they do. (One whose calls did more than look, and which is not
   beside the work, is work, and stays whole.)
6. If it can be either, a side request (`aside-check`) is shown the frames
   of the stack and the other open messages (or that there is no work in
   hand), the exchange, what the agent looked at, and its other calls,
   which may have changed something. The exchange is shown turn by turn:
   what the person typed in each, and all the agent said in it, between
   its calls and after them, not its last reply alone. Within 6,000
   characters it is shown whole. Of a longer one, which can only be an
   answered exchange, the check is shown how it began and where it stood
   last: three turns at most, 600 characters of each message, and of what
   the agent said in a turn 1,200, its beginning and its end. It answers
   two questions:
   - **Is the exchange beside the work**: once answered, is there nothing
     in it the work needs later? A question or an errand about something
     else is; so is a question that only asks how the work or the agent
     stands (how far, what it is doing, why it is idle), answered with a
     plain report. Whatever was asked, an instruction, correction, fact or
     decision the person gives about the work is not, nor a question whose
     answer the work uses, nor an errand that changes what the work uses,
     nor a question that doubts the agent got something right, nor an
     answer that tells of an error, a failure or its cause, or in which
     the agent asks, decides or promises something about the work. A
     doubt is a no.
   - **Is what the agent's tool calls returned needed later**, beyond what
     its answer says? Only when the agent went on with the work in the
     exchange, or the person had it read or learn something to use later.
     Else the answer is enough.

   A plain yes to the first and a plain no to the second, where it can be
   an aside, make it one; with no call in the turn the second answer is
   about nothing, and the first alone decides (the calls of an earlier
   part of the exchange were asked about as it was found). A plain no to
   the second, where
   it can be an answered exchange, makes it that. Anything else, an answer
   that cannot be read among it, leaves the turn no exchange; and so does
   a prompt of the person's already waiting for its turn: it goes out
   first.

   (Two questions, and not one word for "nothing, the words, or all of
   it": asked for one word, a small model kept the words of nearly every
   question about how the work stands, which the first question alone lets
   go.)

The exchange is then **open**: still whole in the view, and recorded with
the session (a meta entry, `mem.aside`: the entry of the file it begins at,
its turns, the person's words, its kind, its calls and
what they did, the files they read), so that a session started again still
pops it. Of an aside the turns are kept whole, since the second check
reads them again (16.3). Of an exchange too long for that, and of the
messages the person is told of, how it began and where it stood last are
kept. One whose calls read more than 400 files is
let go, since a cut that forgot only some of them would leave the model
free to change a file from a copy it no longer has.

Whether a turn is an exchange is known only at its end, and its rounds are
read long before. So where it begins is a cut point from its first request on
(§12.11).

### 16.3 When it is popped

Before the next prompt **that starts a turn** is stored:

- **A prompt the harness wrote itself** is the work going on: the exchange
  is popped, with nothing asked. Those are the session's own work while the
  person is away, a scheduled task's prompt and each later run of a
  `/loop`, the news of something the session started earlier (a background
  command, a Monitor, a sub-agent), and the "go on" after the session
  moved.
- **A prompt the person typed** is put to a second side request
  (`aside-next`), which is shown the work in hand, the exchange and the
  new message: does it go on with the exchange (asks more about it, acts
  on what it found, cannot be understood without it), or leave it (needs
  nothing from it, and goes back to other work or on to something else)?
  The exchange is shown turn by turn, as the session kept it: an aside
  whole, every question and all the agent said in it, since the message
  may be about any of it; of a longer exchange, what was kept of it
  (16.2), in short again when that is still more than 6,000 characters.
  Of the new message 2,000 characters are shown,
  its beginning and its end. A message that
  only sends the agent back to the work in hand ("go on") leaves it;
  with no work in hand, the same words go on with it. Only a plain "it
  does not go on with it" pops. A doubt, an answer that cannot be read, or
  no answer in time (twenty seconds in all; eight for an answered
  exchange, where a miss only leaves things as they were) leaves the
  exchange where it is.
- **A hidden prompt the person caused** (the output of a `!command`, a
  skill, an MCP prompt, `/review`, the first run of a `/loop`) may be
  about the exchange as well as not, and no check reads such a prompt: it
  never pops.
- **Several prompts that start a turn together** never pop either: one of
  them may go on with the exchange whatever another does. A turn decides
  once, at its first prompt. Nor does a prompt that starts a turn **while
  a message of the person's still waits** in line, or is still being let
  in: prompts are let in one after the other, so of two sent together the
  first can start a turn alone, and the message joins that turn or follows
  it.
- **A prompt that goes on with it** starts a turn that is part of the
  exchange if it, too, meets the rules of 16.2: the check is shown the
  whole exchange, the turns before this one with it. The whole is an aside
  only if both parts are, and all of it is still within what a check
  reads; it is an answered exchange if none of its calls, in either part,
  did more than look. Any other end of that turn (a
  message is not closed, a call rules an exchange out, all of it is
  needed) lets the whole exchange go **without a cut**: it has become
  work, or holds something the work may need, and its rows stay until the
  frame around them is popped.

A prompt that does not pop leaves the exchange to the end of the turn it
starts, as one that goes on with it. **Anything written into the
conversation between two turns** while an exchange is open (the output of
a `!command` that the model is not asked about, a summary) lets it go at
once, without a cut: it stands after the exchange, and a cut at the next
prompt would take it along. In plan mode nothing is asked or cut, and an
exchange open then is let go.

An exchange is never popped later than that. A cut made after other rows
had followed would be a cut in the middle, and everything after it would
be read again.

**An aside the harness's own prompt popped may be gone on with all the
same**: the work went on by itself while the person read the answer, and
"and in feet?" would reach a model with no trace of the question. So the
aside is remembered until the person next types a message, whether it
starts a turn or is typed into one that is running. That message is put
to the second check, once, shown the aside in short (its answer cuts
nothing, and one that comes late gives nothing back: eight seconds);
and on its "it goes on with it", which is also
what its doubt says, the model is given the words of the aside again,
turn by turn and whole, in a hidden line with the message that says the
message *may* go
on with it (16.5). The turn then counts as going on with the aside: its
own check is shown the turns the model was given back, before its own,
and the line is of the aside, so
that the turn can be an aside again. A message that comes with
others is not asked about (the next that comes alone is), one typed in
plan mode drops what was remembered, and nothing is kept of this across
a restart.

### 16.4 The cut

One frame entry: `op: "aside"` for an aside, `op: "answered"` for an
answered exchange, with `anchor` the entry the exchange begins at (the
first entry the loop stored of its first turn), `label` the person's first
words, cut short, and `result` the line it leaves, or none. **The range is
every row from the first row of the anchor entry up to the frame entry
itself.** An entry may instead name, as `until`, the entry its range ends
before. The harness writes the entry before it stores the prompt that
follows, so the range is the end of the conversation.

The range is applied as a pop's (section 11: on every request, in every
summary's input), with these differences:

- **Of an aside, nothing is spared.** The prompts in it are the aside, and
  so are its tool calls with what they returned.
- **Of an answered exchange, the words are spared**: every prompt row, the
  person's and the harness's; and of every reply what it said (its
  text), its tool calls and its reasoning taken out of it. A reply that
  said nothing goes, and so does every result row. Two replies whose
  words come to stand next to each other are joined into one message,
  with a blank line between them. This is the one place where a row is
  sent in part: the alternative, to let the words of a reply that called
  a tool go with its calls, loses an answer the model wrote beside a
  call.
- **No note** is put on an answer in front of it. What it leaves is its
  `result`: **a hidden prompt row where the frame entry stands**, after
  the range. That row is a row like any other from there on: a slide or a
  later pop that holds it takes it, and a summary reads it. A pop does not
  spare it as a prompt of its own turn (section 4.2): it is of the
  exchange, and of no turn.
- **No stack.** The stack and its slides are as they were. A reply of an
  answered exchange whose calls were taken out of it is no round for a
  slide to begin or end at: it is words.
- An entry whose anchor (or `until`) is not in the conversation, as after
  a rewind to before the exchange, removes nothing, and its result is not
  shown.
- When the range begins behind the summary, the rows that continue the
  summary stay, as for a pop.

Once the entry is written, the files the calls in the cut read, a
command's as far as the gate could tell among them, and the files they
edited are forgotten, as after a pop (section 6): one of them is read
again before it is changed.

The cut is part of what the prompt after it did: a conversation taken back
to before that prompt (`/rewind`) goes back to before the frame entry too,
so the exchange is whole in the view again, and open, and the line the cut
left is gone with the entry that held it. A slide made to fit that prompt
stands between the two (section 8.2), and is taken back with the cut.

Before it writes the entry, the harness has the rule itself say what the
cut would take (as for a pop's receipt), and writes none that would take a
tool call that is not the exchange's own, or nothing. It keeps the last
entry of the exchange with the open exchange, and makes no cut when
anything the model reads stands after that entry: a session started again
in the middle of a turn that went on with the exchange has that turn's rows
there.

A gnosh older than this rule reads `op: "answered"` as an entry it does not
know, and cuts nothing for it: the exchange is whole in its view again.
Nor does it act on what this one keeps of an open exchange: where the
exchange begins is kept as `at`, and an older gnosh reads `from`, finds
none, and leaves the exchange where it is. (Left to read it, the gnosh
of items 465 to 472 would have refused one that holds a tool call; a
build of item 473 would have cut whole an exchange whose words are to
stay, or an errand, with no line for what it did.) But its view applies
an `op: "aside"`
entry as it finds it, and knows no result: in a session gone back to such
a gnosh, an aside that left a line is still cut, and its line is not
shown. (The files it edited are read again before they are changed, as
after any restart.)

The other way round, an exchange that the session's file holds open as an
older gnosh noted it (under `from`, and without its turns) is let go by
this one at its first prompt: it cuts only what it noted itself. The
person, if they were told it would leave, is told that it stays.

### 16.5 What is told

**The model**, in the hidden row the cut leaves:

- of an aside that only looked: nothing;
- of an aside whose calls did more (`aside-left`):

  ```
  Beside the work, the user asked "add milk to the list" and you saw to it; that exchange was removed from your context. In it you edited notes/list.md. In it you changed mem: Fact `port`. In it you also ran: Bash: cd ~/notes && git commit -am milk. The shell now stands in /home/u/notes. Your reads inside it are forgotten: read a file again before you edit it.
  ```

  The files are named as a pop's receipt names them, the changes to mem
  likewise, and the other calls each in short (a command's line, a tool
  and the file it names, a failed one with "(failed)"); of the last two
  kinds four are named and the rest counted, and what is over the twelve
  of each kind the harness keeps by name is counted too ("It did N more
  things that are not named here."). What the person asked stands in
  quotation marks, their own made single ones. Where the shell stands is
  said when a call left it in another folder. The reads sentence is there
  when a call of the exchange named or read a file;
- of an answered exchange (`answered-left`):

  ```
  Removed from your context, now that the exchange above is answered: the 7 tool calls in it (Bash 3, Read 4), which only looked things up, with what they returned. What the user said and what you said stay. Your reads inside it are forgotten: read a file again before you edit it.
  ```

- with a message that goes on with an aside the harness's own prompt had
  popped (`aside-back`, a hidden line of that prompt):

  ```
  Before the work went on, the user and you had this exchange beside it:
  the user:
    what is the tallest mountain in Africa?
  you:
    Kilimanjaro, at 5,895 metres.
  It was removed from your context, and the user's message may go on with it.
  ```

**The person**:

- as an exchange is found to be an aside: "Side question "…": it and its
  answer leave the model's context once the conversation moves on."; of
  one whose calls did more than look, "Side request "…": it and what
  answered it leave the model's context once the conversation moves on;
  one line will name what it did.";
- when it leaves: "Your side question "…" and its answer left the model's
  context as the conversation goes on: about N tokens. You still see
  them, and the session's file keeps them."; or "Your side request "…"
  and what answered it left the model's context as the conversation goes
  on: about N tokens. One line stays there, naming what it did besides
  looking. …";
- when an aside they were told of is let go instead: "Side question "…"
  stays in the model's context after all: …", with the reason (the next
  turn ran with it still there, and was not found to be a side question
  itself; something else was written after it; the session's file does
  not hold it as it was noted; it grew past what a check reads whole;
  or an older gnosh noted it, and this one cuts only what it noted
  itself); and when it goes on as an answered
  exchange: "Side question "…" stays in the model's context after all,
  with its words: only the tool calls behind it may leave.";
- of an answered exchange, once, as a pop is told, when its calls leave:
  "The 7 tool calls behind the answer to "…" left the model's context as
  the conversation goes on: about N tokens. Your words and the answer stay
  there. …";
- when an aside is given back: "Side question "…" had left the model's
  context when the work went on. Your message seems to go on with it, so
  the model is given that exchange's words again."

mem is not changed by the cut. The person's message was filed there as
every typed message is, and closed by the check.

### 16.6 What it costs, and what it does not cover

- **On the model server** the cut is a pop's: the list is the same up to
  the exchange, which begins at a cut point (§12.11), so everything read
  before it is kept. After an aside the
  next request reads only its own prompt, and the line if the aside left
  one; after an answered exchange, what the model said in it and the
  line as well.
- **One side request** as a turn that closed its message ends, when the
  turn can be an exchange: with work in hand, as before; with none, only
  when its calls all looked and returned 4,000 bytes or more. And **one
  before the next typed prompt** while an exchange is open, or an aside
  the harness's own prompt popped is remembered, which that prompt waits
  for.
- **What stays whole**: an exchange whose calls did more than look and
  which is not beside the work (it is work); one with no work in hand
  whose calls did more than look (the conversation is the work); one that
  edited a file the session had read or written before; one in which a
  call entered or left a todo, asked the person, started something that
  goes on, or was refused; one whose calls only looked and returned
  little, unless it is an aside; one whose words are more than a check
  reads (6,000 characters), unless its calls go as an answered
  exchange's; one typed **into a turn that is
  running**, which is folded into that turn (`/btw` is for those); and
  every exchange whose check did not answer in time, or not plainly.
  (A doubt about the first question is a no by the check's own text.
  The second has no such default: its text names the two cases in which
  the calls are needed, and else the answer is enough. A miss there
  costs a file read again; an aside goes only on a plain yes to the
  first as well.)
- **What an answered exchange's calls returned is gone.** A file is read
  again; a command's output is looked up again, where it still can be
  (a log that has since turned over cannot). The answer is what stays of
  it.
- **A call that read what a background command printed** (TaskOutput) is
  not a look: it takes the output it shows, which a later call does not
  show again. It is named in an aside's line, and keeps any other
  exchange whole.
- A weak judge can call beside the work something the work needed, or find
  the calls of a turn not needed in which the agent went on with the work.
  The instructions, the default on doubt, the need for both answers to be
  plain, and rule 4 stand against the first; what the person typed is
  still in mem, as a closed message, and on their screen, and what was
  changed is named in the line. The second costs a file read again: only
  calls that looked are ever taken from an exchange whose words stay.
