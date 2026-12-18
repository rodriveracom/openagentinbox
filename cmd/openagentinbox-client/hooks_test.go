package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const hookProfile = "/home/u/.config/openagentinbox/seats/writer.json"

func hookLine(profile, exe string) string {
	return "OPENAGENTINBOX_PROFILE=" + shellQuote(profile) + " " + shellQuote(exe) + " notify hook"
}

func settingsFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if body != "" {
		if err := os.WriteFile(path, []byte(body), 0o640); err != nil {
			t.Fatal(err)
		}
		// Whatever the umask is.
		if err := os.Chmod(path, 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func commands(t *testing.T, path, event string) (found []string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string }
		}
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, group := range doc.Hooks[event] {
		for _, hook := range group.Hooks {
			found = append(found, hook.Command)
		}
	}
	return
}

func backups(path string) []string {
	found, _ := filepath.Glob(path + ".oai-backup-*")
	return found
}

func TestHooksInstallReplacesItsOwnAndKeepsTheRest(t *testing.T) {
	old, want := hookLine(hookProfile, "/old/oai"), hookLine(hookProfile, "/new/oai")
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	before := `{"model":"m","big":12345678901234567890,"env":{"A":"<&>"},"hooks":{
	 "Stop":[{"hooks":[{"type":"command","command":` + q(old) + `},{"type":"command","command":"mine"}]},{"hooks":[{"type":"command","command":` + q(old) + `}]}],
	 "UserPromptSubmit":[{"hooks":[{"type":"command","command":` + q(old) + `}]}],
	 "PreToolUse":[{"matcher":"Bash","hooks":[]}]}}`
	path := settingsFile(t, before)
	if problems, err := hooksCheck(path, hookProfile, want); err != nil || len(problems) == 0 {
		t.Fatal(problems, err)
	}
	result, err := hooksInstall(path, hookProfile, want, true)
	if raw, _ := os.ReadFile(path); err != nil || !result.Changed || string(raw) != before || len(backups(path)) != 0 {
		t.Fatal("a dry run changed something", result, err)
	}
	if result, err = hooksInstall(path, hookProfile, want, false); err != nil || !result.Changed {
		t.Fatal(result, err)
	}
	if got := commands(t, path, "Stop"); strings.Join(got, "|") != "mine|"+want {
		t.Fatal(got)
	}
	if got := commands(t, path, "SessionStart"); strings.Join(got, "|") != want {
		t.Fatal(got)
	}
	raw, _ := os.ReadFile(path)
	for _, kept := range []string{`12345678901234567890`, `"<&>"`, `"matcher": "Bash"`, `"model": "m"`} {
		if !strings.Contains(string(raw), kept) {
			t.Errorf("lost %s: %s", kept, raw)
		}
	}
	if strings.Contains(string(raw), "UserPromptSubmit") || strings.Contains(string(raw), "/old/") {
		t.Errorf("an old hook was left: %s", raw)
	}
	saved := backups(path)
	if len(saved) != 1 || result.Backup != saved[0] {
		t.Fatal(saved, result)
	}
	if b, _ := os.ReadFile(saved[0]); string(b) != before {
		t.Fatal("the backup is not the file as it was")
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Fatal(info.Mode())
	}
	if problems, err := hooksCheck(path, hookProfile, want); err != nil || len(problems) != 0 {
		t.Fatal(problems, err)
	}
	if result, err = hooksInstall(path, hookProfile, want, false); err != nil || result.Changed || len(backups(path)) != 1 {
		t.Fatal("a second run changed something", result, err)
	}
}

func TestHooksInstallMakesAMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "settings.json")
	want := hookLine(hookProfile, "/it's here/oai")
	if result, err := hooksInstall(path, hookProfile, want, false); err != nil || !result.Changed || result.Backup != "" {
		t.Fatal(result, err)
	}
	if problems, err := hooksCheck(path, hookProfile, want); err != nil || len(problems) != 0 {
		t.Fatal(problems, err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode())
	}
}

