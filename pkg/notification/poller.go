package notification

import (
	"context"
	"math"
	"math/rand"
	"time"

	"github.com/rs/zerolog/log"
)

// EventFetcher is an interface for fetching events from the Nanit API
type EventFetcher interface {
	FetchLastEvent(babyUID string) (*NotificationEvent, error)
}

// NotificationEvent represents a notification from the Nanit API
type NotificationEvent struct {
	ID        int       `json:"id"`
	BabyUID   string    `json:"baby_uid"`
	Type      string    `json:"type"`
	Time      time.Time `json:"time"`
	CreatedAt string    `json:"created_at"`
	Data      map[string]interface{} `json:"data"`
}

// Poller polls the Nanit REST API for notification events
type Poller struct {
	babyUID      string
	fetcher      EventFetcher
	publisher    *Publisher
	dedup        *Deduplicator
	pollInterval time.Duration
	jitter       float64
	maxBackoff   time.Duration
	consecutive  int
}

// NewPoller creates a new notification poller
func NewPoller(babyUID string, fetcher EventFetcher, publisher *Publisher, opts PollerOpts) *Poller {
	return &Poller{
		babyUID:      babyUID,
		fetcher:      fetcher,
		publisher:    publisher,
		dedup:        NewDeduplicator(1000),
		pollInterval: opts.PollInterval,
		jitter:       opts.Jitter,
		maxBackoff:   opts.MaxBackoff,
	}
}

// PollerOpts holds configuration for the poller
type PollerOpts struct {
	PollInterval time.Duration
	Jitter       float64
	MaxBackoff   time.Duration
}

// Run starts the polling loop
func (p *Poller) Run(ctx context.Context) {
	log.Info().Str("baby_uid", p.babyUID).Dur("interval", p.pollInterval).Msg("Starting notification poller")

	for {
		select {
		case <-ctx.Done():
			log.Info().Str("baby_uid", p.babyUID).Msg("Notification poller stopped")
			return
		case <-time.After(p.nextInterval()):
			p.poll()
		}
	}
}

func (p *Poller) poll() {
	event, err := p.fetcher.FetchLastEvent(p.babyUID)
	if err != nil {
		p.consecutive++
		log.Warn().Err(err).Str("baby_uid", p.babyUID).Int("consecutive_errors", p.consecutive).Msg("Failed to fetch notification events")
		return
	}

	p.consecutive = 0

	if event == nil {
		return
	}

	if p.dedup.IsDuplicate(event.ID) {
		return
	}

	eventType := EventType(event.Type)
	log.Debug().
		Str("baby_uid", p.babyUID).
		Str("event_type", string(eventType)).
		Int("event_id", event.ID).
		Msg("New notification event")

	p.publisher.PublishEvent(p.babyUID, eventType, event.Time)
}

func (p *Poller) nextInterval() time.Duration {
	interval := p.pollInterval

	// Apply exponential backoff on consecutive errors
	if p.consecutive > 0 {
		backoff := time.Duration(math.Pow(2, float64(p.consecutive))) * time.Second
		if backoff > p.maxBackoff {
			backoff = p.maxBackoff
		}
		interval = backoff
	}

	// Apply jitter
	if p.jitter > 0 {
		jitterRange := float64(interval) * p.jitter
		interval += time.Duration(rand.Float64() * jitterRange)
	}

	return interval
}
