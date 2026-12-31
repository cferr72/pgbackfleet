// Package walcheck reports whether a repository holds a file name for every WAL
// segment that a backup needs. It compares names only: it does not read any
// file, and its result says nothing about restores or point-in-time recovery.
// See ADR 0015.
package walcheck

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type State string

const (
	Present State = "PRESENT"
	Gap     State = "GAP"
	Unknown State = "UNKNOWN"
)

// Range is the result for consecutive segments of one timeline.
type Range struct {
	State State  `json:"state"`
	First string `json:"first,omitempty"`
	// Last is the end of the range. A following range ends before its first gap;
	// it has no Last when its first segment is already absent.
	Last         string `json:"last,omitempty"`
	FirstMissing string `json:"first_missing,omitempty"`
	Missing      int64  `json:"missing,omitempty"`
	Reason       string `json:"reason,omitempty"`
}

type Backup struct {
	Label     string `json:"label"`
	ArchiveID string `json:"archive_id,omitempty"`
	// BackupRange covers the first to the last segment of the backup.
	BackupRange Range `json:"backup_range"`
	// FollowingRange starts at the last segment of the backup. Its missing count
	// covers all segments up to NewestSegment.
	FollowingRange Range  `json:"following_range"`
	NewestSegment  string `json:"newest_segment,omitempty"`
	// NewerTimeline is set when the archive holds a later timeline, which is not
	// followed.
	NewerTimeline bool `json:"newer_timeline,omitempty"`
}

type Report struct {
	RepositoryID     string   `json:"repository_id"`
	RepositoryIndex  int      `json:"repository_index"`
	SegmentSizeBytes int64    `json:"segment_size_bytes"`
	Reason           string   `json:"reason,omitempty"`
	Backups          []Backup `json:"backups"`
}

type infoArchive struct {
	ID       string `json:"id"`
	Min      string `json:"min"`
	Max      string `json:"max"`
	Database infoDB `json:"database"`
}
type infoDB struct {
	ID      int  `json:"id"`
	RepoKey *int `json:"repo-key"`
}
type infoBackup struct {
	Label    string `json:"label"`
	Database infoDB `json:"database"`
	Archive  struct {
		Start string `json:"start"`
		Stop  string `json:"stop"`
	} `json:"archive"`
}
type infoStanza struct {
	Name    string        `json:"name"`
	Archive []infoArchive `json:"archive"`
	Backup  []infoBackup  `json:"backup"`
}

func readInfo(data []byte, stanza string, repo int) (infoStanza, error) {
	var stanzas []infoStanza
	if err := json.Unmarshal(data, &stanzas); err != nil {
		return infoStanza{}, fmt.Errorf("the info response could not be read")
	}
	for _, s := range stanzas {
		if s.Name != stanza {
			continue
		}
		other := func(db infoDB) bool { return db.RepoKey != nil && *db.RepoKey != repo }
		s.Archive = slices.DeleteFunc(s.Archive, func(a infoArchive) bool { return other(a.Database) })
		s.Backup = slices.DeleteFunc(s.Backup, func(b infoBackup) bool { return other(b.Database) })
		return s, nil
	}
	return infoStanza{}, fmt.Errorf("the info response does not contain the stanza")
}

