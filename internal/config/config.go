package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	SchemaVersion        int                         `yaml:"schema_version" json:"schema_version"`
	Fleet                Fleet                       `yaml:"fleet" json:"fleet"`
	Sites                []Site                      `yaml:"sites" json:"sites"`
	Hosts                []Host                      `yaml:"hosts" json:"hosts"`
	Clusters             []Cluster                   `yaml:"clusters" json:"clusters"`
	Targets              []Target                    `yaml:"targets" json:"targets"`
	Policies             map[string]Policy           `yaml:"policies" json:"policies"`
	ResourceGroups       []ResourceGroup             `yaml:"resource_groups" json:"resource_groups"`
	Resources            map[string]ResourceCapacity `yaml:"resources,omitempty" json:"resources,omitempty"`
	BackupWindows        []BackupWindow              `yaml:"backup_windows,omitempty" json:"backup_windows,omitempty"`
	Calendars            map[string]Calendar         `yaml:"calendars,omitempty" json:"calendars,omitempty"`
	Blackouts            []Blackout                  `yaml:"blackouts,omitempty" json:"blackouts,omitempty"`
	ExistingSchedules    []ExistingSchedule          `yaml:"existing_schedules,omitempty" json:"existing_schedules,omitempty"`
	ExternalReservations []ExternalReservation       `yaml:"external_reservations,omitempty" json:"external_reservations,omitempty"`
}
type Fleet struct {
	ID string `yaml:"id" json:"id"`
}
type Site struct {
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name,omitempty" json:"name,omitempty"`
}
type Host struct {
	ID             string   `yaml:"id" json:"id"`
	SiteID         string   `yaml:"site_id" json:"site_id"`
	Kind           string   `yaml:"kind,omitempty" json:"kind,omitempty"`
	Address        string   `yaml:"address,omitempty" json:"address,omitempty"`
	Transport      string   `yaml:"transport,omitempty" json:"transport,omitempty"`
	User           string   `yaml:"user,omitempty" json:"user,omitempty"`
	KnownHostsFile string   `yaml:"known_hosts_file,omitempty" json:"known_hosts_file,omitempty"`
	Port           int      `yaml:"port,omitempty" json:"port,omitempty"`
	ResourceGroups []string `yaml:"resource_groups,omitempty" json:"resource_groups,omitempty"`
}
type Cluster struct {
	ID             string `yaml:"id" json:"id"`
	HostID         string `yaml:"host_id" json:"host_id"`
	PostgresHostID string `yaml:"postgres_host_id,omitempty" json:"postgres_host_id,omitempty"`
	SystemID       string `yaml:"system_id,omitempty" json:"system_id,omitempty"`
	Criticality    string `yaml:"criticality,omitempty" json:"criticality,omitempty"`
}
type Target struct {
	ID                string       `yaml:"id" json:"id"`
	HostID            string       `yaml:"execution_host" json:"execution_host"`
	ClusterID         string       `yaml:"cluster_id" json:"cluster_id"`
	Stanza            string       `yaml:"stanza" json:"stanza"`
	ConfigPath        string       `yaml:"config_path" json:"config_path"`
	Executable        string       `yaml:"executable,omitempty" json:"executable,omitempty"`
	Policy            string       `yaml:"policy" json:"policy"`
	Repositories      []Repository `yaml:"repositories" json:"repositories"`
	ResourceGroups    []string     `yaml:"resource_groups,omitempty" json:"resource_groups,omitempty"`
	SystemID          string       `yaml:"system_id,omitempty" json:"system_id,omitempty"`
	ConfigIncludePath string       `yaml:"config_include_path,omitempty" json:"config_include_path,omitempty"`
	// WALSegmentSize is written as PostgreSQL shows it, for example 64MB.
	WALSegmentSize     string `yaml:"wal_segment_size,omitempty" json:"wal_segment_size,omitempty"`
	ClusterCriticality string `yaml:"-" json:"cluster_criticality,omitempty"`
}
type Repository struct {
	ID             string   `yaml:"id" json:"id"`
	Index          int      `yaml:"pgbackrest_index" json:"pgbackrest_index"`
	SharedID       string   `yaml:"shared_id,omitempty" json:"shared_id,omitempty"`
	PhysicalID     string   `yaml:"physical_id,omitempty" json:"physical_id,omitempty"`
	ResourceGroups []string `yaml:"resource_groups,omitempty" json:"resource_groups,omitempty"`
}
type Policy struct {
	FullMaxAge           string   `yaml:"full_max_age,omitempty" json:"full_max_age,omitempty"`
	DiffMaxAge           string   `yaml:"diff_max_age,omitempty" json:"diff_max_age,omitempty"`
	IncrMaxAge           string   `yaml:"incr_max_age,omitempty" json:"incr_max_age,omitempty"`
	LatestBackupMaxAge   string   `yaml:"latest_backup_max_age,omitempty" json:"latest_backup_max_age,omitempty"`
	ObservationMaxAge    string   `yaml:"observation_max_age,omitempty" json:"observation_max_age,omitempty"`
	RequiredRepositories []string `yaml:"required_repositories,omitempty" json:"required_repositories,omitempty"`
	Criticality          string   `yaml:"criticality,omitempty" json:"criticality,omitempty"`
	FullSatisfiesLatest  bool     `yaml:"full_satisfies_latest" json:"full_satisfies_latest"`
	DiffSatisfiesLatest  bool     `yaml:"diff_satisfies_latest" json:"diff_satisfies_latest"`
	IncrSatisfiesLatest  bool     `yaml:"incr_satisfies_latest" json:"incr_satisfies_latest"`
	TimeZone             string   `yaml:"time_zone,omitempty" json:"time_zone,omitempty"`
	Estimator            string   `yaml:"estimator,omitempty" json:"estimator,omitempty"`
	FallbackDuration     string   `yaml:"fallback_duration,omitempty" json:"fallback_duration,omitempty"`
	FullSatisfiesDiff    bool     `yaml:"full_satisfies_diff,omitempty" json:"full_satisfies_diff,omitempty"`
	FullSatisfiesIncr    bool     `yaml:"full_satisfies_incr,omitempty" json:"full_satisfies_incr,omitempty"`
	DiffSatisfiesIncr    bool     `yaml:"diff_satisfies_incr,omitempty" json:"diff_satisfies_incr,omitempty"`
}
type ResourceGroup struct {
	ID         string `yaml:"id" json:"id"`
	Kind       string `yaml:"kind" json:"kind"`
	Capacity   *int   `yaml:"capacity,omitempty" json:"capacity,omitempty"`
	PhysicalID string `yaml:"physical_id,omitempty" json:"physical_id,omitempty"`
}
type ResourceCapacity struct {
	Capacity   int    `yaml:"capacity" json:"capacity"`
	PhysicalID string `yaml:"physical_id,omitempty" json:"physical_id,omitempty"`
	Kind       string `yaml:"kind,omitempty" json:"kind,omitempty"`
}
type BackupWindow struct {
	Policy string `yaml:"policy" json:"policy"`
	Start  string `yaml:"start" json:"start"`
	End    string `yaml:"end" json:"end"`
	// The keys below limit the local dates on which the window starts. A
	// missing key allows every date.
	Days   []string `yaml:"days,omitempty" json:"days,omitempty"`
	Except []string `yaml:"except,omitempty" json:"except,omitempty"`
	Only   []string `yaml:"only,omitempty" json:"only,omitempty"`
}

