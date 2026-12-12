package main

// What bench/run.sh and bench/dryrun.sh ask of the program besides its
// pieces: a run's row, the clock of a run with a cap on its whole time,
// and fields of JSON for a script to test.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// runRow writes the row of a finished run (run.sh): what the run was, how
// it ended, what gnosh printed of itself, and the proxy's counts. Its
// arguments are run.sh's, in this order:
//
//	DIR LANE MODEL WINDOW HARNESS VERSION TASK REP CHECK_RC CHECK_MSG
//	T0 T1 TIMED_OUT SUMMARY EXITS CHECK1 VARIANT SWARM PLANNED_S
//	MEM MEMORY_TEXT THINKING SLOT SIDE_SLOT MAX_TURNS TIMEOUT RUN_TIMEOUT
//	SERVER_WINDOW REASONING SERVER_REASONING PROVIDER_TYPE
//
// an empty argument for what is not set. SUMMARY is what "proxy
// summarize" printed of the run's proxy log, and EXITS the sessions' exit
// codes, separated by spaces.
func runRow(args []string) int {
	if len(args) != 31 {
		return usageOf("row")
	}
	a := func(i int) string { return args[i] }
	d, lane, model, window, harness, version, task, rep := a(0), a(1), a(2), a(3), a(4), a(5), a(6), a(7)
	rc, msg, t0, t1, timedOut, summ, exits, check1, variant, swarm, plannedS := a(8), a(9), a(10), a(11), a(12), a(13), a(14), a(15), a(16), a(17), a(18)
	mem, memText, thinking, slot, sideSlot, maxTurns, timeout, runTimeout := a(19), a(20), a(21), a(22), a(23), a(24), a(25), a(26)
	serverWindow, reasoning, serverReasoning, ptype := a(27), a(28), a(29), a(30)

	var bad error
	whole := func(s string) int64 {
		n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		if err != nil && bad == nil {
			bad = fmt.Errorf("%q is not a whole number", s)
		}
		return n
	}
	real := func(s string) float64 {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil && bad == nil {
			bad = fmt.Errorf("%q is not a number", s)
		}
		return f
	}
	codes := []any{}
	for _, x := range strings.Fields(exits) {
		codes = append(codes, whole(x))
	}
	win := whole(window)
	row := kv("lane", lane, "model", model, "window", win, "harness", harness, "version", version,
		"task", task, "rep", whole(rep), "passed", rc == "0", "check_msg", msg,
		"wall_s", round1(real(t1)-real(t0)), "timed_out", timedOut == "true",
		"exit_codes", codes, "dir", d)
	if check1 != "" {
		row.set("check1", check1)
	}
	if variant != "" {
		row.set("variant", variant)
	}
	if harness == "gnosh-swarm" {
		row.set("swarm", whole(swarm))
		if plannedS != "" {
			row.set("planned_s", real(plannedS))
		} else {
			row.set("planned_s", nil)
		}
	}
	row.set("timeout", whole(timeout))
	if runTimeout != "" {
		row.set("run_timeout", whole(runTimeout))
	}
	if reasoning != "" {
		row.set("reasoning", reasoning)
	}
	if serverReasoning != "" {
		row.set("server_reasoning", serverReasoning)
	}

	// The window the server really has, beside the one the harness was
	// told: what the server itself said (serverfacts), and what the person
	// running the bench said of it (SERVER_WINDOW), kept apart.
	server := newObj()
	if data, err := os.ReadFile(filepath.Join(d, "server.json")); err == nil {
		if o, err := parseObj(data); err == nil {
			server = o
		}
	}
	row.set("window_server", server.get("window_server"))
	row.set("window_server_from", server.get("window_source"))
	if serverWindow != "" {
		row.set("window_server_stated", whole(serverWindow))
	}
	trueWindow := or(row.get("window_server"), row.get("window_server_stated"))
	if !truthy(trueWindow) {
		row.set("window_true", nil)
	} else {
		row.set("window_true", pyEqual(trueWindow, win))
	}

	stopped := ""
	if strings.HasPrefix(harness, "gnosh") {
		// How gnosh was run, and what it printed of itself (sessions.go).
		// (mem_on and not mem: rescore gives a row "mem", mem's calls by name.)
		var slotV any
		if slot != "" {
			slotV = whole(slot)
		}
		row.update(kv("mem_on", mem == "on", "memory_text", memText, "thinking", thinking,
			"slot", slotV, "provider_type", ptype))
		if sideSlot != "" {
			row.set("side_slot", whole(sideSlot))
		}
		if maxTurns != "" {
			row.set("max_turns", whole(maxTurns))
		}
		f := facts(d)
		row.update(f)
		for _, r := range asList(f.get("results")) {
			if r == "error_max_turns" {
				stopped = "turn cap"
			}
		}
	}
	if row.get("timed_out") == true {
		stopped = "wall cap"
	}
	// A run that a cap ended was stopped: its check says how far it had
	// come, not that the model failed.
	outcome := "failed"
	switch {
	case row.get("passed") == true:
		outcome = "passed"
	case stopped != "":
		outcome = "stopped"
	}
	row.set("outcome", outcome)
	if stopped != "" {
		row.set("stopped_by", stopped)
	}
	s, err := parseObj([]byte(summ))
	if err != nil {
		return fail("row: the proxy's summary is not a JSON object: %v", err)
	}
	row.update(s)
	if bad != nil {
		return fail("row: %v", bad)
	}
	fmt.Println(pyDumps.dumps(row))
	return 0
}

