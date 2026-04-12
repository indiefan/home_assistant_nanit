package mqtt

import (
	"encoding/json"
	"fmt"

	MQTT "github.com/eclipse/paho.mqtt.golang"
	"github.com/rs/zerolog/log"
)

// DeviceInfo represents a Home Assistant MQTT device
type DeviceInfo struct {
	Identifiers  []string `json:"identifiers"`
	Name         string   `json:"name"`
	Manufacturer string   `json:"manufacturer"`
	Model        string   `json:"model"`
}

// SensorConfig represents a Home Assistant MQTT sensor discovery config
type SensorConfig struct {
	Name              string      `json:"name"`
	UniqueID          string      `json:"unique_id"`
	StateTopic        string      `json:"state_topic"`
	Device            *DeviceInfo `json:"device"`
	DeviceClass       string      `json:"device_class,omitempty"`
	UnitOfMeasurement string      `json:"unit_of_measurement,omitempty"`
	Icon              string      `json:"icon,omitempty"`
}

// BinarySensorConfig represents a Home Assistant MQTT binary sensor discovery config
type BinarySensorConfig struct {
	Name         string      `json:"name"`
	UniqueID     string      `json:"unique_id"`
	StateTopic   string      `json:"state_topic"`
	PayloadOn    string      `json:"payload_on"`
	PayloadOff   string      `json:"payload_off"`
	Device       *DeviceInfo `json:"device"`
	DeviceClass  string      `json:"device_class,omitempty"`
	Icon         string      `json:"icon,omitempty"`
}

// SwitchConfig represents a Home Assistant MQTT switch discovery config
type SwitchConfig struct {
	Name          string      `json:"name"`
	UniqueID      string      `json:"unique_id"`
	StateTopic    string      `json:"state_topic"`
	CommandTopic  string      `json:"command_topic"`
	PayloadOn     string      `json:"payload_on"`
	PayloadOff    string      `json:"payload_off"`
	Device        *DeviceInfo `json:"device"`
	Icon          string      `json:"icon,omitempty"`
}

// DiscoveryPublisher publishes Home Assistant MQTT discovery configs
type DiscoveryPublisher struct {
	client      MQTT.Client
	topicPrefix string
	rtmpAddr    string
}

// NewDiscoveryPublisher creates a new discovery publisher
func NewDiscoveryPublisher(client MQTT.Client, topicPrefix string, rtmpAddr string) *DiscoveryPublisher {
	return &DiscoveryPublisher{
		client:      client,
		topicPrefix: topicPrefix,
		rtmpAddr:    rtmpAddr,
	}
}

// PublishDiscovery publishes all discovery configs for a baby
func (dp *DiscoveryPublisher) PublishDiscovery(babyUID string, babyName string) {
	device := &DeviceInfo{
		Identifiers:  []string{fmt.Sprintf("nanit_%s", babyUID)},
		Name:         fmt.Sprintf("Nanit %s", babyName),
		Manufacturer: "Nanit",
		Model:        "Baby Monitor",
	}

	dp.publishSensors(babyUID, device)
	dp.publishBinarySensors(babyUID, device)
	dp.publishSwitches(babyUID, device)

	// Publish initial states
	dp.publishState(fmt.Sprintf("%s/babies/%s/camera_online", dp.topicPrefix, babyUID), "true")

	// Publish stream URL if RTMP address is configured
	if dp.rtmpAddr != "" {
		streamURL := fmt.Sprintf("rtmp://%s/local/%s", dp.rtmpAddr, babyUID)
		dp.publishState(fmt.Sprintf("%s/babies/%s/stream_url", dp.topicPrefix, babyUID), streamURL)
	}

	log.Info().Str("baby_uid", babyUID).Str("baby_name", babyName).Msg("Published MQTT discovery configs")
}

