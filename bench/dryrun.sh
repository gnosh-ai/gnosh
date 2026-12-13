#!/bin/bash
# dryrun.sh: proves the bench's plumbing without a model.
#
# It builds gnosh from the tree this script is in, and stands the scripted
# model server (tools/dev/scriptmodel) where a model server would be. Each of
# the four tasks is then run through run.sh exactly as a real run would be:
# the scripted "model" makes a few tool calls and stops, the metering proxy
# counts what passed through it, and the task's own check scores what was
# left. The dry run holds every number it can to what the scripted server is
# known to have served (benchtool dryrun says how), runs the same short task
# the other ways a run can be made (without mem, with the fuller text about
# mem, thinking off, a pinned slot, a wall cap, a turn cap, a swarm), puts
# the rows through the scoring commands, and checks at the end that every
# run kept to its own directory and that nothing is left running.
#
# No model is asked anything, and nothing outside this machine is reached.
# A failing score is the expected one: the scripted model solves no task,
# except that in the two-session task it is handed the solved files, so
# that a check is seen to pass too.
#
# Usage: bench/dryrun.sh
# Environment:
#   GO     the go binary (default: go on PATH). Go 1.27 or newer: it builds
#          gnosh and the bench's own program, from the module cache alone
#   DRY    where to work (default: a new folder under ${TMPDIR:-/tmp}); it is
#          removed at the end, unless KEEP is set
#   KEEP   set to keep the folder, to look at what the runs left
#   ONLY   run only the parts named, of: selftest server tasks ways scoring
#
# Exit 0 when every check passed, 1 otherwise. Linux, bash, git.
set -u
BENCH=$(cd "$(dirname "$0")" && pwd)
TREE=$(dirname "$BENCH")
GO=${GO:-$(command -v go)}
[ -x "$GO" ] || { echo "dryrun.sh: no go binary (set GO)" >&2; exit 2; }
for tool in git timeout; do command -v "$tool" >/dev/null || { echo "dryrun.sh: $tool is needed" >&2; exit 2; }; done
[ -d /proc/self ] || { echo "dryrun.sh: this needs /proc, to see what is left running" >&2; exit 2; }
export GO PATH="$(dirname "$GO"):$PATH"
# The go command's caches stay where they are when HOME is moved, below.
GOCACHE=$("$GO" env GOCACHE); GOMODCACHE=$("$GO" env GOMODCACHE); GOPATH=$("$GO" env GOPATH)
export GOCACHE GOMODCACHE GOPATH

DRY=${DRY:-$(mktemp -d "${TMPDIR:-/tmp}/gnosh-bench-dryrun.XXXXXX")}
mkdir -p "$DRY/bin" "$DRY/runs" "$DRY/scripts" "$DRY/solved" "$DRY/home"
# Nothing is to be written into the tree: what is newer than this file at
# the end was.
touch "$DRY/started"
started=$(date +%s)
bad=0; checks=0
models=()   # the scripted model servers started, by pid
say() { printf '\n== %s\n' "$*"; }
fail() { bad=$((bad + 1)); echo "  FAIL $*"; }
ok() { checks=$((checks + 1)); echo "  ok   $*"; }
want() { case " ${ONLY:-selftest server tasks ways scoring} " in *" $1 "*) return 0 ;; esac; return 1; }

cleanup() {
  for pid in "${models[@]:-}"; do [ -n "$pid" ] && kill "$pid" 2>/dev/null; done
  [ -n "${standin:-}" ] && kill "$standin" 2>/dev/null
  wait 2>/dev/null
  [ -n "${KEEP:-}" ] || rm -rf "$DRY"
}
trap cleanup EXIT

say "building gnosh, the scripted model server and the bench's own program from $TREE"
id=dryrun-tree  # a tree that is no checkout (a copy, an archive) has no commit to name the build by
[ -e "$TREE/.git" ] && id=dryrun-$(git -C "$TREE" rev-parse --short=12 HEAD)
# The build may fetch nothing: neither a module nor a toolchain.
(cd "$TREE" && export GOPROXY=off GOTOOLCHAIN=local \
  && "$GO" build -ldflags "-X github.com/gnosh-ai/gnosh/internal/buildinfo.BuildID=$id" -o "$DRY/bin/gnosh" . \
  && "$GO" build -o "$DRY/bin/scriptmodel" ./tools/dev/scriptmodel \
  && "$GO" build -o "$DRY/bin/benchtool" ./bench/benchtool) \
  || { echo "dryrun.sh: the build failed. It is made with GOPROXY=off, so that nothing is fetched: the module cache must already hold what gnosh is built from" >&2; exit 1; }
