package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A stand-in for tmux. The "socket" is a directory that holds the session list,
// the screen of the one pane and a record of what was typed and pressed. Enter
// takes the line once the file "takes" exists. A file "then" replaces the screen
// as soon as something has been typed.
const fakeTmux = `#!/bin/sh
dir=$3
shift 3
case $1 in
list-sessions) cat "$dir/sessions" 2>/dev/null || exit 1 ;;
display-message)
	case $5 in
	*cursor_x*) if [ -e "$dir/cursor" ]; then cat "$dir/cursor"; else echo "$(cat "$dir/cursorx" 2>/dev/null || echo 0) $(awk '/^[❯›]/{r=NR-1} END{print r+0}' "$dir/screen") 80"; fi ;;
	*) echo %0 ;;
	esac ;;
capture-pane) cat "$dir/screen" ;;
send-keys)
	if [ "$4" = -N ]; then
		echo "$5 $6" >> "$dir/erased"
		if [ ! -e "$dir/stuck" ]; then printf '──────────────\n❯ \n──────────────\n  footer\n' > "$dir/screen"; fi
	elif [ "$4" = -l ]; then
		printf '%s\n' "$6" >> "$dir/typed"
		printf '──────────────\n❯ %s\n──────────────\n  footer\n' "$6" > "$dir/screen"
		echo $((2 + ${#6})) > "$dir/cursorx"
		if [ -e "$dir/then" ]; then sed "s|NOTICE|$6|" "$dir/then" > "$dir/screen"; fi
	else
		echo "$4" >> "$dir/pressed"
		if [ -e "$dir/takes" ]; then printf 'esc to interrupt\n❯ \n' > "$dir/screen"; fi
	fi ;;
esac
`

func fakePane(t *testing.T, screen string) (tmuxServer, string) {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, "tmux")
	for name, body := range map[string]string{"tmux": fakeTmux, "screen": screen, "sessions": "one\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	pause, checks := typePause, submitChecks
	typePause, submitChecks = time.Millisecond, []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { typePause, submitChecks = pause, checks })
	return tmuxServer{binary, dir}, dir
}

