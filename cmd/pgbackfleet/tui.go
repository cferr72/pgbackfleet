package main

import (
	"flag"
	"fmt"
	"os"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/tui"
)

func runTUI(args []string, out, errOut *os.File) int {
	fs := flag.NewFlagSet("tui", flag.ContinueOnError)
	fs.SetOutput(errOut)
	demo := fs.Bool("demo", false, "run the deterministic synthetic fleet demo")
	path := fs.String("config", "", "explicit offline fleet configuration; no hosts are discovered or contacted")
	clusters := fs.Int("clusters", 50, "demo fleet size (5, 20, 50, 250, or 1000)")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if *demo && *path != "" {
		fmt.Fprintln(errOut, "choose --demo or --config")
		return 1
	}
	var m tui.Model
	if *demo {
		if *clusters < 1 || *clusters > 1000 {
			fmt.Fprintln(errOut, "--clusters must be between 1 and 1000")
			return 1
		}
		m = tui.New(tui.DemoRows(*clusters))
	} else if *path != "" {
		c, e := config.Load(*path)
		if e != nil {
			fmt.Fprintln(errOut, "configuration invalid:", e)
			return 1
		}
		m = tui.New(make([]tui.FleetRow, 0, len(c.Targets)))
		sites := map[string]string{}
		for _, s := range c.Sites {
			sites[s.ID] = s.Name
			if sites[s.ID] == "" {
				sites[s.ID] = s.ID
			}
		}
		hosts := map[string]string{}
		for _, h := range c.Hosts {
			hosts[h.ID] = sites[h.SiteID]
		}
		clustersByID := map[string]config.Cluster{}
		for _, cl := range c.Clusters {
			clustersByID[cl.ID] = cl
		}
		for _, t := range c.Targets {
			cl := clustersByID[t.ClusterID]
			for _, r := range t.Repositories {
				m.Rows = append(m.Rows, tui.FleetRow{Host: t.HostID, Site: hosts[t.HostID], Cluster: t.ClusterID, Stanza: t.Stanza, Repository: r.ID, PG: "unknown", Latest: "unknown", Chain: "UNKNOWN", Policy: "UNKNOWN", Freshness: "UNKNOWN", Criticality: cl.Criticality})
			}
		}
	} else {
		m = tui.New(nil)
	}
	if e := tui.Run(m); e != nil {
		fmt.Fprintln(errOut, "TUI failed:", e)
		return 1
	}
	return 0
}
