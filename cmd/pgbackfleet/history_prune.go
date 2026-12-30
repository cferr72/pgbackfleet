package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"pgbackfleet/internal/history"
)

type pruneReport struct {
	Cutoff time.Time `json:"cutoff"`
	history.PruneResult
	Applied     bool   `json:"applied"`
	Backup      string `json:"backup,omitempty"`
	BytesBefore int64  `json:"database_bytes_before"`
	BytesAfter  int64  `json:"database_bytes_after,omitempty"`
}

// runHistoryPrune previews by default. It changes the history only with --apply,
// which needs a path for the backup that is written first.
func runHistoryPrune(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("history prune", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbPath := fs.String("database", "pgbackfleet-history.db", "SQLite history database")
	fleet := fs.String("fleet", "", "fleet id filter")
	olderRaw := fs.String("older-than", "", "age in days (90d) or a Go duration (required)")
	apply := fs.Bool("apply", false, "remove the observations; without it, only report them")
	backup := fs.String("backup", "", "new file for a complete backup, written first (required with --apply)")
	jsonFlag := fs.Bool("json", false, "emit JSON")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "unexpected argument:", fs.Arg(0))
		return 1
	}
	older, err := parseAge(*olderRaw)
	if err != nil {
		fmt.Fprintln(stderr, "--older-than:", err)
		return 1
	}
	if *apply != (*backup != "") {
		fmt.Fprintln(stderr, "--apply and --backup must be used together")
		return 1
	}
	info, err := os.Stat(*dbPath)
	if err != nil {
		fmt.Fprintln(stderr, "history database:", err)
		return 1
	}
	open := history.OpenReadOnly
	if *apply {
		open = history.Open
	}
	s, err := open(*dbPath)
	if err != nil {
		fmt.Fprintln(stderr, "history database:", err)
		return 1
	}
	defer s.Close()
	ctx := context.Background()
	report := pruneReport{Cutoff: time.Now().UTC().Add(-older), Applied: *apply, Backup: *backup, BytesBefore: info.Size()}
	if !*apply {
		if report.PruneResult, err = s.PrunePreview(ctx, *fleet, report.Cutoff); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	} else {
		if report.PruneResult, err = s.Prune(ctx, *fleet, report.Cutoff, *backup); err != nil {
			fmt.Fprintf(stderr, "prune stopped after removing %d observations: %v\n", report.Removed, err)
			return 1
		}
		if report.Removed > 0 {
			// The rows are gone either way; only the file size is affected.
			if err := s.Compact(ctx); err != nil {
				fmt.Fprintln(stderr, "warning: the file was not compacted:", err)
			}
		}
		if info, err = os.Stat(*dbPath); err == nil {
			report.BytesAfter = info.Size()
		}
	}
	if *jsonFlag {
		_ = json.NewEncoder(stdout).Encode(report)
		return 0
	}
	fmt.Fprintf(stdout, "Cutoff: %s\nObservations: %d\nOlder than the cutoff: %d\n", report.Cutoff.Format(time.RFC3339), report.Observations, report.Older)
	if !*apply {
		fmt.Fprintf(stdout, "Removable: %d\nNothing was changed. To remove them, add --apply --backup FILE.\n", report.Removed)
		return 0
	}
	fmt.Fprintf(stdout, "Removed: %d\nBackup: %s\nDatabase bytes: %d -> %d\n", report.Removed, report.Backup, report.BytesBefore, report.BytesAfter)
	return 0
}

// parseAge accepts whole days, which time.ParseDuration does not have.
func parseAge(raw string) (time.Duration, error) {
	age, err := time.ParseDuration(raw)
	if days, ok := strings.CutSuffix(raw, "d"); ok {
		var n int64
		n, err = strconv.ParseInt(days, 10, 32)
		if n > 36500 {
			err = strconv.ErrRange
		}
		age = time.Duration(n) * 24 * time.Hour
	}
	if err != nil || age <= 0 {
		return 0, errors.New("need a positive age such as 90d or 720h")
	}
	return age, nil
}
