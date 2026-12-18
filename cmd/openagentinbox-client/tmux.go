// The tmux adapter types a notice into the session that carries an agent's name.
// It types only into an input box it recognizes whole and finds empty, and presses
// Enter only while that box holds the notice and nothing else.
package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// What the end of a pane says about whether it can take a line now.
var (
	paneBlocked = regexp.MustCompile(`Please run /login|reached its time limit`)
	paneBusy    = regexp.MustCompile(`esc to interrupt|Working \(|Do you want to|❯ 1\. |\[y/n\]|Allow (once|always)|Always allow`)
	paneWorking = regexp.MustCompile(`esc to interrupt|Working \(`)
	// A terminal drops the space after an empty prompt, and some harnesses use a no-break space.
	paneInput = regexp.MustCompile(`^\s*[❯›](?:[\s\p{Zs}](.*))?$`)
	// A line that could be taken for the edge of a boxed editor, and one that is: a
	// plain rule from the first column.
	paneRuleLike = regexp.MustCompile(`^\s*[─━]{10,}`)
	paneRule     = regexp.MustCompile(`^[─━]{10,}$`)
	// A colour or weight change in a captured line.
	paneStyle = regexp.MustCompile("\x1b\\[([0-9;:]*)m")
	// The count differs between a notice left waiting and the next one.
	noticeCount = regexp.MustCompile(`^\[mail\][0-9]+\+?new:`)
)

const noticePrefix = "[mail] "

// How long the adapter waits between typing and Enter, and then between looks at
// whether the line was taken.
var (
	typePause    = 1500 * time.Millisecond
	submitChecks = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second}
)

// How long one tmux command may take.
const tmuxLimit = 5 * time.Second

type tmuxServer struct{ binary, socket string }

func (t tmuxServer) run(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, tmuxLimit)
	defer cancel()
	// -u: a service has no locale, and without it tmux replaces the prompt signs.
	out, e := exec.CommandContext(ctx, t.binary, append([]string{"-u", "-S", t.socket}, args...)...).Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return string(out), e
}

// paneLine is one line of a screen: its text, and the same text without whatever
// is drawn faint, which is how harnesses draw a suggestion at an empty prompt.
type paneLine struct {
	text, solid string
	// row is the line's place in the pane, counted from the top as tmux counts
	// the cursor's row.
	row int
}

func readLine(captured string) paneLine {
	var text, solid strings.Builder
	faint := false
	add := func(part string) {
		text.WriteString(part)
		if !faint {
			solid.WriteString(part)
		}
	}
	at := 0
	for _, m := range paneStyle.FindAllStringSubmatchIndex(captured, -1) {
		add(captured[at:m[0]])
		at = m[1]
		codes := strings.Split(captured[m[2]:m[3]], ";")
		for i := 0; i < len(codes); i++ {
			switch codes[i] {
			case "", "0", "22":
				faint = false
			case "2":
				faint = true
			case "38", "48", "58":
				// An extended colour: its own numbers are not weights.
				if i+1 < len(codes) && codes[i+1] == "5" {
					i += 2
				} else if i+1 < len(codes) && codes[i+1] == "2" {
					i += 4
				}
			}
		}
	}
	add(captured[at:])
	return paneLine{text: text.String(), solid: solid.String()}
}

// screen is the lower part of a pane, blank lines included, without those below
// the last line that holds anything.
func (t tmuxServer) screen(ctx context.Context, pane string) ([]paneLine, error) {
	out, e := t.run(ctx, "capture-pane", "-p", "-e", "-t", pane)
	if e != nil {
		return nil, e
	}
	var lines []paneLine
	for row, captured := range strings.Split(out, "\n") {
		line := readLine(captured)
		line.row = row
		lines = append(lines, line)
	}
	for len(lines) > 0 && lines[len(lines)-1].blank() {
		lines = lines[:len(lines)-1]
	}
	return lines[max(0, len(lines)-40):], nil
}

func (l paneLine) blank() bool { return strings.TrimFunc(l.text, unicode.IsSpace) == "" }

// foot is the text of the last few lines that hold anything, where a harness says
// what it is doing.
func foot(lines []paneLine) string {
	var last []string
	for i := len(lines) - 1; i >= 0 && len(last) < 6; i-- {
		if !lines[i].blank() {
			last = append(last, lines[i].text)
		}
	}
	slices.Reverse(last)
	return strings.Join(last, "\n")
}

