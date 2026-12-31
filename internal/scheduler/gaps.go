package scheduler

import (
	"math"
	"slices"
	"time"
)

// gapIndex holds the maximal intervals in which one resource has room for a
// fixed number of units. It is a treap keyed by interval start; maxLength
// prunes gaps that are too short, so a search does not visit the reservations
// between two usable gaps.
type gapIndex struct {
	units, capacity int
	root            *gapNode
}

// gapNode bounds are nanoseconds since the Unix epoch. math.MinInt64 and
// math.MaxInt64 stand for an open side.
type gapNode struct {
	start, end  int64
	priority    uint64
	maxLength   uint64
	left, right *gapNode
}

func gapLength(start, end int64) uint64 { return uint64(end) - uint64(start) }

// unixNano clamps times that do not fit in an int64 to the open sides.
func unixNano(t time.Time) int64 {
	if t.Before(time.Unix(0, math.MinInt64)) {
		return math.MinInt64
	}
	if t.After(time.Unix(0, math.MaxInt64)) {
		return math.MaxInt64
	}
	return t.UnixNano()
}

func newGapNode(start, end int64) *gapNode {
	// SplitMix64 gives a deterministic priority.
	x := uint64(start) + 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return &gapNode{start: start, end: end, priority: x ^ (x >> 31), maxLength: gapLength(start, end)}
}

func refreshGap(n *gapNode) *gapNode {
	n.maxLength = gapLength(n.start, n.end)
	if n.left != nil {
		n.maxLength = max(n.maxLength, n.left.maxLength)
	}
	if n.right != nil {
		n.maxLength = max(n.maxLength, n.right.maxLength)
	}
	return n
}

func mergeGaps(left, right *gapNode) *gapNode {
	if left == nil {
		return right
	}
	if right == nil {
		return left
	}
	if left.priority < right.priority {
		left.right = mergeGaps(left.right, right)
		return refreshGap(left)
	}
	right.left = mergeGaps(left, right.left)
	return refreshGap(right)
}

// splitGaps separates the gaps that start before at from the others.
func splitGaps(n *gapNode, at int64) (*gapNode, *gapNode) {
	if n == nil {
		return nil, nil
	}
	if n.start < at {
		left, right := splitGaps(n.right, at)
		n.right = left
		return refreshGap(n), right
	}
	left, right := splitGaps(n.left, at)
	n.left = right
	return left, refreshGap(n)
}

func lastGap(n *gapNode) *gapNode {
	for n != nil && n.right != nil {
		n = n.right
	}
	return n
}

func firstGap(n *gapNode) *gapNode {
	for n != nil && n.left != nil {
		n = n.left
	}
	return n
}

func newGapIndex(units, capacity int, cal *calendar) *gapIndex {
	g := &gapIndex{units: units, capacity: capacity}
	if units <= capacity {
		g.root = newGapNode(math.MinInt64, math.MaxInt64)
	}
	if cal != nil && cal.root != nil {
		first := cal.root
		for first.left != nil {
			first = first.left
		}
		g.update(cal, first.value.start, cal.root.maxEnd)
	}
	return g
}

