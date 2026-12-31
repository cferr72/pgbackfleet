package walcheck

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

const mib = int64(1 << 20)

type fixture struct {
	size     int64
	segments []string
	files    []string // paths added as they are
	min, max string
	backups  [][2]string
	after    func(info string) string
}

func file(name string) string {
	return "17-1/" + name[:16] + "/" + name + "-" + strings.Repeat("a", 40) + ".gz"
}

func (f fixture) run(t *testing.T) Report {
	t.Helper()
	entries := map[string]map[string]string{".": {"type": "path"}, "archive.info": {"type": "file"}, "17-1": {"type": "path"}}
	for _, s := range f.segments {
		entries["17-1/"+s[:16]] = map[string]string{"type": "path"}
		entries[file(s)] = map[string]string{"type": "file"}
	}
	for _, path := range f.files {
		entries[path] = map[string]string{"type": "file"}
	}
	list, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if f.min == "" {
		f.min, f.max = f.segments[0], f.segments[len(f.segments)-1]
	}
	backups := []string{}
	for i, b := range f.backups {
		backups = append(backups, fmt.Sprintf(`{"label":"b%d","database":{"id":1,"repo-key":1},"archive":{"start":%q,"stop":%q}}`, i, b[0], b[1]))
	}
	info := fmt.Sprintf(`[{"name":"main","archive":[{"id":"17-1","min":%q,"max":%q,"database":{"id":1,"repo-key":1}}],"backup":[%s]}]`, f.min, f.max, strings.Join(backups, ","))
	after := info
	if f.after != nil {
		after = f.after(info)
		if after == info {
			t.Fatal("the second info response does not differ")
		}
	}
	if f.size == 0 {
		f.size = 16 * mib
	}
	return Evaluate("main", 1, f.size, []byte(info), list, []byte(after))
}

// seq returns the names of n consecutive segments.
func seq(tl int, from int64, n int, size int64) []string {
	out := []string{}
	for i := int64(0); i < int64(n); i++ {
		out = append(out, segment(fmt.Sprintf("%08X", tl), from+i, (1<<32)/size))
	}
	return out
}

func without(names []string, drop ...int) []string {
	out := []string{}
	for i, n := range names {
		skip := false
		for _, d := range drop {
			skip = skip || d == i
		}
		if !skip {
			out = append(out, n)
		}
	}
	return out
}

func wantRange(t *testing.T, name string, got Range, state State, last, firstMissing string, missing int64) {
	t.Helper()
	if got.State != state || got.Last != last || got.FirstMissing != firstMissing || got.Missing != missing {
		t.Errorf("%s = %+v, want %s last=%q first_missing=%q missing=%d", name, got, state, last, firstMissing, missing)
	}
	if (state == Unknown) != (got.Reason != "") {
		t.Errorf("%s: state %s with reason %q", name, got.State, got.Reason)
	}
}

func TestGapsInEachRange(t *testing.T) {
	// The names cross a WAL log file boundary: ...FE, ...FF, then 00 of the next.
	s := seq(1, 0xFC, 10, 16*mib)
	if s[4] != "000000010000000100000000" {
		t.Fatalf("unexpected boundary name %s", s[4])
	}
	backup := [][2]string{{s[1], s[5]}}
	for _, test := range []struct {
		name  string
		drop  []int
		check func(Backup)
	}{
		{"no gap", nil, func(b Backup) {
			wantRange(t, "backup", b.BackupRange, Present, s[5], "", 0)
			wantRange(t, "following", b.FollowingRange, Present, s[9], "", 0)
		}},
		{"gap in the backup range at the boundary", []int{3, 4}, func(b Backup) {
			wantRange(t, "backup", b.BackupRange, Gap, s[5], s[3], 2)
			wantRange(t, "following", b.FollowingRange, Present, s[9], "", 0)
		}},
		{"two gaps in the following range", []int{7, 8}, func(b Backup) {
			wantRange(t, "backup", b.BackupRange, Present, s[5], "", 0)
			wantRange(t, "following", b.FollowingRange, Gap, s[6], s[7], 2)
		}},
		{"last segment of the backup absent", []int{5}, func(b Backup) {
			wantRange(t, "backup", b.BackupRange, Gap, s[5], s[5], 1)
			wantRange(t, "following", b.FollowingRange, Gap, "", s[5], 1)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := fixture{segments: without(s, test.drop...), backups: backup}.run(t)
			if r.Reason != "" || len(r.Backups) != 1 {
				t.Fatalf("%+v", r)
			}
			if r.Backups[0].NewestSegment != s[9] || r.Backups[0].NewerTimeline {
				t.Errorf("%+v", r.Backups[0])
			}
			test.check(r.Backups[0])
		})
	}
}

