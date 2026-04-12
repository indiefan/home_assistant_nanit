package notification

import (
	"context"
	"math"
	"time"

	"github.com/rs/zerolog/log"
)

// StatsFetcher is an interface for fetching sleep stats
type StatsFetcher interface {
	FetchSleepStats(babyUID string) (*SleepStats, error)
}

// StatsPoller polls for sleep statistics and publishes changes
type StatsPoller struct {
	babyUID      string
	fetcher      StatsFetcher
	publisher    *Publisher
	pollInterval time.Duration
	maxBackoff   time.Duration
	consecutive  int
	lastStats    *SleepStats
}

// NewStatsPoller creates a new stats poller
func NewStatsPoller(babyUID string, fetcher StatsFetcher, publisher *Publisher, pollInterval time.Duration, maxBackoff time.Duration) *StatsPoller {
	return &StatsPoller{
		babyUID:      babyUID,
		fetcher:      fetcher,
		publisher:    publisher,
		pollInterval: pollInterval,
		maxBackoff:   maxBackoff,
	}
}

// Run starts the stats polling loop
func (p *StatsPoller) Run(ctx context.Context) {
	log.Info().Str("baby_uid", p.babyUID).Dur("interval", p.pollInterval).Msg("Starting stats poller")

	for {
		select {
		case <-ctx.Done():
			log.Info().Str("baby_uid", p.babyUID).Msg("Stats poller stopped")
			return
		case <-time.After(p.nextInterval()):
			p.poll()
		}
	}
}

func (p *StatsPoller) poll() {
	stats, err := p.fetcher.FetchSleepStats(p.babyUID)
	if err != nil {
		p.consecutive++
		log.Warn().Err(err).Str("baby_uid", p.babyUID).Msg("Failed to fetch sleep stats")
		return
	}

	p.consecutive = 0

	if stats == nil {
		return
	}

	// Only publish if stats changed
	if p.lastStats != nil &&
		p.lastStats.TimesWokeUp == stats.TimesWokeUp &&
		p.lastStats.Interventions == stats.Interventions &&
		p.lastStats.AwakeTime == stats.AwakeTime &&
		p.lastStats.SleepTime == stats.SleepTime {
		return
	}

	p.lastStats = stats

	// Convert seconds to minutes for display
	awakeMinutes := stats.AwakeTime / 60
	sleepMinutes := stats.SleepTime / 60

	p.publisher.PublishSleepStats(p.babyUID, stats.TimesWokeUp, stats.Interventions, awakeMinutes, sleepMinutes)

	log.Debug().
		Str("baby_uid", p.babyUID).
		Int("times_woke_up", stats.TimesWokeUp).
		Int("interventions", stats.Interventions).
		Int("awake_minutes", awakeMinutes).
		Int("sleep_minutes", sleepMinutes).
		Msg("Published sleep stats")
}

func (p *StatsPoller) nextInterval() time.Duration {
	if p.consecutive > 0 {
		backoff := time.Duration(math.Pow(2, float64(p.consecutive))) * time.Second
		if backoff > p.maxBackoff {
			backoff = p.maxBackoff
		}
		return backoff
	}
	return p.pollInterval
}