echo "  $("$DRY/bin/gnosh" --version)"
# The bench's own program, for the dry run's questions and for run.sh, which
# is given it (BENCHTOOL) but for the four tasks: there run.sh builds its
# own, as a real run does.
bt=$DRY/bin/benchtool
export BENCHTOOL=$bt

# The dry run's own home: nothing gnosh does may land in it, since every run
# has a home of its own. It is looked at again at the end.
export HOME="$DRY/home"
export LANE=dryrun MODEL=test-model WINDOW=65536 GNOSH_BIN="$DRY/bin/gnosh" TIMEOUT=300
export RUNS="$DRY/runs" RESULTS="$DRY/results.jsonl" DUMP=1

if want selftest; then
  say "the tasks' own checks: each fails on the task as built and passes on the solved copy"
  if out=$(bash "$BENCH/tasks/selftest.sh" 2>&1); then ok "tasks/selftest.sh"; else fail "tasks/selftest.sh"; fi
  echo "$out" | sed 's/^/       /'
fi

if want server; then
  say "benchtool serverfacts against stand-ins for the three kinds of server"
  "$bt" dryrun standin "$DRY/standin.port" & standin=$!
  for _ in $(seq 100); do [ -s "$DRY/standin.port" ] && break; sleep 0.1; done
  S=http://127.0.0.1:$(cat "$DRY/standin.port")
  facts() { "$bt" serverfacts "$@" 2>&1; }
  field() { "$bt" get "$2" <<< "$1"; }
  is() { if [ "$2" = "$3" ]; then ok "$1: $2"; else fail "$1: $2, want $3"; fi; }
  f=$(facts "$S/plain" qwen)
  is "one llama.cpp model: the window is the slot's, from /props" "$(field "$f" window_server) $(field "$f" window_source)" '32768 "props.n_ctx"'
  f=$(facts --gate --idle-slots 2 "$S/plain" qwen); is "its gate with two slots idle" "$? $(field "$f" idle_slots)" "0 2"
  f=$(facts --gate --idle-slots 3 "$S/plain" qwen); is "its gate when three are wanted" "$?" "1"
  f=$(facts --gate "$S/plain" other); is "its gate for a model it does not list" "$?" "1"
  f=$(facts "$S/router" qwen)
  is "a router: loaded, and no window to be had" "$(field "$f" router) $(field "$f" status) $(field "$f" window_server)" 'true "loaded" null'
  f=$(facts --gate --idle-slots 1 "$S/router" qwen); is "its gate for the loaded model, one slot idle" "$? $(field "$f" idle_slots)" "0 1"
  f=$(facts --gate --idle-slots 1 "$S/router" other); is "its gate for a model that is not loaded" "$? $(field "$f" idle_slots)" "1 null"
  f=$(facts "$S/vllm" qwen); is "vLLM: the window from the list" "$(field "$f" window_server) $(field "$f" window_source)" '131072 "models.max_model_len"'
  f=$(facts http://127.0.0.1:9 qwen); is "no server: said, not thrown" "$? $(field "$f" model_listed)" "0 false"
  asked=$("$bt" dryrun asked "$S")
  # The router was asked for its list, and for the slots of the model it
  # calls loaded, with autoload off: never for /props, and never about the
  # model that is not loaded.
  case "$asked" in *"/router/props"*|*"model=other"*) fail "the router was asked something that could load a model: $asked" ;; *) ok "the router was asked nothing that could load a model" ;; esac
  kill "$standin" 2>/dev/null; wait "$standin" 2>/dev/null; standin=""
fi

