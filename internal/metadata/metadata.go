package metadata

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"pgbackfleet/internal/config"
)

type Evidence struct {
	ID         string    `json:"id"`
	Source     string    `json:"source"`
	Field      string    `json:"field"`
	Value      string    `json:"value,omitempty"`
	ObservedAt time.Time `json:"observed_at"`
}
type FieldState string

const (
	Missing FieldState = "MISSING"
	Null    FieldState = "NULL"
	Value   FieldState = "VALUE"
	Invalid FieldState = "INVALID"
)

type Backup struct {
	ID                        string     `json:"id"`
	TypeState                 FieldState `json:"type_state"`
	LabelState                FieldState `json:"label_state"`
	Label                     string     `json:"label"`
	Type                      string     `json:"type"`
	Start                     *time.Time `json:"start,omitempty"`
	Stop                      *time.Time `json:"stop,omitempty"`
	StartState                FieldState `json:"start_state"`
	StopState                 FieldState `json:"stop_state"`
	Size                      *int64     `json:"size,omitempty"`
	SizeState                 FieldState `json:"size_state"`
	RepositorySize            *int64     `json:"repository_size,omitempty"`
	RepositorySizeState       FieldState `json:"repository_size_state"`
	RepositoryDelta           *int64     `json:"repository_delta,omitempty"`
	RepositoryDeltaState      FieldState `json:"repository_delta_state"`
	Prior                     string     `json:"prior,omitempty"`
	PriorBackupID             string     `json:"prior_backup_id,omitempty"`
	DependencyIDs             []string   `json:"dependency_ids,omitempty"`
	PriorState                FieldState `json:"prior_state"`
	References                []string   `json:"references,omitempty"`
	ReferencesState           FieldState `json:"references_state"`
	Error                     *bool      `json:"error,omitempty"`
	ErrorState                FieldState `json:"error_state"`
	DatabaseID                *int       `json:"database_id,omitempty"`
	SystemID                  string     `json:"system_id,omitempty"`
	PGVersion                 string     `json:"pg_version,omitempty"`
	IdentityState             string     `json:"identity_state"`
	ArchiveStart              string     `json:"archive_start,omitempty"`
	ArchiveStop               string     `json:"archive_stop,omitempty"`
	ArchiveStartState         FieldState `json:"archive_start_state"`
	ArchiveStopState          FieldState `json:"archive_stop_state"`
	SystemIDMatchesConfigured *bool      `json:"system_id_matches_configured,omitempty"`
	ChainState                string     `json:"chain_state"`
	ChainIssues               []string   `json:"chain_issues,omitempty"`
	ObservationID             string     `json:"observation_id"`
	// partialReferences is set when the pgBackRest version that made the backup
	// lists only the backups whose files it reuses, not its whole prior chain.
	partialReferences bool
}
type Observation struct {
	ID                        string        `json:"id"`
	TargetID                  string        `json:"target_id"`
	HostID                    string        `json:"host_id"`
	ClusterID                 string        `json:"cluster_id"`
	ConfiguredSystemID        string        `json:"configured_system_id,omitempty"`
	Stanza                    string        `json:"stanza"`
	RepositoryID              string        `json:"repository_id"`
	RepoIndex                 int           `json:"repo_index"`
	ObservedAt                time.Time     `json:"observed_at"`
	CollectionStartedAt       time.Time     `json:"collection_started_at,omitempty"`
	CollectionCompletedAt     time.Time     `json:"collection_completed_at,omitempty"`
	CollectionDuration        time.Duration `json:"collection_duration_ns,omitempty"`
	CollectionOutcome         string        `json:"collection_outcome,omitempty"`
	SourceID                  string        `json:"source_id,omitempty"`
	Source                    string        `json:"source"`
	RawSHA256                 string        `json:"raw_sha256"`
	StanzaStatus              string        `json:"stanza_status"`
	StanzaStatusState         FieldState    `json:"stanza_status_state"`
	RepositoryCollectionState FieldState    `json:"repository_collection_state"`
	DatabaseCollectionState   FieldState    `json:"database_collection_state"`
	BackupCollectionState     FieldState    `json:"backup_collection_state"`
	RepositoryStatus          string        `json:"repository_status"`
	RepositoryCode            *int          `json:"repository_code,omitempty"`
	RepositorySize            *int64        `json:"repository_size,omitempty"`
	Backups                   []Backup      `json:"backups"`
	ChainState                string        `json:"chain_state"`
	ChainIssues               []string      `json:"chain_issues,omitempty"`
	Evidence                  []Evidence    `json:"evidence"`
}
type rawDB struct {
	ID       *int            `json:"id"`
	RepoKey  *int            `json:"repo-key"`
	SystemID json.RawMessage `json:"system-id"`
	Version  json.RawMessage `json:"version"`
}
type rawBackup struct {
	Type      json.RawMessage `json:"type"`
	Label     json.RawMessage `json:"label"`
	Prior     json.RawMessage `json:"prior"`
	Reference json.RawMessage `json:"reference"`
	Timestamp json.RawMessage `json:"timestamp"`
	Error     json.RawMessage `json:"error"`
	Database  rawDB           `json:"database"`
	Info      json.RawMessage `json:"info"`
	Archive   json.RawMessage `json:"archive"`
	Backrest  json.RawMessage `json:"backrest"`
}
type rawRepo struct {
	Key    *int            `json:"key"`
	Status json.RawMessage `json:"status"`
}
type rawStanza struct {
	Name   json.RawMessage `json:"name"`
	Status json.RawMessage `json:"status"`
	Repo   json.RawMessage `json:"repo"`
	DB     json.RawMessage `json:"db"`
	Backup json.RawMessage `json:"backup"`
}

