package mqtt

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	MQTT "github.com/eclipse/paho.mqtt.golang"
	"github.com/indiefan/home_assistant_nanit/pkg/baby"
	"github.com/indiefan/home_assistant_nanit/pkg/utils"
	"github.com/rs/zerolog/log"
)

type SendLightCommandHandler func(babyUID string, nightLightState bool)
type SendStandbyCommandHandler func(babyUID string, standbyState bool)
type SendBrightnessCommandHandler func(babyUID string, brightness int32)
type SendPlaybackCommandHandler func(babyUID string, action string, soundtrack string, duration int32)
type SendVolumeCommandHandler func(babyUID string, volume int32)

// BabyInfo holds basic info for discovery registration
type BabyInfo struct {
	UID  string
	Name string
}

// Connection - MQTT context
type Connection struct {
	Opts                         Opts
	StateManager                 *baby.StateManager
	client                       MQTT.Client
	sendLightCommandHandler      SendLightCommandHandler
	sendStandbyCommandHandler    SendStandbyCommandHandler
	sendBrightnessCommandHandler SendBrightnessCommandHandler
	sendPlaybackCommandHandler   SendPlaybackCommandHandler
	sendVolumeCommandHandler     SendVolumeCommandHandler
	babies                       []BabyInfo
}

// NewConnection - constructor
func NewConnection(opts Opts) *Connection {
	return &Connection{
		Opts: opts,
	}
}

// Run - runs the mqtt connection handler
func (conn *Connection) Run(manager *baby.StateManager, ctx utils.GracefulContext) {
	conn.StateManager = manager

	opts := MQTT.NewClientOptions()
	opts.AddBroker(conn.Opts.BrokerURL)
	opts.SetClientID(conn.Opts.TopicPrefix)
	opts.SetUsername(conn.Opts.Username)
	opts.SetPassword(conn.Opts.Password)
	opts.SetCleanSession(false)

	conn.client = MQTT.NewClient(opts)

	utils.RunWithPerseverance(func(attempt utils.AttemptContext) {
		runMqtt(conn, attempt)
	}, ctx, utils.PerseverenceOpts{
		RunnerID:       "mqtt",
		ResetThreshold: 2 * time.Second,
		Cooldown: []time.Duration{
			2 * time.Second,
			10 * time.Second,
			1 * time.Minute,
		},
	})
}

func (conn *Connection) RegisterLightHandler(sendLightCommandHandler SendLightCommandHandler) {
	conn.sendLightCommandHandler = sendLightCommandHandler
}

func (conn *Connection) RegisterStandbyHandler(sendStandbyCommandHandler SendStandbyCommandHandler) {
	conn.sendStandbyCommandHandler = sendStandbyCommandHandler
}

func (conn *Connection) RegisterBrightnessHandler(handler SendBrightnessCommandHandler) {
	conn.sendBrightnessCommandHandler = handler
}

func (conn *Connection) RegisterPlaybackHandler(handler SendPlaybackCommandHandler) {
	conn.sendPlaybackCommandHandler = handler
}

func (conn *Connection) RegisterVolumeHandler(handler SendVolumeCommandHandler) {
	conn.sendVolumeCommandHandler = handler
}

// RegisterBaby registers a baby for MQTT discovery
func (conn *Connection) RegisterBaby(uid string, name string) {
	conn.babies = append(conn.babies, BabyInfo{UID: uid, Name: name})
}

func (conn *Connection) subscribeToLightCommand() {
	commandTopic := fmt.Sprintf("%v/babies/+/night_light/switch", conn.Opts.TopicPrefix)
	log.Debug().Str("topic", commandTopic).Msg("Subscribing to command topic")

	handler := func(_ MQTT.Client, msg MQTT.Message) {
		babyUID := extractBabyUID(msg.Topic())
		if babyUID == "" {
			return
		}

		enabled := string(msg.Payload()) == "true"
		log.Debug().Str("baby", babyUID).Bool("enabled", enabled).Msg("Received light command")

		if conn.sendLightCommandHandler != nil {
			conn.sendLightCommandHandler(babyUID, enabled)
		}
	}

	if token := conn.client.Subscribe(commandTopic, 0, handler); token.Wait() && token.Error() != nil {
		log.Error().Err(token.Error()).Str("topic", commandTopic).Msg("Failed to subscribe to command topic")
	}
}

