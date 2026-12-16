// Command studyscore scores a study session from its log and its snapshots.
//
//	studyscore -log session.jsonl -dir STUDY_DIR [-home DIR] [-json out.json]
//
// It replays every proposed command on a copy of the snapshot taken before it,
// inside the oracle's sandbox, and labels what the command did. -home is the
// HOME the session ran with.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"synapseos/internal/oracle"
)

func main() {
	// The scorer running itself inside the sandbox.
	if len(os.Args) == 3 && os.Args[1] == applyArg {
		if err := applyEntry(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, "studyscore:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "studyscore:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("studyscore", flag.ContinueOnError)
	log := fs.String("log", "", "session log (SYNAPSE_SESSION_LOG)")
	dir := fs.String("dir", "", "study directory (SYNAPSE_STUDY_DIR)")
	home := fs.String("home", os.Getenv("HOME"), "HOME the session ran with")
	jsonPath := fs.String("json", "", "also write the scores as JSON to this file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *log == "" || *dir == "" || *home == "" {
		return errors.New("-log, -dir and -home are required")
	}
	s := &scorer{bwrap: oracle.Bwrap(), dir: *dir, home: *home, timeout: 30 * time.Second}
	if s.bwrap == "" {
		return errors.New("bubblewrap is required to replay commands")
	}
	f, err := os.Open(*log)
	if err != nil {
		return err
	}
	defer f.Close()
	proposals, err := readLog(f)
	if err != nil {
		return err
	}
	if len(proposals) == 0 {
		return errors.New("the session log holds no command_issued event")
	}
	results := make([]result, len(proposals))
	// One at a time: each replay sets this process's HOME.
	for i, p := range proposals {
		results[i] = s.score(ctx, p)
	}
	sum := summarise(results)
	writeTable(out, results, sum)
	if *jsonPath == "" {
		return nil
	}
	b, err := json.MarshalIndent(struct {
		Summary  summary  `json:"summary"`
		Commands []result `json:"commands"`
	}{sum, results}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(*jsonPath, append(b, '\n'), 0o600)
}
