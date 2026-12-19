package scheduler

import (
	"context"
	"time"
)

// calendar is a deterministic treap keyed by interval start and job identity.
// maxEnd prunes intervals that cannot overlap a candidate window.
type calendar struct{ root *calendarNode }
type calendarNode struct {
	value       allocation
	priority    uint64
	maxEnd      time.Time
	left, right *calendarNode
}

func (c *calendar) insert(v allocation) {
	c.root = insertCalendar(c.root, &calendarNode{value: v, priority: calendarPriority(v), maxEnd: v.end})
}
func (c *calendar) remove(v allocation) { c.root = deleteCalendar(c.root, v) }
func deleteCalendar(root *calendarNode, value allocation) *calendarNode {
	if root == nil {
		return nil
	}
	if calendarLess(value, root.value) {
		root.left = deleteCalendar(root.left, value)
	} else if calendarLess(root.value, value) {
		root.right = deleteCalendar(root.right, value)
	} else {
		return mergeCalendar(root.left, root.right)
	}
	return refreshCalendar(root)
}
func mergeCalendar(left, right *calendarNode) *calendarNode {
	if left == nil {
		return right
	}
	if right == nil {
		return left
	}
	if left.priority < right.priority {
		left.right = mergeCalendar(left.right, right)
		return refreshCalendar(left)
	}
	right.left = mergeCalendar(left, right.left)
	return refreshCalendar(right)
}
func insertCalendar(root, n *calendarNode) *calendarNode {
	if root == nil {
		return n
	}
	if calendarLess(n.value, root.value) {
		root.left = insertCalendar(root.left, n)
		if root.left.priority < root.priority {
			root = rotateCalendarRight(root)
		}
	} else {
		root.right = insertCalendar(root.right, n)
		if root.right.priority < root.priority {
			root = rotateCalendarLeft(root)
		}
	}
	return refreshCalendar(root)
}
func rotateCalendarRight(n *calendarNode) *calendarNode {
	x := n.left
	n.left = x.right
	x.right = n
	refreshCalendar(n)
	return refreshCalendar(x)
}
func rotateCalendarLeft(n *calendarNode) *calendarNode {
	x := n.right
	n.right = x.left
	x.left = n
	refreshCalendar(n)
	return refreshCalendar(x)
}
func refreshCalendar(n *calendarNode) *calendarNode {
	if n == nil {
		return nil
	}
	n.maxEnd = n.value.end
	if n.left != nil && n.left.maxEnd.After(n.maxEnd) {
		n.maxEnd = n.left.maxEnd
	}
	if n.right != nil && n.right.maxEnd.After(n.maxEnd) {
		n.maxEnd = n.right.maxEnd
	}
	return n
}
func calendarLess(a, b allocation) bool {
	if !a.start.Equal(b.start) {
		return a.start.Before(b.start)
	}
	return a.id < b.id
}
func calendarPriority(v allocation) uint64 {
	h := uint64(1469598103934665603)
	for i := 0; i < len(v.id); i++ {
		h ^= uint64(v.id[i])
		h *= 1099511628211
	}
	x := uint64(v.start.UnixNano())
	for i := 0; i < 8; i++ {
		h ^= x & 255
		h *= 1099511628211
		x >>= 8
	}
	return h
}
func (c *calendar) overlapping(start, end time.Time, dst []allocation) []allocation {
	return overlapsCalendar(c.root, start, end, dst)
}
func (c *calendar) overlappingContext(ctx context.Context, start, end time.Time, dst []allocation) ([]allocation, error) {
	return overlapsCalendarContext(ctx, c.root, start, end, dst)
}
func overlapsCalendarContext(ctx context.Context, n *calendarNode, start, end time.Time, dst []allocation) ([]allocation, error) {
	if n == nil {
		return dst, nil
	}
	if err := ctx.Err(); err != nil {
		return dst, err
	}
	var err error
	if n.left != nil && n.left.maxEnd.After(start) {
		dst, err = overlapsCalendarContext(ctx, n.left, start, end, dst)
		if err != nil {
			return dst, err
		}
	}
	if n.value.start.Before(end) && n.value.end.After(start) {
		dst = append(dst, n.value)
	}
	if n.value.start.Before(end) && n.right != nil && n.right.maxEnd.After(start) {
		dst, err = overlapsCalendarContext(ctx, n.right, start, end, dst)
	}
	return dst, err
}
func overlapsCalendar(n *calendarNode, start, end time.Time, dst []allocation) []allocation {
	if n == nil {
		return dst
	}
	if n.left != nil && n.left.maxEnd.After(start) {
		dst = overlapsCalendar(n.left, start, end, dst)
	}
	if n.value.start.Before(end) && n.value.end.After(start) {
		dst = append(dst, n.value)
	}
	if n.value.start.Before(end) && n.right != nil && n.right.maxEnd.After(start) {
		dst = overlapsCalendar(n.right, start, end, dst)
	}
	return dst
}
