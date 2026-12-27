package main

import (
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Mug-Costanza/tuiwall/internal/tmux"
)

// Terminal.app can come back from display sleep, a locked screen or a long
// idle spell having lost what it had painted: it then repaints only the rows
// that are written to again, so the animated header reappears while the pane
// border and every static row stay blank (window-background gray). tmux still
// has the right contents, so a full client redraw rewrites every row and
// restores the screen. watchUserReturn issues that redraw when the user comes
// back.

const (
	presencePoll = 2 * time.Second
	// Idle for this long counts as "away": long enough that the display may
	// have slept or a screen saver started.
	awayAfter = 60 * time.Second
)

// redrawDelays are when to redraw after the user returns. The display and the
// terminal take a moment to wake, so one redraw straight away can be lost.
var redrawDelays = []time.Duration{0, 3 * time.Second, 10 * time.Second}

var hidIdleRe = regexp.MustCompile(`"HIDIdleTime" = (\d+)`)

// userPresence reports how long the user has gone without keyboard/mouse
// input and whether the screen is locked. ok is false where this can't be
// determined (only macOS is supported).
func userPresence() (idle time.Duration, locked bool, ok bool) {
	if runtime.GOOS != "darwin" {
		return 0, false, false
	}
	out, err := exec.Command("ioreg", "-c", "IOHIDSystem", "-d", "4").Output()
	if err != nil {
		return 0, false, false
	}
	m := hidIdleRe.FindSubmatch(out)
	if m == nil {
		return 0, false, false
	}
	ns, err := strconv.ParseInt(string(m[1]), 10, 64)
	if err != nil {
		return 0, false, false
	}
	// The key is only present in the console session while the screen is locked.
	if root, err := exec.Command("ioreg", "-n", "Root", "-d", "1").Output(); err == nil {
		locked = strings.Contains(string(root), `"CGSSessionScreenIsLocked"=Yes`)
	}
	return time.Duration(ns), locked, true
}

// returnDetector turns presence samples into "the user just came back" events.
type returnDetector struct {
	away bool
}

func (d *returnDetector) update(idle time.Duration, locked bool) (returned bool) {
	if locked || idle >= awayAfter {
		d.away = true
		return false
	}
	returned = d.away
	d.away = false
	return returned
}

func watchUserReturn() {
	if _, _, ok := userPresence(); !ok {
		return
	}
	var d returnDetector
	for range time.Tick(presencePoll) {
		idle, locked, ok := userPresence()
		if !ok || !d.update(idle, locked) {
			continue
		}
		go func() {
			var elapsed time.Duration
			for _, at := range redrawDelays {
				time.Sleep(at - elapsed)
				elapsed = at
				tmux.RedrawAllClients()
			}
		}()
	}
}