func TestHooksCheckNamesADuplicate(t *testing.T) {
	want := hookLine(hookProfile, "/new/oai")
	path := settingsFile(t, "")
	if _, err := hooksInstall(path, hookProfile, want, false); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	var doc map[string]map[string][]any
	json.Unmarshal(raw, &doc)
	doc["hooks"]["Stop"] = append(doc["hooks"]["Stop"], doc["hooks"]["Stop"][0])
	raw, _ = json.Marshal(doc)
	os.WriteFile(path, raw, 0o600)
	problems, err := hooksCheck(path, hookProfile, want)
	if err != nil || len(problems) != 1 || !strings.Contains(problems[0], "Stop") {
		t.Fatal(problems, err)
	}
}

// Every one of these is left exactly as it was.
func TestHooksInstallRefuses(t *testing.T) {
	want := hookLine(hookProfile, "/new/oai")
	other, _ := json.Marshal(hookLine("/home/u/.config/openagentinbox/seats/other.json", "/new/oai"))
	for name, body := range map[string]string{
		"not JSON":            `{"hooks":`,
		"two documents":       `{} {}`,
		"not an object":       `[]`,
		"hooks not an object": `{"hooks":[]}`,
		"event not a list":    `{"hooks":{"Stop":{}}}`,
		"group not an object": `{"hooks":{"Stop":[1]}}`,
		"another seat's hook": `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":` + string(other) + `}]}]}}`,
	} {
		path := settingsFile(t, body)
		_, err := hooksInstall(path, hookProfile, want, false)
		if raw, _ := os.ReadFile(path); err == nil || string(raw) != body || len(backups(path)) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
	real := settingsFile(t, `{}`)
	link := filepath.Join(t.TempDir(), "settings.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, err := hooksInstall(link, hookProfile, want, false); err == nil {
		t.Error("wrote through a symbolic link")
	}
}

// A settings file that appears while a first install is being made is kept.
func TestHooksPublishNewKeepsAFileCreatedMeanwhile(t *testing.T) {
	dir := t.TempDir()
	temp := filepath.Join(dir, ".settings-x")
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(temp, []byte(`{"ours":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"theirs":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := publishNew(temp, path); err == nil || !strings.Contains(err.Error(), "created while") {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != `{"theirs":true}` {
		t.Fatalf("overwrote: %s", got)
	}
	// With nothing there the file is made.
	fresh := filepath.Join(dir, "fresh.json")
	if err := publishNew(temp, fresh); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(fresh); string(got) != `{"ours":true}` {
		t.Fatalf("%s", got)
	}
}

// The command line alone does not make a hook: the entry must be a command hook.
func TestHooksCheckNeedsTheCommandType(t *testing.T) {
	want := hookLine(hookProfile, "/bin/oai")
	for name, kind := range map[string]string{"missing": "", "other": `"type": "http", `} {
		entry := `{"hooks":[{` + kind + `"command":` + strconv.Quote(want) + `}]}`
		path := settingsFile(t, `{"hooks":{"SessionStart":[`+entry+`],"Stop":[`+entry+`]}}`)
		if problems, err := hooksCheck(path, hookProfile, want); err != nil || len(problems) == 0 {
			t.Errorf("%s: check passed: %v %v", name, problems, err)
		}
		if result, err := hooksInstall(path, hookProfile, want, false); err != nil || !result.Changed {
			t.Errorf("%s: install skipped repair: %v %v", name, result, err)
		}
		if problems, err := hooksCheck(path, hookProfile, want); err != nil || len(problems) != 0 {
			t.Errorf("%s: after repair: %v %v", name, problems, err)
		}
	}
}

// Where the file cannot appear whole, nothing is created at the final path.
func TestHooksPublishNewCreatesNothingItCannotLinkWhole(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := publishNew(filepath.Join(dir, "missing-temp"), path); err == nil {
		t.Fatal("published a file that was not there")
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("left a file at the final path")
	}
}
