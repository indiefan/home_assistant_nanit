package notification

// EventType represents the type of notification event from Nanit
type EventType string

const (
	EventMotion          EventType = "MOTION"
	EventSound           EventType = "SOUND"
	EventStanding        EventType = "BABY_STANDING"
	EventCrying          EventType = "CRYING"
	EventLeftBed         EventType = "TODDLER_LEFT_THE_BED"
	EventAlertZone       EventType = "ALERT_ZONE"
	EventTemperature     EventType = "TEMPERATURE"
	EventHumidity        EventType = "HUMIDITY"
	EventBreathingAlert  EventType = "BREATHING_ALERT"
	EventCameraOffline   EventType = "CAMERA_OFFLINE"
	EventCameraOnline    EventType = "CAMERA_ONLINE"
	EventLowBattery      EventType = "LOW_BATTERY"
	EventChangeState     EventType = "CHANGE_STATE"
	EventFellAsleep      EventType = "FELL_ASLEEP"
	EventWokeUp          EventType = "WOKE_UP"
	EventPutInBed        EventType = "PUT_IN_BED"
	EventPutToSleep      EventType = "PUT_TO_SLEEP"
	EventRemoved         EventType = "REMOVED"
	EventRemovedAsleep   EventType = "REMOVED_ASLEEP"
	EventVisit           EventType = "VISIT"
)

// MQTTTopic returns the MQTT topic suffix for an event type
var MQTTTopic = map[EventType]string{
	EventMotion:         "events/motion",
	EventSound:          "events/sound",
	EventStanding:       "events/standing",
	EventCrying:         "events/crying",
	EventLeftBed:        "events/left_bed",
	EventAlertZone:      "events/alert_zone",
	EventTemperature:    "events/temperature_alert",
	EventHumidity:       "events/humidity_alert",
	EventBreathingAlert: "events/breathing_alert",
	EventCameraOffline:  "camera_online",
	EventCameraOnline:   "camera_online",
	EventLowBattery:     "events/low_battery",
}

// BooleanState returns true/false for events that map to binary sensor states
var BooleanState = map[EventType]bool{
	EventMotion:         true,
	EventSound:          true,
	EventStanding:       true,
	EventCrying:         true,
	EventLeftBed:        true,
	EventAlertZone:      true,
	EventTemperature:    true,
	EventHumidity:       true,
	EventBreathingAlert: true,
	EventCameraOnline:   true,
	EventCameraOffline:  false,
	EventLowBattery:     true,
}

// IsSleepEvent returns true if the event type is sleep-related
func IsSleepEvent(eventType EventType) bool {
	switch eventType {
	case EventFellAsleep, EventWokeUp, EventPutInBed, EventPutToSleep,
		EventRemoved, EventRemovedAsleep, EventVisit:
		return true
	}
	return false
}
