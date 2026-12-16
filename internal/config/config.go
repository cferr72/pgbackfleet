package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	SchemaVersion  int               `yaml:"schema_version" json:"schema_version"`
	Fleet          Fleet             `yaml:"fleet" json:"fleet"`
	Sites          []Site            `yaml:"sites" json:"sites"`
	Hosts          []Host            `yaml:"hosts" json:"hosts"`
	Clusters       []Cluster         `yaml:"clusters" json:"clusters"`
	Targets        []Target          `yaml:"targets" json:"targets"`
	Policies       map[string]Policy `yaml:"policies" json:"policies"`
	ResourceGroups []ResourceGroup   `yaml:"resource_groups" json:"resource_groups"`
}
type Fleet struct {
	ID string `yaml:"id" json:"id"`
}
type Site struct {
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name,omitempty" json:"name,omitempty"`
}
type Host struct {
	ID     string `yaml:"id" json:"id"`
	SiteID string `yaml:"site_id" json:"site_id"`
	Kind   string `yaml:"kind,omitempty" json:"kind,omitempty"`
}
type Cluster struct {
	ID          string `yaml:"id" json:"id"`
	HostID      string `yaml:"host_id" json:"host_id"`
	SystemID    string `yaml:"system_id,omitempty" json:"system_id,omitempty"`
	Criticality string `yaml:"criticality,omitempty" json:"criticality,omitempty"`
}
type Target struct {
	ID                 string       `yaml:"id" json:"id"`
	HostID             string       `yaml:"execution_host" json:"execution_host"`
	ClusterID          string       `yaml:"cluster_id" json:"cluster_id"`
	Stanza             string       `yaml:"stanza" json:"stanza"`
	ConfigPath         string       `yaml:"config_path" json:"config_path"`
	Executable         string       `yaml:"executable,omitempty" json:"executable,omitempty"`
	Policy             string       `yaml:"policy" json:"policy"`
	Repositories       []Repository `yaml:"repositories" json:"repositories"`
	ResourceGroups     []string     `yaml:"resource_groups,omitempty" json:"resource_groups,omitempty"`
	SystemID           string       `yaml:"system_id,omitempty" json:"system_id,omitempty"`
	ConfigIncludePath  string       `yaml:"config_include_path,omitempty" json:"config_include_path,omitempty"`
	ClusterCriticality string       `yaml:"-" json:"cluster_criticality,omitempty"`
}
type Repository struct {
	ID             string   `yaml:"id" json:"id"`
	Index          int      `yaml:"pgbackrest_index" json:"pgbackrest_index"`
	SharedID       string   `yaml:"shared_id,omitempty" json:"shared_id,omitempty"`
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
}
type ResourceGroup struct {
	ID   string `yaml:"id" json:"id"`
	Kind string `yaml:"kind" json:"kind"`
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
	if c.SchemaVersion != 1 {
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
		clusters[cl.ID] = cl
	}
	groups := map[string]bool{}
	for _, g := range c.ResourceGroups {
		if !validID(g.ID) || groups[g.ID] {
			return fmt.Errorf("invalid or duplicate resource group id %q", g.ID)
		}
		if g.Kind != "storage" && g.Kind != "network" && g.Kind != "host" && g.Kind != "repository" {
			return fmt.Errorf("resource group %q has unsupported kind %q", g.ID, g.Kind)
		}
		groups[g.ID] = true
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
		if cluster.HostID != t.HostID {
			return fmt.Errorf("target %q host does not match cluster %q host", t.ID, t.ClusterID)
		}
		if t.Stanza == "" || t.ConfigPath == "" || strings.ContainsAny(t.Stanza+t.ConfigPath+t.ConfigIncludePath+t.Executable, "\x00\r\n") {
			return fmt.Errorf("target %q requires stanza and config_path without control characters", t.ID)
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
		for _, raw := range []string{p.FullMaxAge, p.DiffMaxAge, p.IncrMaxAge, p.LatestBackupMaxAge, p.ObservationMaxAge} {
			if raw != "" {
				d, e := time.ParseDuration(raw)
				if e != nil || d <= 0 {
					return fmt.Errorf("policy %q contains invalid positive duration %q", name, raw)
				}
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
	return nil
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