func (conn *Connection) subscribeToStandbyCommand() {
	commandTopic := fmt.Sprintf("%v/babies/+/standby/switch", conn.Opts.TopicPrefix)
	log.Debug().Str("topic", commandTopic).Msg("Subscribing to command topic")

	handler := func(_ MQTT.Client, msg MQTT.Message) {
		babyUID := extractBabyUID(msg.Topic())
		if babyUID == "" {
			return
		}

		enabled := string(msg.Payload()) == "true"
		log.Debug().Str("baby", babyUID).Bool("enabled", enabled).Msg("Received standby command")

		if conn.sendStandbyCommandHandler != nil {
			conn.sendStandbyCommandHandler(babyUID, enabled)
		}
	}

	if token := conn.client.Subscribe(commandTopic, 0, handler); token.Wait() && token.Error() != nil {
		log.Error().Err(token.Error()).Str("topic", commandTopic).Msg("Failed to subscribe to command topic")
	}
}

func (conn *Connection) subscribeToBrightnessCommand() {
	commandTopic := fmt.Sprintf("%v/babies/+/night_light/brightness", conn.Opts.TopicPrefix)
	log.Debug().Str("topic", commandTopic).Msg("Subscribing to brightness command topic")

	handler := func(_ MQTT.Client, msg MQTT.Message) {
		babyUID := extractBabyUID(msg.Topic())
		if babyUID == "" {
			return
		}

		var payload struct {
			Brightness int32 `json:"brightness"`
		}
		if err := json.Unmarshal(msg.Payload(), &payload); err != nil {
			log.Error().Err(err).Str("payload", string(msg.Payload())).Msg("Invalid brightness payload")
			return
		}

		log.Debug().Str("baby", babyUID).Int32("brightness", payload.Brightness).Msg("Received brightness command")

		if conn.sendBrightnessCommandHandler != nil {
			conn.sendBrightnessCommandHandler(babyUID, payload.Brightness)
		}
	}

	if token := conn.client.Subscribe(commandTopic, 0, handler); token.Wait() && token.Error() != nil {
		log.Error().Err(token.Error()).Str("topic", commandTopic).Msg("Failed to subscribe to brightness command topic")
	}
}

func (conn *Connection) subscribeToPlaybackCommand() {
	commandTopic := fmt.Sprintf("%v/babies/+/playback", conn.Opts.TopicPrefix)
	log.Debug().Str("topic", commandTopic).Msg("Subscribing to playback command topic")

	handler := func(_ MQTT.Client, msg MQTT.Message) {
		babyUID := extractBabyUID(msg.Topic())
		if babyUID == "" {
			return
		}

		var payload struct {
			Action     string `json:"action"`
			Soundtrack string `json:"soundtrack"`
			Duration   int32  `json:"duration"`
		}
		if err := json.Unmarshal(msg.Payload(), &payload); err != nil {
			log.Error().Err(err).Str("payload", string(msg.Payload())).Msg("Invalid playback payload")
			return
		}

		log.Debug().Str("baby", babyUID).Str("action", payload.Action).Str("soundtrack", payload.Soundtrack).Msg("Received playback command")

		if conn.sendPlaybackCommandHandler != nil {
			conn.sendPlaybackCommandHandler(babyUID, payload.Action, payload.Soundtrack, payload.Duration)
		}
	}

	if token := conn.client.Subscribe(commandTopic, 0, handler); token.Wait() && token.Error() != nil {
		log.Error().Err(token.Error()).Str("topic", commandTopic).Msg("Failed to subscribe to playback command topic")
	}
}

