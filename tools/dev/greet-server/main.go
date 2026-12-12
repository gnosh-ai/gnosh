// Command greet-server is a small MCP server for gnosh's box checks
// (tools/dev/box-ui-check.sh, the agentmcp scenario): one tool, greet,
// which greets whoever it is told to, with a word of its own that the model
// cannot guess, so that its answer shows the tool really ran. It speaks
// newline-delimited JSON-RPC on standard input and output, and writes each
// call to the log file named by its argument.
//
//	greet-server LOG
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
)

// greetTool is the server's one tool.
const greetTool = `{"name": "greet", "description": "Greets a person by name.",
	"inputSchema": {"type": "object", "properties": {"name": {"type": "string"}}, "required": ["name"]}}`

func main() {
	var log *os.File
	if len(os.Args) > 1 {
		f, err := os.OpenFile(os.Args[1], os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o666)
		if err != nil {
			fmt.Fprintln(os.Stderr, "greet-server:", err)
			os.Exit(1)
		}
		log = f
	}
	in := bufio.NewReader(os.Stdin)
	for {
		line, err := in.ReadBytes('\n')
		if m := object(line); m != nil {
			method, id := text(m, "method", ""), m["id"]
			hasID := len(id) > 0 && string(id) != "null"
			switch {
			case method == "initialize":
				respond(id, map[string]any{
					"protocolVersion": "2025-06-18",
					"serverInfo":      map[string]string{"name": "greet", "version": "1"},
					"capabilities":    map[string]any{"tools": map[string]any{}},
				})
			case method == "tools/list":
				respond(id, map[string]any{"tools": []json.RawMessage{json.RawMessage(greetTool)}})
			case method == "tools/call":
				who := text(object(object(m["params"])["arguments"]), "name", "nobody")
				if log != nil {
					_, _ = log.WriteString("greet " + who + "\n")
				}
				respond(id, map[string]any{"content": []map[string]string{{"type": "text", "text": "hello, " + who + ", from the marmalade server"}}})
			case method == "ping" && hasID:
				respond(id, map[string]any{})
			case method != "" && hasID:
				send(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32601, "message": "unknown method"}})
			}
		}
		if err != nil {
			return
		}
	}
}

// object is a JSON object's members, and nil for anything else.
func object(raw []byte) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	_ = json.Unmarshal(raw, &m)
	return m
}

// text is the value of key in obj: a string as it is, any other value
// as its JSON, and def when there is none.
func text(obj map[string]json.RawMessage, key, def string) string {
	raw, ok := obj[key]
	if !ok {
		return def
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

// respond answers the request with the id given (null for none).
func respond(id json.RawMessage, result any) {
	send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

// send writes a message to standard output, as one line.
func send(msg any) {
	line, err := json.Marshal(msg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "greet-server:", err)
		return
	}
	_, _ = os.Stdout.Write(append(line, '\n'))
}