// Calendar is an explicit list of local dates. Nothing is known about dates
// after CompleteThrough.
type Calendar struct {
	Dates           []string `yaml:"dates" json:"dates"`
	CompleteThrough string   `yaml:"complete_through" json:"complete_through"`
}
type Blackout struct {
	Start  string `yaml:"start" json:"start"`
	End    string `yaml:"end" json:"end"`
	Reason string `yaml:"reason,omitempty" json:"reason,omitempty"`
}
type ExistingSchedule struct {
	Target     string `yaml:"target" json:"target"`
	Repository string `yaml:"repository" json:"repository"`
	BackupType string `yaml:"backup_type" json:"backup_type"`
	At         string `yaml:"at" json:"at"`
	TimeZone   string `yaml:"time_zone" json:"time_zone"`
}
type ExternalReservation struct {
	ID             string   `yaml:"id" json:"id"`
	ResourceGroups []string `yaml:"resource_groups" json:"resource_groups"`
	Start          string   `yaml:"start" json:"start"`
	End            string   `yaml:"end" json:"end"`
	Units          int      `yaml:"units" json:"units"`
}

func Load(path string) (Config, error) {
	f, e := os.Open(path)
	if e != nil {
		return Config{}, e
	}
	defer f.Close()
	return Decode(f)
}
func Decode(r io.Reader) (Config, error) {
	d := yaml.NewDecoder(r)
	d.KnownFields(true)
	var c Config
	if e := d.Decode(&c); e != nil {
		return c, e
	}
	var extra any
	if e := d.Decode(&extra); e != io.EOF {
		if e == nil {
			return c, errors.New("multiple YAML documents are not supported")
		}
		return c, e
	}
	return c, c.Validate()
}
func (c Config) Validate() error {
	if c.SchemaVersion != 1 && c.SchemaVersion != 2 {
		return fmt.Errorf("unsupported schema_version %d", c.SchemaVersion)
	}
	if !validID(c.Fleet.ID) {
		return errors.New("fleet.id is required and must be a safe identifier")
	}
	sites := map[string]bool{}
	for _, s := range c.Sites {
		if !validID(s.ID) || sites[s.ID] {
			return fmt.Errorf("invalid or duplicate site id %q", s.ID)
		}
		sites[s.ID] = true
	}
	hosts := map[string]bool{}
	for _, h := range c.Hosts {
		if !validID(h.ID) || hosts[h.ID] {
			return fmt.Errorf("invalid or duplicate host id %q", h.ID)
		}
		if h.SiteID != "" && !sites[h.SiteID] {
			return fmt.Errorf("host %q references unknown site %q", h.ID, h.SiteID)
		}
		if h.Transport != "" && h.Transport != "local" && h.Transport != "ssh" {
			return fmt.Errorf("host %q has unsupported transport %q", h.ID, h.Transport)
		}
		if h.Transport == "ssh" && (!validAddress(h.Address) || !validSSHUser(h.User)) {
			return fmt.Errorf("SSH host %q requires a valid address and user", h.ID)
		}
		if h.Port < 0 || h.Port > 65535 {
			return fmt.Errorf("host %q has invalid SSH port", h.ID)
		}
		if strings.ContainsAny(h.Address+h.User+h.KnownHostsFile, "\x00\r\n") {
			return fmt.Errorf("host %q contains control characters", h.ID)
		}
		hosts[h.ID] = true
	}
	clusters := map[string]Cluster{}
	for _, cl := range c.Clusters {
		_, clusterExists := clusters[cl.ID]
		if !validID(cl.ID) || clusterExists {
			return fmt.Errorf("invalid or duplicate cluster id %q", cl.ID)
		}
		if !hosts[cl.HostID] {
			return fmt.Errorf("cluster %q references unknown host %q", cl.ID, cl.HostID)
		}
		if cl.PostgresHostID != "" && !hosts[cl.PostgresHostID] {
			return fmt.Errorf("cluster %q references unknown PostgreSQL host %q", cl.ID, cl.PostgresHostID)
		}
		clusters[cl.ID] = cl
	}
	groups := map[string]bool{}
	physicalGroups := map[string]string{}
	for _, g := range c.ResourceGroups {
		if !validID(g.ID) || groups[g.ID] {
			return fmt.Errorf("invalid or duplicate resource group id %q", g.ID)
		}
		if g.Kind != "storage" && g.Kind != "network" && g.Kind != "host" && g.Kind != "repository" {
			return fmt.Errorf("resource group %q has unsupported kind %q", g.ID, g.Kind)
		}
		if g.Capacity != nil && *g.Capacity <= 0 {
			return fmt.Errorf("resource group %q has non-positive capacity", g.ID)
		}
		physical := g.PhysicalID
		if physical != "" {
			if old, ok := physicalGroups[physical]; ok {
				return fmt.Errorf("physical resource %q is duplicated by resource groups %q and %q", physical, old, g.ID)
			}
			physicalGroups[physical] = g.ID
		}
		groups[g.ID] = true
	}
	for id, r := range c.Resources {
		if !validID(id) || r.Capacity <= 0 {
			return fmt.Errorf("resource %q has invalid identity or non-positive capacity", id)
		}
		if groups[id] {
			return fmt.Errorf("resource %q is declared both as a resource group and in resources", id)
		}
		if r.Kind != "" && r.Kind != "storage" && r.Kind != "network" && r.Kind != "host" && r.Kind != "repository" {
			return fmt.Errorf("resource %q has unsupported kind %q", id, r.Kind)
		}
		groups[id] = true
		if r.PhysicalID != "" {
			if old, ok := physicalGroups[r.PhysicalID]; ok {
				return fmt.Errorf("physical resource %q is duplicated by %q and %q", r.PhysicalID, old, id)
			}
			physicalGroups[r.PhysicalID] = id
		}
	}
	for _, h := range c.Hosts {
		for _, id := range h.ResourceGroups {
			if !groups[id] {
				return fmt.Errorf("host %q references unknown resource group %q", h.ID, id)
			}
		}
	}
	targets := map[string]bool{}
	for _, t := range c.Targets {
		if !validID(t.ID) || targets[t.ID] {
			return fmt.Errorf("invalid or duplicate target id %q", t.ID)
		}
		if !hosts[t.HostID] {
			return fmt.Errorf("target %q references unknown host %q", t.ID, t.HostID)
		}
		cluster, clusterOK := clusters[t.ClusterID]
		if !clusterOK {
			return fmt.Errorf("target %q references unknown cluster %q", t.ID, t.ClusterID)
		}
		if _, err := t.WALSegmentBytes(); err != nil {
			return err
		}
		if cluster.HostID != t.HostID {
			return fmt.Errorf("target %q host does not match cluster %q host", t.ID, t.ClusterID)
		}
		if t.Stanza == "" || t.ConfigPath == "" || strings.ContainsAny(t.Stanza+t.ConfigPath+t.ConfigIncludePath+t.Executable, "\x00\r\n") {
			return fmt.Errorf("target %q requires stanza and config_path without control characters", t.ID)
		}
		if t.Executable != "" && t.Executable != "pgbackrest" {
			return fmt.Errorf("target %q executable must be pgbackrest", t.ID)
		}
		if _, ok := c.Policies[t.Policy]; !ok {
			return fmt.Errorf("target %q references unknown policy %q", t.ID, t.Policy)
		}
		repos := map[string]bool{}
		indexes := map[int]bool{}
		for _, r := range t.Repositories {
			if !validID(r.ID) || repos[r.ID] {
				return fmt.Errorf("target %q has invalid or duplicate repository id %q", t.ID, r.ID)
			}
			if r.Index < 1 || indexes[r.Index] {
				return fmt.Errorf("target %q has invalid or duplicate pgbackrest repository index %d", t.ID, r.Index)
			}
			repos[r.ID] = true
			indexes[r.Index] = true
		}
		if len(repos) == 0 {
			return fmt.Errorf("target %q must declare a repository", t.ID)
		}
		for _, id := range t.ResourceGroups {
			if !groups[id] {
				return fmt.Errorf("target %q references unknown resource group %q", t.ID, id)
			}
		}
		for _, r := range t.Repositories {
			if r.SharedID != "" && r.PhysicalID != "" && r.SharedID != r.PhysicalID {
				return fmt.Errorf("repository %q has conflicting shared_id and physical_id", r.ID)
			}
			if r.PhysicalID != "" {
				if old, ok := physicalGroups[r.PhysicalID]; ok {
					found := false
					for _, groupID := range r.ResourceGroups {
						if groupID == old {
							found = true
						}
					}
					if !found {
						return fmt.Errorf("repository %q physical identity %q conflicts with resource group %q; reference the canonical resource group", r.ID, r.PhysicalID, old)
					}
				}
			}
			for _, id := range r.ResourceGroups {
				if !groups[id] {
					return fmt.Errorf("repository %q references unknown resource group %q", r.ID, id)
				}
			}
		}
		targets[t.ID] = true
	}
	if len(targets) == 0 {
		return errors.New("at least one target is required")
	}
	for name, p := range c.Policies {
		if !validID(name) {
			return fmt.Errorf("invalid policy id %q", name)
		}
		for _, raw := range []string{p.FullMaxAge, p.DiffMaxAge, p.IncrMaxAge, p.LatestBackupMaxAge, p.ObservationMaxAge, p.FallbackDuration} {
			if raw != "" {
				d, e := time.ParseDuration(raw)
				if e != nil || d <= 0 {
					return fmt.Errorf("policy %q contains invalid positive duration %q", name, raw)
				}
			}
		}
		if p.Estimator != "" && p.Estimator != "last_successful" && p.Estimator != "rolling_median" && p.Estimator != "p75" && p.Estimator != "p80" && p.Estimator != "p90" && p.Estimator != "p95" && p.Estimator != "adaptive" && p.Estimator != "ewma" && p.Estimator != "size_adjusted" {
			return fmt.Errorf("policy %q has unsupported estimator %q", name, p.Estimator)
		}
		if p.TimeZone != "" {
			if _, e := time.LoadLocation(p.TimeZone); e != nil {
				return fmt.Errorf("policy %q has invalid time_zone", name)
			}
		}
		for _, id := range p.RequiredRepositories {
			found := false
			for _, t := range c.Targets {
				for _, r := range t.Repositories {
					if r.ID == id {
						found = true
					}
				}
			}
			if !found {
				return fmt.Errorf("policy %q requires unknown repository id %q", name, id)
			}
		}
	}
	for _, w := range c.BackupWindows {
		if _, ok := c.Policies[w.Policy]; !ok {
			return fmt.Errorf("backup window references unknown policy %q", w.Policy)
		}
		if !validClock(w.Start) || !validClock(w.End) {
			return errors.New("backup window times must use HH:MM")
		}
		if err := c.validateWindowDates(w); err != nil {
			return fmt.Errorf("backup window of policy %q: %w", w.Policy, err)
		}
	}
	if len(c.Calendars) > 0 && c.SchemaVersion != 2 {
		return errors.New("calendars require schema_version 2")
	}
	for name, calendar := range c.Calendars {
		if !validID(name) {
			return fmt.Errorf("invalid calendar id %q", name)
		}
		if err := calendar.validate(); err != nil {
			return fmt.Errorf("calendar %q: %w", name, err)
		}
	}
	for _, s := range c.ExistingSchedules {
		if !targets[s.Target] || s.At == "" || !validClock(s.At) || (s.BackupType != "full" && s.BackupType != "diff" && s.BackupType != "incr") {
			return fmt.Errorf("invalid existing schedule for target %q", s.Target)
		}
		if s.TimeZone != "" {
			if _, e := time.LoadLocation(s.TimeZone); e != nil {
				return fmt.Errorf("existing schedule for %q has invalid time zone", s.Target)
			}
		}
	}
	for _, b := range c.Blackouts {
		start, e1 := time.Parse(time.RFC3339, b.Start)
		end, e2 := time.Parse(time.RFC3339, b.End)
		if e1 != nil || e2 != nil || !end.After(start) {
			return errors.New("blackout requires increasing RFC3339 timestamps")
		}
	}
	for _, r := range c.ExternalReservations {
		start, e1 := time.Parse(time.RFC3339, r.Start)
		end, e2 := time.Parse(time.RFC3339, r.End)
		if !validID(r.ID) || e1 != nil || e2 != nil || !end.After(start) || r.Units <= 0 || len(r.ResourceGroups) == 0 {
			return fmt.Errorf("invalid external reservation %q", r.ID)
		}
		for _, id := range r.ResourceGroups {
			if !groups[id] {
				return fmt.Errorf("external reservation %q references unknown resource group %q", r.ID, id)
			}
		}
	}
	return nil
}
func (c Config) validateWindowDates(w BackupWindow) error {
	if w.Days == nil && w.Except == nil && w.Only == nil {
		return nil
	}
	if c.SchemaVersion != 2 {
		return errors.New("days, except and only require schema_version 2")
	}
	for key, values := range map[string][]string{"days": w.Days, "except": w.Except, "only": w.Only} {
		if values != nil && len(values) == 0 {
			return fmt.Errorf("%s must not be empty", key)
		}
		seen := map[string]bool{}
		for _, value := range values {
			if seen[value] {
				return fmt.Errorf("%s lists %q twice", key, value)
			}
			seen[value] = true
			if key == "days" {
				if _, ok := weekdays[value]; !ok {
					return fmt.Errorf("unknown weekday %q, use mon, tue, wed, thu, fri, sat or sun", value)
				}
			} else if _, ok := c.Calendars[value]; !ok {
				return fmt.Errorf("%s references unknown calendar %q", key, value)
			}
		}
	}
	return nil
}

