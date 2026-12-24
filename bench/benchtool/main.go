// Command benchtool is the bench's own program (bench/README.md): the
// metering proxy that sits between a harness and the model server, the
// question put to the server before a run, the reading of what gnosh left
// in a run directory, the rows' recount and tables, and the dry run's own
// parts. Each is a command of its own:
//
//	benchtool proxy serve --upstream URL --model M --window N --log FILE ...
//	benchtool proxy summarize FILE
//	benchtool serverfacts [--gate] [--idle-slots N] URL MODEL
//	benchtool sessions DIR...
//	benchtool analyze DIR...
//	benchtool rescore RESULTS
//	benchtool table ROWS [--lane=SUBSTR]...
//	benchtool compare RESULTS...
//	benchtool rounds ROWS
//	benchtool reads DIR...
//	benchtool prefixdiff DIR
//	benchtool memerrors DIR...
//	benchtool waitplan DIR [SECONDS [PID]]
//	benchtool streams                       (URL and MODEL from the environment)
//	benchtool cachetest MODEL MARKER        (URL from the environment)
//
// and, for bench/run.sh and bench/dryrun.sh:
//
//	benchtool row DIR LANE MODEL ...        the row of a run (run.sh)
//	benchtool cap T0 RUN_TIMEOUT TIMEOUT    seconds the next session may take
//	benchtool left T0 RUN_TIMEOUT           exit 0 while the run has time left
//	benchtool since T0                      seconds since T0, to a tenth
//	benchtool codexmodel MODEL WINDOW PROMPT   the catalog that gives Codex its patch tool
//	benchtool get [-raw] [-where KEY=VALUE] KEY...   fields of JSON on stdin
//	benchtool dryrun script|check|standin|asked|rows ...
//
// Until 12 December 2026 these were Python scripts, one for each command
// (proxy.py, serverfacts.py, ...), and run.sh and dryrun.sh ran Python of
// their own. The commands take the scripts' arguments, and read and write
// the files the scripts did, written alike (pyjson.go says how), so that a
// run made by one can be read by the other and their numbers compare.
//
// It is not part of gnosh: nothing of gnosh's imports it, and it imports
// nothing but Go's standard library. run.sh builds it for each run from
// the tree run.sh is in, unless BENCHTOOL names one already built.
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type command struct {
	run   func(args []string) int
	usage string
}

var commands map[string]command

func init() {
	commands = map[string]command{
		"proxy":       {runProxy, "proxy serve --upstream URL --model M --window N --log FILE [--listen HOST:PORT] [--port-file FILE] [--max-tokens-cap N] [--reasoning-effort E] [--dump DIR] [--patch-text FILE]\n       benchtool proxy summarize FILE"},
		"serverfacts": {runServerFacts, "serverfacts [--gate] [--idle-slots N] URL MODEL"},
		"sessions":    {runSessions, "sessions DIR..."},
		"analyze":     {runAnalyze, "analyze DIR..."},
		"rescore":     {runRescore, "rescore RESULTS"},
		"table":       {runTable, "table ROWS [--lane=SUBSTR]..."},
		"compare":     {runCompare, "compare RESULTS..."},
		"rounds":      {runRounds, "rounds ROWS"},
		"reads":       {runReads, "reads DIR..."},
		"prefixdiff":  {runPrefixDiff, "prefixdiff DIR"},
		"memerrors":   {runMemErrors, "memerrors DIR..."},
		"waitplan":    {runWaitPlan, "waitplan DIR [SECONDS [PID]]"},
		"streams":     {runStreams, "streams   (URL and MODEL from the environment)"},
		"cachetest":   {runCacheTest, "cachetest MODEL MARKER   (URL from the environment)"},
		"row":         {runRow, "row DIR LANE MODEL WINDOW HARNESS VERSION TASK REP CHECK_RC CHECK_MSG T0 T1 TIMED_OUT SUMMARY EXITS CHECK1 VARIANT SWARM PLANNED_S MEM MEMORY_TEXT THINKING SLOT SIDE_SLOT MAX_TURNS TIMEOUT RUN_TIMEOUT SERVER_WINDOW REASONING SERVER_REASONING PROVIDER_TYPE"},
		"codexmodel":  {runCodexModel, "codexmodel MODEL WINDOW PROMPT_FILE"},
		"cap":         {runCap, "cap T0 RUN_TIMEOUT TIMEOUT"},
		"left":        {runLeft, "left T0 RUN_TIMEOUT"},
		"since":       {runSince, "since T0"},
		"get":         {runGet, "get [-raw] [-where KEY=VALUE] KEY...   < JSON"},
		"dryrun":      {runDryRun, "dryrun script NAME SOLVED OUT.json EXPECT.json\n       benchtool dryrun check RUNDIR EXPECT.json [OPTION=VALUE...]\n       benchtool dryrun standin PORTFILE\n       benchtool dryrun asked URL\n       benchtool dryrun rows ROWS"},
	}
}

