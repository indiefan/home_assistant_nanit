package notification

import (
	"time"

	"github.com/indiefan/home_assistant_nanit/pkg/client"
)

// RestClientAdapter adapts the NanitClient to the EventFetcher interface
type RestClientAdapter struct {
	Client *client.NanitClient
}

// NewRestClientAdapter creates a new adapter
func NewRestClientAdapter(c *client.NanitClient) *RestClientAdapter {
	return &RestClientAdapter{Client: c}
}

// FetchLastEvent fetches the last notification event for a baby
func (a *RestClientAdapter) FetchLastEvent(babyUID string) (*NotificationEvent, error) {
	data, err := a.Client.FetchLastEvent(babyUID)
	if err != nil {
		return nil, err
	}
	if data == nil {
		return nil, nil
	}

	eventTime, _ := time.Parse(time.RFC3339, data.Time)

	return &NotificationEvent{
		ID:      data.ID,
		BabyUID: data.BabyUID,
		Type:    data.Type,
		Time:    eventTime,
		Data:    data.Data,
	}, nil
}

// FetchSleepEvents fetches sleep events for a baby
func (a *RestClientAdapter) FetchSleepEvents(babyUID string) ([]SleepEvent, error) {
	data, err := a.Client.FetchSleepEvents(babyUID)
	if err != nil {
		return nil, err
	}

	events := make([]SleepEvent, len(data))
	for i, d := range data {
		events[i] = SleepEvent{
			Key:       d.Key,
			Time:      d.Time,
			BeginTS:   d.BeginTS,
			EndTS:     d.EndTS,
			BabyUID:   d.BabyUID,
			CameraUID: d.CameraUID,
			UID:       d.UID,
		}
	}
	return events, nil
}

// FetchSleepStats fetches the latest sleep stats for a baby
func (a *RestClientAdapter) FetchSleepStats(babyUID string) (*SleepStats, error) {
	data, err := a.Client.FetchSleepStats(babyUID)
	if err != nil {
		return nil, err
	}
	if data == nil {
		return nil, nil
	}

	return &SleepStats{
		SleepTime:     data.SleepTime,
		AwakeTime:     data.AwakeTime,
		TimesWokeUp:   data.TimesWokeUp,
		Interventions: data.Interventions,
	}, nil
}
