package picture

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"html"
	"net/url"
	"path/filepath"
	"strings"
)

// This file is the page an animation is opened as (spec/DECISIONS.md item
// 451). macOS opens a GIF with Preview, which shows its frames, each as a
// still, and does not play it: the person who asked for an animation got
// pictures of one. A browser plays it, and an animated PNG or WebP too. So
// a batch with an animation in it is opened as a page that shows all of its
// pictures. It stands in their folder, and open hands it to the person's
// browser.
//
// The page is gnosh's own, all of it but the pictures' names, and those are
// what fileName leaves of them, written so that a browser reads words and
// no markup. There is no script on it, and its policy lets it load pictures
// from files and nothing else: nothing on it comes from a network or goes
// to one.

// pageName is the page's file in the folder of its batch. A picture's file
// ends as pictures do, so none of them is ever called this.
const pageName = "pictures.html"

// pageStyle is how the page looks: every picture at its own size, or as
// large as fits the window, with its name under it; white behind what is
// clear in it, as on paper; and light or dark as the person's machine is.
const pageStyle = `
:root { color-scheme: light dark; }
body { margin: 0; min-height: 100vh; display: grid; place-content: center; font: 13px/20px system-ui, sans-serif; }
figure { margin: 12px; }
img { display: block; margin: 0 auto; max-width: calc(100vw - 48px); max-height: calc(100vh - 56px); background: #fff; }
figcaption { margin-top: 8px; text-align: center; overflow-wrap: anywhere; }
`

// pagePolicy is what the page may do: show pictures from files, in the style
// above and in no other.
var pagePolicy = func() string {
	sum := sha256.Sum256([]byte(pageStyle))
	return "default-src 'none'; img-src file:; style-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; base-uri 'none'; form-action 'none'"
}()

// page is the page that shows the pictures in files, which lie in the folder
// it goes to.
func page(files []string) []byte {
	names := make([]string, len(files))
	for i, f := range files {
		base := filepath.Base(f)
		names[i] = html.EscapeString(strings.TrimSuffix(base, filepath.Ext(base)))
	}
	title := names[0]
	if more := len(names) - 1; more > 0 {
		title += fmt.Sprintf(" and %d more", more)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="%s">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title>
<style>%s</style>
</head>
<body>
`, pagePolicy, title, pageStyle)
	for i, f := range files {
		fmt.Fprintf(&b, "<figure><img src=\"%s\" alt=\"%s\"><figcaption>%s</figcaption></figure>\n",
			html.EscapeString(url.PathEscape(filepath.Base(f))), names[i], names[i])
	}
	b.WriteString("</body>\n</html>\n")
	return []byte(b.String())
}
