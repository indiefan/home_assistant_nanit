package notification

import (
	"sync"
)

// Deduplicator tracks seen message IDs to avoid double-publishing
type Deduplicator struct {
	mu      sync.Mutex
	seen    map[int]bool
	order   []int
	maxSize int
}

// NewDeduplicator creates a new deduplicator with the given max size
func NewDeduplicator(maxSize int) *Deduplicator {
	return &Deduplicator{
		seen:    make(map[int]bool),
		maxSize: maxSize,
	}
}

// IsDuplicate returns true if the message ID has been seen before, and marks it as seen
func (d *Deduplicator) IsDuplicate(messageID int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.seen[messageID] {
		return true
	}

	d.seen[messageID] = true
	d.order = append(d.order, messageID)

	// Evict oldest if over max size
	for len(d.order) > d.maxSize {
		oldest := d.order[0]
		d.order = d.order[1:]
		delete(d.seen, oldest)
	}

	return false
}

// UIDDeduplicator tracks seen UIDs as strings
type UIDDeduplicator struct {
	mu      sync.Mutex
	seen    map[string]bool
	order   []string
	maxSize int
}

// NewUIDDeduplicator creates a new UID deduplicator
func NewUIDDeduplicator(maxSize int) *UIDDeduplicator {
	return &UIDDeduplicator{
		seen:    make(map[string]bool),
		maxSize: maxSize,
	}
}

// IsDuplicate returns true if the UID has been seen before, and marks it as seen
func (d *UIDDeduplicator) IsDuplicate(uid string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.seen[uid] {
		return true
	}

	d.seen[uid] = true
	d.order = append(d.order, uid)

	for len(d.order) > d.maxSize {
		oldest := d.order[0]
		d.order = d.order[1:]
		delete(d.seen, oldest)
	}

	return false
}