func (conn *Connection) subscribeToVolumeCommand() {
	commandTopic := fmt.Sprintf("%v/babies/+/volume", conn.Opts.TopicPrefix)
	log.Debug().Str("topic", commandTopic).Msg("Subscribing to volume command topic")

	handler := func(_ MQTT.Client, msg MQTT.Message) {
		babyUID := extractBabyUID(msg.Topic())
		if babyUID == "" {
			return
		}

		var payload struct {
			Volume int32 `json:"volume"`
		}
		if err := json.Unmarshal(msg.Payload(), &payload); err != nil {
			log.Error().Err(err).Str("payload", string(msg.Payload())).Msg("Invalid volume payload")
			return
		}

		log.Debug().Str("baby", babyUID).Int32("volume", payload.Volume).Msg("Received volume command")

		if conn.sendVolumeCommandHandler != nil {
			conn.sendVolumeCommandHandler(babyUID, payload.Volume)
		}
	}

	if token := conn.client.Subscribe(commandTopic, 0, handler); token.Wait() && token.Error() != nil {
		log.Error().Err(token.Error()).Str("topic", commandTopic).Msg("Failed to subscribe to volume command topic")
	}
}

// Publish - publishes a message to an MQTT topic
func (conn *Connection) Publish(topic string, payload interface{}) {
	token := conn.client.Publish(topic, 0, false, fmt.Sprintf("%v", payload))
	if token.Wait(); token.Error() != nil {
		log.Error().Err(token.Error()).Str("topic", topic).Msg("Unable to publish MQTT message")
	}
}

// GetClient - returns the underlying MQTT client
func (conn *Connection) GetClient() MQTT.Client {
	return conn.client
}

// extractBabyUID extracts the baby UID from an MQTT topic of the form prefix/babies/{uid}/...
func extractBabyUID(topic string) string {
	parts := strings.Split(topic, "/")
	if len(parts) < 3 {
		log.Error().Str("topic", topic).Msg("Invalid command topic format")
		return ""
	}
	babyUID := parts[2]
	baby.EnsureValidBabyUID(babyUID)
	return babyUID
}

func runMqtt(conn *Connection, attempt utils.AttemptContext) {

	if token := conn.client.Connect(); token.Wait() && token.Error() != nil {
		log.Error().Str("broker_url", conn.Opts.BrokerURL).Err(token.Error()).Msg("Unable to connect to MQTT broker")
		attempt.Fail(token.Error())
		return
	}

	log.Info().Str("broker_url", conn.Opts.BrokerURL).Msg("Successfully connected to MQTT broker")

	unsubscribe := conn.StateManager.Subscribe(func(babyUID string, state baby.State) {
		publish := func(key string, value interface{}) {
			topic := fmt.Sprintf("%v/babies/%v/%v", conn.Opts.TopicPrefix, babyUID, key)
			log.Trace().Str("topic", topic).Interface("value", value).Msg("MQTT publish")

			token := conn.client.Publish(topic, 0, false, fmt.Sprintf("%v", value))
			if token.Wait(); token.Error() != nil {
				log.Error().Err(token.Error()).Msgf("Unable to publish %v update", key)
			}
		}

		for key, value := range state.AsMap(false) {
			publish(key, value)
		}

		if state.StreamState != nil && *state.StreamState != baby.StreamState_Unknown {
			publish("is_stream_alive", *state.StreamState == baby.StreamState_Alive)
		}
	})

	// Publish MQTT discovery configs
	if conn.Opts.DiscoveryEnabled {
		discoveryPublisher := NewDiscoveryPublisher(conn.client, conn.Opts.TopicPrefix, conn.Opts.RTMPAddr)
		for _, b := range conn.babies {
			discoveryPublisher.PublishDiscovery(b.UID, b.Name)
		}
	}

	// Subscribe to command topics
	conn.subscribeToLightCommand()
	conn.subscribeToStandbyCommand()
	conn.subscribeToBrightnessCommand()
	conn.subscribeToPlaybackCommand()
	conn.subscribeToVolumeCommand()

	// Wait until interrupt signal is received
	<-attempt.Done()

	log.Debug().Msg("Closing MQTT connection on interrupt")
	unsubscribe()
	conn.client.Disconnect(250)
}