// update recomputes the gaps after the allocations of [start, end) changed.
func (g *gapIndex) update(cal *calendar, start, end time.Time) {
	from, to := unixNano(start), unixNano(end)
	if g.units > g.capacity || from >= to {
		return
	}
	before, rest := splitGaps(g.root, from)
	inside, after := splitGaps(rest, to)
	pieces := []gapNode{}
	add := func(start, end int64) {
		if start >= end {
			return
		}
		if last := len(pieces) - 1; last >= 0 && pieces[last].end == start {
			pieces[last].end = end
			return
		}
		pieces = append(pieces, gapNode{start: start, end: end})
	}
	// Gaps that cross or touch a boundary are joined to the new ones.
	tail := int64(math.MinInt64)
	if gap := lastGap(before); gap != nil && gap.end >= from {
		before, _ = splitGaps(before, gap.start)
		add(gap.start, from)
		tail = gap.end
	}
	if gap := lastGap(inside); gap != nil {
		tail = max(tail, gap.end)
	}
	if gap := firstGap(after); gap != nil && gap.start == to {
		_, after = splitGaps(after, to+1)
		tail = gap.end
	}

	type change struct {
		at    int64
		delta int
	}
	changes := []change{}
	for _, a := range cal.overlapping(start, end, nil) {
		changes = append(changes, change{max(from, unixNano(a.start)), a.units}, change{min(to, unixNano(a.end)), -a.units})
	}
	slices.SortFunc(changes, func(a, b change) int {
		if a.at < b.at {
			return -1
		}
		if a.at > b.at {
			return 1
		}
		return 0
	})
	used, at := g.units, from
	for i := 0; i < len(changes); {
		next := changes[i].at
		if used <= g.capacity {
			add(at, next)
		}
		for ; i < len(changes) && changes[i].at == next; i++ {
			used += changes[i].delta
		}
		at = next
	}
	if used <= g.capacity {
		add(at, to)
	}
	add(to, tail)

	for _, piece := range pieces {
		before = mergeGaps(before, newGapNode(piece.start, piece.end))
	}
	g.root = mergeGaps(before, after)
}

// containing returns the last gap that starts at or before at, or nil.
func (g *gapIndex) containing(at int64) *gapNode {
	var found *gapNode
	for n := g.root; n != nil; {
		if n.start <= at {
			found, n = n, n.right
		} else {
			n = n.left
		}
	}
	return found
}

// earliest returns the first start at or after from with room for length.
func (g *gapIndex) earliest(from int64, length uint64) (int64, bool) {
	if gap := g.containing(from); gap != nil && gap.end >= from && gapLength(from, gap.end) >= length {
		return from, true
	}
	if gap := firstLongGap(g.root, from, length); gap != nil {
		return gap.start, true
	}
	return 0, false
}

func firstLongGap(n *gapNode, after int64, length uint64) *gapNode {
	if n == nil || n.maxLength < length {
		return nil
	}
	if n.start <= after {
		return firstLongGap(n.right, after, length)
	}
	if gap := firstLongGap(n.left, after, length); gap != nil {
		return gap
	}
	if gapLength(n.start, n.end) >= length {
		return n
	}
	return firstLongGap(n.right, after, length)
}

// latest returns the last start at or before to with room for length.
func (g *gapIndex) latest(to int64, length uint64) (int64, bool) {
	gap := lastLongGap(g.root, to, length)
	if gap == nil {
		return 0, false
	}
	return min(to, gap.end-int64(length)), true
}

func lastLongGap(n *gapNode, to int64, length uint64) *gapNode {
	if n == nil || n.maxLength < length {
		return nil
	}
	if n.start > to {
		return lastLongGap(n.left, to, length)
	}
	if gap := lastLongGap(n.right, to, length); gap != nil {
		return gap
	}
	if gapLength(n.start, n.end) >= length {
		return n
	}
	return lastLongGap(n.left, to, length)
}

// gapsFor returns the index of a requirement, built on first use. reserve and
// release keep existing indexes up to date.
func (e *engine) gapsFor(q Requirement) *gapIndex {
	for _, g := range e.gaps[q.ResourceID] {
		if g.units == q.Units {
			return g
		}
	}
	g := newGapIndex(q.Units, e.resources[q.ResourceID].Capacity, e.calendars[q.ResourceID])
	if e.gaps == nil {
		e.gaps = map[string][]*gapIndex{}
	}
	e.gaps[q.ResourceID] = append(e.gaps[q.ResourceID], g)
	return g
}

func (e *engine) updateGaps(resource string, start, end time.Time) {
	for _, g := range e.gaps[resource] {
		g.update(e.calendars[resource], start, end)
	}
}

