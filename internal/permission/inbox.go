package permission

import "strings"

// inboxChange says why the command c changes whose words this machine's
// sessions are told as another machine's, or returns "": gnosh inbox
// take, which keeps a message as coming from whatever machine it names, and
// gnosh inbox allow with --write and gnosh inbox pair, which let another
// machine's key in for good (spec/DECISIONS.md items 456 to 458). Such a
// call harms no file, and still no rule approves it, and it asks in every
// mode, skipping permissions included, as a dangerous removal does: a
// model that could make it on its own could have its own words told to
// its sessions as another machine's, or let a machine in nobody chose. A
// word after inbox that is only known when the line runs is read as any
// of them. gnosh inbox with its other words (send, the listing, senders,
// key, drop, clear, read) is judged as any command is.
func inboxChange(c *simpleCmd) string {
	ws := c.words
	if len(ws) < 3 || !ws[0].static() || baseName(ws[0].joined()) != "gnosh" {
		return ""
	}
	at := -1
	for i, w := range ws[1:] {
		if w.static() && w.joined() == "inbox" {
			at = i + 1
			break
		}
	}
	if at < 0 || at+1 >= len(ws) {
		return ""
	}
	sub := ws[at+1]
	if !sub.static() {
		return "This runs gnosh inbox with a word known only when it runs, which may let another machine in or leave a message as one (gnosh inbox take, allow --write, pair)."
	}
	switch sub.joined() {
	case "take":
		return "This leaves a message in this machine's inbox as another machine's (gnosh inbox take): its sessions would be told words of this one as that machine's."
	case "pair":
		return "This lets another machine's inbox key in on this machine, and this one's there, for good (gnosh inbox pair)."
	case "allow":
		for _, w := range ws[at+2:] {
			if !w.static() || w.joined() == "--write" || strings.HasPrefix(w.joined(), "--write=") {
				return "This lets another machine's inbox key in on this machine for good (gnosh inbox allow --write)."
			}
		}
	}
	return ""
}

// inboxChangeIn says whether the words of a piece of a line gnosh could not
// read whole may run gnosh inbox take, allow or pair: the name gnosh, then
// inbox, then one of those words.
func inboxChangeIn(fields []string) bool {
	for i := 0; i+2 < len(fields); i++ {
		if baseName(fields[i]) != "gnosh" {
			continue
		}
		for j := i + 1; j+1 < len(fields); j++ {
			if fields[j] == "inbox" {
				switch fields[j+1] {
				case "take", "allow", "pair":
					return true
				}
			}
		}
	}
	return false
}