func Normalize(data []byte, t config.Target, observed time.Time) ([]Observation, error) {
	var stanzas []json.RawMessage
	if e := json.Unmarshal(data, &stanzas); e != nil {
		return nil, fmt.Errorf("invalid pgBackRest JSON: %w", e)
	}
	if len(stanzas) == 0 {
		return nil, errors.New("pgBackRest JSON contains no stanza records")
	}
	var selected *rawStanza
	var rawSelected json.RawMessage
	for _, raw := range stanzas {
		var s rawStanza
		if e := json.Unmarshal(raw, &s); e != nil {
			return nil, fmt.Errorf("invalid stanza record: %w", e)
		}
		var name string
		if e := json.Unmarshal(s.Name, &name); e != nil || name != t.Stanza {
			continue
		}
		selected = &s
		rawSelected = raw
		break
	}
	if selected == nil {
		return nil, fmt.Errorf("selected stanza %q not present in output", t.Stanza)
	}
	var repos []rawRepo
	repoState := arrayField(selected.Repo, &repos)
	if repoState == Invalid {
		return nil, errors.New("repo field is not a valid array")
	}
	var backups []rawBackup
	backupState := arrayField(selected.Backup, &backups)
	if backupState == Invalid {
		return nil, errors.New("backup field is not a valid array")
	}
	var dbs []rawDB
	dbState := arrayField(selected.DB, &dbs)
	if dbState == Invalid {
		return nil, errors.New("db field is not a valid array")
	}
	rawHash := sha256.Sum256(rawSelected)
	hash := hex.EncodeToString(rawHash[:])
	var out []Observation
	for _, cr := range t.Repositories {
		o := Observation{TargetID: t.ID, HostID: t.HostID, ClusterID: t.ClusterID, ConfiguredSystemID: t.SystemID, Stanza: t.Stanza, RepositoryID: cr.ID, RepoIndex: cr.Index, ObservedAt: observed.UTC(), Source: "pgbackrest-info-json", RawSHA256: hash, StanzaStatus: statusMessage(selected.Status), RepositoryStatus: "UNKNOWN", ChainState: "UNKNOWN", StanzaStatusState: fieldState(selected.Status), RepositoryCollectionState: repoState, DatabaseCollectionState: dbState, BackupCollectionState: backupState}
		o.ID = shortID(fmt.Sprintf("%s|%s|%d|%s|%s", t.ID, cr.ID, cr.Index, o.ObservedAt.Format(time.RFC3339Nano), hash))
		for _, r := range repos {
			if r.Key != nil && *r.Key == cr.Index {
				o.RepositoryStatus = statusMessage(r.Status)
				o.RepositoryCode = statusCode(r.Status)
				if n, ok := intField(r.Status, "size"); ok {
					o.RepositorySize = &n
				}
				break
			}
		}
		for _, rb := range backups {
			repoKey := rb.Database.RepoKey
			if repoKey == nil {
				if len(t.Repositories) == 1 {
					repoKey = &cr.Index
				} else {
					continue
				}
			}
			if *repoKey != cr.Index {
				continue
			}
			b := normalizeBackup(rb, dbs, cr.Index, o.ID, t.ID, cr.ID)
			if t.SystemID != "" {
				match := b.SystemID == t.SystemID
				b.SystemIDMatchesConfigured = &match
			}
			o.Backups = append(o.Backups, b)
			ev := Evidence{ID: shortID(o.ID + "|backup|" + b.Label), Source: "pgbackrest-info-json", Field: "backup." + b.Label, Value: b.Type, ObservedAt: o.ObservedAt}
			o.Evidence = append(o.Evidence, ev)
		}
		for i := range o.Backups {
			for j := range o.Backups {
				if i == j {
					continue
				}
				if o.Backups[i].Prior == o.Backups[j].Label && o.Backups[i].Prior != "" {
					o.Backups[i].PriorBackupID = o.Backups[j].ID
				}
				if contains(o.Backups[i].References, o.Backups[j].Label) {
					o.Backups[i].DependencyIDs = append(o.Backups[i].DependencyIDs, o.Backups[j].ID)
				}
			}
			sort.Strings(o.Backups[i].DependencyIDs)
		}
		assessChain(&o)
		out = append(out, o)
	}
	return out, nil
}