var weekdays = map[string]time.Weekday{"mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday, "thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday, "sun": time.Sunday}

func (c Calendar) validate() error {
	if _, err := time.Parse(time.DateOnly, c.CompleteThrough); err != nil {
		return errors.New("complete_through must be a YYYY-MM-DD date")
	}
	seen := map[string]bool{}
	for _, date := range c.Dates {
		if _, err := time.Parse(time.DateOnly, date); err != nil {
			return fmt.Errorf("date %q must be YYYY-MM-DD", date)
		}
		if seen[date] {
			return fmt.Errorf("date %q is listed twice", date)
		}
		seen[date] = true
		if date > c.CompleteThrough {
			return fmt.Errorf("date %q is after complete_through", date)
		}
	}
	return nil
}

// WindowStartsOn reports whether the window starts on the local date of day.
func (c Config) WindowStartsOn(w BackupWindow, day time.Time) bool {
	date := day.Format(time.DateOnly)
	listed := func(calendars []string) bool {
		return slices.ContainsFunc(calendars, func(name string) bool { return slices.Contains(c.Calendars[name].Dates, date) })
	}
	if len(w.Days) > 0 && !slices.ContainsFunc(w.Days, func(name string) bool { return weekdays[name] == day.Weekday() }) {
		return false
	}
	return !listed(w.Except) && (len(w.Only) == 0 || listed(w.Only))
}

