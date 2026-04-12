package notification

import (
	"fmt"
	"time"

	"github.com/rs/zerolog/log"
)

// MQTTPublisher is an interface for publishing to MQTT
type MQTTPublisher interface {
	Publish(topic string, payload interface{})
}

// Publisher publishes notification events to MQTT
type Publisher struct {
	mqtt        MQTTPublisher
	topicPrefix string
}

// NewPublisher creates a new notification publisher
func NewPublisher(mqtt MQTTPublisher, topicPrefix string) *Publisher {
	return &Publisher{
		mqtt:        mqtt,
		topicPrefix: topicPrefix,
	}
}

// PublishEvent publishes a notification event to MQTT
func (p *Publisher) PublishEvent(babyUID string, eventType EventType, timestamp time.Time) {
	mqttTopic, ok := MQTTTopic[eventType]
	if !ok {
		log.Debug().Str("event_type", string(eventType)).Msg("No MQTT topic mapping for event type")
		return
	}

	topic := fmt.Sprintf("%s/babies/%s/%s", p.topicPrefix, babyUID, mqttTopic)

	// Determine the value to publish
	if boolState, hasBool := BooleanState[eventType]; hasBool {
		p.mqtt.Publish(topic, boolState)
	} else {
		p.mqtt.Publish(topic, timestamp.Format(time.RFC3339))
	}

	log.Debug().
		Str("baby_uid", babyUID).
		Str("event_type", string(eventType)).
		Str("topic", topic).
		Msg("Published notification event")
}

// PublishSleepState publishes sleep state to MQTT
func (p *Publisher) PublishSleepState(babyUID string, isAsleep bool, inBed bool, lastEvent string) {
	prefix := fmt.Sprintf("%s/babies/%s", p.topicPrefix, babyUID)

	p.mqtt.Publish(fmt.Sprintf("%s/is_asleep", prefix), isAsleep)
	p.mqtt.Publish(fmt.Sprintf("%s/in_bed", prefix), inBed)
	if lastEvent != "" {
		p.mqtt.Publish(fmt.Sprintf("%s/last_sleep_event", prefix), lastEvent)
	}
}

// PublishSleepStats publishes sleep statistics to MQTT
func (p *Publisher) PublishSleepStats(babyUID string, timesWokeUp int, interventions int, awakeMinutes int, sleepMinutes int) {
	prefix := fmt.Sprintf("%s/babies/%s", p.topicPrefix, babyUID)

	p.mqtt.Publish(fmt.Sprintf("%s/times_woke_up", prefix), timesWokeUp)
	p.mqtt.Publish(fmt.Sprintf("%s/sleep_interventions", prefix), interventions)
	p.mqtt.Publish(fmt.Sprintf("%s/awake_time_today", prefix), awakeMinutes)
	p.mqtt.Publish(fmt.Sprintf("%s/sleep_time_today", prefix), sleepMinutes)
}