# one <script name> <harness> [check option...]: a run of run.sh against a
# scripted model server of its own, then the check of what it left.
# Variables set before the call (MEM=off one ...) reach run.sh alone.
runs=0
one() {
  local name=$1 harness=$2; shift 2
  runs=$((runs + 1))
  local s=$DRY/scripts/$runs-$name
  "$bt" dryrun script "$name" "$DRY/solved" "$s.json" "$s.expect" || { fail "$name: its script could not be written"; return; }
  rm -f "$s.url"
  "$DRY/bin/scriptmodel" "$s.json" > "$s.url" 2> "$s.err" &
  local model=$!; models+=("$model")
  for _ in $(seq 100); do [ -s "$s.url" ] && break; sleep 0.1; done
  local task before after dir
  task=$("$bt" get -raw task < "$s.expect")
  before=$(ls "$RUNS")
  UPSTREAM=$(cat "$s.url") bash "$BENCH/run.sh" "$harness" "$task" "$runs" > "$s.row" 2> "$s.runerr"
  local rc=$?
  kill "$model" 2>/dev/null; wait "$model" 2>/dev/null
  after=$(ls "$RUNS")
  dir=$(comm -13 <(echo "$before") <(echo "$after") | head -1)
  echo
  if [ $rc != 0 ] || [ -z "$dir" ] || [ ! -s "$RUNS/$dir/row.json" ]; then
    fail "$name: run.sh exited $rc and left no row: $(head -3 "$s.runerr" | tr '\n' ' ')"; return
  fi
  local n
  "$bt" dryrun check "$RUNS/$dir" "$s.expect" "$@" > "$s.check" 2>&1; rc=$?
  cat "$s.check"
  n=$(grep -c '^  ok  ' "$s.check"); checks=$((checks + n))
  n=$(grep -c '^  FAIL' "$s.check"); bad=$((bad + n))
  [ $rc != 0 ] && [ "$n" = 0 ] && fail "$name: the check itself broke"
  last=$RUNS/$dir
}

if want tasks || want ways; then
  # The solved copies: the scripted "model" is handed a file from them
  # where a run is to show a part of its task done.
  for t in rename algos bugs continue; do
    bash "$BENCH/tasks/$t/make.sh" --solved "$DRY/solved/$t" > /dev/null 2>&1 || { echo "dryrun.sh: tasks/$t/make.sh --solved failed" >&2; exit 1; }
  done
fi

LEAN=$TREE/internal/prompt/texts/memory.md
FULL=$TREE/internal/prompt/texts/memory-full.md

if want tasks; then
  say "the four tasks, each run once as a real run would be"
  export LANE=dryrun
  for t in rename algos bugs continue; do
    BENCHTOOL= one "$t" gnosh harness=gnosh memory="$LEAN" thinking=on
  done
fi