func (dp *DiscoveryPublisher) publishSensors(babyUID string, device *DeviceInfo) {
	prefix := dp.topicPrefix

	sensors := []SensorConfig{
		{
			Name:              "Temperature",
			UniqueID:          fmt.Sprintf("nanit_%s_temperature", babyUID),
			StateTopic:        fmt.Sprintf("%s/babies/%s/temperature", prefix, babyUID),
			Device:            device,
			DeviceClass:       "temperature",
			UnitOfMeasurement: "°C",
		},
		{
			Name:              "Humidity",
			UniqueID:          fmt.Sprintf("nanit_%s_humidity", babyUID),
			StateTopic:        fmt.Sprintf("%s/babies/%s/humidity", prefix, babyUID),
			Device:            device,
			DeviceClass:       "humidity",
			UnitOfMeasurement: "%",
		},
		{
			Name:       "Last Motion",
			UniqueID:   fmt.Sprintf("nanit_%s_motion_timestamp", babyUID),
			StateTopic: fmt.Sprintf("%s/babies/%s/motion_timestamp", prefix, babyUID),
			Device:     device,
			DeviceClass: "timestamp",
			Icon:       "mdi:motion-sensor",
		},
		{
			Name:       "Last Sound",
			UniqueID:   fmt.Sprintf("nanit_%s_sound_timestamp", babyUID),
			StateTopic: fmt.Sprintf("%s/babies/%s/sound_timestamp", prefix, babyUID),
			Device:     device,
			DeviceClass: "timestamp",
			Icon:       "mdi:ear-hearing",
		},
		{
			Name:       "Stream URL",
			UniqueID:   fmt.Sprintf("nanit_%s_stream_url", babyUID),
			StateTopic: fmt.Sprintf("%s/babies/%s/stream_url", prefix, babyUID),
			Device:     device,
			Icon:       "mdi:video",
		},
	}

	for _, sensor := range sensors {
		topic := fmt.Sprintf("homeassistant/sensor/nanit_%s_%s/config", babyUID, sensor.UniqueID)
		dp.publishJSON(topic, sensor)
	}
}

func (dp *DiscoveryPublisher) publishBinarySensors(babyUID string, device *DeviceInfo) {
	prefix := dp.topicPrefix

	binarySensors := []BinarySensorConfig{
		{
			Name:       "Night",
			UniqueID:   fmt.Sprintf("nanit_%s_is_night", babyUID),
			StateTopic: fmt.Sprintf("%s/babies/%s/is_night", prefix, babyUID),
			PayloadOn:  "true",
			PayloadOff: "false",
			Device:     device,
			Icon:       "mdi:weather-night",
		},
		{
			Name:        "Stream Active",
			UniqueID:    fmt.Sprintf("nanit_%s_is_stream_alive", babyUID),
			StateTopic:  fmt.Sprintf("%s/babies/%s/is_stream_alive", prefix, babyUID),
			PayloadOn:   "true",
			PayloadOff:  "false",
			Device:      device,
			DeviceClass: "connectivity",
		},
		{
			Name:        "Camera Online",
			UniqueID:    fmt.Sprintf("nanit_%s_camera_online", babyUID),
			StateTopic:  fmt.Sprintf("%s/babies/%s/camera_online", prefix, babyUID),
			PayloadOn:   "true",
			PayloadOff:  "false",
			Device:      device,
			DeviceClass: "connectivity",
		},
		{
			Name:       "Crying",
			UniqueID:   fmt.Sprintf("nanit_%s_crying", babyUID),
			StateTopic: fmt.Sprintf("%s/babies/%s/events/crying", prefix, babyUID),
			PayloadOn:  "true",
			PayloadOff: "false",
			Device:     device,
			DeviceClass: "sound",
			Icon:       "mdi:emoticon-cry-outline",
		},
		{
			Name:        "Standing",
			UniqueID:    fmt.Sprintf("nanit_%s_standing", babyUID),
			StateTopic:  fmt.Sprintf("%s/babies/%s/events/standing", prefix, babyUID),
			PayloadOn:   "true",
			PayloadOff:  "false",
			Device:      device,
			Icon:        "mdi:human-handsup",
		},
		{
			Name:        "Left Bed",
			UniqueID:    fmt.Sprintf("nanit_%s_left_bed", babyUID),
			StateTopic:  fmt.Sprintf("%s/babies/%s/events/left_bed", prefix, babyUID),
			PayloadOn:   "true",
			PayloadOff:  "false",
			Device:      device,
			Icon:        "mdi:bed-empty",
		},
		{
			Name:        "Alert Zone",
			UniqueID:    fmt.Sprintf("nanit_%s_alert_zone", babyUID),
			StateTopic:  fmt.Sprintf("%s/babies/%s/events/alert_zone", prefix, babyUID),
			PayloadOn:   "true",
			PayloadOff:  "false",
			Device:      device,
			DeviceClass: "motion",
		},
		{
			Name:        "Temperature Alert",
			UniqueID:    fmt.Sprintf("nanit_%s_temp_alert", babyUID),
			StateTopic:  fmt.Sprintf("%s/babies/%s/events/temperature_alert", prefix, babyUID),
			PayloadOn:   "true",
			PayloadOff:  "false",
			Device:      device,
			DeviceClass: "problem",
		},
		{
			Name:        "Humidity Alert",
			UniqueID:    fmt.Sprintf("nanit_%s_humidity_alert", babyUID),
			StateTopic:  fmt.Sprintf("%s/babies/%s/events/humidity_alert", prefix, babyUID),
			PayloadOn:   "true",
			PayloadOff:  "false",
			Device:      device,
			DeviceClass: "problem",
		},
		{
			Name:        "Breathing Alert",
			UniqueID:    fmt.Sprintf("nanit_%s_breathing_alert", babyUID),
			StateTopic:  fmt.Sprintf("%s/babies/%s/events/breathing_alert", prefix, babyUID),
			PayloadOn:   "true",
			PayloadOff:  "false",
			Device:      device,
			DeviceClass: "problem",
		},
		{
			Name:        "Low Battery",
			UniqueID:    fmt.Sprintf("nanit_%s_low_battery", babyUID),
			StateTopic:  fmt.Sprintf("%s/babies/%s/events/low_battery", prefix, babyUID),
			PayloadOn:   "true",
			PayloadOff:  "false",
			Device:      device,
			DeviceClass: "battery",
		},
		{
			Name:       "Asleep",
			UniqueID:   fmt.Sprintf("nanit_%s_is_asleep", babyUID),
			StateTopic: fmt.Sprintf("%s/babies/%s/is_asleep", prefix, babyUID),
			PayloadOn:  "true",
			PayloadOff: "false",
			Device:     device,
			Icon:       "mdi:sleep",
		},
		{
			Name:       "In Bed",
			UniqueID:   fmt.Sprintf("nanit_%s_in_bed", babyUID),
			StateTopic: fmt.Sprintf("%s/babies/%s/in_bed", prefix, babyUID),
			PayloadOn:  "true",
			PayloadOff: "false",
			Device:     device,
			Icon:       "mdi:bed",
		},
	}

	for _, sensor := range binarySensors {
		topic := fmt.Sprintf("homeassistant/binary_sensor/nanit_%s_%s/config", babyUID, sensor.UniqueID)
		dp.publishJSON(topic, sensor)
	}
}

