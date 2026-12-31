package metadata

import (
	"bytes"
	"encoding/json"
	"os"
	"pgbackfleet/internal/config"
	"strings"
	"testing"
	"time"
)

func target() config.Target {
	return config.Target{ID: "t", HostID: "host", ClusterID: "cluster", Stanza: "demo", Repositories: []config.Repository{{ID: "east", Index: 1}, {ID: "west", Index: 2}}}
}
func TestCaptured2601NormalizesRepositoryChains(t *testing.T) {
	b, e := os.ReadFile("../../testdata/fixtures/pgbackrest-2.60.1-info-all.json")
	if e != nil {
		t.Fatal(e)
	}
	o, e := Normalize(b, target(), time.Unix(1797431200, 0))
	if e != nil {
		t.Fatal(e)
	}
	if len(o) != 2 || len(o[0].Backups) != 3 || len(o[1].Backups) != 1 {
		t.Fatalf("unexpected repositories/backups: %#v", o)
	}
	if o[0].ChainState != "CONSISTENT" || o[1].ChainState != "CONSISTENT" {
		t.Fatalf("unexpected chain states %s %s", o[0].ChainState, o[1].ChainState)
	}
}
func TestMissingDependencyIsScopedToRepo(t *testing.T) {
	raw := `[{"name":"demo","repo":[{"key":1,"status":{"code":0,"message":"ok"}}],"db":[{"id":1,"repo-key":1,"system-id":7,"version":"16"}],"backup":[{"type":"diff","label":"d","prior":"f","reference":["f"],"timestamp":{"start":10,"stop":11},"database":{"id":1,"repo-key":1}}]}]`
	o, e := Normalize([]byte(raw), config.Target{ID: "t", HostID: "h", ClusterID: "c", Stanza: "demo", Repositories: []config.Repository{{ID: "r", Index: 1}}}, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if o[0].ChainState == "CONSISTENT" {
		t.Fatal("missing full dependency passed")
	}
}
func TestMalformedAndUnknownFields(t *testing.T) {
	if _, e := Normalize([]byte("{"), target(), time.Now()); e == nil {
		t.Fatal("malformed JSON accepted")
	}
	b, _ := os.ReadFile("../../testdata/fixtures/pgbackrest-2.60.1-info-all.json")
	b = bytes.Replace(b, []byte(`"cipher": "none"`), []byte(`"future": true, "cipher": "none"`), 1)
	if _, e := Normalize(b, target(), time.Now()); e != nil {
		t.Fatalf("unknown field rejected: %v", e)
	}
}
func FuzzNormalize(f *testing.F) {
	b, _ := os.ReadFile("../../testdata/fixtures/pgbackrest-2.60.1-info-all.json")
	f.Add(b)
	f.Add([]byte(`[]`))
	f.Fuzz(func(t *testing.T, b []byte) { _, _ = Normalize(b, target(), time.Unix(1, 0)) })
}
func BenchmarkNormalize1000(b *testing.B) {
	raw, _ := os.ReadFile("../../testdata/fixtures/pgbackrest-2.60.1-info-all.json")
	for i := 0; i < b.N; i++ {
		_, _ = Normalize(raw, target(), time.Unix(1797431200, 0))
	}
}
func fixtureBytes(t *testing.T) []byte {
	t.Helper()
	b, e := os.ReadFile("../../testdata/fixtures/pgbackrest-2.60.1-info-all.json")
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func TestMissingNullAndZeroTimestampRemainDistinct(t *testing.T) {
	for _, tc := range []struct {
		name   string
		remove bool
		want   FieldState
	}{{"missing", true, Missing}, {"null", false, Null}} {
		var root []map[string]any
		if err := json.Unmarshal(fixtureBytes(t), &root); err != nil {
			t.Fatal(err)
		}
		diff := root[0]["backup"].([]any)[1].(map[string]any)
		if tc.remove {
			delete(diff, "reference")
		} else {
			diff["reference"] = nil
		}
		raw, _ := json.Marshal(root)
		o, err := Normalize(raw, target(), time.Unix(1797431200, 0))
		if err != nil {
			t.Fatal(err)
		}
		if o[0].Backups[1].ReferencesState != tc.want {
			t.Fatalf("%s reference state %s", tc.name, o[0].Backups[1].ReferencesState)
		}
	}
	var root []map[string]any
	if err := json.Unmarshal(fixtureBytes(t), &root); err != nil {
		t.Fatal(err)
	}
	first := root[0]["backup"].([]any)[0].(map[string]any)
	first["timestamp"].(map[string]any)["start"] = int64(0)
	raw, _ := json.Marshal(root)
	o, err := Normalize(raw, target(), time.Unix(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	if o[0].Backups[0].Start == nil || !o[0].Backups[0].Start.Equal(time.Unix(0, 0)) {
		t.Fatal("zero timestamp was treated as missing")
	}
}
func TestDuplicateLabelsAndCyclesAreDetected(t *testing.T) {
	var root []map[string]any
	if e := json.Unmarshal(fixtureBytes(t), &root); e != nil {
		t.Fatal(e)
	}
	s := root[0]
	backs := s["backup"].([]any)
	dup := map[string]any{}
	for k, v := range backs[1].(map[string]any) {
		dup[k] = v
	}
	s["backup"] = append(backs, dup)
	raw, _ := json.Marshal(root)
	o, e := Normalize(raw, target(), time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if o[0].ChainState != "INCONSISTENT" {
		t.Fatal("duplicate label accepted")
	}
	if e = json.Unmarshal(fixtureBytes(t), &root); e != nil {
		t.Fatal(e)
	}
	backs = root[0]["backup"].([]any)
	diff := backs[1].(map[string]any)
	incr := backs[2].(map[string]any)
	diff["prior"] = incr["label"]
	diff["reference"] = []any{backs[0].(map[string]any)["label"], incr["label"]}
	incr["prior"] = diff["label"]
	incr["reference"] = []any{backs[0].(map[string]any)["label"], diff["label"]}
	raw, _ = json.Marshal(root)
	o, e = Normalize(raw, target(), time.Now())
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, issue := range o[0].Backups[1].ChainIssues {
		if strings.Contains(issue, "cycle") {
			found = true
		}
	}
	if !found {
		t.Fatalf("cycle not detected: %+v", o[0].Backups[1])
	}
}
func TestDatabaseGenerationsAndConflictingIdentityEvidence(t *testing.T) {
	var root []map[string]any
	if e := json.Unmarshal(fixtureBytes(t), &root); e != nil {
		t.Fatal(e)
	}
	s := root[0]
	dbs := s["db"].([]any)
	conflict := map[string]any{"id": 1, "repo-key": 1, "system-id": 7, "version": "18"}
	s["db"] = append(dbs, conflict)
	raw, _ := json.Marshal(root)
	o, e := Normalize(raw, target(), time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if o[0].Backups[0].IdentityState != "CONFLICTING" {
		t.Fatalf("identity conflict lost: %+v", o[0].Backups[0])
	}
	if e = json.Unmarshal(fixtureBytes(t), &root); e != nil {
		t.Fatal(e)
	}
	s = root[0]
	dbs = s["db"].([]any)
	s["db"] = append(dbs, map[string]any{"id": 3, "repo-key": 1, "system-id": 999, "version": "20"})
	backs := s["backup"].([]any)
	full := map[string]any{}
	for k, v := range backs[0].(map[string]any) {
		full[k] = v
	}
	full["label"] = "20261217-010000F"
	full["database"] = map[string]any{"id": 3, "repo-key": 1}
	full["timestamp"] = map[string]any{"start": 1797469200, "stop": 1797469210}
	s["backup"] = append(backs, full)
	raw, _ = json.Marshal(root)
	o, e = Normalize(raw, target(), time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if o[0].ChainState != "CONSISTENT" {
		t.Fatalf("independent PG generation should be retained: %v", o[0].ChainIssues)
	}
}
func TestEmptyRepositoryAndRepositorySizes(t *testing.T) {
	var root []map[string]any
	if e := json.Unmarshal(fixtureBytes(t), &root); e != nil {
		t.Fatal(e)
	}
	root[0]["backup"] = []any{}
	raw, _ := json.Marshal(root)
	o, e := Normalize(raw, target(), time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if o[0].ChainState != "UNKNOWN" {
		t.Fatalf("empty repository chain state %s", o[0].ChainState)
	}
	root = []map[string]any{}
	_ = root
	o, e = Normalize(fixtureBytes(t), target(), time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if o[0].Backups[0].RepositorySize == nil || *o[0].Backups[0].RepositorySize == 0 {
		t.Fatal("repository size not normalized")
	}
}
func TestBackupCollectionMissingNullAndEmpty(t *testing.T) {
	for _, tc := range []struct {
		name   string
		value  any
		remove bool
		want   FieldState
	}{{"missing", nil, true, Missing}, {"null", nil, false, Null}, {"empty", []any{}, false, Value}} {
		var root []map[string]any
		if err := json.Unmarshal(fixtureBytes(t), &root); err != nil {
			t.Fatal(err)
		}
		if tc.remove {
			delete(root[0], "backup")
		} else {
			root[0]["backup"] = tc.value
		}
		raw, _ := json.Marshal(root)
		o, err := Normalize(raw, target(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if o[0].BackupCollectionState != tc.want {
			t.Fatalf("%s backup collection state %s", tc.name, o[0].BackupCollectionState)
		}
	}
}
func TestInvalidKnownFieldIsExplicit(t *testing.T) {
	var root []map[string]any
	if e := json.Unmarshal(fixtureBytes(t), &root); e != nil {
		t.Fatal(e)
	}
	first := root[0]["backup"].([]any)[0].(map[string]any)
	first["info"].(map[string]any)["size"] = "large"
	raw, _ := json.Marshal(root)
	o, e := Normalize(raw, target(), time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if o[0].Backups[0].SizeState != Invalid {
		t.Fatalf("invalid size lost: %s", o[0].Backups[0].SizeState)
	}
}
func TestRepositoryFailureAndDependenciesStayRepositoryScoped(t *testing.T) {
	var root []map[string]any
	if e := json.Unmarshal(fixtureBytes(t), &root); e != nil {
		t.Fatal(e)
	}
	root[0]["repo"].([]any)[0].(map[string]any)["status"].(map[string]any)["code"] = 1
	raw, _ := json.Marshal(root)
	o, e := Normalize(raw, target(), time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if o[0].RepositoryCode == nil || *o[0].RepositoryCode != 1 || o[1].RepositoryCode == nil || *o[1].RepositoryCode != 0 {
		t.Fatalf("repo status scope lost: %+v", o)
	}
	if len(o[0].Backups[1].DependencyIDs) != 1 || len(o[1].Backups) != 1 || o[1].Backups[0].PriorBackupID != "" {
		t.Fatalf("repository dependencies crossed scope: %+v %+v", o[0].Backups, o[1].Backups)
	}
}
func TestObservationIDsAndJSONAreDeterministic(t *testing.T) {
	raw := fixtureBytes(t)
	now := time.Unix(1797431200, 0)
	a, e := Normalize(raw, target(), now)
	if e != nil {
		t.Fatal(e)
	}
	b, e := Normalize(raw, target(), now)
	if e != nil {
		t.Fatal(e)
	}
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if !bytes.Equal(ja, jb) {
		t.Fatal("same fixture and injected time produced different normalized output")
	}
}
func TestCapturedPg17PgBackRest2580Schema(t *testing.T) {
	raw, e := os.ReadFile("../../experiments/metadata/out/info-pg17-pgbackrest-2.58.0.json")
	if e != nil {
		t.Fatal(e)
	}
	target := config.Target{ID: "pg17-demo", HostID: "host17", ClusterID: "cluster17", Stanza: "demo", Repositories: []config.Repository{{ID: "repo-local", Index: 1}}}
	obs, e := Normalize(raw, target, time.Unix(1797438000, 0))
	if e != nil {
		t.Fatal(e)
	}
	if len(obs) != 1 || len(obs[0].Backups) != 1 || obs[0].Backups[0].PGVersion != "17" || obs[0].Backups[0].Type != "full" || obs[0].ChainState != "CONSISTENT" {
		t.Fatalf("unexpected pgBackRest 2.58 capture: %+v", obs)
	}
}
func TestStopBeforeStartTimestampIsInconsistent(t *testing.T) {
	var root []map[string]any
	if e := json.Unmarshal(fixtureBytes(t), &root); e != nil {
		t.Fatal(e)
	}
	first := root[0]["backup"].([]any)[0].(map[string]any)
	first["timestamp"].(map[string]any)["stop"] = int64(1797430000)
	raw, _ := json.Marshal(root)
	o, e := Normalize(raw, target(), time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if o[0].ChainState != "INCONSISTENT" {
		t.Fatalf("timestamp anomaly passed: %v", o[0].ChainIssues)
	}
}

func TestDependentBackupCannotBeEligibleWhenParentSuccessIsUnknownOrFailed(t *testing.T) {
	start := time.Unix(100, 0).UTC()
	fullStop := start.Add(time.Minute)
	diffStop := fullStop.Add(time.Minute)
	databaseID := 1
	good, failed := false, true
	full := Backup{ID: "full-id", Label: "full", Type: "full", TypeState: Value, LabelState: Value, Start: &start, Stop: &fullStop, Error: &failed, ErrorState: Value, DatabaseID: &databaseID, SystemID: "sys", PGVersion: "17", IdentityState: "KNOWN", PriorState: Missing, ReferencesState: Value}
	diff := Backup{ID: "diff-id", Label: "diff", Type: "diff", TypeState: Value, LabelState: Value, Start: &fullStop, Stop: &diffStop, Error: &good, ErrorState: Value, DatabaseID: &databaseID, SystemID: "sys", PGVersion: "17", IdentityState: "KNOWN", Prior: "full", PriorState: Value, References: []string{"full"}, ReferencesState: Value}
	o := Observation{Backups: []Backup{full, diff}}
	assessChain(&o)
	if o.Backups[1].ChainState != "INCONSISTENT" {
		t.Fatalf("dependent backup passed with failed parent: %+v", o.Backups[1])
	}
	o.Backups[0].Error = nil
	assessChain(&o)
	if o.Backups[1].ChainState != "INCONSISTENT" {
		t.Fatalf("dependent backup passed with unknown parent success: %+v", o.Backups[1])
	}
}

// chainResponse is a full, a diff and an incr made by one pgBackRest version,
// with the given reference lists.
func chainResponse(t *testing.T, version string, diffRefs, incrRefs []string) []byte {
	t.Helper()
	backup := func(kind, label string, prior any, refs []string, start int) map[string]any {
		b := map[string]any{
			"type": kind, "label": label, "prior": prior, "reference": nil, "error": false,
			"timestamp": map[string]any{"start": start, "stop": start + 1},
			"database":  map[string]any{"id": 1, "repo-key": 1},
		}
		if refs != nil {
			b["reference"] = refs
		}
		if version != "" {
			b["backrest"] = map[string]any{"format": 5, "version": version}
		}
		return b
	}
	raw, err := json.Marshal([]any{map[string]any{
		"name":   "demo",
		"repo":   []any{map[string]any{"key": 1, "status": map[string]any{"code": 0, "message": "ok"}}},
		"db":     []any{map[string]any{"id": 1, "repo-key": 1, "system-id": 7, "version": "14"}},
		"backup": []any{backup("full", "f", nil, nil, 10), backup("diff", "d", "f", diffRefs, 20), backup("incr", "i", "d", incrRefs, 30)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The lists are those that each version reported for the same three backups of
// an idle database; see docs/metadata-compatibility.md.
func TestReferenceListsOfEachPgBackRestVersion(t *testing.T) {
	target := config.Target{ID: "x", Stanza: "demo", Repositories: []config.Repository{{ID: "r", Index: 1}}}
	for _, tc := range []struct {
		name, version      string
		diffRefs, incrRefs []string
		want               string
	}{
		{"2.40 lists only backups with reused files", "2.40", []string{"f"}, []string{"f"}, "CONSISTENT"},
		{"2.41 lists only backups with reused files", "2.41", []string{"f"}, []string{"f"}, "CONSISTENT"},
		{"2.41 complete list", "2.41", []string{"f"}, []string{"f", "d"}, "CONSISTENT"},
		{"2.41 reference outside the prior chain", "2.41", []string{"f", "i"}, []string{"f"}, "INCONSISTENT"},
		{"2.41 unknown reference", "2.41", []string{"f"}, []string{"f", "gone"}, "INCONSISTENT"},
		{"2.41 own label", "2.41", []string{"f"}, []string{"f", "d", "i"}, "INCONSISTENT"},
		{"2.42 lists the backup itself", "2.42", []string{"f", "d"}, []string{"f", "d", "i"}, "CONSISTENT"},
		{"2.42 omits the prior backup", "2.42", []string{"f", "d"}, []string{"f", "i"}, "INCONSISTENT"},
		{"2.43 complete list", "2.43", []string{"f"}, []string{"f", "d"}, "CONSISTENT"},
		{"2.43 omits the prior backup", "2.43", []string{"f"}, []string{"f"}, "INCONSISTENT"},
		{"2.43 own label", "2.43", []string{"f"}, []string{"f", "d", "i"}, "INCONSISTENT"},
		{"2.60.2 omits the prior backup", "2.60.2", []string{"f"}, []string{"f"}, "INCONSISTENT"},
		{"no version omits the prior backup", "", []string{"f"}, []string{"f"}, "INCONSISTENT"},
		{"unreadable version omits the prior backup", "2.x", []string{"f"}, []string{"f"}, "INCONSISTENT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, err := Normalize(chainResponse(t, tc.version, tc.diffRefs, tc.incrRefs), target, time.Unix(100, 0))
			if err != nil {
				t.Fatal(err)
			}
			if o[0].ChainState != tc.want {
				t.Fatalf("chain %s, want %s: %v", o[0].ChainState, tc.want, o[0].ChainIssues)
			}
		})
	}
}