// IncompleteCalendar returns a calendar used by the windows of the policy that
// does not cover the local date of day, or an empty string.
func (c Config) IncompleteCalendar(policy string, day time.Time) string {
	for _, w := range c.BackupWindows {
		if w.Policy != policy {
			continue
		}
		for _, name := range slices.Concat(w.Except, w.Only) {
			if day.Format(time.DateOnly) > c.Calendars[name].CompleteThrough {
				return name
			}
		}
	}
	return ""
}

// WALSegmentBytes returns the configured WAL segment size, or 16 MiB. PostgreSQL
// allows powers of two from 1MB to 1GB.
func (t Target) WALSegmentBytes() (int64, error) {
	if t.WALSegmentSize == "" {
		return 16 << 20, nil
	}
	for size := int64(1); size <= 1024; size *= 2 {
		if t.WALSegmentSize == fmt.Sprintf("%dMB", size) || size == 1024 && t.WALSegmentSize == "1GB" {
			return size << 20, nil
		}
	}
	return 0, fmt.Errorf("target %q: wal_segment_size must be a power of two from 1MB to 1GB, for example 16MB", t.ID)
}

func validAddress(s string) bool {
	return s != "" && !strings.HasPrefix(s, "-") && !strings.ContainsAny(s, " \t\x00\r\n")
}
func validSSHUser(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_.-", r)) {
			return false
		}
	}
	return true
}
func validClock(s string) bool {
	if len(s) != 5 || s[2] != ':' {
		return false
	}
	_, err := time.Parse("15:04", s)
	return err == nil
}
func validID(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_.", r)) {
			return false
		}
	}
	return strings.TrimSpace(s) == s
}

// ValidID reports whether a value is a safe stable identifier suitable for
// use in configuration-backed selectors and remote pgBackRest arguments.
func ValidID(s string) bool { return validID(s) }