func (dp *DiscoveryPublisher) publishSwitches(babyUID string, device *DeviceInfo) {
	prefix := dp.topicPrefix

	switches := []SwitchConfig{
		{
			Name:         "Night Light",
			UniqueID:     fmt.Sprintf("nanit_%s_night_light", babyUID),
			StateTopic:   fmt.Sprintf("%s/babies/%s/night_light", prefix, babyUID),
			CommandTopic: fmt.Sprintf("%s/babies/%s/night_light/switch", prefix, babyUID),
			PayloadOn:    "true",
			PayloadOff:   "false",
			Device:       device,
			Icon:         "mdi:lightbulb-night",
		},
		{
			Name:         "Standby",
			UniqueID:     fmt.Sprintf("nanit_%s_standby", babyUID),
			StateTopic:   fmt.Sprintf("%s/babies/%s/standby", prefix, babyUID),
			CommandTopic: fmt.Sprintf("%s/babies/%s/standby/switch", prefix, babyUID),
			PayloadOn:    "true",
			PayloadOff:   "false",
			Device:       device,
			Icon:         "mdi:power-standby",
		},
	}

	for _, sw := range switches {
		topic := fmt.Sprintf("homeassistant/switch/nanit_%s_%s/config", babyUID, sw.UniqueID)
		dp.publishJSON(topic, sw)
	}
}

// RemoveDiscovery removes all discovery configs for a baby by publishing empty payloads
func (dp *DiscoveryPublisher) RemoveDiscovery(babyUID string) {
	// Publish empty payloads to remove entities
	entityTypes := []string{"sensor", "binary_sensor", "switch"}
	for _, entityType := range entityTypes {
		// We don't know all entity IDs, so we publish empty to known ones
		topic := fmt.Sprintf("homeassistant/%s/nanit_%s/config", entityType, babyUID)
		dp.publishState(topic, "")
	}
}

func (dp *DiscoveryPublisher) publishJSON(topic string, payload interface{}) {
	data, err := json.Marshal(payload)
	if err != nil {
		log.Error().Err(err).Str("topic", topic).Msg("Failed to marshal discovery config")
		return
	}

	token := dp.client.Publish(topic, 0, true, data)
	if token.Wait(); token.Error() != nil {
		log.Error().Err(token.Error()).Str("topic", topic).Msg("Failed to publish discovery config")
	}
}

func (dp *DiscoveryPublisher) publishState(topic string, value string) {
	token := dp.client.Publish(topic, 0, true, value)
	if token.Wait(); token.Error() != nil {
		log.Error().Err(token.Error()).Str("topic", topic).Msg("Failed to publish state")
	}
}
