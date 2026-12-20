package app

import (
	"os"
	"path/filepath"
)

// The screen /restart hands on (DECISIONS 468). A front end that draws on
// the terminal knows the rows it drew there, and needs to: a question or
// a menu too tall for the rows below the conversation lifts the
// conversation instead of pushing it into the scrollback only when every
// row above the prompt box is known. A gnosh that /restart started knew
// none of the rows the gnosh before it drew, so that the first tall menu
// left blank rows where it had stood (Jae, 19 December 2026: "fix the
// whitespace issue, too many blank lines etc."). So what the front end
// knew as its session ended (ScreenKeeper) goes to the gnosh that starts in
// its place, in a file that ScreenEnv names, as the background commands
// go (handover.go), and that gnosh's front end is given it
// (FrontendInfo.Screen). Its front end takes it up only when the terminal
// is the same size and the cursor where it was left.

// ScreenEnv names, for the gnosh /restart starts, the file in which the
// gnosh before it left what its front end knew of the screen. As with
// RestartedEnv, gnosh takes it out of its environment as it starts.
const ScreenEnv = "GNOSH_SCREEN"

// maxScreen is the most a front end's screen may take: a screen's worth of
// rows, styles and all, is a few tens of kilobytes.
const maxScreen = 1 << 20

// keepScreen keeps what the front end knew of the screen as its session
// ended, for a restart.
func (p *program) keepScreen(data []byte) {
	if len(data) == 0 || len(data) > maxScreen {
		data = nil
	}
	p.restartMu.Lock()
	p.screen = data
	p.restartMu.Unlock()
}

// screenFile writes the screen kept for a restart to a file of its own
// and returns its path, or "" when there is none to hand on.
func (p *program) screenFile() string {
	p.restartMu.Lock()
	data := p.screen
	p.restartMu.Unlock()
	if len(data) == 0 {
		return ""
	}
	f, err := os.CreateTemp("", "gnosh-screen-*.json")
	if err != nil {
		return ""
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return ""
	}
	return f.Name()
}

// takeScreen reads and removes the file the gnosh before this one left
// its screen in (ScreenEnv), for this one's first front end.
func takeScreen(path string) []byte {
	if !filepath.IsAbs(path) {
		return nil
	}
	defer os.Remove(path)
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxScreen {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return data
}