// promptRow is the last line that begins with a prompt sign.
func promptRow(lines []paneLine) int {
	for i := len(lines) - 1; i >= 0; i-- {
		if paneInput.MatchString(lines[i].text) {
			return i
		}
	}
	return -1
}

// editor returns every row of the input box that the last prompt line opens. Two
// shapes are known, those of Claude Code and Codex. Anything else, and anything
// that could be read two ways, is not recognized, because the end of what a
// person has typed cannot then be told.
func editor(lines []paneLine) ([]paneLine, bool) {
	i := promptRow(lines)
	// Both draw the sign in the first column and indent what continues below it.
	if i < 1 || strings.TrimLeftFunc(lines[i].text, unicode.IsSpace) != lines[i].text {
		return nil, false
	}
	if strings.HasPrefix(lines[i].text, "❯") {
		// A box between two plain rules of one length. Only one line below the
		// prompt may look like a rule at all: with another, one of them was typed.
		above := strings.TrimRightFunc(lines[i-1].text, unicode.IsSpace)
		end := -1
		for j := i + 1; j < len(lines); j++ {
			if paneRuleLike.MatchString(lines[j].text) {
				if end >= 0 {
					return nil, false
				}
				end = j
			}
		}
		if !paneRule.MatchString(above) || end < 0 || len(lines)-end-1 > 4 ||
			strings.TrimRightFunc(lines[end].text, unicode.IsSpace) != above {
			return nil, false
		}
		return lines[i:end], true
	}
	// Rows from a blank line to the next one, then a footer of a few indented lines
	// that ends the screen. A blank row typed into the box breaks that shape.
	if !lines[i-1].blank() {
		return nil, false
	}
	for j := i + 1; j < len(lines); j++ {
		if !lines[j].blank() {
			continue
		}
		footer := lines[j+1:]
		if len(footer) < 1 || len(footer) > 3 {
			return nil, false
		}
		for _, line := range footer {
			if line.blank() || !strings.HasPrefix(line.text, "  ") {
				return nil, false
			}
		}
		return lines[i:j], true
	}
	return nil, false
}

// What the input box holds.
type inputState int

const (
	noPrompt  inputState = iota // no input box recognized
	empty                       // nothing, or only a faint suggestion
	ourNotice                   // this notice and nothing else, whatever its count
	otherText                   // anything else: someone's words
)

func squeeze(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	return noticeCount.ReplaceAllString(s, "[mail]new:")
}

// input reads the whole input box. Every row of it counts.
func input(lines []paneLine, notice string) inputState {
	rows, ok := editor(lines)
	if !ok {
		return noPrompt
	}
	var typed strings.Builder
	if m := paneInput.FindStringSubmatch(rows[0].solid); m != nil {
		typed.WriteString(m[1])
	} else {
		typed.WriteString(rows[0].solid)
	}
	for _, row := range rows[1:] {
		// An empty row below the prompt is a line someone added.
		if row.blank() {
			return otherText
		}
		typed.WriteString(row.solid)
	}
	switch squeeze(typed.String()) {
	case "":
		return empty
	case squeeze(notice):
		return ourNotice
	}
	return otherText
}

// refused is why a screen cannot be typed into or have Enter pressed on it now.
func refused(lines []paneLine) (string, string) {
	if m := paneBlocked.FindString(foot(lines)); m != "" {
		return "blocked", m
	}
	if m := paneBusy.FindString(foot(lines)); m != "" {
		return "busy", m
	}
	return "", ""
}

// geometry is where the cursor is and how wide the pane is, in columns.
type geometry struct{ cursorX, cursorY, width int }

// cursor asks tmux for the cursor column and the pane width. ok is false when
// tmux did not answer in a form that can be trusted.
func (t tmuxServer) cursor(ctx context.Context, pane string) (g geometry, ok bool) {
	out, e := t.run(ctx, "display-message", "-p", "-t", pane, "#{cursor_x} #{cursor_y} #{pane_width}")
	if e != nil {
		return g, false
	}
	f := strings.Fields(out)
	if len(f) != 3 {
		return g, false
	}
	x, e1 := strconv.Atoi(f[0])
	y, e2 := strconv.Atoi(f[1])
	w, e3 := strconv.Atoi(f[2])
	if e1 != nil || e2 != nil || e3 != nil || x < 0 || y < 0 || w < 1 {
		return g, false
	}
	return geometry{x, y, w}, true
}

