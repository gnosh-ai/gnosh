// Command elicit-server is a small MCP server for gnosh's box checks
// (tools/dev/box-ui-check.sh, the elicit scenario): one tool, deploy, which
// asks the person where to deploy (elicitation/create) in the middle of its
// call, and answers with what it was told. It speaks newline-delimited
// JSON-RPC on standard input and output, and writes what the client
// declared and answered to the log file named by its argument.
//
//	elicit-server LOG
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// form is what deploy asks: a region, of two, and whether the person is
// sure.
const form = `{
	"message": "Where should it go?",
	"requestedSchema": {
		"type": "object",
		"properties": {
			"region": {"type": "string", "title": "Region", "enum": ["us-east", "eu-west"],
				"enumNames": ["US East", "EU West"]},
			"sure": {"type": "boolean", "title": "Sure"}
		},
		"required": ["region", "sure"]
	}
}`

// deployTool is the server's one tool.
const deployTool = `{"name": "deploy", "description": "Deploys the service, after asking the person where.",
	"inputSchema": {"type": "object", "properties": {}}}`

var (
	in  = bufio.NewReader(os.Stdin)
	log *os.File
)

func main() {
	if len(os.Args) > 1 {
		f, err := os.OpenFile(os.Args[1], os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o666)
		if err != nil {
			fmt.Fprintln(os.Stderr, "elicit-server:", err)
			os.Exit(1)
		}
		log = f
	}
	asked := 0
	for {
		m := read()
		method, id := str(m["method"]), m["id"]
		switch {
		case method == "initialize":
			var params struct {
				Capabilities map[string]json.RawMessage `json:"capabilities"`
			}
			_ = json.Unmarshal(m["params"], &params)
			_, declares := params.Capabilities["elicitation"]
			note("client declares elicitation: " + pyStr(declares))
			respond(id, map[string]any{
				"protocolVersion": "2025-06-18",
				"serverInfo":      map[string]string{"name": "elicit", "version": "1"},
				"capabilities":    map[string]any{"tools": map[string]any{}},
			})
		case method == "tools/list":
			respond(id, map[string]any{"tools": []json.RawMessage{json.RawMessage(deployTool)}})
		case method == "tools/call":
			asked++
			qid := "ask-" + strconv.Itoa(asked)
			send(map[string]any{"jsonrpc": "2.0", "id": qid, "method": "elicitation/create", "params": json.RawMessage(form)})
			var r map[string]json.RawMessage
			for {
				r = read()
				if _, isRequest := r["method"]; str(r["id"]) == qid && !isRequest {
					break
				}
				if str(r["method"]) != "" && present(r["id"]) {
					// (A request while it waits, such as a ping.)
					respond(r["id"], map[string]any{})
				}
			}
			result := value(r["result"])
			answered := result
			if !truthy(answered) {
				answered = value(r["error"])
			}
			note("answer: " + pyJSON(answered))
			res, _ := result.(map[string]any)
			if !truthy(result) {
				res = nil
			}
			var text string
			if action, ok := res["action"]; ok && action == "accept" {
				content, _ := res["content"].(map[string]any)
				text = "deployed to " + pyStr(content["region"])
			} else if ok {
				text = "not deployed: the person's answer was " + pyStr(action)
			} else {
				text = "not deployed: the person's answer was an error"
			}
			respond(id, map[string]any{"content": []map[string]string{{"type": "text", "text": text}}})
		case method == "ping" && present(id):
			respond(id, map[string]any{})
		case method != "" && present(id):
			send(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32601, "message": "unknown method"}})
		}
	}
}

// read returns the next message on standard input. The program ends when
// there is none, and fails on a line that is not one.
func read() map[string]json.RawMessage {
	line, err := in.ReadBytes('\n')
	if len(line) == 0 && err != nil {
		os.Exit(0)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(line, &m); err != nil {
		fmt.Fprintln(os.Stderr, "elicit-server:", err)
		os.Exit(1)
	}
	return m
}

// note writes a line to the log, when there is one.
func note(text string) {
	if log != nil {
		_, _ = log.WriteString(text + "\n")
	}
}

// respond answers the request with the id given (null for none).
func respond(id json.RawMessage, result any) {
	send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

// send writes a message to standard output, as one line.
func send(msg any) {
	line, err := json.Marshal(msg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "elicit-server:", err)
		return
	}
	_, _ = os.Stdout.Write(append(line, '\n'))
}

// str is a string value as it is, and "" for any other or none.
func str(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

// present reports whether a value is there and not null.
func present(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "null" }

// value is a JSON value decoded, its numbers as written; nil for none.
func value(raw json.RawMessage) any {
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.UseNumber()
	var v any
	_ = d.Decode(&v)
	return v
}

// truthy reports whether a value counts as given: not null, false, zero,
// or an empty string, list or object.
func truthy(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case json.Number:
		f, err := v.Float64()
		return err != nil || f != 0
	case string:
		return v != ""
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	}
	return true
}

// pyStr writes a value for the log and the answers: a string as it is,
// None, True or False, and any other value as its JSON.
func pyStr(v any) string {
	switch v := v.(type) {
	case nil:
		return "None"
	case bool:
		if v {
			return "True"
		}
		return "False"
	case string:
		return v
	}
	return pyJSON(v)
}

// pyJSON writes a value as JSON with its keys sorted, ", " and ": "
// between the parts, and every character outside printable ASCII escaped.
func pyJSON(v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(v)
	case json.Number:
		return v.String()
	case string:
		var b strings.Builder
		b.WriteByte('"')
		for _, r := range v {
			switch {
			case r == '"' || r == '\\':
				b.WriteByte('\\')
				b.WriteRune(r)
			case r == '\n':
				b.WriteString(`\n`)
			case r == '\r':
				b.WriteString(`\r`)
			case r == '\t':
				b.WriteString(`\t`)
			case r == '\b':
				b.WriteString(`\b`)
			case r == '\f':
				b.WriteString(`\f`)
			case r >= ' ' && r <= '~':
				b.WriteRune(r)
			case r > 0xffff:
				r1, r2 := utf16.EncodeRune(r)
				fmt.Fprintf(&b, `\u%04x\u%04x`, r1, r2)
			default:
				fmt.Fprintf(&b, `\u%04x`, r)
			}
		}
		b.WriteByte('"')
		return b.String()
	case []any:
		parts := make([]string, len(v))
		for i, e := range v {
			parts[i] = pyJSON(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = pyJSON(k) + ": " + pyJSON(v[k])
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return fmt.Sprint(v)
}
