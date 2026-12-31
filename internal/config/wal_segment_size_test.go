package config

import "testing"

func TestWALSegmentSize(t *testing.T) {
	for text, want := range map[string]int64{"": 16 << 20, "1MB": 1 << 20, "64MB": 64 << 20, "1024MB": 1 << 30, "1GB": 1 << 30} {
		got, err := Target{ID: "a", WALSegmentSize: text}.WALSegmentBytes()
		if err != nil || got != want {
			t.Errorf("%q: %d, %v; want %d", text, got, err, want)
		}
	}
	for _, text := range []string{"0MB", "3MB", "2GB", "2048MB", "16", "16 MB", "16mb", "16777216"} {
		c := Config{SchemaVersion: 2, Fleet: Fleet{ID: "f"}, Hosts: []Host{{ID: "h"}}, Clusters: []Cluster{{ID: "c", HostID: "h"}},
			Targets: []Target{{ID: "a", HostID: "h", ClusterID: "c", Stanza: "s", WALSegmentSize: text}}}
		want := `target "a": wal_segment_size must be a power of two from 1MB to 1GB, for example 16MB`
		if err := c.Validate(); err == nil || err.Error() != want {
			t.Errorf("%q: %v", text, err)
		}
	}
}