func columns(s string) int { return utf8.RuneCountInString(s) }

// onlyNotice says whether the box holds this notice and not one character more
// or less. Capture trims the end of every row, so the whitespace a person adds
// at the end of the notice shows only as the cursor sitting past the last
// character: a box whose cursor is anywhere else is not ours to erase. A row
// break is trusted only where the row is as wide as the pane lets it be.
func onlyNotice(lines []paneLine, notice string, g geometry) bool {
	rows, ok := editor(lines)
	if !ok {
		return false
	}
	rest := notice
	for i, row := range rows {
		text := row.solid
		if i == 0 {
			m := paneInput.FindStringSubmatch(text)
			if m == nil {
				return false
			}
			text = m[1]
		} else {
			// The indent of a continuation row is the harness's own.
			text = strings.TrimLeft(text, " ")
		}
		last := i == len(rows)-1
		part := strings.TrimRightFunc(text, unicode.IsSpace)
		if part == "" || !strings.HasPrefix(rest, part) {
			return false
		}
		rest = rest[len(part):]
		if last {
			// The notice ends here, and the cursor sits right after it.
			full := strings.TrimRightFunc(row.text, unicode.IsSpace)
			// The cursor is on this row, the last one of the box, not just in the
			// same column of an earlier row.
			return rest == "" && g.cursorY == row.row && g.cursorX == columns(full)
		}
		// A break inside the notice swallows at most one space, and only where
		// the next word or character no longer fit on this row.
		width := columns(strings.TrimRightFunc(row.text, unicode.IsSpace))
		next := rest
		if strings.HasPrefix(rest, " ") {
			next = rest[1:]
			rest = next
			if first, _, _ := strings.Cut(next, " "); width+1+columns(first) <= g.width {
				return false
			}
		} else if width < g.width {
			return false
		}
		if rest == "" {
			return false
		}
	}
	return false
}

// erase takes back a notice that this wake typed and could not submit. It presses no key unless the box holds exactly that notice. It reports
// whether the notice may still be there. A person typing between the look and
// the keys can lose as many characters as are erased: tmux cannot do both at once.
func (t tmuxServer) erase(ctx context.Context, pane, notice string) (left bool) {
	lines, e := t.screen(ctx, pane)
	if e != nil {
		return true
	}
	// Keys typed at a question or a login screen could answer it.
	g, known := t.cursor(ctx, pane)
	if reason, _ := refused(lines); reason == "blocked" || !known || !onlyNotice(lines, notice, g) {
		return input(lines, notice) == ourNotice
	}
	count := strconv.Itoa(utf8.RuneCountInString(notice))
	// Backspaces rather than C-u, which leaves all but one row of a wrapped line.
	if _, e = t.run(ctx, "send-keys", "-t", pane, "-N", count, "BSpace"); e != nil {
		return true
	}
	pause(ctx, typePause)
	lines, e = t.screen(ctx, pane)
	return e != nil || input(lines, notice) != empty
}