// earliestStart returns the first feasible start at or after start whose
// reserved interval ends by deadline and inside the horizon. blockedBy names
// the resources that a walk from one release of capacity to the next finds in
// the way, in that order.
//
// The walk itself is skipped where its outcome is known: while a resource
// blocks every start up to a point, the walk always stops exactly there, and
// it can only name resources that sort before that one.
func (e *engine) earliestStart(j Job, start, deadline time.Time, reserved time.Duration) (found time.Time, ok bool, blockedBy []string, err error) {
	indexes := make([]*gapIndex, len(j.Requirements))
	for i, q := range j.Requirements {
		indexes[i] = e.gapsFor(q)
	}
	reported := make([]bool, len(indexes))
	freeFrom := make([]int64, len(indexes)) // First free start.
	freeTo := make([]int64, len(indexes))   // Last start before the next block, for free resources.
	length := uint64(reserved)
	for !start.Add(reserved).After(deadline) {
		if err := e.ctx.Err(); err != nil {
			return time.Time{}, false, nil, err
		}
		if next, ok := e.nextPolicyInterval(start, reserved, j.Windows, j.Blackouts); !ok {
			break
		} else if next.After(start) {
			start = next
			continue
		}
		if start.Add(reserved).After(e.end) {
			break
		}
		at, first := unixNano(start), -1
		for i, g := range indexes {
			from, ok := g.earliest(at, length)
			if !ok {
				from = math.MaxInt64
			}
			freeFrom[i] = from
			if from > at {
				if first < 0 || j.Requirements[i].ResourceID < j.Requirements[first].ResourceID {
					first = i
				}
			} else {
				freeTo[i] = g.containing(at).end - int64(length)
			}
		}
		if first < 0 {
			return start, true, blockedBy, nil
		}
		if !reported[first] {
			reported[first] = true
			blockedBy = append(blockedBy, j.Requirements[first].ResourceID)
		}
		skip := at
		for i, from := range freeFrom {
			if from <= skip || !reported[i] {
				continue
			}
			known := true
			for k := range indexes {
				if reported[k] || j.Requirements[k].ResourceID > j.Requirements[i].ResourceID {
					continue
				}
				if freeFrom[k] > at || freeTo[k] < from {
					known = false
					break
				}
			}
			if known {
				skip = from
			}
		}
		if skip == math.MaxInt64 {
			break
		}
		if skip > at {
			start = start.Add(time.Duration(skip - at))
			continue
		}
		// Another resource may be named on the way: take one step of the walk.
		_, _, next, err := e.conflict(start, start.Add(reserved), j.Requirements)
		if err != nil {
			return time.Time{}, false, nil, err
		}
		if !next.After(start) {
			break
		}
		start = next
	}
	return time.Time{}, false, blockedBy, nil
}

// latestStart returns the last feasible start from earliest to target.
func (e *engine) latestStart(j Job, earliest, target time.Time, duration time.Duration) (time.Time, bool, error) {
	for start := target; !start.Before(earliest); {
		if err := e.ctx.Err(); err != nil {
			return time.Time{}, false, err
		}
		candidate, ok := latestPolicyStart(start, duration, j.Windows, j.Blackouts)
		if !ok {
			break
		}
		for _, q := range j.Requirements {
			at := unixNano(candidate)
			latest, ok := e.gapsFor(q).latest(at, uint64(duration))
			if !ok {
				return time.Time{}, false, nil
			}
			candidate = candidate.Add(-time.Duration(at - latest))
		}
		if candidate.Equal(start) {
			return start, true, nil
		}
		start = candidate
	}
	return time.Time{}, false, nil
}

// latestPolicyStart returns the last start at or before start that fits a
// backup window, moved before the first blackout that it overlaps.
func latestPolicyStart(start time.Time, duration time.Duration, windows []Window, blackouts []Blackout) (time.Time, bool) {
	if len(windows) > 0 {
		var latest time.Time
		ok := false
		for _, w := range windows {
			at := minTime(start, w.End.UTC().Add(-duration))
			if !at.Before(w.Start.UTC()) && (!ok || at.After(latest)) {
				latest, ok = at, true
			}
		}
		if !ok {
			return time.Time{}, false
		}
		start = latest
	}
	for _, b := range blackouts {
		if start.Before(b.End.UTC()) && b.Start.UTC().Before(start.Add(duration)) {
			return b.Start.UTC().Add(-duration), true
		}
	}
	return start, true
}
