# ADR: Two-tree (lightning-style) search for hard problems

Status: **Implemented on branch, CI green; awaiting merge to `main` (2026-12-26)**  
Branch: `studio/two-tree-search`  
Author: gnosh session on Jae's Mac Studio  
Area: `internal/app/ownskills.go`, `internal/prompt/texts/`, `spec/gnosh/`

---

## 1. Context and the lightning observation

A lightning strike to ground develops in two connected processes. A
negatively charged **stepped leader** descends from the cloud in successive
~50 m segments (pausing between steps, sensing only the charge near its
tip, branching as it seeks a path). As it approaches, the ground and tall
objects emit **upward positive streamers**. When a descending leader branch
meets an upward streamer, the channel is completed (attachment) and the
return stroke discharges along the whole path. Neither side alone defines
the path: the discharge happens at the connection of two growing searches
from opposite directions.

(Surveyed 2026-12-25 from the National Weather Service/weather.gov lightning
science pages and Wikipedia's *Lightning* article; the user pointed to
https://www.youtube.com/watch?v=RLWIBrweSU8 on stepped leaders and streamers.)

The user asks gnosh to mirror this for the hardest prompts:

- a **top-down "leader" tree** over the domain space of *best approaches*:
  hypotheses derived from first principles, known laws, theorems, best
  practices — abstract subdomains of the problem space, refined
  ("zooming down into") jointly or disjointly, breadth-first and not as a
  naive exhaustive tree iteration;
- a **bottom-up "streamer" tree** over the *real-world/empirical side*:
  backwards reasoning from known empirical observations, constraints and
  empirical models — its own tree, rooted at the prompt question as it
  touches reality;
- each explored subdomain is its own **frame context object** (a todo in
  mem, with its own push/pop context), nested where needed, forming a
  tree rooted at the prompt question (abstract side vs real-world side);
- gnosh does **breadth-first hopping among the open leaves of both trees**,
  pruning uninteresting branches and growing interesting branches into
  further buds, and stops/attaches when a sufficient connection between the
  two frontiers makes the solution clear.

The existing gnosh already provides the hard substrate: `mem` stores a
tree of todos (each with its own frame in the session's context stack),
push/pop cuts a frame's work from the model's context while keeping its
result, thoughts survive pops, `mem.Later`/`Todo`/`Frame`/`Next`/`Leave`/
`Drop` manage the tree, and gnosh has built-in skills (`/simplify`,
`/verify`) that the model can load and the person can type.

## 2. Design goal

Make gnosh, out of the box, solve the hardest prompts in the two-tree way
described above, without breaking gnosh's existing guarantees:

1. **No new unsafe surface, no layout break** unless justified: prefer
   instructions/skills and the existing frame/mem machinery over a new
   realm layout or a new tool that would change the model header on every
   session.
2. **Operational, not merely descriptive**: the model must be told a
   concrete procedure that maps to real gnosh calls (`mem.Todo`, `.Push()`,
   `.Pop(result)`, `mem.Leave`, `mem.Drop`, `mem.Think`, `mem.Later`) so the
   abstract trees are actual frame context objects with clean context cuts.
3. **Breadth-first, not naive**: the procedure must explicitly maintain a
   frontier of open leaves across both trees, hop breadth-first among them,
   zoom into joint or disjoint subdomains, prune with a reason, and grow buds
   only when evidence warrants.
4. **Attachment rule**: the procedure must define when the two trees are
   deemed connected (a top-down hypothesis is supported by an empirical/
   bottom-up model, or a streamer constrains the search to an approach that
   satisfies it) and then produce the solution from that connection.
5. **Cheap and always available**: the guidance should be available to the
   model for ordinary sessions without inflating the fixed system prompt
   beyond its strict budgets, and usable by the person explicitly.
6. **Testable**: the change should be exercised by gnosh's own tests with
   real scenario prompts and real model interactions (apptest worlds, real
   skill loading, frame/todo behavior), and reviewed for elegance.

## 3. Spec candidates

### Candidate A — Prompt-only default note in `memory.md`
Add a paragraph to the lean memory prompt (and memory-full) telling the
model to run a two-tree search with mem todos when a prompt is hard.

- Pros: present on every session with `gnovm_run`; no new skill catalog
  entry.
- Cons: every session pays the tokens; `memory.md` has a strict 1,649-token
  budget and `TestMemoryFullIsLeanAndMore` requires lean and full texts to
  stay word-for-word aligned; guidance is long and would either crowd out
  core memory instructions or get truncated. No concrete trigger to load
  detailed procedure. Models often do not follow long procedures kept only
  in a system prompt. **Rejected.**

### Candidate B — Built-in skill `/two-tree` (gnosh's own skill), no
harness code beyond the skill registry
Add a third `ownSkills` entry with a carefully written description and
body containing the full two-tree procedure using mem frames. The model sees
the skill in its skill list and loads it via the `Skill` tool when a task
matches; the person can type `/two-tree`.

- Pros: gnosh's established mechanism for task procedures (`/simplify`,
  `/verify`; DECISIONS item 509); body is loaded only when relevant, so the
  fixed system prompt budgets are untouched; same safety gating as existing
  own skills; testable exactly like `TestOwnSkillLoadedByTheModel`.
- Cons: discovery relies on the description matching the model's task
  framing. For truly novel hard prompts the model may not associate "hard"
  with the skill. Needs a short, well-crafted default pointer or trigger to
  make it discoverable; purely textual, so no harness-level reminder to hop
  breadth-first between trees.

### Candidate C — Built-in skill plus a tiny default-note pointer in the
memory/core prompt
Candidate B plus one concise sentence in `memory.md` (and `memory-full.md`)
telling the model: for a difficult or open-ended prompt whose approach is
unclear, load the `two-tree` skill and run the two-tree search over frames.
Budget raised explicitly and goldens/tests updated.

- Pros: solves the discovery problem for hard prompts; tiny token cost
  compared with Candidate A (one sentence, not the whole procedure); the
  procedure itself remains on-demand in the skill; matches the user's phrase
  "gnosh or its default notes best be improved".
- Cons: modifies the budgeted memory text (tests must be updated; the
  "lean and full word-for-word" invariant must be kept); still relies on the
  model's compliance for the actual procedure.

### Candidate D — Harness-enforced two-tree mode via a new mem API and
layout change
Add two-tree search operations to the Gno mem realm (`mem.Leader`,
`mem.Streamer`, `mem.Bud`, `mem.Attach`, `mem.Prune`), a new realm layout,
plus a slash command/hook that creates the two roots and displays a
two-frontier status line.

- Pros: strongest structural support; frontier state can be queried and
  reminded by the harness.
- Cons: changes the mem realm layout (rebuilds every mem and shuts out older
  gnosh sessions), touches Gno code with its own audit and licensing rules,
  larger risk and effort; overkill for a methodology that the frame tree
  and a skill already express. **Rejected for this change; could be a later
  ADR.**

### Candidate E — Harness-side `two-tree` coordinator feature (no realm
layout change)
Keep the skill, but add a host-side feature that recognizes the two-tree
roots in mem and injects a small prompt line/reminder when the session stands
in them ("breadth-first: consider the other frontier before deepening").