// wake types the notice and presses Enter, looking at the screen again before
// every key. A notice still waiting in the input is only ever sent with Enter,
// never retyped. The returned detail is a fixed marker, never screen content.
func (t tmuxServer) wake(ctx context.Context, session, notice string) (detail string, outcome error) {
	// One pane for the whole wake, whichever pane becomes active meanwhile.
	id, e := t.run(ctx, "display-message", "-p", "-t", "="+session+":", "#{pane_id}")
	pane := strings.TrimSpace(id)
	if e != nil || !strings.HasPrefix(pane, "%") {
		return "", wakeRefusal{"no-session"}
	}
	lines, e := t.screen(ctx, pane)
	if e != nil {
		return "", wakeRefusal{"no-session"}
	}
	if reason, marker := refused(lines); reason != "" {
		return marker, wakeRefusal{reason}
	}
	line := noticePrefix + strings.Join(strings.Fields(notice), " ")
	// However a wake that typed fails, cancelled or not, its notice is not left
	// waiting in the input. One that was there before may be someone else's.
	typed := false
	defer func() {
		if outcome != nil && typed && t.erase(context.WithoutCancel(ctx), pane, line) {
			detail += ", notice left at the prompt"
		}
	}()
	switch input(lines, line) {
	case noPrompt:
		return "no input box recognized", wakeRefusal{"busy"}
	case otherText:
		return "text at the prompt", wakeRefusal{"busy"}
	case ourNotice:
		detail = "an earlier notice was waiting in the input"
	case empty:
		typed = true
		if _, e = t.run(ctx, "send-keys", "-t", pane, "-l", "--", line); e != nil {
			return "typing failed", e
		}
		pause(ctx, typePause)
		if e = ctx.Err(); e != nil {
			return detail, e
		}
		if lines, e = t.screen(ctx, pane); e != nil {
			return "screen unreadable before Enter", e
		}
	}
	if reason, _ := refused(lines); reason != "" || input(lines, line) != ourNotice {
		return "the screen changed before Enter", wakeRefusal{"not-submitted"}
	}
	for _, wait := range submitChecks {
		if _, e = t.run(ctx, "send-keys", "-t", pane, "Enter"); e != nil {
			return "Enter failed", e
		}
		pause(ctx, wait)
		if e = ctx.Err(); e != nil {
			return detail, e
		}
		if lines, e = t.screen(ctx, pane); e != nil {
			return "screen unreadable after Enter", e
		}
		if paneWorking.MatchString(foot(lines)) {
			return detail, nil
		}
		if input(lines, line) == ourNotice {
			if reason, marker := refused(lines); reason != "" {
				return "typed, then " + marker, wakeRefusal{"not-submitted"}
			}
			continue
		}
		// A notice still on the prompt line with more around it is theirs to send;
		// otherwise it was taken.
		if holdsNotice(lines) {
			return "text added after the notice", wakeRefusal{"not-submitted"}
		}
		return detail, nil
	}
	return "typed and not taken", wakeRefusal{"not-submitted"}
}

// holdsNotice says whether the last prompt line still begins with a notice.
func holdsNotice(lines []paneLine) bool {
	i := promptRow(lines)
	if i < 0 {
		return false
	}
	m := paneInput.FindStringSubmatch(lines[i].text)
	return strings.HasPrefix(strings.TrimFunc(m[1], unicode.IsSpace), strings.TrimSpace(noticePrefix))
}

// findTmux looks where tmux is usually installed as well as on PATH, because a
// service starts with a short PATH.
func findTmux() string {
	if path, e := exec.LookPath("tmux"); e == nil {
		return path
	}
	for _, path := range []string{"/opt/homebrew/bin/tmux", "/usr/local/bin/tmux", "/usr/bin/tmux"} {
		if info, e := os.Stat(path); e == nil && !info.IsDir() && info.Mode()&0111 != 0 {
			return path
		}
	}
	return ""
}

// userSockets lists the sockets in the directory where tmux puts this user's.
func userSockets() []string {
	base := os.Getenv("TMUX_TMPDIR")
	if base == "" {
		base = "/tmp"
	}
	found, _ := filepath.Glob(filepath.Join(base, "tmux-"+strconv.Itoa(os.Geteuid()), "*"))
	return slices.DeleteFunc(found, func(path string) bool {
		info, e := os.Lstat(path)
		return e != nil || info.Mode()&os.ModeSocket == 0
	})
}

// tmux does not allow a dot or a colon in a session name.
func sessionName(agent string) string { return strings.ReplaceAll(agent, ".", "_") }

// sessions maps each session name to the sockets that have it, in order. A socket that
// does not answer in time keeps what it listed before, so that a slow moment does
// not stop every listener; one that answers with an error has no sessions.
func sessions(ctx context.Context, binary string, sockets []string, last map[string][]string) map[string][]string {
	found := map[string][]string{}
	for _, socket := range sockets {
		out, e := tmuxServer{binary, socket}.run(ctx, "list-sessions", "-F", "#{session_name}")
		names := strings.Fields(out)
		switch {
		case errors.Is(e, context.DeadlineExceeded):
			names = last[socket]
		case e != nil:
			names = nil
		}
		last[socket] = names
		for _, name := range names {
			found[name] = append(found[name], socket)
		}
	}
	return found
}
