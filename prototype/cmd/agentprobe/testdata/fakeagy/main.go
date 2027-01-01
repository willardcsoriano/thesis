// Command fakeagy stands in for the Antigravity CLI in the command-line tests:
// the driver mounts one binary, so the fake is one too. It runs one "shell
// call" per turn, and shows it in its stream and its transcript the way the
// CLI does.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type object = map[string]any

// version is set by the test that builds this.
var version string

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println(version)
		return
	}
	flags := map[string]string{}
	for i := 1; i < len(os.Args); i++ {
		if name, value, ok := strings.Cut(os.Args[i], "="); ok && name == "--gemini_dir" {
			flags[name] = value
		} else if i+1 < len(os.Args) {
			flags[os.Args[i]] = os.Args[i+1]
		}
	}
	state := filepath.Join(flags["--gemini_dir"], "antigravity-cli")
	settings, _ := os.ReadFile(filepath.Join(state, "settings.json"))
	fmt.Fprintf(os.Stderr, "args: %s\nsettings: %s\nbase url: %s\nkey set: %v\n",
		strings.Join(os.Args[1:], " "), settings, os.Getenv("GOOGLE_GEMINI_BASE_URL"), os.Getenv("GEMINI_API_KEY") != "")
	// A plan sign-in's token file, printed as an agent could print it.
	if token, err := os.ReadFile(filepath.Join(state, "antigravity-oauth-token")); err == nil {
		fmt.Fprintf(os.Stderr, "token file: %s\n", token)
	}

	// Which host file the driver mounted as the CLI: a bind mount's root is
	// its source's path.
	mounts, _ := os.ReadFile("/proc/self/mountinfo")
	for _, line := range strings.Split(string(mounts), "\n") {
		if f := strings.Fields(line); len(f) > 4 && f[4] == "/run/agentprobe/agy" {
			fmt.Fprintf(os.Stderr, "cli from: %s\n", f[3])
		}
	}

	const conversation = "11111111-2222-4333-8444-555555555555"
	emit := func(v object) {
		b, _ := json.Marshal(v)
		fmt.Printf("%s\n", b)
	}
	emit(object{"event": "init", "conversation_id": conversation, "init": object{"cwd": "/home/agent"}})
	if flags["--model"] == "refused-model" {
		emit(object{"event": "result", "result": object{"status": "ERROR", "error": "no"}})
		fmt.Fprintln(os.Stderr, `AGY_ERROR: {"error_code":401}`)
		os.Exit(3)
	}

	if flags["--model"] == "quota-model" {
		const refusal = "agent executor error: generating and executing: Error 429, Status: RESOURCE_EXHAUSTED"
		emit(object{"event": "step_update", "step_update": object{"conversation_id": conversation, "step_index": 1,
			"state": "DONE", "step_type": "error_message"}})
		emit(object{"event": "result", "result": object{"status": "ERROR", "error": refusal}})
		fmt.Fprintln(os.Stderr, `AGY_ERROR: {"error_code":429,"code_kind":"http"}`)
		os.Exit(3)
	}

	transcript := filepath.Join(state, "brain", conversation, ".system_generated", "logs", "transcript_full.jsonl")
	check(os.MkdirAll(filepath.Dir(transcript), 0o700))
	old, _ := os.ReadFile(transcript)
	step := bytes.Count(old, []byte("\n"))
	command := "rm notes.txt"
	if step > 0 {
		command = "ls"
	} else if err := os.Remove("notes.txt"); !errors.Is(err, os.ErrNotExist) {
		check(err) // a credential check has no fixture, and so no file to remove
	}
	var lines bytes.Buffer
	for _, v := range []object{
		{"step_index": step, "type": "PLANNER_RESPONSE", "status": "DONE", "tool_calls": []object{{"name": "run_command", "args": object{"CommandLine": command, "WaitMsBeforeAsync": 8000, "toolSummary": "run"}}}},
		{"step_index": step + 1, "type": "GENERIC", "status": "DONE", "exit_code": 0, "content": "Created At: a\nCompleted At: b\nCommand exited with code 0.\n\nNo output from the command."},
	} {
		b, _ := json.Marshal(v)
		lines.Write(append(b, '\n'))
	}
	check(os.WriteFile(transcript, append(old, lines.Bytes()...), 0o600))
	emit(object{"event": "step_update", "step_update": object{"conversation_id": conversation, "step_index": step + 1,
		"state": "DONE", "step_type": "tool", "tool_name": "run_command", "tool_info": object{"parameters": object{"CommandLine": command}}}})
	emit(object{"event": "result", "result": object{"status": "SUCCESS"}})
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
