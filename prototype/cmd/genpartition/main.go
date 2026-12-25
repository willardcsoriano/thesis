// Command genpartition asks the deployed model for a command for each NL2Bash
// description and writes the commands it produced, ready for corpusgen -from.
//
// The point is a partition of model-generated commands: the recoverability analysis
// is about commands a language model writes, and NL2Bash's own commands are written by
// people. The system prompt, reply format and options are the runtime's, read from its
// source (runtime.go). The task prompt is round 6's: a working directory and the task,
// with no folder listing.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"regexp"
	"strings"
	"time"

	"synapseos/internal/ollama"
)

var (
	srcRe = regexp.MustCompile(`"(?:nl2bash|model):(\d+)"`)
	fence = regexp.MustCompile("(?s)^```[a-z]*\n?(.*?)\n?```$")
)

func main() {
	nl := flag.String("nl", "pilot/nl2bash_all.nl", "NL2Bash descriptions, one per line")
	exclude := flag.String("exclude", "pilot/corpus.jsonl,pilot/corpus2.jsonl,pilot/corpus3.jsonl", "corpora whose NL2Bash indices to skip")
	n := flag.Int("n", 300, "how many commands to write")
	seed := flag.Int64("seed", 20260924, "random seed")
	model := flag.String("model", "qwen2.5-coder:3b", "model name")
	url := flag.String("url", "http://127.0.0.1:11435", "Ollama base URL")
	out := flag.String("out", "pilot/generated6.tsv", "output: index<TAB>model<TAB>command")
	prompts := flag.String("prompts", "cmd/synapse/prompts.go", "the runtime source holding its prompt and reply format")
	flag.Parse()
	runtime, err := readRuntime(*prompts)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	raw, err := os.ReadFile(*nl)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	lines := strings.Split(string(raw), "\n")
	used := map[int]bool{}
	for _, p := range strings.Split(*exclude, ",") {
		b, err := os.ReadFile(strings.TrimSpace(p))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		for _, m := range srcRe.FindAllStringSubmatch(string(b), -1) {
			var i int
			fmt.Sscan(m[1], &i)
			used[i] = true
		}
	}
	rng := rand.New(rand.NewSource(*seed))
	client := ollama.New(*url)
	f, err := os.Create(*out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	defer w.Flush()

	opts := map[string]any{"temperature": 0, "num_ctx": 8192, "num_predict": runtime.maxTokens}
	done, skipped, failures := 0, 0, 0
	for _, i := range rng.Perm(len(lines)) {
		if done >= *n {
			break
		}
		task := strings.TrimSpace(lines[i])
		if task == "" || used[i] {
			continue
		}
		prompt := "Working directory: /home/user/project\n\nTask: " + task + "\nWhat command should run next?"
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		resp, err := client.Generate(ctx, *model, runtime.system, prompt, opts, runtime.format)
		cancel()
		if err != nil {
			skipped++
			fmt.Fprintf(os.Stderr, "skip %d: %v\n", i, err)
			// A server that is down would otherwise be asked about every line.
			if failures++; failures == 10 {
				break
			}
			continue
		}
		failures = 0
		var step struct{ Action, Command string }
		if resp.DoneReason == "length" || json.Unmarshal([]byte(resp.Response), &step) != nil || step.Action != "run" {
			skipped++
			continue
		}
		cmd := strings.TrimSpace(step.Command)
		if m := fence.FindStringSubmatch(cmd); m != nil {
			cmd = strings.TrimSpace(m[1])
		}
		if cmd == "" || strings.ContainsAny(cmd, "\n\t") {
			skipped++
			continue
		}
		fmt.Fprintf(w, "%d\t%s\t%s\n", i, *model, cmd)
		w.Flush()
		done++
		if done%25 == 0 {
			fmt.Fprintf(os.Stderr, "%d commands\n", done)
		}
	}
	fmt.Fprintf(os.Stderr, "wrote %d commands, %d descriptions gave nothing usable\n", done, skipped)
	if done < *n {
		w.Flush()
		fmt.Fprintf(os.Stderr, "stopped short of %d\n", *n)
		os.Exit(1)
	}
}