if want ways; then
  say "the same short run, the ways a run can be made"
  export LANE=dryrun-ways
  one short-nomem gnosh-nomem mem=off harness=gnosh-nomem not_memory="$LEAN,$FULL"
  one planned gnosh-full harness=gnosh-full memory="$FULL"
  THINKING=off one short gnosh thinking=off harness=gnosh
  PROVIDER_TYPE=openai-compatible THINKING=off one short gnosh provider=openai-compatible thinking=off
  SLOT=2 SIDE_SLOT=1 one planned gnosh slot=2 side_slot=1
  # The switches of a prompt experiment: a text added to the system prompt,
  # one added to the prompt, the user's own prompt texts, and their names
  # in the row.
  mkdir -p "$DRY/exp/fulltext"; cp "$FULL" "$DRY/exp/fulltext/memory.md"
  echo "Work in small steps." > "$DRY/exp/append.txt"; echo " Say when you are done." > "$DRY/exp/suffix.txt"
  GNOSH_APPEND_FILE=$DRY/exp/append.txt PROMPT_SUFFIX_FILE=$DRY/exp/suffix.txt VARIANT=steps GNOSH_PROMPTS=$DRY/exp/fulltext REASONING=low \
    one short gnosh harness=gnosh memory="$FULL" appended="$DRY/exp/append.txt" suffix="$DRY/exp/suffix.txt" variant=steps prompts=fulltext
  CONTINUE_MODE=new one fresh gnosh session_files=2
  # A switch that cannot be used stops the run before anything is started.
  before=$(ls "$RUNS" | wc -l)
  if MEMORY_TEXT=full GNOSH_PROMPTS=$DRY/exp/fulltext UPSTREAM=http://127.0.0.1:9 bash "$BENCH/run.sh" gnosh rename 0 2> "$DRY/refused.err" \
     || MEM=maybe UPSTREAM=http://127.0.0.1:9 bash "$BENCH/run.sh" gnosh rename 0 2>> "$DRY/refused.err"; then
    fail "run.sh went ahead with switches it cannot use"
  elif [ "$(ls "$RUNS" | wc -l)" = "$before" ] && [ "$(wc -l < "$DRY/refused.err")" = 2 ]; then
    ok "two switches that cannot be used were refused, each with a line saying why, before a run directory was made"
  else
    fail "a refused run left something behind: $(cat "$DRY/refused.err")"
  fi
  MAX_TURNS=2 one long gnosh outcome=stopped stopped_by="turn cap" turn_cap=2 exit_codes=1
  # The two caps that follow stop a command that sleeps 50 s. They leave the
  # first request time to go out: before it, gnosh files the person's
  # message in mem, which starts mem's machine, and on a busy machine that
  # took more than the 3 s the whole run was once given.
  TIMEOUT=12 one sleeper gnosh outcome=stopped stopped_by="wall cap" exit_codes=124
  # The command the stopped session had started is gone with it.
  left=""
  for p in /proc/[0-9]*; do
    [ "$(readlink "$p/cwd" 2>/dev/null)" = "$last/work" ] && left="$left ${p#/proc/}"
  done
  if [ -z "$left" ]; then ok "nothing the stopped session started is still running"; else fail "still running in the stopped run's folder: pids$left"; fi
  # A cap on the whole run: it stops the first session though that session's
  # own cap is far off, and the second session is not started.
  RUN_TIMEOUT=12 one sleeper2 gnosh outcome=stopped stopped_by="wall cap" exit_codes=124 started=1
  SWARM=2 one swarm gnosh-swarm harness=gnosh-swarm
  if [ -n "$("$bt" get -raw planned_s < "$last/row.json")" ]; then
    ok "the swarm's helper started once the plan was in mem"
  else
    fail "the swarm's plan was never seen: $(cat "$last/row.json")"
  fi

  say "matrix.sh: two ways of running gnosh side by side, once the gate lets them start"
  # Every request is given the same one reply, so that it does not matter
  # which of them the scripted server answers first: words, which as the
  # answer to the check of the person's message that gnosh with mem makes
  # as its turn ends (spec/DECISIONS.md item 435) say the message was
  # answered.
  s=$DRY/scripts/matrix
  r='{"text": "{\"asks\": [{\"verdict\": \"answered\", \"reason\": \"a dry run asks nothing more\"}]}"}'
  printf '[%s, %s, %s]\n' "$r" "$r" "$r" > "$s.json"
  "$DRY/bin/scriptmodel" "$s.json" > "$s.url" 2> "$s.err" & model=$!; models+=("$model")
  for _ in $(seq 100); do [ -s "$s.url" ] && break; sleep 0.1; done
  {
    echo "export LANE=dryrun-matrix UPSTREAM=$(cat "$s.url") HARNESSES=\"gnosh gnosh-nomem\" MATRIX_LOG=$s.log"
    echo "export MATRIX_GATE=\"$bt serverfacts --gate $(cat "$s.url") test-model\""
  } > "$s.env"
  bash "$BENCH/matrix.sh" "$s.env" 1 rename
  kill "$model" 2>/dev/null; wait "$model" 2>/dev/null
  got=$("$bt" get -raw -where lane=dryrun-matrix harness requests outcome < "$RESULTS" | LC_ALL=C sort | tr '\n' ';')
  if [ "$got" = "gnosh 2 failed;gnosh-nomem 1 failed;" ] && grep -q "MATRIX DONE dryrun-matrix" "$s.log"; then
    ok "matrix.sh ran gnosh and gnosh-nomem on the task, one row each, and one request each but gnosh's check of the message"
  else
    fail "matrix.sh: rows $got; its log: $(tail -3 "$s.log" 2>/dev/null | tr '\n' ' ')"
  fi
  runs=$((runs + 2))

  say "a summary, counted by the proxy and by gnosh alike"
  # Two prompts in one session, the second the command that summarizes:
  # the proxy must count the request it makes as a summary, by the words
  # gnosh's own text begins with, and the session file must hold one. The
  # first prompt's turn ends with the check of the message it was.
  s=$DRY/scripts/summary; d=$DRY/runs/summary; mkdir -p "$d/home/.config/gnosh" "$d/work"
  printf '[{"text": "A first answer."}, %s, {"text": "The user asked for a first answer and got one."}]\n' \
    '{"text": "{\"asks\": [{\"verdict\": \"answered\", \"reason\": \"a dry run asks nothing more\"}]}"}' > "$s.json"
  "$DRY/bin/scriptmodel" "$s.json" > "$s.url" 2> "$s.err" & model=$!; models+=("$model")
  for _ in $(seq 100); do [ -s "$s.url" ] && break; sleep 0.1; done
  "$bt" proxy serve --listen 127.0.0.1:0 --port-file "$d/port" --upstream "$(cat "$s.url")" \
    --model test-model --window 65536 --log "$d/proxy.jsonl" > "$d/proxy.err" 2>&1 & proxy=$!
  echo "$proxy" > "$d/proxy.pid"
  for _ in $(seq 100); do [ -s "$d/port" ] && break; sleep 0.1; done
  printf '{"providers": {"box": {"type": "llamacpp", "baseUrl": "http://127.0.0.1:%s", "listModels": false}},\n "models": {"box/test-model": {"contextWindow": 65536}},\n "model": "box/test-model"}\n' "$(cat "$d/port")" > "$d/home/.config/gnosh/gnosh.json"
  g=(env -i PATH="$PATH" HOME="$d/home" XDG_CONFIG_HOME="$d/home/.config" XDG_DATA_HOME="$d/home/.local/share" XDG_CACHE_HOME="$d/home/.cache" TERM=dumb
     "$DRY/bin/gnosh" -p -y --cwd "$d/work" --output-format stream-json)
  "${g[@]}" -- "Say something." < /dev/null > "$d/session-1.out" 2> "$d/session-1.err"
  "${g[@]}" --continue -- "/compact" < /dev/null > "$d/session-2.out" 2> "$d/session-2.err"
  kill "$proxy" "$model" 2>/dev/null; wait "$proxy" "$model" 2>/dev/null
  sum=$("$bt" proxy summarize "$d/proxy.jsonl")
  got="$("$bt" get requests summaries <<< "$sum") $("$bt" analyze "$d" | "$bt" get summary_messages)"
  if [ "$got" = "3 1 1" ]; then ok "three requests, one of them a summary and one the check of the first prompt; one summary in the session file"; else fail "requests, summaries by the proxy, summaries in the session file: $got, want 3 1 1 ($(head -2 "$d/session-2.err" | tr '\n' ' '))"; fi
  # The words the proxy tells a summary request by are the first words of
  # gnosh's own text for it: if that text changes, this says so.
  if grep -q "about to be replaced by a summary" "$TREE/internal/prompt/texts/summary.md"; then ok "gnosh's text for a summary still begins as the proxy expects"; else fail "internal/prompt/texts/summary.md no longer says what the proxy's summaryRE (bench/benchtool/proxy.go) looks for"; fi
