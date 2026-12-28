package inbox

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"regexp"
)

// A send's receipt (spec/DECISIONS.md item 514). gnosh inbox send prints,
// of a message it left in an inbox, the host, the message's size, the name
// the inbox kept it under and a proof: a keyed digest of the name and of
// the mark of the session whose command ran it (shelltool.MarkVar, which
// every command of a session is given), made with this machine's inbox
// key. A session that sent a message to its own machine's inbox knows it
// by the receipt in the result of its call that sent, and is not told it.
// The names are no secret (the model's gnosh inbox lists them): without the
// proof, a command's output that copied a name, or another session's
// receipt, would keep a message from the session, which only the person
// may do (gnosh inbox drop). What the proof does not stop is a send whose
// answer names a message that was not just kept: a far machine that
// answers with the name of one it left here before, or a program put in
// ssh's place. Taking a message for one's own only keeps it from being
// told, so that keeps no more from the session than its sender could.

// sentLine is the receipt as gnosh inbox send prints it.
const sentLine = "Sent to %s's inbox (%d bytes), kept there as %s (receipt %s).\n"

// sentRule is a line of sentLine, with the message's name and its proof.
var sentRule = regexp.MustCompile(`(?m)^Sent to \S+'s inbox \([0-9]+ bytes\), kept there as (\S+) \(receipt ([0-9a-f]{16})\)\.$`)

// noProof stands in a receipt for a proof that could not be made: no
// session takes its message for its own.
const noProof = "none"

// receiptProof is the proof of the receipt of the message named id, sent
// by a command of the session marked mark, and whether there was a key to
// make it with: this account's own plain file.
func (b *Box) receiptProof(mark, id string) (string, bool) {
	f, err := os.OpenFile(b.KeyPath(), os.O_RDONLY|noFollow, 0)
	if err != nil {
		return "", false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !mine(info) || info.Size() > maxKeyFile {
		return "", false
	}
	key, err := io.ReadAll(io.LimitReader(f, maxKeyFile+1))
	if err != nil || len(key) == 0 || len(key) > maxKeyFile {
		return "", false
	}
	k := sha256.Sum256(append([]byte("gnosh inbox receipt\n"), key...))
	mac := hmac.New(sha256.New, k[:])
	mac.Write([]byte(mark + "\n" + id))
	return hex.EncodeToString(mac.Sum(nil))[:16], true
}

// receipts are the names of the messages whose receipts text holds, each
// with the proof this machine's key makes of it for the session marked
// mark. A session with no mark has none.
func (b *Box) receipts(mark, text string) []string {
	if mark == "" {
		return nil
	}
	var ids []string
	for _, m := range sentRule.FindAllStringSubmatch(text, -1) {
		if !idRule.MatchString(m[1]) {
			continue
		}
		if proof, ok := b.receiptProof(mark, m[1]); ok && hmac.Equal([]byte(proof), []byte(m[2])) {
			ids = append(ids, m[1])
		}
	}
	return ids
}