- Pros: harness-level nudge independent of model memory.
- Cons: adds a new prompt line on every request in those frames (costs
  budget/tests), needs heuristics to recognize trees and frontier leaves,
  duplicates what the skill text can say; risk of nagging. **Not chosen now;
  noted as a follow-up if measurement shows the skill alone is ignored.**

### Review/convergence of candidates

Weighed against gnosh's principles (small fixed prompt, safety unchanged,
existing own-skill mechanism, no counter/no layout churn) and against the
user's explicit ask for both a design goal and a concrete implementation:

- A fails on budget/alignment and reliability.
- D fails on scope/risk (realm layout change) and is unnecessary because
  frames already are the context-object tree.
- E is speculative harness machinery without measured need.
- **B + C** together is the best elegant solution: the **`/two-tree` built-in
  skill** carries the concrete operational procedure over real mem frames
  (depth/breadth, pruning, buds, attachment), while **one short line in the
  default memory note** makes the skill discoverable for difficult prompts
  without bloating the system prompt. It is surgical, uses only existing
  mechanisms, and is directly testable.

## 4. Chosen specification

### 4.1 Built-in skill `two-tree` (`internal/app/ownskills.go`)

Add to `ownSkills`:

- Name: `two-tree`
- ArgumentHint: `[the problem]`
- Description: concise trigger text naming hard/open-ended problems where
  the approach is unclear, and saying the skill grows a top-down
  hypothesis/approach tree and a bottom-up observation/real-world tree as
  nested mem frames, exploring both breadth-first until they connect.
- Body: a procedure that:
  1. Reads/enters the problem todo (or creates one with
     `mem.Todo("...", ...).Push()`), and records the exact prompt question
     as the root purpose/thought.
  2. Creates two child frames under the problem root:
     - `leader` — abstractions/approaches from first principles, laws,
       theorems, best practices.
     - `streamer` — backwards reasoning from known empirical observations,
       real-world constraints, and empirical models.
     (Concrete mem calls: `mem.Todo(...)` under the root for each tree, and
     nested todos for subdomains; use `.Push()`/`.Pop(result)` per leaf.)
  3. Maintains a frontier list (thoughts in mem naming the open leaves of
     both trees) and hops breadth-first across leaves: shortest open depth
     first, alternating trees; each leaf is a frame when worked.
  4. "Zooms down" joint/disjoint subdomains: when a branch looks promising,
     add its child subdomains as nested todos and explore them before
     deeper unrelated branches; prune uninteresting branches with
     `mem.Drop(name, "why")` or a thought/Leave why; never drop without
     recording why.
  5. Grows buds: every interesting branch gets its next refinement as a
     nested todo, rather than collapsing the search early.
  6. Attachment: when a leader hypothesis and a streamer model connect
     (evidence supports it or constraints force it), record the connection
     as a thought/result, then solve and verify it; if no connection yet,
     keep hopping/growing. The procedure explicitly says to state the
     connection and solution, and check it with the available verification
     tools/tests.