// RepositoryKeys returns the pgBackRest repository indexes that a response
// lists for a stanza. A response obtained with --repo=N lists only N. The
// result is empty when the response does not state its repositories, or when it
// cannot be read; Normalize reports the reason for the latter.
func RepositoryKeys(data []byte, stanza string) map[int]bool {
	keys := map[int]bool{}
	var stanzas []rawStanza
	if json.Unmarshal(data, &stanzas) != nil {
		return keys
	}
	for _, s := range stanzas {
		if rawString(s.Name) != stanza {
			continue
		}
		var repos []rawRepo
		if arrayField(s.Repo, &repos) == Value {
			for _, r := range repos {
				if r.Key != nil {
					keys[*r.Key] = true
				}
			}
		}
		break
	}
	return keys
}

func normalizeBackup(r rawBackup, dbs []rawDB, repo int, obs, targetID, repoID string) Backup {
	b := Backup{ChainState: "UNKNOWN", ObservationID: obs, IdentityState: "UNKNOWN"}
	b.TypeState = stringValue(r.Type, &b.Type)
	b.LabelState = stringValue(r.Label, &b.Label)
	b.PriorState = stringValue(r.Prior, &b.Prior)
	b.ReferencesState = stringSliceValue(r.Reference, &b.References)
	applyReferenceVersion(&b, r.Backrest)
	b.ErrorState = fieldState(r.Error)
	if b.ErrorState == Value {
		var v bool
		if json.Unmarshal(r.Error, &v) == nil {
			b.Error = &v
		} else {
			b.ErrorState = Invalid
		}
	}
	var ts struct {
		Start json.RawMessage `json:"start"`
		Stop  json.RawMessage `json:"stop"`
	}
	_ = json.Unmarshal(r.Timestamp, &ts)
	b.Start, b.StartState = timestampValue(ts.Start)
	b.Stop, b.StopState = timestampValue(ts.Stop)
	b.Size, b.SizeState = sizeValue(rawObjectField(r.Info, "size"))
	b.RepositorySize, b.RepositorySizeState = sizeValue(rawNestedField(r.Info, "repository", "size"))
	b.RepositoryDelta, b.RepositoryDeltaState = sizeValue(rawNestedField(r.Info, "repository", "delta"))
	var ar struct {
		Start json.RawMessage `json:"start"`
		Stop  json.RawMessage `json:"stop"`
	}
	_ = json.Unmarshal(r.Archive, &ar)
	b.ArchiveStartState = stringValue(ar.Start, &b.ArchiveStart)
	b.ArchiveStopState = stringValue(ar.Stop, &b.ArchiveStop)
	if r.Database.ID != nil {
		b.DatabaseID = r.Database.ID
	}
	identities := map[string]bool{}
	for _, d := range dbs {
		if d.RepoKey == nil || *d.RepoKey != repo || d.ID == nil || b.DatabaseID == nil || *d.ID != *b.DatabaseID {
			continue
		}
		b.SystemID = rawString(d.SystemID)
		b.PGVersion = rawString(d.Version)
		identities[b.SystemID+"|"+b.PGVersion] = true
	}
	if len(identities) > 1 {
		b.IdentityState = "CONFLICTING"
	} else if b.DatabaseID != nil && b.SystemID != "" && b.PGVersion != "" {
		b.IdentityState = "SUFFICIENT"
	}
	databaseID := "missing"
	if b.DatabaseID != nil {
		databaseID = strconv.Itoa(*b.DatabaseID)
	}
	b.ID = shortID(fmt.Sprintf("%s|%s|%s|%s|%s", targetID, repoID, b.Label, databaseID, b.SystemID))
	return b
}