func main() {
	if len(os.Args) < 2 {
		usage(os.Stderr)
		os.Exit(2)
	}
	name := os.Args[1]
	if name == "-h" || name == "--help" || name == "help" {
		usage(os.Stdout)
		return
	}
	c, ok := commands[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "benchtool: no command %q\n", name)
		usage(os.Stderr)
		os.Exit(2)
	}
	os.Exit(c.run(os.Args[2:]))
}

func usage(f *os.File) {
	fmt.Fprintln(f, "usage: benchtool COMMAND [ARGUMENTS]   (bench/README.md)")
	for _, name := range []string{"proxy", "serverfacts", "sessions", "analyze", "rescore", "table", "compare", "rounds", "reads", "prefixdiff", "memerrors", "waitplan", "streams", "cachetest", "row", "codexmodel", "cap", "left", "since", "get", "dryrun"} {
		fmt.Fprintln(f, "       benchtool "+commands[name].usage)
	}
}

// usageOf says how a command is used, and is the exit status for a
// command given the wrong arguments.
func usageOf(name string) int {
	fmt.Fprintln(os.Stderr, "usage: benchtool "+commands[name].usage)
	return 2
}

// fail says what went wrong and is the exit status for it.
func fail(format string, args ...any) int {
	fmt.Fprintf(os.Stderr, "benchtool: "+format+"\n", args...)
	return 1
}

// flags reads a command's options wherever they stand among its other
// arguments, as Python's argparse did: --name VALUE, --name=VALUE, and a
// bare --name for a switch. "--" ends the options.
type flags struct {
	values map[string]string // option -> value; a switch has "true"
	bools  map[string]bool   // the switches a command knows
	known  map[string]bool   // the options with a value a command knows
	rest   []string
}

func parseFlags(args []string, valued, switches []string) (*flags, error) {
	f := &flags{values: map[string]string{}, bools: map[string]bool{}, known: map[string]bool{}}
	for _, s := range switches {
		f.bools[s] = true
	}
	for _, s := range valued {
		f.known[s] = true
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			f.rest = append(f.rest, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "--") || len(a) == 2 {
			f.rest = append(f.rest, a)
			continue
		}
		name, value, hasValue := strings.Cut(a[2:], "=")
		switch {
		case f.bools[name]:
			if hasValue {
				return nil, fmt.Errorf("--%s takes no value", name)
			}
			f.values[name] = "true"
		case f.known[name]:
			if !hasValue {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("--%s needs a value", name)
				}
				i++
				value = args[i]
			}
			f.values[name] = value
		default:
			return nil, fmt.Errorf("no option --%s", name)
		}
	}
	return f, nil
}

func (f *flags) str(name, def string) string {
	if v, ok := f.values[name]; ok {
		return v
	}
	return def
}

func (f *flags) on(name string) bool { return f.values[name] == "true" }

// int is an option's value as a whole number, def when it is not given.
func (f *flags) int(name string, def int64) (int64, error) {
	v, ok := f.values[name]
	if !ok {
		return def, nil
	}
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("--%s: %q is not a whole number", name, v)
	}
	return n, nil
}
