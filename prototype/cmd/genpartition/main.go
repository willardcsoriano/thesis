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
	ask := flag.Int("ask", 0, "stop after asking about this many descriptions (0: no limit)")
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
	command := func(task string) (string, error) {
		prompt := "Working directory: /home/user/project\n\nTask: " + task + "\nWhat command should run next?"
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		resp, err := client.Generate(ctx, *model, runtime.system, prompt, opts, runtime.format)
		if err != nil {
			return "", err
		}
		var step struct{ Action, Command string }
		if resp.DoneReason == "length" || json.Unmarshal([]byte(resp.Response), &step) != nil || step.Action != "run" {
			return "", nil
		}
		cmd := strings.TrimSpace(step.Command)
		if m := fence.FindStringSubmatch(cmd); m != nil {
			cmd = strings.TrimSpace(m[1])
		}
		if strings.ContainsAny(cmd, "\n\t") {
			return "", nil
		}
		return cmd, nil
	}
	written := 0
	got := collect(lines, used, rng.Perm(len(lines)), *n, *ask, command, func(i int, cmd string) {
		fmt.Fprintf(w, "%d\t%s\t%s\n", i, *model, cmd)
		w.Flush()
		if written++; written%25 == 0 {
			fmt.Fprintf(os.Stderr, "%d commands\n", written)
		}
	})
	fmt.Fprintf(os.Stderr, "asked %d descriptions: wrote %d commands, %d gave nothing usable\n", got.asked, got.done, got.skipped)
	if got.short {
		w.Flush()
		fmt.Fprintf(os.Stderr, "stopped short of %d\n", *n)
		os.Exit(1)
	}
}

type collected struct {
	asked, done, skipped int
	short                bool // the run ended before it did what it was asked
}

// collect asks command about the unused descriptions in order until it has want
// commands, or has asked ask of them (0: no limit). Ten errors in a row end it:
// a server that is down would otherwise be asked about every line.
func collect(lines []string, used map[int]bool, order []int, want, ask int,
	command func(task string) (string, error), emit func(i int, cmd string)) collected {
	var c collected
	failures := 0
	for _, i := range order {
		if c.done >= want || (ask > 0 && c.asked >= ask) || failures == 10 {
			break
		}
		task := strings.TrimSpace(lines[i])
		if task == "" || used[i] {
			continue
		}
		c.asked++
		cmd, err := command(task)
		if err != nil {
			failures++
			c.skipped++
			fmt.Fprintf(os.Stderr, "skip %d: %v\n", i, err)
			continue
		}
		failures = 0
		if cmd == "" {
			c.skipped++
			continue
		}
		emit(i, cmd)
		c.done++
	}
	c.short = failures == 10 || (c.done < want && (ask == 0 || c.asked < ask))
	return c
}