// applyReferenceVersion accounts for what a reference list contains in the
// pgBackRest version that made the backup. Up to 2.41 it has only the backups
// whose files are reused, 2.42 adds the backup itself, and from 2.43 on it is
// the whole prior chain. An unknown version gets the rule for current ones.
func applyReferenceVersion(b *Backup, backrest json.RawMessage) {
	var major, minor int
	if n, _ := fmt.Sscanf(rawString(rawObjectField(backrest, "version")), "%d.%d", &major, &minor); n != 2 || major != 2 {
		return
	}
	b.partialReferences = minor <= 41
	if minor == 42 {
		var others []string
		for _, label := range b.References {
			if label != b.Label {
				others = append(others, label)
			}
		}
		b.References = others
	}
}

func assessChain(o *Observation) {
	labels := map[string]int{}
	for i := range o.Backups {
		b := &o.Backups[i]
		labels[b.Label]++
		b.ChainState = "CONSISTENT"
	}
	for i := range o.Backups {
		b := &o.Backups[i]
		issues := []string{}
		if labels[b.Label] > 1 {
			issues = append(issues, "duplicate label within repository and target identity")
		}
		if b.Label == "" || b.Type != "full" && b.Type != "diff" && b.Type != "incr" {
			issues = append(issues, "unsupported or missing backup identity/type")
		}
		if b.Error != nil && *b.Error {
			issues = append(issues, "backup metadata marks error")
		}
		if b.Type == "full" {
			if b.PriorState == Value && b.Prior != "" {
				issues = append(issues, "full backup unexpectedly references a prior backup")
			}
			if b.ReferencesState == Value && len(b.References) > 0 {
				issues = append(issues, "full backup unexpectedly lists references")
			}
		} else {
			if b.PriorState != Value || b.Prior == "" {
				issues = append(issues, "direct prior backup reference is missing or unknown")
			} else if labels[b.Prior] == 0 {
				issues = append(issues, "missing referenced prior backup")
			} else if parent := findBackup(o.Backups, b.Prior); parent != nil {
				if b.Type == "diff" && parent.Type != "full" {
					issues = append(issues, "differential backup prior is not a full backup")
				}
				if !sameGeneration(*b, *parent) {
					issues = append(issues, "backup dependency crosses database generation identity")
				}
			}
			if b.ReferencesState != Value {
				issues = append(issues, "complete dependency reference list is missing or unknown")
			} else {
				for _, ref := range b.References {
					if labels[ref] == 0 {
						issues = append(issues, "missing backup in dependency reference list: "+ref)
					}
				}
				if b.Prior != "" && !b.partialReferences && !contains(b.References, b.Prior) {
					issues = append(issues, "reference list omits direct prior backup")
				}
			}
		}
		if b.Start == nil || b.Stop == nil {
			issues = append(issues, "backup timestamp evidence is missing or invalid")
		} else if b.Stop.Before(*b.Start) {
			issues = append(issues, "backup stop timestamp precedes start")
		}
		if b.DatabaseID == nil || b.SystemID == "" || b.PGVersion == "" {
			issues = append(issues, "database generation identity is incomplete")
		}
		if b.IdentityState == "CONFLICTING" {
			issues = append(issues, "conflicting database generation identity evidence")
		}
		b.ChainIssues = unique(issues)
		if len(issues) > 0 {
			b.ChainState = "INCONSISTENT"
		}
		o.ChainIssues = append(o.ChainIssues, b.ChainIssues...)
	}
	// Validate complete transitive reference sets and cycles without guessing from labels.
	for i := range o.Backups {
		b := &o.Backups[i]
		if b.Type == "full" || b.Prior == "" {
			continue
		}
		seen := map[string]bool{b.Label: true}
		current := b.Prior
		expected := []string{}
		cycle := false
		for current != "" {
			if seen[current] {
				cycle = true
				break
			}
			seen[current] = true
			parent := findBackup(o.Backups, current)
			if parent == nil {
				break
			}
			expected = append(expected, current)
			current = parent.Prior
		}
		required := b.References
		if cycle {
			addIssue(b, "dependency cycle")
		} else if b.ReferencesState == Value && b.partialReferences {
			for _, label := range b.References {
				if !contains(expected, label) {
					addIssue(b, "dependency references disagree with prior chain")
				}
			}
			// The list proves less than a complete one, so check the whole chain.
			required = unique(append(append([]string{}, expected...), b.References...))
		} else if b.ReferencesState == Value && !sameSet(expected, b.References) {
			addIssue(b, "dependency references disagree with prior chain")
		}
		if b.ReferencesState == Value {
			for _, label := range required {
				parent := findBackup(o.Backups, label)
				if parent == nil {
					addIssue(b, "backup dependency is missing from repository metadata")
					continue
				}
				if !sameGeneration(*b, *parent) {
					addIssue(b, "backup reference crosses database generation identity")
				}
				if parent.Error == nil || *parent.Error {
					addIssue(b, "backup dependency success state is missing or failed")
				}
				if parent.ChainState != "CONSISTENT" {
					addIssue(b, "backup dependency metadata chain is inconsistent")
				}
				if parent.Stop == nil || b.Stop == nil || parent.Stop.After(*b.Stop) {
					addIssue(b, "backup dependency completion order is unknown or invalid")
				}
			}
		}
	}
	if len(o.Backups) == 0 {
		o.ChainState = "UNKNOWN"
		o.ChainIssues = append(o.ChainIssues, "no backup metadata available")
	} else {
		o.ChainState = "CONSISTENT"
		for _, b := range o.Backups {
			if b.ChainState != "CONSISTENT" {
				o.ChainState = "INCONSISTENT"
			}
		}
		hasFull := false
		for _, b := range o.Backups {
			if b.Type == "full" && (b.Error == nil || !*b.Error) {
				hasFull = true
			}
		}
		if !hasFull {
			o.ChainState = "INCONSISTENT"
			o.ChainIssues = append(o.ChainIssues, "no successful full backup evidence")
		}
	}
	for _, b := range o.Backups {
		o.ChainIssues = append(o.ChainIssues, b.ChainIssues...)
	}
	o.ChainIssues = unique(o.ChainIssues)
}
func sameGeneration(a, b Backup) bool {
	return a.DatabaseID != nil && b.DatabaseID != nil && *a.DatabaseID == *b.DatabaseID && a.SystemID != "" && a.SystemID == b.SystemID && a.PGVersion != "" && a.PGVersion == b.PGVersion
}
func addIssue(b *Backup, s string) {
	b.ChainState = "INCONSISTENT"
	b.ChainIssues = unique(append(b.ChainIssues, s))
}
func stringValue(raw json.RawMessage, dest *string) FieldState {
	state := fieldState(raw)
	if state != Value {
		return state
	}
	if json.Unmarshal(raw, dest) != nil || *dest == "" {
		return Invalid
	}
	return Value
}
func stringSliceValue(raw json.RawMessage, dest *[]string) FieldState {
	state := fieldState(raw)
	if state != Value {
		return state
	}
	var values []json.RawMessage
	if json.Unmarshal(raw, &values) != nil {
		return Invalid
	}
	for _, v := range values {
		var item string
		if json.Unmarshal(v, &item) != nil || item == "" {
			return Invalid
		}
		*dest = append(*dest, item)
	}
	return Value
}
func timestampValue(raw json.RawMessage) (*time.Time, FieldState) {
	state := fieldState(raw)
	if state != Value {
		return nil, state
	}
	t := parseTime(raw)
	if t == nil || t.Unix() < 0 {
		return nil, Invalid
	}
	return t, Value
}
func sizeValue(raw json.RawMessage) (*int64, FieldState) {
	state := fieldState(raw)
	if state != Value {
		return nil, state
	}
	var n int64
	if json.Unmarshal(raw, &n) != nil || n < 0 {
		return nil, Invalid
	}
	return &n, Value
}
func rawObjectField(raw json.RawMessage, key string) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return m[key]
}
func rawNestedField(raw json.RawMessage, parent, key string) json.RawMessage {
	return rawObjectField(rawObjectField(raw, parent), key)
}

