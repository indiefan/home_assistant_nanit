package notification

// SleepEvent represents a sleep event from the Nanit API
type SleepEvent struct {
	Key       string `json:"key"`
	Time      string `json:"time"`
	BeginTS   string `json:"begin_ts"`
	EndTS     string `json:"end_ts"`
	BabyUID   string `json:"baby_uid"`
	CameraUID string `json:"camera_uid"`
	UID       string `json:"uid"`
}

// GetEventType maps sleep event keys to EventType
func (e *SleepEvent) GetEventType() EventType {
	switch e.Key {
	case "fell_asleep":
		return EventFellAsleep
	case "woke_up":
		return EventWokeUp
	case "put_in_bed":
		return EventPutInBed
	case "put_to_sleep":
		return EventPutToSleep
	case "removed":
		return EventRemoved
	case "removed_asleep":
		return EventRemovedAsleep
	case "visit":
		return EventVisit
	default:
		return EventType(e.Key)
	}
}

// SleepStats represents sleep statistics from the Nanit API
type SleepStats struct {
	SleepTime     int `json:"sleep_time"`
	AwakeTime     int `json:"awake_time"`
	TimesWokeUp   int `json:"times_woke_up"`
	Interventions int `json:"interventions"`
}