### 4.2 Default memory-note discovery line (`internal/prompt/texts/memory.md`
and `memory-full.md`)

Add one short sentence in the "When a task starts" / planning guidance:
for a difficult or open-ended problem where the approach is unclear, load
the `two-tree` skill (`Skill` tool) and run the two-tree search as nested
frames. The lean text gets the sentence and the full text keeps the
word-for-word ordering invariant. Update `budgetMemory`/
`budgetMemoryFull`/`budgetSystem` with the documented reason in
`texts_test.go`, and regenerate/update golden files in `testdata/golden/`.

### 4.3 Non-goals (this ADR)

- No Gno realm layout change; the two trees are mem todos/frames, using
  existing `Todo`/`Frame`/`Push`/`Pop`/`Leave`/`Drop`/`Think` operations.
- No new tool; no change to the model's tool header.
- No automatic detection or host-side nagging; the skill is loaded by the
  model or typed by the person, as `/simplify` and `/verify` are.
- No change to the close check, goal driver, or permission rules beyond
  the existing own-skill gating (gnosh's own skills load without asking).

## 5. Implementation notes

- `ownSkills` entry in `internal/app/ownskills.go`, with `Body` a raw
  string constant (like `simplifyBody`/`verifyBody`).
- Memory prompt edits in `internal/prompt/texts/memory.md` and
  `memory-full.md`, plus budgets/tests and goldens.
- Tests: extend/add app test coverage that a model can load `two-tree` via
  the `Skill` tool and that the person can type `/two-tree`; verify `/help`
  and `/skills` list it; run existing own-skill tests to ensure no
  hardcoded expectations break; add prompt tests for the new sentence and
  budgets/goldens.
- Run `gofmt -l`, `go vet`, and relevant `go test` on a gno.run droplet
  (never on this Mac), then full `tools/dev/remote-ci.sh` if available,
  and destroy the droplet after archiving results.

## 6. Verification scenarios (to run and record)

1. A model given an open-ended hard prompt (with `two-tree` in its skill
   list) loads the skill and produces the expected two-root frame plan in
   mem; test asserts the loaded text contains the leader/streamer procedure
   and real mem calls.
2. A person typing `/two-tree <problem>` gets the skill text in front of
   the model, as `/simplify` does.
3. `/skills` and `/help` list `two-tree` alongside `simplify`, `verify`,
   and switching it off with `skillOverrides` hides it (existing own-skill
   behavior).
4. Prompt budget tests pass with the updated memory text; goldens updated
   and reviewed; no other prompt behavior changes.
5. Full repository gofmt/vet/test run on the droplet is green.

## 7. Implementation status (2026-12-25, branch `studio/two-tree-search`)

Implemented as chosen (B + C):

- `internal/app/ownskills.go`: third built-in skill `two-tree` with the
  six-step leader/streamer procedure over real mem frames (`mem.Todo`,
  `.Push()`, `mem.Pop`, `mem.Leave`, `mem.Drop`, `mem.Think`).
- `internal/prompt/texts/memory.md` and `memory-full.md`: one discovery
  sentence in the memory part (38 tokens each): load `two-tree` for a
  difficult or open-ended problem whose approach is unclear.
- `internal/prompt/texts/about-skills.md`, `README.md`: three own skills,
  `simplify`, `verify`, `two-tree`.
- `internal/prompt/texts_test.go`: `budgetMemory` 1649 → 1687,
  `budgetMemoryFull` 1906 → 1944, `budgetSystem` 2700 → 2738, with the
  reason recorded beside them.
- Goldens updated (`system.golden`, `memory-full.golden`, `about.golden`)
  and the skill-list expectations in `internal/app` tests (`ownskills_test`,
  `skilldoctor_test`, `skills_test`, `skillswatch_test`, `run_test`) updated
  for three own skills.

Verification run on the devbox (`tools/dev/remote-ci.sh`, never on the
Studio): commit `940bc40e` (the implementation plus test updates) passed
`gofmt`, `go vet`, `go build ./...` and the full `go test` suite
(`go test -count=1 -timeout 30m` on all packages except internal/gnovm's
own suite), including `internal/app` (230.6 s) and `internal/prompt`
(1.7 s), `remote-ci-exit=0`. The earlier run on `f836c43e` failed only
`TestSkillOverridesBySlashSkills`; the fix in `940bc40e` turns `two-tree`
off in that test too. `93d2a2e6` is a one-word wording change in the skill
body; its full CI run is recorded in the commit's todo result.

Not done / left for the MacBook session: merging the branch into `main`,
and the Claude audit before push (the workbench Claude OAuth session is
expired; the push follows the repo's studio-branch rule).