func arrayField(raw json.RawMessage, dest any) FieldState {
	state := fieldState(raw)
	if state != Value {
		return state
	}
	if json.Unmarshal(raw, dest) != nil {
		return Invalid
	}
	return Value
}
func fieldState(r json.RawMessage) FieldState {
	if len(r) == 0 {
		return Missing
	}
	if string(r) == "null" {
		return Null
	}
	return Value
}
func parseTime(r json.RawMessage) *time.Time {
	if len(r) == 0 || string(r) == "null" {
		return nil
	}
	var n json.Number
	if e := json.Unmarshal(r, &n); e != nil {
		return nil
	}
	i, e := strconv.ParseInt(n.String(), 10, 64)
	if e != nil {
		return nil
	}
	t := time.Unix(i, 0).UTC()
	return &t
}
func rawString(r json.RawMessage) string {
	if len(r) == 0 || string(r) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(r, &s) == nil {
		return s
	}
	return string(r)
}
func statusMessage(raw json.RawMessage) string {
	var s struct {
		Message string `json:"message"`
		Code    *int   `json:"code"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return "UNKNOWN"
	}
	if s.Message != "" {
		return s.Message
	}
	if s.Code != nil {
		return fmt.Sprintf("code-%d", *s.Code)
	}
	return "UNKNOWN"
}

func statusCode(raw json.RawMessage) *int {
	var s struct {
		Code *int `json:"code"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	return s.Code
}
func intField(raw json.RawMessage, key string) (int64, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return 0, false
	}
	v, ok := m[key]
	if !ok || string(v) == "null" {
		return 0, false
	}
	var n int64
	if json.Unmarshal(v, &n) != nil {
		return 0, false
	}
	return n, true
}
func nestedIntField(raw json.RawMessage, parent, key string) (int64, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return 0, false
	}
	return intField(m[parent], key)
}
func shortID(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:12]) }
func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
func unique(s []string) []string {
	m := map[string]bool{}
	o := []string{}
	for _, x := range s {
		if !m[x] {
			m[x] = true
			o = append(o, x)
		}
	}
	sort.Strings(o)
	return o
}
func sameSet(a, b []string) bool { return fmt.Sprint(unique(a)) == fmt.Sprint(unique(b)) }
func findBackup(bs []Backup, label string) *Backup {
	for i := range bs {
		if bs[i].Label == label {
			return &bs[i]
		}
	}
	return nil
}
