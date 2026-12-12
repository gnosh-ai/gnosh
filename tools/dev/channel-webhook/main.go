// Command channel-webhook is a channel for trying gnosh --channels: an MCP
// server on standard input and output that declares itself a channel (the
// experimental capability claude/channel) and listens for HTTP POSTs on
// 127.0.0.1:PORT. Each body is pushed into the session as an event
// (notifications/claude/channel), with a chat_id. Its one tool, reply,
// appends what the model answers to the file REPLIES, when one is given.
//
//	channel-webhook PORT [REPLIES [QUESTIONS]]
//
// Given QUESTIONS too, it relays permission questions
// (claude/channel/permission): each question gnosh sends is appended to
// that file as a line "<id> <tool>: <description> <input>", and a POST of
// "yes <id>" or "no <id>" answers it instead of being pushed as an event.
//
//	go build -o channel-webhook ./tools/dev/channel-webhook
//	{"mcpServers": {"hook": {"command": "/full/path/to/channel-webhook", "args": ["8788"]}}}
//	gnosh --channels server:hook
//	curl -d "build failed on main" 127.0.0.1:8788
//
// Anyone who can reach the port can put words in front of the model, and
// answer its questions when QUESTIONS is given, so it listens on 127.0.0.1
// alone. tools/dev/box-ui-check.sh starts it in its channel and relay
// scenarios.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// instructions tell the model how the events come and how to answer one.
const instructions = `Events arrive as <channel source="hook" chat_id="...">. ` +
	"Answer one with the reply tool, passing the chat_id from its tag."

// replyTool is the server's one tool.
const replyTool = `{"name": "reply", "description": "Sends an answer back over the webhook channel.",
	"inputSchema": {"type": "object", "properties": {"chat_id": {"type": "string"}, "text": {"type": "string"}},
		"required": ["chat_id", "text"]}}`

// verdict is a POST that answers a permission question: yes or no, then
// the question's id, five letters without an l.
var verdict = regexp.MustCompile(`(?i)^\s*(y|yes|n|no)\s+([a-km-z]{5})\s*$`)

// out keeps the messages on standard output whole: the answers go out
// from the loop that reads standard input, the events from the HTTP
// handlers.
var out sync.Mutex

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: channel-webhook PORT [REPLIES [QUESTIONS]]")
		os.Exit(2)
	}
	port, err := strconv.Atoi(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "channel-webhook: the port is not a number: %q\n", os.Args[1])
		os.Exit(2)
	}
	var replies, questions string
	if len(os.Args) > 2 {
		replies = os.Args[2]
	}
	if len(os.Args) > 3 {
		questions = os.Args[3]
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		fmt.Fprintln(os.Stderr, "channel-webhook:", err)
		os.Exit(1)
	}
	go func() { _ = http.Serve(ln, &hook{questions: questions != ""}) }()
	in := bufio.NewReader(os.Stdin)
	for {
		line, err := in.ReadBytes('\n')
		if len(line) > 0 {
			answer(line, replies, questions)
		}
		if err != nil {
			return
		}
	}
}

// hook takes the POSTs: each is an event for the session, or, when
// questions are relayed, may be the answer to one.
type hook struct {
	questions bool

	mu    sync.Mutex
	chats int
}

func (h *hook) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "only POST", http.StatusNotImplemented)
		return
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	body := string(data)
	if m := verdict.FindStringSubmatch(body); m != nil && h.questions {
		behavior := "deny"
		if strings.HasPrefix(strings.ToLower(m[1]), "y") {
			behavior = "allow"
		}
		notify("notifications/claude/channel/permission", map[string]string{"request_id": strings.ToLower(m[2]), "behavior": behavior})
		_, _ = io.WriteString(w, "verdict sent\n")
		return
	}
	h.mu.Lock()
	h.chats++
	chat := strconv.Itoa(h.chats)
	h.mu.Unlock()
	notify("notifications/claude/channel", map[string]any{"content": body, "meta": map[string]string{"chat_id": chat}})
	_, _ = io.WriteString(w, "ok\n")
}

// answer reads one line from gnosh and answers it. A line that is not a
// message is passed over.
func answer(line []byte, replies, questions string) {
	m := object(line)
	if m == nil {
		return
	}
	method, id, params := text(m, "method", ""), m["id"], object(m["params"])
	switch {
	case method == "initialize":
		experimental := map[string]any{"claude/channel": map[string]any{}}
		if questions != "" {
			experimental["claude/channel/permission"] = map[string]any{}
		}
		respond(id, map[string]any{
			"protocolVersion": "2025-06-18",
			"serverInfo":      map[string]string{"name": "webhook", "version": "0.1"},
			"capabilities":    map[string]any{"tools": map[string]any{}, "experimental": experimental},
			"instructions":    instructions,
		})
	case method == "notifications/claude/channel/permission_request" && questions != "":
		appendLine(questions, fmt.Sprintf("%s %s: %s %s", text(params, "request_id", "?"), text(params, "tool_name", "?"),
			text(params, "description", ""), text(params, "input_preview", "")))
	case method == "tools/list":
		respond(id, map[string]any{"tools": []json.RawMessage{json.RawMessage(replyTool)}})
	case method == "tools/call":
		args := object(params["arguments"])
		if replies != "" {
			appendLine(replies, text(args, "chat_id", "?")+": "+text(args, "text", ""))
		}
		respond(id, map[string]any{"content": []map[string]string{{"type": "text", "text": "sent"}}})
	case method == "ping":
		respond(id, map[string]any{})
	case len(id) > 0 && string(id) != "null":
		send(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32601, "message": "not supported"}})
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

// appendLine adds a line to the file at path, which it makes if need be.
func appendLine(path, line string) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o666)
	if err == nil {
		_, err = f.WriteString(line + "\n")
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "channel-webhook:", err)
	}
}

// respond answers the request with the id given (null for none).
func respond(id json.RawMessage, result any) {
	send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

// notify sends gnosh a notification.
func notify(method string, params any) {
	send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

// send writes a message to standard output, as one line.
func send(msg any) {
	line, err := json.Marshal(msg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "channel-webhook:", err)
		return
	}
	out.Lock()
	defer out.Unlock()
	_, _ = os.Stdout.Write(append(line, '\n'))
}