func lines(path string) []string {
	raw, _ := os.ReadFile(path)
	if len(raw) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

// The two input boxes that are recognized, holding the given rows after the sign.
func boxed(rows string) string {
	return "output\n──────────────\n❯ " + rows + "\n──────────────\n  footer\n"
}
func unboxed(rows string) string { return "output\n\n› " + rows + "\n\n  model · folder\n  hints\n" }

func TestTmuxWakeTypesNothingIntoAPaneThatCannotTakeIt(t *testing.T) {
	for screen, reason := range map[string]string{
		"✻ Working (3s · esc to interrupt)\n" + boxed(""):               "busy",
		"Do you want to proceed?\n❯ 1. Yes\n":                           "busy",
		"Please run /login\n" + boxed(""):                               "blocked",
		boxed("half a sentence"):                                        "busy",
		unboxed("\x1b[2msuggested\x1b[0m typed"):                        "busy",
		unboxed("\x1b[7man entry in a menu\x1b[0m"):                     "busy",
		boxed("[mail] 1 new: client inbox and my own words"):            "busy",
		boxed("[mail] a different line"):                                "busy",
		boxed("\n  words on the next row"):                              "busy",
		boxed("\n"):                                                     "busy",
		boxed("\x1b[2msuggested\x1b[0m\n  words on the next row"):       "busy",
		boxed("[mail] 1 new: client inbox\n  and a row of my own"):      "busy",
		boxed("\n  ────────────── and mine"):                            "busy",
		boxed("\n──────────────\n  and mine"):                           "busy",
		boxed("\n  ──────────────\n  and mine"):                         "busy",
		boxed("words\n  ──────────────\n  ❯ "):                          "busy",
		"──────────────\n❯ \n──────────── and mine\n":                   "busy",
		"──────────────\n❯ \n────────────\n  footer\n":                  "busy",
		"───── name ─────\n❯ \n──────────────\n":                        "busy",
		"──────────────\n  ❯ \n──────────────\n":                        "busy",
		"──────────────\n❯ \n──────────────\n  a\n  b\n  c\n  d\n  e\n": "busy",
		unboxed("\n  words on the next row"):                            "busy",
		unboxed("\n\n  words after an empty row"):                       "busy",
		unboxed("[mail] 1 new: client inbox\n  and a row of my own"):    "busy",
		"$ a shell with no prompt sign\n":                               "busy",
		"❯\n":                                                           "busy",
		"──────────────\n❯\n":                                           "busy",
		"output\n\n›\n": "busy",
	} {
		pane, dir := fakePane(t, screen)
		_, e := pane.wake(t.Context(), "one", "1 new: client inbox")
		if r, ok := refusal(e); !ok || r.reason != reason {
			t.Errorf("%q: %v, want %s", screen, e, reason)
		}
		if got := append(lines(dir+"/typed"), lines(dir+"/pressed")...); len(got) != 0 {
			t.Errorf("%q: sent %q", screen, got)
		}
	}
}

// A faint suggestion is how a harness draws an empty prompt.
func TestTmuxWakeTypesAtAnEmptyPrompt(t *testing.T) {
	for _, screen := range []string{
		boxed(""),
		boxed(" "),
		boxed("\x1b[2mTry this\x1b[0m"),
		boxed("\x1b[2ma suggestion long enough\x1b[0m\n  \x1b[2mto wrap\x1b[0m"),
		"──────────────\n\x1b[38;5;246m❯ \x1b[39m\n──────────────\n",
		unboxed("\x1b[2mAsk for anything\x1b[0m"),
		"❯ [mail] 9 new: sent before\nanswered\n" + boxed(""),
	} {
		pane, dir := fakePane(t, screen)
		if err := os.WriteFile(dir+"/takes", nil, 0o600); err != nil {
			t.Fatal(err)
		}
		detail, e := pane.wake(t.Context(), "one", "1 new: client inbox")
		if e != nil || len(lines(dir+"/typed")) != 1 || len(lines(dir+"/pressed")) != 1 {
			t.Errorf("%q: %q %v, typed %q pressed %q", screen, detail, e, lines(dir+"/typed"), lines(dir+"/pressed"))
		}
	}
}

func TestTmuxWakePressesNothingOnceTheScreenHasChanged(t *testing.T) {
	for name, after := range map[string]string{
		"a question":         "Do you want to proceed?\n" + boxed("NOTICE"),
		"a turn":             "esc to interrupt\n" + boxed("NOTICE"),
		"words after it":     boxed("NOTICE and mine"),
		"a row below it":     boxed("NOTICE\n  and mine"),
		"an empty row below": boxed("NOTICE\n"),
		"a typed rule":       boxed("NOTICE\n  ──────────────\n  and mine"),
		"a typed edge":       "──────────────\n❯ NOTICE\n──────────── and mine\n",
		"other words":        boxed("mine"),
		"no box any longer":  "something else\n",
	} {
		pane, dir := fakePane(t, boxed(""))
		if err := os.WriteFile(dir+"/then", []byte(after), 0o600); err != nil {
			t.Fatal(err)
		}
		_, e := pane.wake(t.Context(), "one", "1 new: client inbox")
		if r, ok := refusal(e); !ok || r.reason != "not-submitted" {
			t.Errorf("%s: %v", name, e)
		}
		if got := lines(dir + "/pressed"); len(got) != 0 {
			t.Errorf("%s: pressed %q", name, got)
		}
	}
}

func TestTmuxWakeTypesOnceAndThenOnlyPressesEnter(t *testing.T) {
	pane, dir := fakePane(t, boxed(""))
	_, e := pane.wake(t.Context(), "one", "2 new:\nclient inbox")
	if r, ok := refusal(e); !ok || r.reason != "not-submitted" {
		t.Fatalf("a line that is never taken: %v", e)
	}
	want := []string{"[mail] 2 new: client inbox"}
	if got := lines(dir + "/typed"); !slices.Equal(got, want) {
		t.Fatalf("typed %q", got)
	}
	pressed := len(lines(dir + "/pressed"))
	if pressed != len(submitChecks) {
		t.Fatalf("pressed %d times", pressed)
	}
	// The next try finds the notice still waiting, wrapped by a narrow pane.
	for name, body := range map[string]string{"takes": "", "screen": boxed("[mail] 2 new: cli\n  ent inbox")} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, e = pane.wake(t.Context(), "one", "3 new: client inbox"); e != nil {
		t.Fatal(e)
	}
	if got := lines(dir + "/typed"); !slices.Equal(got, want) {
		t.Fatalf("retyped: %q", got)
	}
	if len(lines(dir+"/pressed")) != pressed+1 {
		t.Fatalf("pressed %q", lines(dir+"/pressed"))
	}
}

// A notice that was typed and not taken is erased, and only when the box holds
// exactly that notice.
func TestTmuxWakeLeavesNoNoticeOfItsOwnUnsent(t *testing.T) {
	for name, tc := range map[string]struct {
		then, detail string
		stuck        bool
		erased       int
	}{
		"never taken":              {"", "typed and not taken", false, 1},
		"a turn began":             {"esc to interrupt\n" + boxed("NOTICE"), "the screen changed before Enter", false, 1},
		"wrapped":                  {boxed("[mail] 1 new: cli\n  ent inbox"), "typed and not taken", false, 1},
		"cursor on an earlier row": {boxed("[mail] 1 new: cli\n  ent inbox"), "typed and not taken, notice left at the prompt", false, 0},
		"erasing fails":            {"", "typed and not taken, notice left at the prompt", true, 1},
		"a space after it":         {boxed("NOTICE "), "typed and not taken, notice left at the prompt", false, 0},
		"words after it":           {boxed("NOTICE and mine"), "the screen changed before Enter", false, 0},
		"a space inside it":        {boxed("[mail] 1 new:  client inbox"), "typed and not taken, notice left at the prompt", false, 0},
		"a space taken out":        {boxed("[mail] 1 new: clientinbox"), "typed and not taken, notice left at the prompt", false, 0},
		"another count":            {boxed("[mail] 7 new: client inbox"), "typed and not taken, notice left at the prompt", false, 0},
		"a login screen":           {"Please run /login\n" + boxed("NOTICE"), "the screen changed before Enter, notice left at the prompt", false, 0},
		"a question instead":       {"Do you want to proceed?\n❯ 1. Yes\n", "the screen changed before Enter", false, 0},
	} {
		pane, dir := fakePane(t, boxed(""))
		if tc.then != "" {
			if err := os.WriteFile(dir+"/then", []byte(tc.then), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if tc.stuck {
			if err := os.WriteFile(dir+"/stuck", nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		// Where the cursor sits and how wide the pane is: right after the notice,
		// except where a test says otherwise.
		if cursor := map[string]string{"wrapped": "11 3 19\n", "cursor on an earlier row": "11 2 19\n", "a space after it": "29 2 80\n"}[name]; cursor != "" {
			if err := os.WriteFile(dir+"/cursor", []byte(cursor), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		detail, e := pane.wake(t.Context(), "one", "1 new: client inbox")
		if r, ok := refusal(e); !ok || r.reason != "not-submitted" || detail != tc.detail {
			t.Errorf("%s: %q %v, want %q", name, detail, e, tc.detail)
		}
		if got := lines(dir + "/erased"); len(got) != tc.erased {
			t.Errorf("%s: erased %q", name, got)
		}
	}
}

// A notice that was in the box before the wake is not erased: the wake did not
// type it, so it cannot tell whose it is.
func TestTmuxWakeErasesNothingItDidNotType(t *testing.T) {
	const notice = "[mail] 1 new: client inbox"
	for name, screen := range map[string]string{
		"not taken": boxed(notice),
		"busy":      "esc to interrupt\n" + boxed(notice),
		"blocked":   "Please run /login\n" + boxed(notice),
	} {
		pane, dir := fakePane(t, screen)
		if _, e := pane.wake(t.Context(), "one", "1 new: client inbox"); e == nil {
			t.Errorf("%s: the wake succeeded", name)
		}
		if got := append(lines(dir+"/typed"), lines(dir+"/erased")...); len(got) != 0 {
			t.Errorf("%s: sent %q", name, got)
		}
	}
}

// A wake that is cancelled after typing still takes its notice back.
func TestTmuxWakeErasesItsNoticeWhenCancelled(t *testing.T) {
	pane, dir := fakePane(t, boxed(""))
	typePause = time.Second
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if _, e := pane.wake(ctx, "one", "1 new: client inbox"); e == nil {
		t.Fatal("a cancelled wake succeeded")
	}
	if got := lines(dir + "/erased"); len(got) != 1 {
		t.Fatalf("erased %q, typed %q", got, lines(dir+"/typed"))
	}
}

// One session name for two profiles, or one name on two sockets, wakes neither.
func TestServeWakesNothingThroughAnAmbiguousSession(t *testing.T) {
	pane, first := fakePane(t, "❯\n")
	_, second := fakePane(t, "❯\n")
	home := t.TempDir()
	profiles := filepath.Join(home, ".config/openagentinbox/seats")
	if err := os.MkdirAll(profiles, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, letter := range map[string]string{"a.b": "a", "a_b": "b", "one": "c"} {
		if err := installProfile(filepath.Join(profiles, name+".json"), profile{"https://inbox.example", name, strings.Repeat(letter, 43)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{first, second} {
		if err := os.WriteFile(dir+"/sessions", []byte("a_b\none\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	look := func(c serveConfig) discovered {
		t.Helper()
		c.Tmux = pane.binary
		d, err := discover(t.Context(), home, c, map[string][]string{})
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(d.agents)
		return d
	}
	listed := serveConfig{TmuxSockets: []string{second, first}}
	d := look(listed)
	if !slices.Equal(d.agents, []string{"one"}) || d.socket["one"] != second || d.idle["a.b"] == "" || d.idle["a_b"] == "" {
		t.Fatal(d.agents, d.idle, d.socket)
	}
	listed.Skip = []string{"a_b"}
	if d = look(listed); !slices.Equal(d.agents, []string{"a.b", "one"}) {
		t.Fatal(d.agents, d.idle)
	}
	if found := sessions(t.Context(), pane.binary, []string{first, second}, map[string][]string{}); len(found["one"]) != 2 {
		t.Fatal(found)
	}
}

// The last prompt line opens the input box, whatever the history above it holds.
func TestTmuxWakeReadsTheWholeInputBox(t *testing.T) {
	for screen, want := range map[string]inputState{
		"❯ [mail] 1 new: x\nanswered\n" + boxed(""): empty,
		boxed(" [mail] 7 new: x"):                   ourNotice,
		unboxed("[mail] 100+ new: x"):               ourNotice,
		boxed("half a sentence"):                    otherText,
		boxed("[mail] 1 new: x\n──────────────"):    noPrompt,
		boxed("[mail] 1 new: x\n  and more"):        otherText,
		"nothing here":                              noPrompt,
		"❯ [mail] 1 new: x":                         noPrompt,
		unboxed("x\n\n  after an empty row"):        noPrompt,
		"output\n\n› \n\n  a\n  b\n  c\n  d":        noPrompt,
		"output\n\n› \n\nnot a footer":              noPrompt,
	} {
		var read []paneLine
		for _, line := range strings.Split(strings.TrimRight(screen, "\n"), "\n") {
			read = append(read, readLine(line))
		}
		if got := input(read, "[mail] 1 new: x"); got != want {
			t.Errorf("%q: %v, want %v", screen, got, want)
		}
	}
}

func TestServeFindsProfilesAndWakesThem(t *testing.T) {
	every := superviseEvery
	superviseEvery = 20 * time.Millisecond
	t.Cleanup(func() { superviseEvery = every })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		waiting := r.Header.Get("Authorization") == "Bearer "+strings.Repeat("a", 43)
		switch r.URL.Path {
		case "/api/agent/watch":
			if waiting && r.URL.Query().Get("after") == "0" {
				w.Write([]byte(`{"cursor":1}`))
				return
			}
			select {
			case <-r.Context().Done():
			case <-time.After(50 * time.Millisecond):
			}
			w.Write([]byte(`{"cursor":0}`))
		case "/api/agent/notice":
			w.Write([]byte(`{"cursor":1,"count":1}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer server.Close()
	pane, dir := fakePane(t, boxed(""))
	if err := os.WriteFile(dir+"/takes", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	profiles := filepath.Join(home, ".config/openagentinbox/seats")
	if err := os.MkdirAll(profiles, 0o700); err != nil {
		t.Fatal(err)
	}
	add := func(name, letter string) {
		t.Helper()
		if err := installProfile(filepath.Join(profiles, name+".json"), profile{server.URL, name, strings.Repeat(letter, 43)}); err != nil {
			t.Fatal(err)
		}
	}
	add("one", "a")
	add("two.b", "b")
	add("left-alone", "c")
	if err := os.WriteFile(filepath.Join(profiles, "broken.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err := json.Marshal(serveConfig{Tmux: pane.binary, TmuxSockets: []string{dir}, Skip: []string{"left-alone"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(serveBase(home)+".json", config, 0o600); err != nil {
		t.Fatal(err)
	}
	type report struct {
		Agents     struct{ Watched, Connected int }
		NotWatched map[string]string `json:"not_watched"`
	}
	await := func(what string, ok func(report, error) bool) {
		t.Helper()
		var last report
		var err error
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			var out bytes.Buffer
			last = report{}
			err = serveReport(home, &out)
			if out.Len() > 0 {
				if e := json.Unmarshal(out.Bytes(), &last); e != nil {
					t.Fatal(e)
				}
			}
			if ok(last, err) {
				return
			}
		}
		t.Fatalf("%s: %+v %v", what, last, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, home) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	await("only the profile with a session is watched", func(r report, e error) bool {
		return e == nil && r.Agents.Watched == 1 && r.Agents.Connected == 1 && r.NotWatched["two.b"] != "" &&
			r.NotWatched["left-alone"] != "" && r.NotWatched["broken"] != ""
	})
	await("the waiting mail is typed", func(report, error) bool { return len(lines(dir+"/typed")) == 1 })
	if line := lines(dir + "/typed")[0]; !strings.HasPrefix(line, "[mail] 1 new: ") {
		t.Errorf("typed %q", line)
	}
	if err := serve(t.Context(), home); err == nil {
		t.Error("a second process started")
	}
	// A session appears for one profile, and a new profile with its session.
	add("three", "d")
	if err := os.WriteFile(dir+"/sessions", []byte("one\ntwo_b\nthree\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	await("new sessions and profiles", func(r report, e error) bool { return e == nil && r.Agents.Connected == 3 })
	if err := os.Remove(filepath.Join(profiles, "three.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/sessions", []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	await("removed profile and session", func(r report, e error) bool { return e == nil && r.Agents.Watched == 1 })
}

func TestServeFindsPairedWorkspaces(t *testing.T) {
	home := t.TempDir()
	const origin = "https://inbox.example"
	if err := os.MkdirAll(filepath.Dir(hostPath(home, origin)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := installProfile(hostPath(home, origin), profile{origin, "host", strings.Repeat("h", 43)}); err != nil {
		t.Fatal(err)
	}
	found, err := discover(t.Context(), home, serveConfig{Wake: []string{"/bin/true"}}, map[string][]string{})
	if err != nil || !slices.Equal(found.origins, []string{origin}) {
		t.Fatal(found.origins, err)
	}
	off := false
	found, err = discover(t.Context(), home, serveConfig{Wake: []string{"/bin/true"}, Onboard: &off}, map[string][]string{})
	if err != nil || len(found.origins) != 0 {
		t.Fatal(found.origins, err)
	}
}

func TestServeServiceDefinitions(t *testing.T) {
	const exe = "/Users/example/Space & Tools/client"
	_, path, body, err := serviceDefinition("darwin", "/Users/example", exe, "org.example.mail")
	if err != nil || !strings.HasSuffix(path, "/Library/LaunchAgents/org.example.mail.plist") || !ours(body) ||
		!strings.Contains(body, "<string>/Users/example/Space &amp; Tools/client</string><string>notify</string><string>serve</string>") ||
		!strings.Contains(body, "<key>HOME</key><string>/Users/example</string>") {
		t.Fatal(path, body, err)
	}
	id, _, body, err := serviceDefinition("linux", "/home/example", "/opt/client", defaultLabel)
	if err != nil || id != defaultLabel+".service" || !ours(body) || !strings.Contains(body, `ExecStart="/opt/client" notify serve`) || !strings.Contains(body, `Environment="HOME=/home/example"`) {
		t.Fatal(id, body, err)
	}
	for _, label := range []string{"", "../x", "a b"} {
		if _, _, _, err = serviceDefinition("darwin", "/Users/example", exe, label); err == nil {
			t.Errorf("accepted the label %q", label)
		}
	}
	file := filepath.Join(t.TempDir(), "service")
	if err = os.WriteFile(file, []byte("someone else's"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = writeService(file, body); err == nil {
		t.Fatal("replaced another definition")
	}
	if err = os.Remove(file); err != nil {
		t.Fatal(err)
	}
	// Only services that run this client are installed again after an upgrade.
	home := t.TempDir()
	for _, platform := range []string{"darwin", "linux"} {
		for label, program := range map[string]string{"mine": "/opt/a & b/client", "other": "/opt/other/client"} {
			_, path, text, err := serviceDefinition(platform, home, program, label)
			if err == nil {
				err = writeService(path, text)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if got := installedLabels(platform, home, "/opt/a & b/client"); !slices.Equal(got, []string{"mine"}) {
			t.Errorf("%s: %q", platform, got)
		}
	}
	for _, next := range []string{body, body + "# newer\n"} {
		if err = writeService(file, next); err != nil {
			t.Fatal(err)
		}
	}
}

func TestServeServiceIsNotInstalledFromAMountedVolume(t *testing.T) {
	const away = "/Volumes/No Such Disk/bin/client"
	if err := onLocalDisk("darwin", "the client", away); err == nil || !strings.Contains(err.Error(), "external or shared volume") {
		t.Error(err)
	}
	for platform, path := range map[string]string{"linux": away, "darwin": filepath.Join(t.TempDir(), "not/yet/there")} {
		if err := onLocalDisk(platform, "the client", path); err != nil {
			t.Error(platform, err)
		}
	}
}
