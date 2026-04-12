package notification

import (
	"sync"

	"github.com/rs/zerolog/log"
)

// SleepStateTracker maintains the sleep state for a baby
type SleepStateTracker struct {
	mu       sync.RWMutex
	isAsleep bool
	inBed    bool
}

// NewSleepStateTracker creates a new sleep state tracker
func NewSleepStateTracker() *SleepStateTracker {
	return &SleepStateTracker{}
}

// ProcessEvent updates the sleep state based on a sleep event
// Returns true if state changed
func (t *SleepStateTracker) ProcessEvent(event SleepEvent) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	prevAsleep := t.isAsleep
	prevInBed := t.inBed

	eventType := event.GetEventType()

	switch eventType {
	case EventFellAsleep:
		t.isAsleep = true
		t.inBed = true
	case EventWokeUp:
		t.isAsleep = false
		// Still in bed
	case EventPutInBed, EventPutToSleep:
		t.inBed = true
	case EventRemoved:
		t.inBed = false
		t.isAsleep = false
	case EventRemovedAsleep:
		t.inBed = false
		// Still asleep (moved while sleeping)
	}

	changed := prevAsleep != t.isAsleep || prevInBed != t.inBed
	if changed {
		log.Debug().
			Bool("is_asleep", t.isAsleep).
			Bool("in_bed", t.inBed).
			Str("event", string(eventType)).
			Msg("Sleep state changed")
	}

	return changed
}

// GetState returns the current sleep state
func (t *SleepStateTracker) GetState() (isAsleep bool, inBed bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.isAsleep, t.inBed
}
