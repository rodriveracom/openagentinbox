package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

// The events the client's hook answers.
var hookEvents = []string{"SessionStart", "Stop"}

// A command that hooks-config prints, for any profile and any client path.
var oaiHook = regexp.MustCompile(`^OPENAGENTINBOX_PROFILE=('(?:[^']|'\\'')*') '(?:[^']|'\\'')*' notify hook$`)

func hookGroup(command string) map[string]any {
	return map[string]any{"hooks": []any{map[string]any{"type": "command", "command": command, "timeout": 5}}}
}

type hooksResult struct {
	File    string `json:"file"`
	Changed bool   `json:"changed"`
	DryRun  bool   `json:"dry_run"`
	Backup  string `json:"backup,omitempty"`
}

// claudeSettings is the user settings file of Claude Code.
func claudeSettings() (string, error) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json"), nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".claude", "settings.json"), err
}

// readSettings returns the file as it is, its parsed form and its mode. A file
// that is not there is empty. Anything that is not a plain file is refused.
func readSettings(path string) (raw []byte, doc map[string]any, mode fs.FileMode, err error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, map[string]any{}, 0o600, nil
	}
	if err != nil {
		return nil, nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, 0, fmt.Errorf("%s is not a regular file", path)
	}
	if raw, err = os.ReadFile(path); err != nil {
		return nil, nil, 0, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err = d.Decode(&doc); err != nil || doc == nil {
		return nil, nil, 0, fmt.Errorf("%s is not a JSON object", path)
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, nil, 0, fmt.Errorf("%s holds more than one JSON value", path)
	}
	return raw, doc, info.Mode().Perm(), nil
}

// withoutOwn removes this profile's hooks from every event, with whatever that
// leaves empty. It returns how many each event held and whether each was the
// wanted command, and refuses a shape it cannot read.
func withoutOwn(doc map[string]any, profile, command string) (held map[string][]bool, err error) {
	held = map[string][]bool{}
	if doc["hooks"] == nil {
		return held, nil
	}
	events, ok := doc["hooks"].(map[string]any)
	if !ok {
		return nil, errors.New(`"hooks" is not an object`)
	}
	for event, value := range events {
		groups, ok := value.([]any)
		if !ok {
			return nil, fmt.Errorf("hooks.%s is not a list", event)
		}
		kept := []any{}
		for _, value := range groups {
			group, ok := value.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("hooks.%s holds a group that is not an object", event)
			}
			hooks, ok := group["hooks"].([]any)
			if !ok {
				return nil, fmt.Errorf("hooks.%s holds a group without a list of hooks", event)
			}
			before := len(hooks)
			rest := []any{}
			for _, value := range hooks {
				hook, _ := value.(map[string]any)
				line, _ := hook["command"].(string)
				m := oaiHook.FindStringSubmatch(line)
				if m == nil {
					rest = append(rest, value)
					continue
				}
				// Two seats' hooks in one file would both run in every session.
				if m[1] != shellQuote(profile) {
					return nil, fmt.Errorf("hooks.%s holds the hook of another profile, %s: remove it or use a separate settings file", event, m[1])
				}
				// Only a command hook runs the line: the same text under another type, or
				// none, is not this hook.
				kind, _ := hook["type"].(string)
				held[event] = append(held[event], line == command && kind == "command")
			}
			if len(rest) == before {
				kept = append(kept, group)
			} else if len(rest) > 0 {
				group["hooks"] = rest
				kept = append(kept, group)
			}
		}
		if len(kept) == 0 && len(held[event]) > 0 {
			delete(events, event)
		} else {
			events[event] = kept
		}
	}
	return held, nil
}

// hookProblems says what differs from exactly one wanted hook at each event.
func hookProblems(held map[string][]bool) (problems []string) {
	events := slices.Clone(hookEvents)
	for event := range held {
		if !slices.Contains(events, event) {
			problems = append(problems, event+": holds a mail hook it should not")
		}
	}
	for _, event := range events {
		switch got := held[event]; {
		case len(got) == 0:
			problems = append(problems, event+": the mail hook is missing")
		case len(got) > 1:
			problems = append(problems, fmt.Sprintf("%s: the mail hook is there %d times", event, len(got)))
		case !got[0]:
			problems = append(problems, event+": the mail hook runs another client path")
		}
	}
	slices.Sort(problems)
	return problems
}

func hooksCheck(path, profile, command string) ([]string, error) {
	_, doc, _, err := readSettings(path)
	if err != nil {
		return nil, err
	}
	held, err := withoutOwn(doc, profile, command)
	if err != nil {
		return nil, err
	}
	return hookProblems(held), nil
}

// hooksInstall leaves exactly one of this profile's hooks at each event and
// everything else as it was, apart from the order of keys and the indentation.
func hooksInstall(path, profile, command string, dryRun bool) (result hooksResult, err error) {
	result = hooksResult{File: path, DryRun: dryRun}
	raw, doc, mode, err := readSettings(path)
	if err != nil {
		return result, err
	}
	held, err := withoutOwn(doc, profile, command)
	if err != nil {
		return result, err
	}
	if len(hookProblems(held)) == 0 {
		return result, nil
	}
	result.Changed = true
	if dryRun {
		return result, nil
	}
	events, _ := doc["hooks"].(map[string]any)
	if events == nil {
		events = map[string]any{}
		doc["hooks"] = events
	}
	for _, event := range hookEvents {
		groups, _ := events[event].([]any)
		events[event] = append(groups, hookGroup(command))
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err = encoder.Encode(doc); err != nil {
		return result, err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return result, err
	}
	if raw != nil {
		// The settings can hold secrets, so the copy is the owner's alone.
		backup := path + ".oai-backup-" + time.Now().UTC().Format("20060102T150405.000000000Z")
		if err = os.WriteFile(backup, raw, 0o600); err != nil {
			return result, err
		}
		result.Backup = backup
	}
	temp, err := os.CreateTemp(dir, ".settings-*")
	if err != nil {
		return result, err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(out.Bytes())
	if err = errors.Join(err, temp.Chmod(mode), temp.Sync(), temp.Close()); err != nil {
		return result, err
	}
	// Claude Code writes this file too: do not replace a change made meanwhile.
	if now, err := os.ReadFile(path); raw != nil && (err != nil || !bytes.Equal(now, raw)) {
		return result, fmt.Errorf("%s changed while it was being edited", path)
	}
	if raw != nil {
		return result, os.Rename(temp.Name(), path)
	}
	// There was no file: publish without replacing one that appeared meanwhile.
	return result, publishNew(temp.Name(), path)
}

// publishNew puts the finished temp file at path only if nothing is there. The
// file appears whole or not at all: where a hard link cannot do that, nothing is
// published and the settings stay as they were.
func publishNew(temp, path string) error {
	err := os.Link(temp, path)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s was created while it was being edited", path)
	}
	if err != nil {
		return fmt.Errorf("%s cannot be published without replacing a file that may appear meanwhile: %w", path, err)
	}
	return nil
}
