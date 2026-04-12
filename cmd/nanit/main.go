package main

import (
	"os"
	"os/signal"
	"regexp"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/indiefan/home_assistant_nanit/pkg/app"
	"github.com/indiefan/home_assistant_nanit/pkg/mqtt"
	"github.com/indiefan/home_assistant_nanit/pkg/utils"
)

func main() {
	initLogger()
	logAppVersion()
	utils.LoadDotEnvFile()
	setLogLevel()

	opts := app.Opts{
		NanitCredentials: app.NanitCredentials{
			Email:        utils.EnvVarStr("NANIT_EMAIL", ""),
			Password:     utils.EnvVarStr("NANIT_PASSWORD", ""),
			RefreshToken: utils.EnvVarStr("NANIT_REFRESH_TOKEN", ""),
		},
		SessionFile:     utils.EnvVarStr("NANIT_SESSION_FILE", "/data/session.json"),
		DataDirectories: ensureDataDirectories(),
		HTTPEnabled:     false,
		EventPolling: app.EventPollingOpts{
			// Event message polling disabled by default
			Enabled: utils.EnvVarBool("NANIT_EVENTS_POLLING", false),
			// 30 second default polling interval
			PollingInterval: utils.EnvVarSeconds("NANIT_EVENTS_POLLING_INTERVAL", 30*time.Second),
			// 300 second (5 min) default message timeout (unseen messages are ignored once they are this old)
			MessageTimeout: utils.EnvVarSeconds("NANIT_EVENTS_MESSAGE_TIMEOUT", 300*time.Second),
		},
	}

	if utils.EnvVarBool("NANIT_RTMP_ENABLED", true) {
		publicAddr := utils.EnvVarReqStr("NANIT_RTMP_ADDR")
		m := regexp.MustCompile("(:[0-9]+)$").FindStringSubmatch(publicAddr)
		if len(m) != 2 {
			log.Fatal().Msg("Invalid NANIT_RTMP_ADDR. Unable to parse port.")
		}

		opts.RTMP = &app.RTMPOpts{
			ListenAddr: m[1],
			PublicAddr: publicAddr,
		}
	}

	if utils.EnvVarBool("NANIT_MQTT_ENABLED", false) {
		opts.MQTT = &mqtt.Opts{
			BrokerURL:        utils.EnvVarReqStr("NANIT_MQTT_BROKER_URL"),
			ClientID:         utils.EnvVarStr("NANIT_MQTT_CLIENT_ID", "nanit"),
			Username:         utils.EnvVarStr("NANIT_MQTT_USERNAME", ""),
			Password:         utils.EnvVarStr("NANIT_MQTT_PASSWORD", ""),
			TopicPrefix:      utils.EnvVarStr("NANIT_MQTT_PREFIX", "nanit"),
			DiscoveryEnabled: utils.EnvVarBool("NANIT_MQTT_DISCOVERY", true),
			RTMPAddr:         utils.EnvVarStr("NANIT_RTMP_ADDR", ""),
		}

		opts.WebSocketReset = app.WebSocketResetOpts{
			Enabled:        utils.EnvVarBool("NANIT_MQTT_RESET_WHEN_FAILED", false),
			CommandTimeout: utils.EnvVarSeconds("NANIT_WEBSOCKET_TIMEOUT", 1*time.Second),
		}
	}

	if utils.EnvVarBool("NANIT_NOTIFICATIONS_ENABLED", false) {
		opts.Notifications = app.NotificationOpts{
			Enabled:                true,
			PollInterval:           utils.EnvVarSeconds("NANIT_NOTIFICATIONS_POLL_INTERVAL", 10*time.Second),
			Jitter:                 0.3,
			MaxBackoff:             utils.EnvVarSeconds("NANIT_NOTIFICATIONS_MAX_BACKOFF", 300*time.Second),
			EnableSleepTracking:    utils.EnvVarBool("NANIT_SLEEP_TRACKING_ENABLED", true),
			SleepEventPollInterval: utils.EnvVarSeconds("NANIT_SLEEP_EVENT_POLL_INTERVAL", 30*time.Second),
			StatsPollInterval:      utils.EnvVarSeconds("NANIT_STATS_POLL_INTERVAL", 60*time.Second),
		}
		log.Info().Msgf("Notifications enabled with poll interval %v", opts.Notifications.PollInterval)
	}

	if opts.EventPolling.Enabled {
		log.Info().Msgf("Event polling enabled with an interval of %v", opts.EventPolling.PollingInterval)
	}

	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)

	instance := app.NewApp(opts)

	runner := utils.RunWithGracefulCancel(instance.Run)

	<-interrupt
	log.Warn().Msg("Received interrupt signal, terminating")

	waitForCleanup := make(chan struct{}, 1)

	go func() {
		runner.Cancel()
		close(waitForCleanup)
	}()

	select {
	case <-interrupt:
		log.Fatal().Msg("Received another interrupt signal, forcing termination without clean up")
	case <-waitForCleanup:
		log.Info().Msg("Clean exit")
		return
	}
}
