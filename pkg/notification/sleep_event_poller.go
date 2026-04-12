package notification

import (
	"context"
	"math"
	"time"

	"github.com/rs/zerolog/log"
)

// SleepEventFetcher is an interface for fetching sleep events
type SleepEventFetcher interface {
	FetchSleepEvents(babyUID string) ([]SleepEvent, error)
}

// SleepEventPoller polls for sleep events and updates state
type SleepEventPoller struct {
	babyUID      string
	fetcher      SleepEventFetcher
	publisher    *Publisher
	tracker      *SleepStateTracker
	dedup        *UIDDeduplicator
	pollInterval time.Duration
	maxBackoff   time.Duration
	consecutive  int
}

// NewSleepEventPoller creates a new sleep event poller
func NewSleepEventPoller(babyUID string, fetcher SleepEventFetcher, publisher *Publisher, pollInterval time.Duration, maxBackoff time.Duration) *SleepEventPoller {
	return &SleepEventPoller{
		babyUID:      babyUID,
		fetcher:      fetcher,
		publisher:    publisher,
		tracker:      NewSleepStateTracker(),
		dedup:        NewUIDDeduplicator(500),
		pollInterval: pollInterval,
		maxBackoff:   maxBackoff,
	}
}

// Run starts the sleep event polling loop
func (p *SleepEventPoller) Run(ctx context.Context) {
	log.Info().Str("baby_uid", p.babyUID).Dur("interval", p.pollInterval).Msg("Starting sleep event poller")

	for {
		select {
		case <-ctx.Done():
			log.Info().Str("baby_uid", p.babyUID).Msg("Sleep event poller stopped")
			return
		case <-time.After(p.nextInterval()):
			p.poll()
		}
	}
}

func (p *SleepEventPoller) poll() {
	events, err := p.fetcher.FetchSleepEvents(p.babyUID)
	if err != nil {
		p.consecutive++
		log.Warn().Err(err).Str("baby_uid", p.babyUID).Msg("Failed to fetch sleep events")
		return
	}

	p.consecutive = 0

	for _, event := range events {
		if event.UID == "" || p.dedup.IsDuplicate(event.UID) {
			continue
		}

		eventType := event.GetEventType()
		if !IsSleepEvent(eventType) {
			continue
		}

		log.Debug().
			Str("baby_uid", p.babyUID).
			Str("event_type", string(eventType)).
			Str("uid", event.UID).
			Msg("New sleep event")

		if p.tracker.ProcessEvent(event) {
			isAsleep, inBed := p.tracker.GetState()
			p.publisher.PublishSleepState(p.babyUID, isAsleep, inBed, string(eventType))
		}
	}
}

func (p *SleepEventPoller) nextInterval() time.Duration {
	if p.consecutive > 0 {
		backoff := time.Duration(math.Pow(2, float64(p.consecutive))) * time.Second
		if backoff > p.maxBackoff {
			backoff = p.maxBackoff
		}
		return backoff
	}
	return p.pollInterval
}