fi

if want scoring; then
  say "the rows, through the scoring commands"
  rows=$(wc -l < "$RESULTS" 2>/dev/null | tr -d ' ')
  if [ "${rows:-0}" -gt 0 ]; then
    dirs=$("$bt" get -raw dir < "$RESULTS" | tr '\n' ' ')
    step() { local what=$1; shift; if "$@" > "$DRY/step.out" 2> "$DRY/step.err"; then ok "$what"; else fail "$what: $(head -3 "$DRY/step.err" | tr '\n' ' ')"; fi; }
    step "rescore recounts $rows rows" "$bt" rescore "$RESULTS"; cp "$DRY/step.out" "$DRY/rows.jsonl"
    [ "$(wc -l < "$DRY/rows.jsonl" | tr -d ' ')" = "$rows" ] || fail "rescore wrote $(wc -l < "$DRY/rows.jsonl") rows of $rows"
    grep -q analyze_error "$DRY/rows.jsonl" && fail "rescore could not read a run's sessions: $(grep -o 'analyze_error[^,]*' "$DRY/rows.jsonl" | head -1)"
    # A recounted row keeps how the run was made, and gains what the model
    # did: its tool calls by name, mem's calls by name, the todos popped.
    if "$bt" dryrun rows "$DRY/rows.jsonl"; then
      ok "a recounted row keeps how the run was made and gains what the model did"
    else
      fail "a recounted row lacks a field: $(head -c 600 "$DRY/rows.jsonl")"
    fi
    step "table" "$bt" table "$DRY/rows.jsonl"; cp "$DRY/step.out" "$DRY/table.md"
    step "compare" "$bt" compare "$DRY/rows.jsonl"; cp "$DRY/step.out" "$DRY/compare.md"
    step "rounds" "$bt" rounds "$DRY/rows.jsonl"
    # shellcheck disable=SC2086
    step "reads" "$bt" reads $dirs
    # shellcheck disable=SC2086
    step "memerrors" "$bt" memerrors $dirs; cp "$DRY/step.out" "$DRY/memerrors.txt"
    # shellcheck disable=SC2086
    step "analyze" "$bt" analyze $dirs
    step "prefixdiff" "$bt" prefixdiff "${dirs%% *}"
    if want tasks; then
      grep -q "close refused by the close review" "$DRY/memerrors.txt" && ok "memerrors names the refused close" || fail "memerrors did not name the refused close: $(cat "$DRY/memerrors.txt")"
      grep -q '^| gnosh | 1/4 ' "$DRY/table.md" && ok "table: gnosh passed 1 of the 4 tasks (the one it was handed)" || fail "table's line for gnosh: $(grep '^| gnosh ' "$DRY/table.md" | head -1)"
    fi
    if want ways; then
      grep -q -- "- STOPPED gnosh r[0-9]* (wall cap)" "$DRY/table.md" && ok "table lists the capped run as stopped, not failed" || fail "table does not list the capped run as stopped"
      grep -q "| gnosh-nomem |" "$DRY/table.md" && grep -q "| gnosh-full |" "$DRY/table.md" && ok "table tells the three ways of running gnosh apart" || fail "table lacks a line for gnosh-nomem or gnosh-full"
    fi
    echo; sed 's/^/       /' "$DRY/table.md" | sed -n '1,14p'
  else
    fail "there are no rows to score"
  fi
