package main

import (
	"flag"
	"fmt"
	"os"
	"pgbackfleet/internal/tui"
	"time"
)

func runTUI(args []string, out, errOut *os.File) int {
	fs := flag.NewFlagSet("tui", flag.ContinueOnError)
	fs.SetOutput(errOut)
	demo := fs.Bool("demo", false, "run the deterministic synthetic fleet demo")
	live := fs.Bool("live", false, "explicitly refresh configured targets using read-only pgBackRest info collection")
	path := fs.String("config", "", "explicit offline fleet configuration; no hosts are discovered or contacted")
	fixtureDir := fs.String("fixture-dir", "", "offline pgBackRest info JSON fixtures for configured targets")
	historyDB := fs.String("history-db", "", "explicit local SQLite observation database")
	refreshInterval := fs.String("refresh-interval", "", "periodic read-only refresh interval (requires --live; disabled by default)")
	clusters := fs.Int("clusters", 50, "demo fleet size (50 or 250)")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if *demo && (*path != "" || *fixtureDir != "" || *historyDB != "" || *live) {
		fmt.Fprintln(errOut, "choose --demo or configured input flags")
		return 1
	}
	if *live && *path == "" {
		fmt.Fprintln(errOut, "--live requires --config and is not available in demo mode")
		return 1
	}
	var interval time.Duration
	if *refreshInterval != "" {
		if !*live {
			fmt.Fprintln(errOut, "--refresh-interval requires --live")
			return 1
		}
		var err error
		interval, err = time.ParseDuration(*refreshInterval)
		if err != nil || interval <= 0 {
			fmt.Fprintln(errOut, "--refresh-interval must be a positive duration")
			return 1
		}
	}
	if !*demo && *clusters != 50 {
		fmt.Fprintln(errOut, "--clusters applies only with --demo")
		return 1
	}
	var d *tui.Dataset
	var err error
	if *demo {
		d, err = tui.LoadDemo(*clusters)
	} else if *path != "" {
		d, err = tui.LoadConfigured(*path, *fixtureDir, *historyDB)
		if err != nil {
			fmt.Fprintln(errOut, "configuration invalid:", err)
			return 1
		}
	} else {
		if len(fs.Args()) != 0 {
			fmt.Fprintln(errOut, "unexpected tui arguments; use --demo or --config <path>")
			return 1
		}
		if e := tui.Run(tui.NewDatasetModel(nil)); e != nil {
			fmt.Fprintln(errOut, "TUI failed:", e)
			return 1
		}
		return 0
	}
	if err != nil {
		fmt.Fprintln(errOut, "TUI data preparation failed:", err)
		return 1
	}
	m := tui.NewDatasetModel(d)
	m.LiveEnabled = *live
	m.RefreshInterval = interval
	if interval > 0 {
		m.RefreshTimerID = 1
		m.NextRefreshAt = time.Now().UTC().Add(interval)
	}
	if e := tui.Run(m); e != nil {
		fmt.Fprintln(errOut, "TUI failed:", e)
		return 1
	}
	return 0
}
