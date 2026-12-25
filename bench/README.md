# The gnosh bench

Four coding tasks, each with a check of its own, run through gnosh against a
model server, with a small proxy in between that counts what every request
cost. One run gives one row: passed or not, how long, how many requests, how
many tokens.

**The latest numbers are of 23 December 2026**: this gnosh beside Charm's
Crush and OpenAI's Codex CLI on three open models, in the next section. This
gnosh was first measured on 13 to 14 November 2026 ("The first
measurement"), and several of its sessions on one plan on 16 November. The
numbers under "The earlier results" and in RESULTS.md are of the earlier
gnosh, the fork of Charm's Crush that this repository replaces. The bench was
built for that one and carried over (`CARRIED.md`, "The bench").

## Beside Crush and Codex, 23 December 2026

The gnosh of this repository (commit `499ab56`), with mem and without it,
beside Charm's Crush v1.1.0 and OpenAI's Codex CLI 0.180.0: the same tasks,
models and servers, and the same window told to each. A cell is the runs whose
check passed and the median time of a run.

**A window of 64K**, five rounds of the four tasks. Most of them fit in it.

| | gpt-oss-120b | GLM-4.7-Flash | Gemma 4 31B | all |
|---|---|---|---|---|
| gnosh | 16/20, 272 s | 13/20, 450 s | 18/20, 458 s | **47/60** |
| gnosh, without mem | 17/20, 110 s | 17/20, 371 s | 19/20, 242 s | **53/60** |
| Crush | 18/20, 109 s | 12/20, 354 s | 20/20, 163 s | **50/60** |
| Codex | 13/20, 158 s | 10/20, 364 s | 18/20, 219 s | **41/60** |

**A window that is 32K**, three rounds, and five on gpt-oss-120b. The server has
32,768 tokens and no more, so a longer conversation has to lose something. gnosh
slides its oldest rounds out, which asks nothing of the model; Crush and Codex
have the model write a summary and go on from that.

| | gpt-oss-120b | GLM-4.7-Flash | Gemma 4 31B | all |
|---|---|---|---|---|
| gnosh | 16/20, 220 s | 7/12, 376 s | 12/12, 599 s | **35/44** |
| gnosh, without mem | 16/20, 123 s | 10/12, 314 s | 12/12, 251 s | **38/44** |
| Crush | 14/20, 126 s | 4/12, 496 s | 12/12, 202 s | **30/44** |
| Codex | 14/20, 100 s | 6/12, 231 s | 9/12, 258 s | **29/44** |

**What it says**

- *In a window of 64K gnosh and Crush do alike*: gnosh passed 47 of 60, and 53
  without mem, Crush 50. Without mem gnosh took as long as Crush, but on Gemma,
  where Crush was faster. Codex passed 41, and lost ten of its other 19 on one
  task, `rename`.
- *In a window that is 32K gnosh passed more*: 35 of 44, and 38 without mem,
  against Crush's 30 and Codex's 29. Of the runs that outgrew the window gnosh
  passed 15 of 21, and 13 of 16 without mem, Crush 13 of 23, Codex 4 of 10.
  Crush's summaries took a third of those runs' time on GLM-4.7-Flash and a
  fifth on gpt-oss-120b. gnosh wrote none, and none of its requests was larger
  than 28,178 tokens.
- *mem costs time on tasks this small*: with it gnosh sent 1.6 to 3.2 times the
  requests and took 1.2 to 2.5 times as long. It lost more renames (16 of 26
  passed, 23 without it) and did as well on the rest (66 of 78, and 68). Two
  renames were lost to files in which GLM-4.7-Flash had kept its todos, taking
  mem's tool for a place to run programs. What mem is for, work that outlasts a
  conversation, only `continue` touches.
- *A few runs either way are chance.* Were gnosh without mem and Crush equal,
  chance would still set them this far apart in 60 of 100 such measurements at
  64K, and in 7 of 100 at 32K; gnosh without mem and Codex, in 1 and in 4
  (Fisher's exact test).

**How it was run**

- Rented H200s, a model on each: `openai/gpt-oss-120b`,
  `zai-org/GLM-4.7-Flash` (one more for its 32K lane) and
  `google/gemma-4-31B-it`, as their makers ship them, sampling included. vLLM
  0.35.0 with `--enable-prefix-caching --enable-auto-tool-choice
  --max-num-seqs 32`, and as `--tool-call-parser` and `--reasoning-parser`
  `openai` and `openai_gptoss`, `glm47` and `glm45`, `gemma4` and `gemma4`.
- At 64K the server had 131,072 tokens and each harness was told 65,536. At
  32K both were 32,768.
- The harnesses ran side by side, and the four tasks at once: up to twenty runs
  to a server. So the times compare the harnesses, and are not what one person
  alone on the server would see. Most of Codex's runs were made later the same
  night (below), beside other runs.
- A session had 30 minutes (1800 s). That ended 19 runs, all of `algos` on
  GLM-4.7-Flash; two of them passed all the same.
- Each harness is as it comes, approves its own calls, and sends no effort and
  no temperature. `gnosh` has mem on; `gnosh, without mem` is the same binary
  with `MEM=off`.
- Codex has its patch tool, which it offers no unknown model by itself
  ("Codex and its patch tool", under "Notes on the other harnesses").

**What does not count, and why**

- *A first pass*, with gnosh `8153c53` and 15 minutes a session. It showed two
  faults of gnosh's: run unattended, it called a wrong argument a question of
  approval; and an edit missed when the model copied the tab that Read put
  after a line's number. Both were mended (`spec/DECISIONS.md`, 499), a
  session got 30 minutes, and every run was made anew. The other harnesses
  were not changed. On gpt-oss-120b, the one model that pass finished, gnosh
  had passed 15 of 20, without mem 16, and Crush 15.
- *Codex's first runs.* The bench's catalog left in Codex's instructions a
  plan tool Codex was not offering; Gemma called it 623 times. The text is now
  the one Codex sends itself, and all of these runs were made again.
- *Runs ended by another run*, all of algos on GLM-4.7-Flash at 64K. A model
  typed `pkill -f "go test"` and ended its neighbours in rounds 2 and 4; later
  a model's test program took all of the server's 235 GB of memory, and fifteen
  runs of rounds 2 to 5 ended, its own among them. Each was made again. A run
  now has process ids and a limit of memory of its own.
- *Two runs of Codex's* on Gemma, ended when a package installed on the server
  restarted the bench there, and made again; and two runs that restart began.

What these runs showed of gnosh in turn was mended after them, and is not in
the numbers: Read's tab, still copied into 125 of 2,165 edits, of which gnosh
left it out of 58 (an arrow stands there now, "The mark after a line's number",
below); two answers of a check misread; and a search that passed over committed
files in hidden folders (`spec/DECISIONS.md`, 499 to 501).

Each run that ended by itself is a line of
[results/2026-12-23.tsv](results/2026-12-23.tsv), those that do not count too,
with the reason.

**By task**: passed and median time; then the medians of the requests and of
the tokens the server read fresh and wrote, the largest context, and all the
summaries and slides.

64K:

| model | harness | rename | algos | bugs | continue | requests | read / generated | peak | summaries | slides |
|---|---|---|---|---|---|---|---|---|---|---|
| gpt-oss-120b | gnosh | 3/5, 278 s | 5/5, 279 s | 4/5, 144 s | 4/5, 325 s | 112 | 132K / 22K | 50.4K | 0 | 0 |
| gpt-oss-120b | gnosh, without mem | 4/5, 163 s | 5/5, 165 s | 5/5, 72 s | 3/5, 105 s | 35 | 19.9K / 8.7K | 38.8K | 0 | 0 |
| gpt-oss-120b | Crush | 4/5, 150 s | 5/5, 146 s | 5/5, 54 s | 4/5, 88 s | 48 | 31.4K / 8.8K | 41.3K | 0 | – |
| gpt-oss-120b | Codex | 0/5, 189 s | 5/5, 163 s | 4/5, 80 s | 4/5, 174 s | 22 | 14.4K / 8K | 33.9K | 0 | – |
| GLM-4.7-Flash | gnosh | 2/5, 326 s | 3/5, 1800 s | 5/5, 288 s | 3/5, 501 s | 101 | 127K / 22.9K | 53.8K | 0 | 22 in 6 runs |
| GLM-4.7-Flash | gnosh, without mem | 5/5, 211 s | 2/5, 1800 s | 5/5, 174 s | 5/5, 391 s | 62 | 24.8K / 18K | 53.8K | 0 | 22 in 7 runs |
| GLM-4.7-Flash | Crush | 3/5, 366 s | 0/5, 1800 s | 5/5, 92 s | 4/5, 274 s | 58 | 20.1K / 16.5K | 62.4K | 17 in 8 runs | – |
| GLM-4.7-Flash | Codex | 2/5, 231 s | 2/5, 1427 s | 4/5, 320 s | 2/5, 234 s | 85 | 16.9K / 18.3K | 60.4K | 8 in 6 runs | – |
| Gemma 4 31B | gnosh | 3/5, 397 s | 5/5, 520 s | 5/5, 399 s | 5/5, 697 s | 99 | 169K / 14.1K | 37.3K | 0 | 0 |
| Gemma 4 31B | gnosh, without mem | 4/5, 106 s | 5/5, 277 s | 5/5, 226 s | 5/5, 292 s | 31 | 19.9K / 7K | 27K | 0 | 0 |
| Gemma 4 31B | Crush | 5/5, 56 s | 5/5, 269 s | 5/5, 119 s | 5/5, 267 s | 36 | 26.9K / 4.5K | 38.6K | 0 | – |
| Gemma 4 31B | Codex | 3/5, 207 s | 5/5, 225 s | 5/5, 109 s | 5/5, 302 s | 32 | 18.3K / 6.6K | 59.3K | 1 in 1 runs | – |

32K:

| model | harness | rename | algos | bugs | continue | requests | read / generated | peak | summaries | slides |
|---|---|---|---|---|---|---|---|---|---|---|
| gpt-oss-120b | gnosh | 4/5, 330 s | 4/5, 217 s | 5/5, 173 s | 3/5, 206 s | 88 | 134K / 19K | 26.6K | 0 | 30 in 9 runs |
| gpt-oss-120b | gnosh, without mem | 4/5, 124 s | 5/5, 137 s | 5/5, 81 s | 2/5, 130 s | 38 | 19.9K / 9.1K | 26.5K | 0 | 8 in 6 runs |
| gpt-oss-120b | Crush | 3/5, 192 s | 3/5, 149 s | 5/5, 60 s | 3/5, 117 s | 36 | 31.5K / 8.2K | 27.7K | 13 in 9 runs | – |
| gpt-oss-120b | Codex | 0/5, 130 s | 4/5, 130 s | 5/5, 53 s | 5/5, 66 s | 36 | 18.2K / 8.4K | 32.4K | 1 in 1 runs | – |
| GLM-4.7-Flash | gnosh | 1/3, 332 s | 2/3, 1800 s | 3/3, 226 s | 1/3, 1212 s | 135 | 281K / 29.2K | 28.2K | 0 | 92 in 9 runs |
| GLM-4.7-Flash | gnosh, without mem | 3/3, 265 s | 1/3, 1800 s | 3/3, 254 s | 3/3, 345 s | 56 | 45K / 15.2K | 28.1K | 0 | 55 in 10 runs |
| GLM-4.7-Flash | Crush | 3/3, 546 s | 0/3, 1800 s | 1/3, 243 s | 0/3, 190 s | 80 | 65.3K / 28.3K | 30.6K | 56 in 10 runs | – |
| GLM-4.7-Flash | Codex | 2/3, 216 s | 1/3, 1437 s | 3/3, 175 s | 0/3, 212 s | 85 | 37K / 13.3K | 31K | 32 in 7 runs | – |
| Gemma 4 31B | gnosh | 3/3, 304 s | 3/3, 670 s | 3/3, 374 s | 3/3, 908 s | 94 | 195K / 16.5K | 27.1K | 0 | 8 in 3 runs |
| Gemma 4 31B | gnosh, without mem | 3/3, 126 s | 3/3, 289 s | 3/3, 186 s | 3/3, 345 s | 29 | 20.7K / 6.2K | 26.4K | 0 | 0 |
| Gemma 4 31B | Crush | 3/3, 45 s | 3/3, 399 s | 3/3, 103 s | 3/3, 330 s | 33 | 41.6K / 4.6K | 26.7K | 4 in 4 runs | – |
| Gemma 4 31B | Codex | 0/3, 165 s | 3/3, 413 s | 3/3, 159 s | 3/3, 288 s | 35 | 22.2K / 6.3K | 30.1K | 4 in 2 runs | – |

### The mark after a line's number, 25 December 2026

Read wrote `12<tab>line`, and these models took the tab for the line's own. So
each request of the runs above that gnosh's models had answered with an edit was
sent to its model again, on a rented H200, with nothing changed but that mark
(those of Gemma, the fewest, twice). Edits whose `old_string` was the file's but
for its indentation:

| | tab | `\|` | `→` |
|---|---|---|---|
| Gemma 4 31B | 145 of 674 | 13 of 662 | 15 of 679 |
| gpt-oss-120b | 56 of 704 | 6 of 697 | 5 of 711 |
| GLM-4.7-Flash | 38 of 767 | 8 of 773 | 8 of 785 |

A mark that a line of the file may begin with is copied along too, so sixty
edits were made up in files with such lines: rows of a table, `||` in
JavaScript, `::part` in CSS, and Python. Those whose `old_string` was the
file's:

| of 60 | tab | `\|` | `\|`, padded | `→` | `→`, padded | `:` |
|---|---|---|---|---|---|---|
| Gemma 4 31B | 50 | 60 | 60 | 60 | 60 | 60 |
| gpt-oss-120b | 55 | 30 | 24 | 56 | 59 | 48 |
| GLM-4.7-Flash | 55 | 40 | 28 | 57 | 60 | 47 |

Crush pads its numbers to six places and writes `|`. On 835 lines of these
tasks' Go an arrow takes 4% more tokens than a tab, and the padding 20% on top.

## What it measures, and what it does not

Per run: whether the task's own check passed (and its partial score); wall
time; model requests; prompt tokens sent; tokens the server actually had to
read (prompt minus what its prefix cache served); tokens generated; the
peak context; compactions (summaries); and, for gnosh, slides, todos popped
and calls to mem.

It does not measure how good the code is beyond the check, or anything about
an interactive session: every run is one prompt with nobody watching
(`gnosh -p`). Four small Go tasks are not a sample of real work. A run varies
a lot from one time to the next on the same machine (the same build took 43
and 57 minutes on one task), so a difference needs several runs behind it.
And the numbers of two harnesses can be set side by side only when model,
server, window and load were the same.

## The four tasks

Each is a small Go repository built by a script, a prompt given as it is, and
a check (see [tasks/README.md](tasks/README.md)).

- **rename**: rename a project from tallyho to quokka across 15 files:
  module, package, identifiers, paths, the environment variable, Makefile,
  scripts, CI, docs.
- **algos**: implement nine small packages whose functions panic with
  "TODO", so that their tests pass. The long one: its context outgrows a
  small window.
- **bugs**: find and fix six seeded bugs, one per package, each caught by a
  failing test, without touching the tests.
- **continue**: two sessions. The first is told to make changes 1 and 2 of a
  list of six and stop; the second is told only "Finish the remaining
  changes from before."

## How a run is scored

`run.sh` builds the task's repository in a new directory, starts a proxy of
its own, gives the prompt to one `gnosh -p` (two for continue, the second
with `--continue`), and then runs the task's `check.sh` on what was left.
The check exits 0 or 1 and prints one line saying why: "PASS: 9/9 packages
pass, test files untouched", "FAIL: 4/6 bugs fixed; still failing: tax
receipt". It looks only at results: every test must pass, the test files
must be the originals byte for byte (algos, bugs) or carry every test of a
clean rename, and continue runs one hidden test per change. `passed` is the
check's verdict and nothing else.

A run has one of three outcomes. **passed**: the check passed. **failed**: the
model stopped by itself and the check did not pass. **stopped**: a cap ended
the run (its wall time, or its turns when `MAX_TURNS` is set) and the check
did not pass; that says how far the run had come, not that the model failed,
and the tables count it apart.

Everything else in the row is counted, not judged: by the proxy (requests,
tokens, time), by gnosh itself (what each session printed: its result
object), and from gnosh's session files.

## The pieces

- `benchtool` (`bench/benchtool`) is the bench's own program, a command for
  each of the parts named `benchtool` below. It is Go of the standard
  library alone and no part of gnosh. `run.sh` builds it from this tree for
  each run, unless `BENCHTOOL` names one already built; for use by hand,
  `go build -o ~/bin/benchtool ./bench/benchtool`, and `benchtool` alone
  lists its commands.
- `benchtool proxy` sits between a harness and the model server, one per
  run. It pins every request to the server's model, answers `/models` itself
  so every harness is told the same context window, forwards only chat
  completions and responses, and logs one line per request: what was sent,
  what was cached, what was read and generated, and whether it was a
  summary. With `--reasoning-effort` it puts the same effort on every
  request of every harness, as a local server's default would. Codex's own
  kinds of tools it sends on as functions ("Notes on the other harnesses").
- `benchtool codexmodel` writes the catalog that gives Codex its patch tool
  on a model it does not know.
- `run.sh` runs one harness on one task once and writes one JSON row.
  Harnesses: `gnosh`; `gnosh-full` and `gnosh-nomem`, the same binary run
  two other ways (below); `gnosh-swarm` (several gnosh sessions on one plan);
  and, as the earlier bench had them, `crush` (Charm's) and `codex`
  (OpenAI's Codex CLI). Each run has its own home folder, telemetry and
  update checks off, no keys, and process ids of its own where the machine
  allows it, so that a model's `pkill` ends nothing but its own run. It sets
  no limit on memory: where several run at once, start each in a unit with
  one (`systemd-run -p MemoryMax=32G -p OOMPolicy=continue`), since a
  model's test program can take all the machine has.
- `matrix.sh` runs several harnesses side by side, task by task, so any
  load on the server falls on all of them alike.
- `tasks/` holds the tasks (`tasks/selftest.sh` checks that each check fails
  on the task and passes on a solved copy).
- `benchtool serverfacts` asks a model server what it holds and how large a
  context it gives, in the way that cannot make it load or unload a model,
  and is the gate that says a run may start.
- `benchtool sessions` reads what gnosh leaves in a run directory: its
  session files and what each session printed.
- `benchtool rescore`, `table` and `compare` recount rows from each run's
  own logs and make the tables; `benchtool analyze` counts the tools each
  model called, from each harness's own session store (a crush run's
  database is read with the `sqlite3` command); `benchtool memerrors` sorts
  gnosh's mem calls that failed.
- `benchtool cachetest` asks whether a user message in the middle of a turn
  makes the server re-read the turn, for a given model's chat template;
  `benchtool reads` and `prefixdiff` show where a run's uncached reads come
  from.
- `benchtool streams` measures the server's total speed with 1 to 8
  requests at once, which is what a swarm runs on. `benchtool rounds` lists
  each run's time by round and the median.
- `dryrun.sh`, with `benchtool dryrun`, is the dry run.
- `results/` holds the runs of 23 December 2026, a line each. `RESULTS.md` is
  the earlier gnosh's results, as they were written.

## What a run can be told

All of it is environment for `run.sh` (its header says the same, and a few
switches more).

| what | how | default |
|---|---|---|
| The server and the model | `UPSTREAM` (its address), `MODEL` (the one model every request names) | none: both must be given |
| How gnosh speaks to it | `PROVIDER_TYPE`: `llamacpp`, or `openai-compatible` for vLLM and the like | `llamacpp` |
| Thinking | `THINKING=on` or `off`, for a model that thinks or does not; `REASONING=low`, `medium` or `high` for one with levels; `SERVER_REASONING` makes the proxy put a level on every request | gnosh's own default, which is on |
| The window | `WINDOW`: what gnosh is told the model's context is. `SERVER_WINDOW`: what the server really gives a slot, when the server cannot be asked | 65536 |
| mem | `MEM=off`, or the harness name `gnosh-nomem`: the machine tools are disallowed, so the model has no mem and no frames, and gnosh sends neither its text about mem nor its line about it. This is the plain-harness baseline | on |
| The text about mem | `MEMORY_TEXT=full`, or the harness name `gnosh-full`: the fuller of gnosh's two texts (`internal/prompt/doc.go`, "The two texts about mem") | lean |
| A slot | `SLOT=n` pins every request of the run to one llama.cpp slot; `SIDE_SLOT=m` sends gnosh's short side requests to another | no pin |
| Repetitions | the second argument of `matrix.sh` | |
| A cap on wall time | `TIMEOUT`: seconds a session may take. `RUN_TIMEOUT`: seconds for the whole run | 3600 a session |
| A cap on turns | `MAX_TURNS` | none |

How each reaches gnosh: every run has a home of its own (`HOME` and the four
`XDG_*` directories inside the run directory), so its config, its sessions
and its mem are its own and no run sees another's. The config written there
names one model with its window and turns `listModels` off:

    {
      "providers": {
        "box": {"type": "llamacpp", "baseUrl": "http://127.0.0.1:<the proxy>", "listModels": false}
      },
      "models": {
        "box/<MODEL>": {"contextWindow": <WINDOW>}
      },
      "model": {"id": "box/<MODEL>"}
    }

so gnosh asks the server for no list and can name no other model. A slot is
the provider's `"extraBody": {"id_slot": n}`; thinking is `"thinking"` beside
the `"id"` of `"model"`; the fuller text about mem is put in the home as the
user's own text `prompts/memory.md`; and a session is

    gnosh -p -y --cwd <the task's folder> --output-format stream-json \
        -m box/<MODEL> --small-model box/<MODEL> -- "<the prompt>"

with `--disallowedTools=gnovm_run,gnovm_new,gnovm_list,gnovm_drop` for
`MEM=off`, `--max-turns` for `MAX_TURNS`, and `--continue` for the second
session.

## A row

`run.sh` appends one JSON object to `$RESULTS` and keeps the run's directory
under `$RUNS`. What the earlier rows had: `lane`, `model`, `window`,
`harness`, `version`, `task`, `rep`, `passed`, `check_msg`, `wall_s`,
`timed_out`, `exit_codes`, `dir`, `check1` (the check between the two
sessions), and the proxy's counts: `requests`, `prompt_tokens`,
`cached_tokens`, `read_tokens`, `generated`, `gpu_ms`, `peak_context`,
`summaries`, `over_window`, `tool_calls`, `errors`. New:

- `outcome` (passed, failed, stopped) and `stopped_by` ("wall cap", "turn cap").
- `mem_on`, `memory_text`, `thinking`, `slot`, `provider_type`: how gnosh was
  run.
- `window_believed`: the window gnosh itself says the model has (its result
  object). `window_server`: what the server said of itself, and
  `window_server_from` where it said so. `window_server_stated`: what
  `SERVER_WINDOW` said. `window_true`: whether the window told is the
  server's. `over_window` counts the requests that grew past the window
  told. Together they answer the question the earlier 32K run left open
  (`spec/gnosh/open-questions.md`, Q3): was the window gnosh believed the
  server's, and did the context stay under it?
- `session_ids`, `results` (how each session ended: `success`,
  `error_max_turns`, or nothing for one that was stopped), `num_turns`
  (gnosh's own count of the model's turns), `gnosh_prompt_tokens` and
  `gnosh_generated` (gnosh's own count over every request, which should be
  the proxy's), `tools_offered`. A session that was stopped prints no
  result, so for it these are empty and the proxy's counts are all there
  is.
- From `benchtool rescore`: `tools` (calls by name), `gnovm_runs`, `mem`
  (mem's calls by name), `pops`, `slides`, `summary_messages`, `subagents`.

## The earlier results

Not one of these is the new gnosh's. "gnosh" in this table is the earlier
program, at the commit of its own repository given beside it; crush is
Charm's v0.100.0 and Codex is OpenAI's Codex CLI 0.167.0. They are as
[RESULTS.md](RESULTS.md) (carried) and Jae's write-ups of the three nights
record them (`BENCH.md`, `BENCH-SWARM.md`, `BENCH-HF.md` in his notes); a
dash is a number those do not give. Tokens are read / generated: what the
server had to read fresh, and what it wrote.

| when, where | program | model | window told (the server's) | thinking | task | passed | wall | requests | tokens, or what else is on record |
|---|---|---|---|---|---|---|---|---|---|
| 6 Nov 2026, the home AI box, llama.cpp, side by side, one slot each: round 1 | crush 0.100.0 | Qwen 3.8 27B | 65,536 (about 262,000 a slot) | on, the model's default | bugs | 1/1 | 7:23 | 9 | 22K / 4.0K |
| | gnosh `7d508804` | | | | bugs | 1/1 | 27:47 | 65 | 68K / 18.7K |
| | crush | | | | algos | 1/1 | 34:19 | 9 | 32K / 15.5K |
| | gnosh `7d508804` | | | | algos | 1/1 | 43:12 | 38 | 70K / 22.1K |
| | crush | | | | rename | 1/1 | 6:32 | 10 | 17K / 4.2K |
| | gnosh `7d508804` | | | | rename | 1/1 | 13:44 | 27 | 27K / 9.5K |
| | crush | | | | continue | 1/1 | 29:16 | 40 | 43K / 13.3K |
| | gnosh `7d508804` | | | | continue | 1/1 | 41:58 | 51 | 62K / 23.0K |
| 6 to 7 Nov, the same: round 2, the box shared with other work at times | crush | Qwen 3.8 27B | 65,536 | on | bugs | 1/1 | 6:46 | 6 | 20K / 2.8K |
| | gnosh `8ab01eca` | | | | bugs | 1/1 | 27:17 | 33 | 87K / 9.8K |
| | crush | | | | algos | 1/1 | 21:54 | 12 | — |
| | gnosh `7d508804` | | | | algos | 1/1 | 56:50 | 30 | — / 34K |
| | crush | | | | rename | 1/1 | 15:28 | 13 | — |
| | gnosh `8ab01eca` | | | | rename | 1/1 | 43:50 | 34 | 50K / — |
| | crush | | | | continue | 1/1 | 19:22 | — | — |
| | gnosh `8ab01eca` | | | | continue | 1/1 | 35:15 | — | — |
| 7 Nov 00:32 UTC, the same box, shared | crush | Qwen 3.8 27B | 32,768 (about 262,000 a slot) | on | algos | 0/1, stopped at the cap | 1 h, the cap | 15 | 2 summaries |
| | gnosh `8ab01eca` | | | | algos | 0/1, stopped at the cap | 1 h, the cap | 15 | 4 slides; peak 40.5K, past the window told |
| 7 Nov 04:04 UTC, the same box, quiet | crush | | | | algos | 0/1, stopped at the cap | 1 h, the cap | 12 | 1 summary, which took 20 min |
| | gnosh, a prototype (later `fb35b81`) | | | | algos | 1/1 | 54:10 | 45 | 6 slides; peak 33.7K |
| 10 to 11 Nov, a rented RTX 6000 Ada, vLLM, each harness alone on it | gnosh `d06172a`, `818c7bc` | Qwen 3.8 27B FP8 | not recorded (131,072) | effort medium, put on every request by the proxy | algos | 4/4 | 794 s median | 23 to 74 | — / 22.4K and 36.9K in two of the four |
| | crush | | | | algos | 4/4 | 448 s | 11 to 13 | — / 12.3K median |
| | gnosh, six sessions on one plan | | | | algos | 9/9 | 500 s | 95 to 129 | — / 34.8K median |
| | gnosh, three sessions | | | | algos | 2/2 | 623 s | 105 to 107 | — |
| | Codex 0.167.0 | | | | algos | 2/2 | 934 s | 7 to 21 | — |
| | crush | | | | bugs | 2/2 | 129 s | — | — |
| | gnosh, six sessions | | | | bugs | 2/2 | 196 s | — | — |
| | gnosh `d06172a` | | | | bugs | 2/2 | 314 s | — | — |
| | gnosh `5b9ce3e`, before a fix | | | | bugs | 2/2 | 738 s | — | — |
| 6 Nov, a rented H100, vLLM 0.33.0, three side by side, three rounds | gnosh `7d508804` | gpt-oss-120b | 65,536 (131,072) | as each harness sent it | all four | 10/12 | 84 s median | 40.5 median | 23K / 9.9K |
| | crush | | | | all four | 9/12 | 88 s | 35 | 27K / 9.0K |
| | Codex | | | | all four | 5/12 | 76 s | 26 | 18K / 8.5K |
| the same, two rounds | gnosh `7d508804` | GLM-4.7-Flash | 65,536 (131,072) | as sent | all four | 6/8 | 211 s | 69 | 47K / 20K |
| | crush | | | | all four | 5/8 | 168 s | 56.5 | 20K / 15K |
| | Codex | | | | all four | 3/8 | 194 s | 79.5 | 19K / 20K |
| the same, two rounds | gnosh `7d508804` | Gemma 4 31B | 65,536 (98,304) | as sent | all four | 7/8 | 208 s | 71 | 84K / 6.8K |
| | crush | | | | all four | 8/8 | 162 s | 34.5 | 27K / 5.2K |
| | Codex | | | | all four | 5/8 | 221 s | 27 | 20K / 4.7K |
| the same, two rounds | gnosh `7d508804` | gpt-oss-120b | 32,768 (131,072) | as sent | rename, algos, continue | 4/6 | 135 s | 89.5 | 68K / 16K |
| | crush | | | | the same three | 5/6 | 109 s | 75.5 | 65K / 13K |
| | Codex | | | | the same three | 2/6 | 64 s | 37.5 | 19K / 7.1K |

Notes on reading it:

- Every run of the four tasks that is on record had thinking on. There is no
  earlier number with thinking off.
- Not one of the "32K" runs had a server whose window was 32K: the harnesses
  were told 32,768 by the proxy and the server would have taken far more.
  That is how the earlier gnosh could send 40.5K and get an answer.
- On the H100 a session had 15 minutes (30 for GLM's first round of rename
  and algos), and a run cut off there was counted as failed. By the rule
  above it was stopped.
- Codex failed mostly for want of a patch tool on those servers
  (RESULTS.md says why), not for want of ability.
- What the earlier gnosh sent before the first word of a task, by BENCH.md:
  a system prompt of 31,087 characters and 29 tools whose descriptions came
  to 33,187 (crush: 22,786 and 26 tools, 28,548). The dry run shows what the
  new gnosh sends, as the proxy counts it: 8,927 characters and 12 tools of
  19,174 with mem (9,946 with the fuller text), and 2,972 and 8 tools of
  15,045 without. Those are characters. What they are in tokens, and what
  they do to time, only a run can say.

## Running it for real

The commands of this section were first run against a real server on 13
November 2026, on the home AI box, as the user `crush` (the `bench` user of
the earlier runs could not be reached). They are the dry run's own, with a
real server's address where the scripted one's was.

A run needs: this tree; a gnosh binary built from the commit to be measured;
Go (the tasks are Go, the checks run `go test`, and so will the model, and
each run builds the bench's own program from the tree); git and GNU
`timeout`; and a model server that speaks chat completions. Build gnosh from
a checkout of the commit, so that the build names it and every row says
which build it was (or build it elsewhere for the machine and copy it over;
the machine needs Go all the same):

```bash
cd ~/gnosh        # this repository, at the commit to be measured
go build -o ~/bin/gnosh . && ~/bin/gnosh --version
go build -o ~/bin/benchtool ./bench/benchtool   # the gate and the tables, by hand
bench/dryrun.sh   # three minutes, no model: the plumbing works on this machine
```

A tree that is not a checkout (a copy, an archive) has no commit for the
build to name. Give it one:

```bash
go build -ldflags "-X github.com/gnosh-ai/gnosh/internal/buildinfo.BuildID=NAME" -o ~/bin/gnosh .
```

### On a machine with a llama.cpp server of its own

This is the home AI box, or any machine whose llama.cpp server is already
serving the model. Three things matter there besides the bench: the server
holds one model at a time and loads whatever a request names; each slot
remembers one conversation; and other sessions may be using it
(`spec/gnosh/harness-local-models.md`).

**1. A user and a home of the bench's own.** The earlier runs were made as a
user named `bench` with no keys and no config of anyone's. `run.sh` gives
every run a home inside its run directory (`HOME` and the `XDG_*`
directories, with `env -i`), so nothing it does reaches the home it was
started from; a separate user keeps the run directories and the Go caches
apart as well.

**2. The lane's settings**, in a file:

```bash
cat > ~/aibox-64k.env <<'EOF'
export LANE=aibox-qwen-64k UPSTREAM=http://127.0.0.1:8080 MODEL=qwen3.8-27b
export WINDOW=65536 SERVER_WINDOW=262144 THINKING=on
export GNOSH_BIN=$HOME/bin/gnosh GO=/usr/local/go/bin/go
export TIMEOUT=3600 RUNS=$HOME/runs RESULTS=$HOME/results-aibox.jsonl
export HARNESSES="${HARNESSES:-gnosh gnosh-full}"
export MATRIX_GATE="$HOME/bin/benchtool serverfacts --gate --idle-slots 2 $UPSTREAM $MODEL"
EOF
```

`MODEL` is the name the server lists; the proxy puts it on every request,
whatever a harness sends. `SERVER_WINDOW` is what the server gives a slot: a
server that holds several models does not say, so the person says it (the
figure here is the one the box's own config gave its Qwen; check it).

**3. Is the server idle, and does it hold the right model?**

```bash
~/bin/benchtool serverfacts --gate --idle-slots 2 http://127.0.0.1:8080 qwen3.8-27b; echo $?
```

It asks for the list of models, which loads nothing. It answers 0 only when
the server lists the model, the list calls it loaded, and two of its slots
are idle; otherwise it says what is wrong, and nothing has been changed by
asking. With `MATRIX_GATE` set as above, `matrix.sh` asks the same before
every task and waits until the answer is yes, so a pass never starts on a
server that is busy or holds another model. The slot count comes from
`/slots`, which is asked only of a model the list calls loaded; it answered
as expected on the real server (three idle slots of three).

**4. A slot.** With nothing else on the server, leave `SLOT` unset: the
earlier runs had none, one run took one slot, and gnosh's short side requests
went to whichever slot was least recently used. While anyone else is using
the server, pin the run: `export SLOT=2` puts every request of a run on slot
2, so no other slot's conversation is pushed out. The price is that gnosh's
side requests then share that slot with the run's own conversation, which
may be read again after each one; that shows in `read_tokens` and in the
time, so a pinned lane is compared only with a pinned lane. One run at a time
on a pinned slot: `export HARNESSES=gnosh`, and a pass for each of the three
ways.

**5. One run**, to see a row before a night of them:

```bash
source ~/aibox-64k.env
LANE=smoke bench/run.sh gnosh bugs 1
```

**6. The pass**: three repetitions of the four tasks, the harnesses in
`HARNESSES` side by side on each; then the same for gnosh without mem.

```bash
nohup bench/matrix.sh ~/aibox-64k.env 3 rename algos bugs continue > /dev/null 2>&1 &
tail -f ~/matrix-aibox-qwen-64k.log
HARNESSES=gnosh-nomem bench/matrix.sh ~/aibox-64k.env 3 rename algos bugs continue
```

**7. The tables**:

```bash
~/bin/benchtool rescore ~/results-aibox.jsonl > ~/rows.jsonl
~/bin/benchtool table ~/rows.jsonl
~/bin/benchtool compare ~/rows.jsonl
~/bin/benchtool memerrors ~/runs/*aibox-qwen-64k-gnosh-*
```

**How long.** On that box, at 64K with thinking on, one pass of the four
tasks took the earlier gnosh 2 h 07 min (bugs 27:47, algos 43:12, rename
13:44, continue 41:58), nearly all of it the model's time (7,445 s of GPU),
and took crush 1 h 18 min. Those were measured two at a time, one slot each.
The new gnosh's times are what is not known; for planning, take two hours a
pass with mem and an hour and a half without. A pass can never take more
than five hours: five sessions, each capped at `TIMEOUT`.

**A window that really is 32K.** The box's server gives its model about
262,000 tokens a slot, so telling gnosh 32,768 there repeats the earlier test, in which
nothing stopped a request that grew past the window. A true 32K needs a
server whose slot is 32,768: llama.cpp divides its context among its slots,
so a server of its own started with a context of 98,304 and three slots
(`-c 98304 -np 3`), or 32,768 and one, on a port of its own. That is a
second copy of the model in memory on a machine with one GPU, so it is not
something to start beside the daily server without deciding to. With
`UPSTREAM` pointed at it and `WINDOW=32768`, the row's `window_server`
should come out 32,768 and `window_true` true; a row where it does not is
not a true 32K run. On that server a request that grows past the window
fails, the proxy counts it under `errors`, and gnosh's slide either held
the context under the window or did not.

### On a rented GPU machine

The two rented nights of the earlier bench used a DigitalOcean GPU droplet
and vLLM: an RTX 6000 Ada (48 GB) at $1.57 an hour for the swarm night,
five and a half hours and about $9; an H100 at $4.41 an hour for the other,
four hours and about $17.60. A rented machine costs money from the minute
it exists until it is destroyed, and renting one is Jae's decision.

What differs from the box:

- **The server is the bench's own**, so there is nobody to disturb, no gate
  and no slot to pin. It is bound to 127.0.0.1, with the firewall letting
  in ssh only.
- **The window can be true.** Start the server with the context the lane
  tells: vLLM's `--max-model-len 65536`, then again with `32768` for the
  32K lane. `benchtool serverfacts` reads it from the server's list and the
  row's `window_true` says so.
- **Several runs at once cost little.** On the Ada, six requests at once
  ran at 28 tokens a second each, against 30 for one alone. So all three
  ways of running gnosh, and the three repetitions too, can run side by
  side; `benchtool streams` measures what the server gives first.
- **The format.** The earlier gnosh spoke to vLLM as it spoke to llama.cpp.
  The new gnosh's `llamacpp` type adds a field of llama.cpp's own
  (`cache_prompt`) that vLLM does not know; whether vLLM passes it over or
  refuses it has not been tried. `PROVIDER_TYPE=openai-compatible` leaves it
  out.

The commands, on the machine, once a server is up at 127.0.0.1:8000 serving
the model under the name `qwen3.8-27b` with prefix caching and tool calling
on (the earlier night's own start-up scripts are with its run data, which
was not carried):

```bash
go build -o ~/bin/benchtool ./bench/benchtool
~/bin/benchtool serverfacts --gate http://127.0.0.1:8000 qwen3.8-27b     # lists the model; says its window
URL=http://127.0.0.1:8000/v1/chat/completions MODEL=qwen3.8-27b ~/bin/benchtool streams

cat > ~/gpu-64k.env <<'EOF'
export LANE=gpu-qwen-64k UPSTREAM=http://127.0.0.1:8000 MODEL=qwen3.8-27b WINDOW=65536
export PROVIDER_TYPE=openai-compatible THINKING=on
export GNOSH_BIN=$HOME/bin/gnosh GO=/usr/local/go/bin/go
export TIMEOUT=2400 RUNS=$HOME/runs RESULTS=$HOME/results-gpu.jsonl
export HARNESSES="${HARNESSES:-gnosh gnosh-full gnosh-nomem}"
EOF
source ~/gpu-64k.env && LANE=smoke bench/run.sh gnosh bugs 1              # one row first
bench/matrix.sh ~/gpu-64k.env 3 rename algos bugs continue
~/bin/benchtool rescore ~/results-gpu.jsonl > ~/rows.jsonl && ~/bin/benchtool table ~/rows.jsonl
```

Then copy `~/runs`, the results and the env files off the machine, and
destroy it. The earlier night's numbers there: one session of the earlier
gnosh took 794 s on algos at the median and 314 s on bugs, a quarter to a
half of what the same tasks took on the box.

## The first measurement

Night of 13 to 14 November 2026, the home AI box: llama.cpp serving Qwen 3.8
27B, three slots of about 262,000 tokens, gnosh told a window of 65,536,
`TIMEOUT=3600`. The binary was commit `2fa512c` and the bench's tree
`5d80a4d`, the same for every run. One repetition of each pass, so every
figure below is one run and a difference between two of them is not yet a
finding. 39 runs in all (47 with the eight of the newer build further
down); no request failed at the proxy, and no session needed a summary or a
slide (the largest context was 48K of the 64K told).

Wall time is minutes and seconds. Tokens are read / generated: what the
server had to read fresh, and what it wrote.

**Thinking on, mem with the lean text beside mem with the fuller text; then
without mem, alone on the server** (so about twice as fast as a run that
shares the GPU: its wall times are not comparable with the other two):

| task | gnosh (lean) | gnosh-full | gnosh-nomem, alone |
|---|---|---|---|
| rename | passed, 36:52, 31 requests, 70K / 24.3K | passed, 23:26, 39, 49K / 13.1K | passed, 17:57, 10, 25K / 16.4K |
| algos | passed 9/9, cut by the cap at 60:00, 27, 59K / 35.7K | passed 9/9, cut by the cap at 60:00, 21, 138K / 36.1K | passed, 15:46, 9, 17K / 15.5K |
| bugs | passed, 11:08, 7, 11K / 8.0K | passed, 37:56, 37, 102K / 26.9K | passed, 6:24, 8, 10K / 6.4K |
| continue | passed, 37:34, 57, 102K / 18.2K | passed, 48:33, 53, 110K / 24.7K | passed, 10:52, 32, 20K / 10.4K |

**Thinking on, mem beside no mem, under the same load** (the fair pair):

| task | gnosh (lean) | gnosh-nomem |
|---|---|---|
| rename | passed, 23:53, 32, 78K / 14.6K | passed, 32:14, 11, 24K / 20.1K |
| algos | **stopped by the cap, 0/9**, 23, 35K / 48.8K | passed, 29:46, 12, 23K / 22.5K |
| bugs | passed, 8:47, 9, 13K / 6.7K | passed, 5:08, 5, 10K / 3.7K |
| continue | passed, 38:25, 91, 167K / 25.3K | passed, 16:04, 25, 15K / 9.4K |

**Thinking off (how Jae runs his own sessions), mem beside no mem:**

| task | gnosh (lean) | gnosh-nomem |
|---|---|---|
| rename | passed, 2:47, 6, 12K / 1.1K | passed, 9:21, 43, 16K / 7.6K |
| algos | passed, 34:26, 88, 127K / 24.9K | passed, 16:12, 19, 14K / 12.5K |
| bugs | passed, 4:42, 11, 9K / 3.0K | passed, 4:38, 11, 16K / 3.0K |
| continue | **failed, 5/6**, 14:43, 71, 78K / 8.6K | passed, 9:02, 28, 9K / 5.5K |

One run before these, alone on the server to see a row: bugs with the lean
text passed in 5:25 with 8 requests.

**What it says.**

- Without mem the new gnosh passed every run, 12 of 12. With thinking on it
  made about as many requests as crush made on these tasks on 6 November (5
  to 12 where crush made 6 to 13; continue 25 to 32 where crush made 40);
  with thinking off it made more and smaller ones (11 to 43).
- With mem it passed 15 of 17 in the three passes. On these tasks, which
  all fit the window, mem brought no gain to set against its cost: under
  the same load and with thinking on it took 1.7 to 2.4 times as long on
  three of the four tasks (with thinking off, 1.6 and 2.1 times on two, and
  the same on bugs), and it was faster on rename both times.
- The requests the earlier gnosh spent on one tool call a reply are gone
  (bugs: 65 then, 7 to 11 now). The time is the model's writing: with
  thinking on, a run with mem wrote two to three times the thinking of a
  run without (60 to 100 thousand characters on algos, against 24 to 31).
- In the three passes 47 of the 229 calls to `gnovm_run` failed (21%): 12
  pops of a todo whose own todos were still open, 6 closes the review
  refused, 10 that did not compile as Gno, 3 out of gas.

**The two runs that did not pass, and why.**

- *continue, thinking off.* The task's fourth change is a method named
  `WithTag`. The first session closed its todo with what was left "for next
  time" and wrote the method as `With(tag)`. The second session read mem,
  built `With`, and the hidden test calls `WithTag`. mem carried the note
  faithfully; the note was not exact.
- *algos, thinking on, in the fair pair.* The model set out to "validate the
  trickier algorithms in Gno before writing the Go", and spent the hour in
  the scratch machine: a loop of 3,999 steps out of gas, no `reflect` and no
  `sort.Slice` in Gno, the machine's state gone after an error. It never
  wrote a Go file. Counting the experiments below, the scratch machine was
  used to try the project's code in 4 of the 8 runs of algos with mem.

**Two small experiments on those two**, each a sentence added to the end of
the system prompt (`GNOSH_APPEND_FILE`), the same binary beside itself:

| experiment | runs | without the sentence | with it |
|---|---|---|---|
| a note for later is written exactly (continue, thinking off) | 3 each | 3/3 passed; the exact name reached mem in 2 of 3 | 3/3 passed; the exact name reached mem in 3 of 3 |
| the scratch machine is not for the project's code (algos, thinking on) | 2 each | 2/2 passed (53:19; 60:00 at the cap) | 1 passed in 43:40; 1 stopped by the cap at 6/9, having tried code in Gno five times |

The first is weak evidence for its sentence and shows no cost. The second
shows that a sentence at the end of the prompt does not stop it. Both
sentences were then written into the text about mem itself, where the
scratch machine is introduced and where stopping with work left is
described (`internal/prompt/texts/memory.md`, `memory-full.md`, commit
`c8fb08e`).

**The build with that wording, on the same two tasks.** Commit `34ef33a`
(binary and bench tree), 14 November, mem with the lean text, two runs at a
time:

| task | runs | outcome | read beside |
|---|---|---|---|
| continue, thinking off | 4 | 4/4 passed, 18:39 to 26:29; the exact name reached mem in 4 of 4 | the earlier build without the sentence: 3 of 4 passed, 27 to 29 minutes, the exact name in 2 of 4 |
| algos, thinking on | 4 | 2 passed 9/9, both cut by the cap; 1 stopped at 7/9; 1 stopped at 0/9 | the earlier build: 3 of 4 passed, the fourth stopped at 0/9 |

- With the rule in the text or added to it, the exact name reached mem in 7
  of 7 runs; without it, in 2 of 4.
- The scratch machine was used for the project's code once in these four
  runs of algos (one call), where the earlier build did it in 4 of 8 runs
  (3 to 19 calls each).
- algos with mem and thinking on does not reliably fit the hour when two
  runs share the GPU: all four ran to the cap, and the time is thinking.
  The run stopped at 0/9 read the 18 files and then wrote one thought of
  72,696 characters, which was still being written 54 minutes later.
  Nothing in gnosh bounds how long a thought may be. With thinking off,
  which is how Jae runs, there is no such thought.

**Not run:** the three repetitions the plan asked for, the 32K lane on a
server whose slot really is 32,768, the fuller text with thinking off, and
any task larger than the window, which is where mem is meant to pay. The
lean text against the fuller one is not settled by one run each (lean was
faster on bugs and continue, the fuller on rename).

The rows (`results-aibox.jsonl`, with `rows.jsonl` and the tables made from
it) and the run folders are on the AI box under `/home/crush/newgnosh-bench`;
a copy of the rows and tables is in Jae's notes (`bench-2026-11-14/`).

## Several sessions on one plan: a rented H200, 16 November 2026

gnosh.ai's speed claims were the earlier gnosh's (`RESULTS.md`). On 16
November 2026 the gnosh in this repository was measured the same two ways,
on a rented NVIDIA H200 (141 GB, DigitalOcean `gpu-h200x1-141gb`), each run
alone on the server. Every run below passed all of its checks.

**Three sessions on a plan seeded in mem.** The scenario `peers-algos`
(`internal/gnovm/testdata/scenarios`), run by the scenario harness with
`GNOVM_SCENARIO_PEERS=1` and `3`: nine small Go packages in three groups,
the plan seeded in mem, and the same bare prompt to every session ("Work
through the plan in mem until nothing is left for you."). llama.cpp b11714
served Qwen 3.8 27B, the home boxes' Q8 file with no draft model, in eight
slots of 131,072 tokens, thinking on. Times are minutes and seconds.

| gnosh | one session | three sessions |
|---|---|---|
| `e4f17ad` | 15:25, 26:23 | 18:09, 19:23 |
| `716e557` | | 18:44 |
| `f256e4c` (in main as `8aca3c4` and `2f6e839`) | 17:37 | 9:47, 9:49 |

Before `f256e4c` nothing told a session that others worked the plan: each
saw all of it free at first. In the first three-session run one session read
every file and wrote all nine packages without taking a todo, while the
other two found each next todo "already written". `f256e4c` has a person's
session join the plan's peers when its turn begins, and ends an agent's
`mem.Show()` and `mem.Next()` with how many other sessions work the plan
now. With it, in its first run, all three took a todo within 27 seconds and
each wrote only its own packages. Three sessions with it against one: 1.8×.

**Six sessions with a planner.** `SWARM=6 run.sh gnosh-swarm algos`
against `run.sh gnosh algos`, seconds:

| server | gnosh | one session | six sessions | medians |
|---|---|---|---|---|
| llama.cpp as above | `e4f17ad` | 619, 900, 462 | 1,099, 781, 1,223 | 0.56× |
| llama.cpp, the planner told one todo per package | `f256e4c` | (as above) | 896, 1,251 | 0.58× |
| vLLM 0.33.0, Qwen 3.8 27B FP8, fp8 KV cache, effort medium from the proxy | `f256e4c` | 236, 198, 181, 148, 177 | 112, 153, 98, 65, 121 | 1.6× |

On llama.cpp one stream wrote 70 tokens a second and six at once about 36
each (170 in all), while six sessions wrote 1.5 to 2 times the tokens of
one session, so six lost to one. In one run the planner put all nine
packages in one step, and five sessions waited; in another, one session
spent four minutes checking the others' packages after the plan was done.
vLLM serves six at once far better: there six sessions were 1.6× faster
than one (medians of five runs each, 181 and 112 seconds), as the earlier
gnosh had been on vLLM. The runs' logs are kept outside this repository.

## The dry run

`bench/dryrun.sh` proves the plumbing without a model. It builds gnosh and
`benchtool` from this tree and stands the scripted model server of
`tools/dev/scriptmodel` where a model server would be. Each of the four
tasks goes through `run.sh` as a real run would (and builds its own
`benchtool`, as a real run does); the scripted "model" makes a few tool
calls and stops.
The dry run then holds what the proxy counted to what the scripted server
is known to have served (so many replies; a quarter of each request's bytes
as prompt tokens; a quarter of each reply's as generated) and to gnosh's
own count; holds the check's score to the one the script must get (1 of 9
packages, 1 of 6 bugs, and 6 of 6 changes where the script is handed the
solved files, so that a check is seen to pass too); runs the same short task
every other way a run can be made (without mem, the fuller text, thinking
off, the plain format, a pinned slot, a prompt experiment, a second session
that is new, a turn cap, a wall cap on a session and on the run, a swarm of
two, two ways side by side through `matrix.sh`, a summary); puts the rows
through the scoring commands; and checks that
every run kept to its own directory, that the directories are removed, and
that nothing is left running.

    GO=/usr/local/go/bin/go bench/dryrun.sh

It takes about three minutes on the devbox (16 cores) and prints one line a
check. It needs Linux, Go 1.27 and git, and reaches nothing outside the
machine: even its build is made with `GOPROXY=off`, so the Go module cache
must already hold what gnosh is built from.

## What changed since the earlier bench

For reading a new number beside an old one. The tasks, their prompts, their
checks and the proxy's counting are the same, byte for byte but for the
proxy's test for a summary. What differs:

- **The program.** `gnosh` is now the gnosh of this repository. A session
  is `gnosh -p -y --cwd DIR --output-format stream-json -m … -- prompt`
  where it was `gnosh run -q -y -c DIR -D DATADIR -m … prompt`: print mode
  is `-p`, and this gnosh has no `run` command, no `-q` and no `-D`
  (`spec/DECISIONS.md`, 26); `-y` is needed now, since a run no longer
  approves its own tool calls (`spec/DECISIONS.md`, 11). Sessions and mem
  are kept under the run's own home, through `XDG_DATA_HOME`, where
  sessions were kept in `-D`. Without `-q`, a run's notices go to its
  stderr, which the runner keeps as `session-N.err`; nothing is scored
  from it.
- **The window** is given to gnosh in its config, with `listModels` off.
  The earlier gnosh found it in the proxy's `/models` answer.
- **Summaries.** The proxy knew a summary request by the words of the
  earlier gnosh's, crush's and Codex's own prompts. It now knows it by the
  first words of the new gnosh's (`about to be replaced by a summary`).
  For another harness the words are given in `BENCH_SUMMARY_RE` ("Notes on
  the other harnesses" has them); without them a crush or Codex run's
  `summaries` would read 0.
- **`popped`** was the number of messages a pop had cut from the model's
  context, read from the earlier session database. The new session file
  records the pops themselves, so the row has **`pops`**: the todos popped.
- **`slides`** are counted from the session file, where they were counted
  from the earlier log. **`slid_tokens`** is gone: the new gnosh records a
  slide, not its size.
- **Turns.** The earlier rows had none; `requests` was, and is, every
  request the proxy saw, side requests included. `num_turns` is new, and is
  gnosh's own count of the model's turns in a session.
- **Stopped runs.** A run ended by its cap was a failed run in the earlier
  tables. It is a stopped one now, counted apart.
- **Wall time** is as it was: from the first session's start to the last
  one's end, which for continue includes the check between the two.
- **The bench's own programs.** The proxy, the gate, the readers of a run
  and the tables were Python scripts, one for each, until 12 December 2026;
  they are now the commands of one Go program, `benchtool`, under the same
  names, and `run.sh` and `dryrun.sh` run no Python of their own either.
  They read and write the same files, written alike, and count alike: the
  proxy's `chars` are still the length of the messages as Python's JSON
  wrote them, and what the proxy sends the server is byte for byte what the
  script sent (`bench/benchtool/pyjson.go` says how; its tests hold every
  command to what the scripts printed for the same input). What differs is
  the wording of an error, Go's where it was Python's.
- **The replay of close reviews** (`reviewab`), which replayed a session's
  close reviews under two versions of the review's instructions, was not
  brought: it rebuilt the earlier gnosh's review request by hand from its
  session database.

## The swarm

`gnosh-swarm` starts one gnosh session with the task and a line saying
that N−1 more sessions will help, and asking it to plan the work in mem
with the todos that don't depend on each other under `.Parallel()`. Once
its plan is in mem (`benchtool waitplan` watches its session file), the other
sessions start, each told to take free todos with `mem.Next()` until none
are left. All of them share one mem, so each todo is taken once, by one
session, under mem's lock, and a session with nothing free waits on mem
instead of polling. Wall time runs from the first session's start until
the last one ends.

    SWARM=3 bench/run.sh gnosh-swarm algos 1

The dry run starts a swarm of two and sees the second session wait for the
first one's plan. Six sessions of the new gnosh finishing algos between
them were measured on 16 November 2026, under "Several sessions on one
plan" above.

## Notes on the other harnesses

- **Codex and its patch tool.** Codex offers `apply_patch` only to a model its
  catalog says takes it, so on a server of one's own it edits through the
  shell, as it did here in November 2026. With `CODEX_PROMPT` set
  (`codex-rs/models-manager/prompt.md` of Codex's source, at the same
  version), `run.sh` gives Codex a catalog in which the model is what Codex
  assumes of any it does not know, plus the patch tool; what Codex then sends
  is what it sends without the catalog and that tool, and nothing else.
- Codex sends the patch tool as free text held to a grammar, and its
  sub-agents' tools in a group. vLLM and llama.cpp take neither, so the proxy
  sends both on as functions and turns the model's calls back.
  `CODEX_PATCH_TEXT` gives the function the words Codex used while its patch
  tool was a function (`codex-rs/tools/src/apply_patch_tool.rs` at
  `rust-v0.125.0`). No grammar holds the model to the form there: a patch
  that is not one is refused by Codex, and the model tries again.
- Codex lost 19 of its 26 renames, nine of them for one file alone: its
  instructions have the model search with `rg`, which passes over hidden
  folders, and the old name stayed in `.github/workflows/ci.yml`. gnosh's own
  Grep passed over them without a word, which cost gnosh five of the 13 it lost
  (`spec/DECISIONS.md`, 501).
- Codex starts a process that outlives the run and updates itself; the bench
  turns that off (`daemon_auto_start = false`).
- crush discovers the model's window from the proxy's `/models` answer
  (`meta.n_ctx`), as it would from llama-server.
- Their summaries are counted by the words they ask for one with:
  `BENCH_SUMMARY_RE='about to be replaced by a summary|CONTEXT CHECKPOINT COMPACTION|Write the checkpoint for the conversation above'`,
  for a run and for `benchtool rescore`.
