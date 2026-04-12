package notification

import (
	"context"
	"time"

	"github.com/rs/zerolog/log"
)

// ManagerOpts holds configuration for the notification manager
type ManagerOpts struct {
	PollInterval          time.Duration
	Jitter                float64
	MaxBackoff            time.Duration
	EnableSleepTracking   bool
	SleepEventPollInterval time.Duration
	StatsPollInterval     time.Duration
}

// Fetcher combines all API fetcher interfaces
type Fetcher interface {
	EventFetcher
	SleepEventFetcher
	StatsFetcher
}

// Manager coordinates all notification pollers for all babies
type Manager struct {
	fetcher   Fetcher
	publisher *Publisher
	opts      ManagerOpts
	babyUIDs  []string
}

// NewManager creates a new notification manager
func NewManager(fetcher Fetcher, publisher *Publisher, opts ManagerOpts) *Manager {
	return &Manager{
		fetcher:   fetcher,
		publisher: publisher,
		opts:      opts,
	}
}

// RegisterBaby adds a baby to be polled
func (m *Manager) RegisterBaby(babyUID string) {
	m.babyUIDs = append(m.babyUIDs, babyUID)
}

// Run starts all pollers
func (m *Manager) Run(ctx context.Context) {
	log.Info().Int("babies", len(m.babyUIDs)).Msg("Starting notification manager")

	for _, babyUID := range m.babyUIDs {
		uid := babyUID

		// Start event poller
		poller := NewPoller(uid, m.fetcher, m.publisher, PollerOpts{
			PollInterval: m.opts.PollInterval,
			Jitter:       m.opts.Jitter,
			MaxBackoff:   m.opts.MaxBackoff,
		})
		go poller.Run(ctx)

		// Start sleep tracking pollers if enabled
		if m.opts.EnableSleepTracking {
			sleepPoller := NewSleepEventPoller(uid, m.fetcher, m.publisher, m.opts.SleepEventPollInterval, m.opts.MaxBackoff)
			go sleepPoller.Run(ctx)

			statsPoller := NewStatsPoller(uid, m.fetcher, m.publisher, m.opts.StatsPollInterval, m.opts.MaxBackoff)
			go statsPoller.Run(ctx)
		}
	}

	<-ctx.Done()
	log.Info().Msg("Notification manager stopped")
}