fi

say "every run kept to its own directory, and nothing is left running"
n=$(find "$RUNS" -mindepth 1 -maxdepth 1 -type d | wc -l | tr -d ' ')
homes=$(find "$RUNS" -mindepth 2 -maxdepth 2 -type d -name home | wc -l | tr -d ' ')
[ "$n" = "$homes" ] && ok "$n run directories, each with a home of its own" || fail "$n run directories and $homes homes"
stray=$(find "$HOME" -mindepth 1 \( -name gnosh -o -name '.gnosh' \) 2>/dev/null | head -3)
[ -z "$stray" ] && ok "nothing of gnosh's is in the home the dry run itself ran under" || fail "gnosh wrote outside its run's home: $stray"
written=$(find "$TREE" -newer "$DRY/started" -not -path "$TREE/.git/*" -not -path "$DRY/*" 2>/dev/null | head -3)
[ -z "$written" ] && ok "nothing was written into the tree" || fail "written into the tree while the dry run ran: $(echo $written)"
alive=""
for f in "$RUNS"/*/proxy.pid; do [ -f "$f" ] && kill -0 "$(cat "$f")" 2>/dev/null && alive="$alive $(cat "$f")"; done
for pid in "${models[@]:-}"; do [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null && alive="$alive $pid"; done
for p in /proc/[0-9]*; do  # anything still running one of the dry run's own binaries: gnosh, its GnoVM worker, the scripted server
  case "$(readlink "$p/exe" 2>/dev/null)" in "$DRY"/bin/*) alive="$alive ${p#/proc/}" ;; esac
done
[ -z "$alive" ] && ok "no proxy, no scripted server, no gnosh and no GnoVM worker is left running" || fail "still running: pids$alive"

took=$(( $(date +%s) - started ))
trap - EXIT; cleanup
if [ -z "${KEEP:-}" ]; then
  [ ! -e "$DRY" ] && ok "the run directories are removed ($DRY)" || fail "$DRY is still there"
else
  echo "  kept: $DRY"
fi
echo
if [ $bad = 0 ]; then
  echo "dry run: ok. $checks checks passed, $runs runs through run.sh, ${took} s. No model was asked anything."
  exit 0
fi
echo "dry run: $bad of $((checks + bad)) checks FAILED (${took} s)."
exit 1