// clockArgs reads the numbers a clock command is given.
func clockArgs(name string, args []string, n int) ([]float64, bool) {
	if len(args) != n {
		return nil, false
	}
	out := make([]float64, n)
	for i, a := range args {
		f, err := strconv.ParseFloat(strings.TrimSpace(a), 64)
		if err != nil {
			fmt.Fprintf(os.Stderr, "benchtool %s: %q is not a number\n", name, a)
			return nil, false
		}
		out[i] = f
	}
	return out, true
}

// runCap prints the seconds the next session of a run may take: TIMEOUT,
// or what is left of RUN_TIMEOUT when that is less, and at least 1. T0 is
// when the run began, as date +%s.%N gives it.
func runCap(args []string) int {
	v, ok := clockArgs("cap", args, 3)
	if !ok {
		return usageOf("cap")
	}
	t0, run, one := v[0], v[1], v[2]
	c := math.Trunc(math.Min(one, run-(now()-t0)))
	fmt.Println(int64(math.Max(1, c)))
	return 0
}

// runLeft exits 0 while a run that began at T0 has time left of
// RUN_TIMEOUT, and 1 once it has none.
func runLeft(args []string) int {
	v, ok := clockArgs("left", args, 2)
	if !ok {
		return usageOf("left")
	}
	if now()-v[0] < v[1] {
		return 0
	}
	return 1
}

// runSince prints the seconds since T0, to a tenth.
func runSince(args []string) int {
	v, ok := clockArgs("since", args, 1)
	if !ok {
		return usageOf("since")
	}
	fmt.Println(floatRepr(round1(now() - v[0])))
	return 0
}

// runGet prints fields of the JSON objects on its input, a line of them
// for each object, separated by spaces: each as JSON, or with -raw a
// string as it is and null as nothing. With -where KEY=VALUE only the
// objects whose KEY is VALUE (as -raw writes it) are printed. The input
// is one object or more, on one line each or over many.
func runGet(args []string) int {
	raw := false
	var where []string
	var keys []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-raw":
			raw = true
		case "-where":
			if i+1 >= len(args) || !strings.Contains(args[i+1], "=") {
				return usageOf("get")
			}
			i++
			where = append(where, args[i])
		default:
			keys = append(keys, args[i])
		}
	}
	if len(keys) == 0 {
		return usageOf("get")
	}
	rawOf := func(v any) string {
		switch v := v.(type) {
		case nil:
			return ""
		case string:
			return v
		}
		return pyDumps.dumps(v)
	}
	dec := json.NewDecoder(bufio.NewReader(os.Stdin))
	dec.UseNumber()

	for {
		v, err := decodeValue(dec)
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail("get: %v", err)
		}
		o, ok := v.(*obj)
		if !ok {
			return fail("get: not a JSON object: %s", head(pyDumps.dumps(v), 80))
		}
		match := true
		for _, w := range where {
			k, want, _ := strings.Cut(w, "=")
			if rawOf(o.get(k)) != want {
				match = false
			}
		}
		if !match {
			continue
		}
		var out bytes.Buffer
		for i, k := range keys {
			if i > 0 {
				out.WriteByte(' ')
			}
			if raw {
				out.WriteString(rawOf(o.get(k)))
			} else {
				out.WriteString(pyDumps.dumps(o.get(k)))
			}
		}
		fmt.Println(out.String())
	}
	return 0
}