func TestEverySegmentSizeCrossesTheLogFileBoundary(t *testing.T) {
	for size := mib; size <= 1024*mib; size *= 2 {
		perLog := (int64(1) << 32) / size
		s := seq(1, perLog-2, 4, size)
		if s[2] != "000000010000000100000000" {
			t.Fatalf("size %d: boundary name %s", size, s[2])
		}
		full := fixture{size: size, segments: s, backups: [][2]string{{s[0], s[3]}}}.run(t)
		wantRange(t, fmt.Sprint(size), full.Backups[0].BackupRange, Present, s[3], "", 0)
		gap := fixture{size: size, segments: without(s, 2), backups: [][2]string{{s[0], s[3]}}}.run(t)
		wantRange(t, fmt.Sprint(size), gap.Backups[0].BackupRange, Gap, s[3], s[2], 1)
	}
}

func TestImpossibleNameForTheConfiguredSizeIsUnknown(t *testing.T) {
	s := seq(1, 0x3E, 4, 16*mib) // 3E, 3F, 40, 41: with 64 MiB the last name is 3F
	r := fixture{size: 64 * mib, segments: s, backups: [][2]string{{s[0], s[1]}}}.run(t)
	wantRange(t, "backup", r.Backups[0].BackupRange, Unknown, "", "", 0)
	if !strings.Contains(r.Backups[0].BackupRange.Reason, "wal_segment_size") {
		t.Errorf("%+v", r.Backups[0].BackupRange)
	}
}

func TestOnlyTheTimelineOfTheBackupIsFollowed(t *testing.T) {
	old, next := seq(1, 1, 3, 16*mib), seq(2, 3, 3, 16*mib)
	r := fixture{segments: append(append([]string{}, old...), next...), files: []string{"17-1/00000002.history"},
		backups: [][2]string{{old[0], old[1]}, {next[0], next[1]}, {old[2], next[0]}}}.run(t)
	wantRange(t, "old following", r.Backups[0].FollowingRange, Present, old[2], "", 0)
	wantRange(t, "new following", r.Backups[1].FollowingRange, Present, next[2], "", 0)
	wantRange(t, "across", r.Backups[2].BackupRange, Unknown, next[0], "", 0)
	if !r.Backups[0].NewerTimeline || r.Backups[1].NewerTimeline {
		t.Errorf("newer timeline: %+v", r.Backups)
	}
	// A history file alone also shows that a later timeline exists.
	r = fixture{segments: old, files: []string{"17-1/00000002.history"}, backups: [][2]string{{old[0], old[1]}}}.run(t)
	if !r.Backups[0].NewerTimeline {
		t.Error("history file ignored")
	}
}

func TestDuplicateSegmentMakesOnlyItsRangeUnknown(t *testing.T) {
	s := seq(1, 1, 6, 16*mib)
	second := func(name string) []string {
		return []string{strings.Replace(file(name), strings.Repeat("a", 40), strings.Repeat("b", 40), 1)}
	}
	r := fixture{segments: s, files: second(s[1]), backups: [][2]string{{s[0], s[2]}, {s[3], s[4]}}}.run(t)
	wantRange(t, "containing", r.Backups[0].BackupRange, Unknown, s[2], "", 0)
	wantRange(t, "following", r.Backups[0].FollowingRange, Present, s[5], "", 0)
	wantRange(t, "other", r.Backups[1].BackupRange, Present, s[4], "", 0)
	r = fixture{segments: s, files: second(s[5]), backups: [][2]string{{s[0], s[2]}}}.run(t)
	wantRange(t, "backup", r.Backups[0].BackupRange, Present, s[2], "", 0)
	wantRange(t, "following with duplicate", r.Backups[0].FollowingRange, Unknown, "", "", 0)
}