// fingerprint covers what must not change while the archive is listed. New WAL
// is expected, so the highest segment is left out.
func (s infoStanza) fingerprint() string {
	lines := []string{}
	for _, a := range s.Archive {
		lines = append(lines, fmt.Sprintf("archive %q %d %q", a.ID, a.Database.ID, a.Min))
	}
	for _, b := range s.Backup {
		lines = append(lines, fmt.Sprintf("backup %q %d %q %q", b.Label, b.Database.ID, b.Archive.Start, b.Archive.Stop))
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

var (
	segmentName = regexp.MustCompile(`^[0-9A-F]{24}$`)
	segmentFile = regexp.MustCompile(`^([0-9A-F]{24})-[0-9a-f]{40}(\.[a-z0-9]+)?$`)
	// Names that are expected beside segments but are not segments.
	otherFile   = regexp.MustCompile(`^[0-9A-F]{24}\.([0-9A-F]{8}\.backup|partial)(-[0-9a-f]{40})?(\.[a-z0-9]+)?$`)
	historyFile = regexp.MustCompile(`^([0-9A-F]{8})\.history(-[0-9a-f]{40})?(\.[a-z0-9]+)?$`)
	temporary   = ".pgbackrest.tmp"
)

type timeline struct {
	ordinals   []int64 // sorted and unique
	duplicates []int64 // sorted
}

// archive holds the segments of one archive ID, such as 17-1.
type archive struct {
	timelines map[string]*timeline
	newest    string // highest timeline in a segment or history file name
	reason    string // why nothing can be said about this archive
}

func (a *archive) see(tl string) {
	if tl > a.newest {
		a.newest = tl
	}
}

func (a *archive) has(name string, perLog int64) bool {
	o, ok := ordinal(name, perLog)
	t := a.timelines[name[:8]]
	if !ok || t == nil {
		return false
	}
	_, found := slices.BinarySearch(t.ordinals, o)
	return found
}

// ordinal is the position of a segment on its timeline. It is not valid when the
// name cannot exist with the given number of segments per WAL log file.
func ordinal(name string, perLog int64) (int64, bool) {
	log, err1 := strconv.ParseInt(name[8:16], 16, 64)
	seg, err2 := strconv.ParseInt(name[16:], 16, 64)
	return log*perLog + seg, err1 == nil && err2 == nil && seg < perLog
}

func segment(tl string, ordinal, perLog int64) string {
	return fmt.Sprintf("%s%08X%08X", tl, ordinal/perLog, ordinal%perLog)
}

func readList(data []byte, perLog int64) (map[string]*archive, error) {
	var entries map[string]struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("the archive list could not be read")
	}
	if entries["."].Type != "path" {
		return nil, fmt.Errorf("the archive list has an unexpected format")
	}
	archives := map[string]*archive{}
	for path, entry := range entries {
		id, rest, nested := strings.Cut(path, "/")
		if !nested {
			continue // archive.info, its copy, and the archive ID directories
		}
		a := archives[id]
		if a == nil {
			a = &archive{timelines: map[string]*timeline{}}
			archives[id] = a
		}
		if entry.Type == "path" || strings.HasSuffix(rest, temporary) {
			continue
		}
		if m := historyFile.FindStringSubmatch(rest); m != nil {
			a.see(m[1])
			continue
		}
		dir, file, _ := strings.Cut(rest, "/")
		if otherFile.MatchString(file) {
			continue
		}
		m := segmentFile.FindStringSubmatch(file)
		if m == nil || dir != m[1][:16] || entry.Type != "file" {
			a.reason = "the archive list contains an unexpected entry"
			continue
		}
		o, ok := ordinal(m[1], perLog)
		if !ok {
			a.reason = "segment " + m[1] + " cannot exist with the configured wal_segment_size"
			continue
		}
		tl := m[1][:8]
		a.see(tl)
		if a.timelines[tl] == nil {
			a.timelines[tl] = &timeline{}
		}
		a.timelines[tl].ordinals = append(a.timelines[tl].ordinals, o)
	}
	for _, a := range archives {
		for _, t := range a.timelines {
			slices.Sort(t.ordinals)
			for i := 1; i < len(t.ordinals); i++ {
				if t.ordinals[i] == t.ordinals[i-1] {
					t.duplicates = append(t.duplicates, t.ordinals[i])
				}
			}
			t.ordinals = slices.Compact(t.ordinals)
		}
	}
	return archives, nil
}

// missing returns the first absent ordinal between from and to, both included,
// and how many are absent. The work depends on the files listed, not on the
// distance between from and to.
func (t *timeline) missing(from, to int64) (first, count int64) {
	low, _ := slices.BinarySearch(t.ordinals, from)
	high, found := slices.BinarySearch(t.ordinals, to)
	if found {
		high++
	}
	held := t.ordinals[low:high]
	count = to - from + 1 - int64(len(held))
	first = from
	for _, o := range held {
		if o != first {
			break
		}
		first++
	}
	return first, count
}

func (t *timeline) duplicated(from, to int64) bool {
	i, _ := slices.BinarySearch(t.duplicates, from)
	return i < len(t.duplicates) && t.duplicates[i] <= to
}

const duplicateReason = "more than one file exists for a segment of this range"

func (b *Backup) unknown(reason string) {
	b.BackupRange = Range{State: Unknown, Reason: reason}
	b.FollowingRange = Range{State: Unknown, Reason: reason}
}

func evaluate(b infoBackup, info infoStanza, archives map[string]*archive, perLog int64) Backup {
	out := Backup{Label: b.Label}
	start, stop := b.Archive.Start, b.Archive.Stop
	if !segmentName.MatchString(start) || !segmentName.MatchString(stop) {
		out.unknown("info does not state the WAL range of this backup")
		return out
	}
	var source *infoArchive
	for i := range info.Archive {
		if info.Archive[i].Database.ID == b.Database.ID {
			if source != nil {
				out.unknown("info lists more than one archive for the database of this backup")
				return out
			}
			source = &info.Archive[i]
		}
	}
	if source == nil {
		out.unknown("info lists no archive for the database of this backup")
		return out
	}
	out.ArchiveID = source.ID
	a := archives[source.ID]
	if a == nil {
		out.unknown("the archive of this backup is not in the list")
		return out
	}
	if a.reason != "" {
		out.unknown(a.reason)
		return out
	}
	// Both ends come from the same directories as the list. If the list lacks
	// one of them it is not complete, and its gaps mean nothing.
	for _, end := range []string{source.Min, source.Max} {
		if !segmentName.MatchString(end) || !a.has(end, perLog) {
			out.unknown("the list does not contain the lowest and highest segment that info reports")
			return out
		}
	}
	from, okStart := ordinal(start, perLog)
	to, okStop := ordinal(stop, perLog)
	if !okStart || !okStop {
		out.unknown("the WAL range of this backup cannot exist with the configured wal_segment_size")
		return out
	}
	tl := stop[:8]
	out.NewerTimeline = a.newest > tl
	t := a.timelines[tl]
	if t == nil {
		t = &timeline{}
	}

	switch {
	case start[:8] != tl:
		out.BackupRange = Range{State: Unknown, First: start, Last: stop, Reason: "the backup range covers more than one timeline"}
	case from > to:
		out.BackupRange = Range{State: Unknown, First: start, Last: stop, Reason: "the backup range ends before it starts"}
	case t.duplicated(from, to):
		out.BackupRange = Range{State: Unknown, First: start, Last: stop, Reason: duplicateReason}
	default:
		out.BackupRange = Range{State: Present, First: start, Last: stop}
		if first, count := t.missing(from, to); count > 0 {
			out.BackupRange.State = Gap
			out.BackupRange.FirstMissing = segment(tl, first, perLog)
			out.BackupRange.Missing = count
		}
	}

	newest := to
	if n := len(t.ordinals); n > 0 && t.ordinals[n-1] > to {
		newest = t.ordinals[n-1]
	}
	first, count := t.missing(to, newest)
	end := newest
	following := Range{State: Present, First: stop}
	if count > 0 {
		end = first - 1
		following.State = Gap
		following.FirstMissing = segment(tl, first, perLog)
		following.Missing = count
	}
	if end >= to {
		following.Last = segment(tl, end, perLog)
	}
	if t.duplicated(to, end) {
		following = Range{State: Unknown, First: stop, Reason: duplicateReason}
	}
	out.FollowingRange = following
	if count == 0 || newest > to {
		out.NewestSegment = segment(tl, newest, perLog)
	}
	return out
}

// Evaluate checks the backups that before reports against the archive list.
// before and after are info responses from before and after the list was made.
func Evaluate(stanza string, repo int, segmentSize int64, before, list, after []byte) Report {
	report := Report{RepositoryIndex: repo, SegmentSizeBytes: segmentSize, Backups: []Backup{}}
	info, err := readInfo(before, stanza, repo)
	if err != nil {
		report.Reason = err.Error()
		return report
	}
	fail := func(reason string) Report {
		return unevaluated(report, info, reason)
	}
	perLog := int64(1<<32) / segmentSize
	archives, err := readList(list, perLog)
	if err != nil {
		return fail(err.Error())
	}
	later, err := readInfo(after, stanza, repo)
	if err != nil {
		return fail(err.Error())
	}
	if info.fingerprint() != later.fingerprint() {
		return fail("the backups or the lowest WAL segment changed during the check")
	}
	for _, b := range info.Backup {
		report.Backups = append(report.Backups, evaluate(b, info, archives, perLog))
	}
	return report
}

// NotEvaluated reports every backup of an info response as UNKNOWN.
func NotEvaluated(stanza string, repo int, segmentSize int64, before []byte, reason string) Report {
	report := Report{RepositoryIndex: repo, SegmentSizeBytes: segmentSize, Reason: reason, Backups: []Backup{}}
	info, err := readInfo(before, stanza, repo)
	if err != nil {
		return report
	}
	return unevaluated(report, info, reason)
}

func unevaluated(report Report, info infoStanza, reason string) Report {
	report.Reason = reason
	for _, b := range info.Backup {
		item := Backup{Label: b.Label}
		item.unknown(reason)
		report.Backups = append(report.Backups, item)
	}
	return report
}