func TestFilesThatAreNotSegmentsDoNotFillAGap(t *testing.T) {
	s := seq(1, 1, 4, 16*mib)
	dir := "17-1/" + s[1][:16] + "/"
	hash := strings.Repeat("c", 40)
	r := fixture{segments: without(s, 1), files: []string{
		dir + s[1] + ".partial-" + hash + ".gz",
		dir + s[1] + ".00000028.backup",
		dir + s[1] + "-" + hash + ".gz.pgbackrest.tmp",
	}, backups: [][2]string{{s[0], s[2]}}}.run(t)
	wantRange(t, "backup", r.Backups[0].BackupRange, Gap, s[2], s[1], 1)
}

func TestUnexpectedInputIsUnknown(t *testing.T) {
	s := seq(1, 1, 4, 16*mib)
	backups := [][2]string{{s[0], s[1]}}
	replace := func(old, new string) func(string) string {
		return func(info string) string { return strings.Replace(info, old, new, 1) }
	}
	for name, f := range map[string]fixture{
		"unexpected file":            {segments: s, files: []string{"17-1/" + s[0][:16] + "/notes.txt"}, backups: backups},
		"segment in wrong directory": {segments: s, files: []string{"17-1/0000000100000009/" + s[0] + "-" + strings.Repeat("d", 40)}, backups: backups},
		"list without the newest":    {segments: s[:3], min: s[0], max: s[3], backups: backups},
		"list without the lowest":    {segments: s[1:], min: s[0], max: s[3], backups: backups},
		"backup without range":       {segments: s, backups: [][2]string{{"", ""}}},
		"reversed range":             {segments: s, backups: [][2]string{{s[1], s[0]}}},
		"expire during the check":    {segments: s, backups: backups, after: replace(`"min":"`+s[0], `"min":"`+s[1])},
		"backup removed":             {segments: s, backups: backups, after: replace(`"label":"b0"`, `"label":"b9"`)},
		"unreadable second info":     {segments: s, backups: backups, after: func(string) string { return "{" }},
	} {
		t.Run(name, func(t *testing.T) {
			r := f.run(t)
			if len(r.Backups) != 1 || r.Backups[0].BackupRange.State != Unknown || r.Backups[0].BackupRange.Reason == "" {
				t.Fatalf("%+v", r)
			}
		})
	}
	info := []byte(`[{"name":"main","archive":[{"id":"17-1","min":"` + s[0] + `","max":"` + s[3] + `","database":{"id":1}}],"backup":[{"label":"b0","database":{"id":1},"archive":{"start":"` + s[0] + `","stop":"` + s[1] + `"}}]}]`)
	// pgBackRest answers with success and only "." when the path does not exist.
	for _, list := range []string{``, `[]`, `{}`, `null`, `{".":{"type":"path"}}`} {
		r := Evaluate("main", 1, 16*mib, info, []byte(list), info)
		if len(r.Backups) != 1 || r.Backups[0].BackupRange.State != Unknown {
			t.Errorf("list %q: %+v", list, r)
		}
	}
}

func TestNewWALDuringTheCheckIsAccepted(t *testing.T) {
	s := seq(1, 1, 4, 16*mib)
	r := fixture{segments: s, backups: [][2]string{{s[0], s[1]}}, after: func(info string) string {
		return strings.Replace(info, `"max":"`+s[3], `"max":"`+seq(1, 9, 1, 16*mib)[0], 1)
	}}.run(t)
	wantRange(t, "following", r.Backups[0].FollowingRange, Present, s[3], "", 0)
}

// The files are responses of pgBackRest in disposable containers, after a full
// backup, one more WAL switch and a promotion to timeline 2.
func TestCapturedResponses(t *testing.T) {
	for _, version := range []string{"2.40", "2.60.2"} {
		read := func(kind string) []byte {
			data, err := os.ReadFile("testdata/" + kind + "-" + version + ".json")
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
		info, list := read("info"), read("list")
		r := Evaluate("s", 1, 16*mib, info, list, info)
		if r.Reason != "" || len(r.Backups) != 1 {
			t.Fatalf("%s: %+v", version, r)
		}
		b := r.Backups[0]
		wantRange(t, version, b.BackupRange, Present, "000000010000000000000002", "", 0)
		wantRange(t, version, b.FollowingRange, Present, "000000010000000000000003", "", 0)
		if !b.NewerTimeline {
			t.Errorf("%s: timeline 2 not reported", version)
		}
	}
}
