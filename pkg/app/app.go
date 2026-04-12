package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/indiefan/home_assistant_nanit/pkg/baby"
	"github.com/indiefan/home_assistant_nanit/pkg/client"
	"github.com/indiefan/home_assistant_nanit/pkg/message"
	"github.com/indiefan/home_assistant_nanit/pkg/mqtt"
	"github.com/indiefan/home_assistant_nanit/pkg/notification"
	"github.com/indiefan/home_assistant_nanit/pkg/rtmpserver"
	"github.com/indiefan/home_assistant_nanit/pkg/session"
	"github.com/indiefan/home_assistant_nanit/pkg/utils"
	"github.com/rs/zerolog/log"
)

type commandRetry struct {
	Command func(conn *client.WebsocketConnection)
}

// App - application container
type App struct {
	Opts             Opts
	SessionStore     *session.Store
	BabyStateManager *baby.StateManager
	RestClient       *client.NanitClient
	MQTTConnection   *mqtt.Connection

	babyConnectionsMu sync.RWMutex
	babyConnections   map[string]*client.WebsocketConnection

	babyManagersMu sync.RWMutex
	babyManagers   map[string]*client.WebsocketConnectionManager

	pendingRetriesMu sync.Mutex
	pendingRetries   map[string]commandRetry
}

// NewApp - constructor
func NewApp(opts Opts) *App {
	sessionStore := session.InitSessionStore(opts.SessionFile)

	instance := &App{
		Opts:             opts,
		BabyStateManager: baby.NewStateManager(),
		SessionStore:     sessionStore,
		RestClient: &client.NanitClient{
			Email:        opts.NanitCredentials.Email,
			Password:     opts.NanitCredentials.Password,
			RefreshToken: opts.NanitCredentials.RefreshToken,
			SessionStore: sessionStore,
		},
		babyConnections: make(map[string]*client.WebsocketConnection),
		babyManagers:    make(map[string]*client.WebsocketConnectionManager),
		pendingRetries:  make(map[string]commandRetry),
	}

	if opts.MQTT != nil {
		instance.MQTTConnection = mqtt.NewConnection(*opts.MQTT)
	}

	return instance
}

// Run - application main loop
func (app *App) Run(ctx utils.GracefulContext) {
	// Reauthorize if we don't have a token or we assume it is invalid
	app.RestClient.MaybeAuthorize(false)

	// Fetches babies info if they are not present in session
	app.RestClient.EnsureBabies()

	// RTMP
	if app.Opts.RTMP != nil {
		rtmpServer := rtmpserver.NewRTMPServer(app.BabyStateManager)
		go rtmpServer.Run(app.Opts.RTMP.ListenAddr)
	}

	// Health endpoint for Docker HEALTHCHECK
	go startHealthServer(app.BabyStateManager)

	// MQTT
	if app.MQTTConnection != nil {
		// Register babies for MQTT discovery
		for _, babyInfo := range app.SessionStore.Session.Babies {
			name := babyInfo.Name
			if name == "" {
				name = babyInfo.UID
			}
			app.MQTTConnection.RegisterBaby(babyInfo.UID, name)
		}

		// Register global MQTT command handlers (routes to correct baby via registry)
		app.MQTTConnection.RegisterLightHandler(func(babyUID string, enabled bool) {
			app.sendLightCommandWithReset(babyUID, enabled)
		})
		app.MQTTConnection.RegisterStandbyHandler(func(babyUID string, enabled bool) {
			app.sendStandbyCommandWithReset(babyUID, enabled)
		})
		app.MQTTConnection.RegisterBrightnessHandler(func(babyUID string, brightness int32) {
			app.sendBrightnessCommandRouted(babyUID, brightness)
		})
		app.MQTTConnection.RegisterPlaybackHandler(func(babyUID string, action string, soundtrack string, duration int32) {
			app.sendPlaybackCommandRouted(babyUID, action, soundtrack, duration)
		})
		app.MQTTConnection.RegisterVolumeHandler(func(babyUID string, volume int32) {
			app.sendVolumeCommandRouted(babyUID, volume)
		})

		ctx.RunAsChild(func(childCtx utils.GracefulContext) {
			app.MQTTConnection.Run(app.BabyStateManager, childCtx)
		})
	}

	// Notification polling
	if app.Opts.Notifications.Enabled && app.MQTTConnection != nil {
		restAdapter := notification.NewRestClientAdapter(app.RestClient)
		publisher := notification.NewPublisher(app.MQTTConnection, app.MQTTConnection.Opts.TopicPrefix)
		notifManager := notification.NewManager(restAdapter, publisher, notification.ManagerOpts{
			PollInterval:           app.Opts.Notifications.PollInterval,
			Jitter:                 app.Opts.Notifications.Jitter,
			MaxBackoff:             app.Opts.Notifications.MaxBackoff,
			EnableSleepTracking:    app.Opts.Notifications.EnableSleepTracking,
			SleepEventPollInterval: app.Opts.Notifications.SleepEventPollInterval,
			StatsPollInterval:      app.Opts.Notifications.StatsPollInterval,
		})

		for _, babyInfo := range app.SessionStore.Session.Babies {
			notifManager.RegisterBaby(babyInfo.UID)
		}

		ctx.RunAsChild(func(childCtx utils.GracefulContext) {
			notifCtx, cancel := context.WithCancel(context.Background())
			go func() {
				<-childCtx.Done()
				cancel()
			}()
			notifManager.Run(notifCtx)
		})
	}

	// Start reading the data from the stream
	for _, babyInfo := range app.SessionStore.Session.Babies {
		_babyInfo := babyInfo
		ctx.RunAsChild(func(childCtx utils.GracefulContext) {
			app.handleBaby(_babyInfo, childCtx)
		})
	}

	// Start serving content over HTTP
	if app.Opts.HTTPEnabled {
		go serve(app.SessionStore.Session.Babies, app.Opts.DataDirectories)
	}

	<-ctx.Done()
}

func (app *App) handleBaby(b baby.Baby, ctx utils.GracefulContext) {
	if app.Opts.RTMP != nil || app.MQTTConnection != nil {
		// Websocket connection
		ws := client.NewWebsocketConnectionManager(b.UID, b.CameraUID, app.SessionStore.Session, app.RestClient, app.BabyStateManager)

		app.registerBabyManager(b.UID, ws)

		ws.WithReadyConnection(func(conn *client.WebsocketConnection, childCtx utils.GracefulContext) {
			app.registerBabyConnection(b.UID, conn)
			app.runWebsocket(b.UID, conn, childCtx)
			app.unregisterBabyConnection(b.UID)
		})

		if app.Opts.EventPolling.Enabled {
			go app.pollMessages(b.UID, app.BabyStateManager)
		}

		ctx.RunAsChild(func(childCtx utils.GracefulContext) {
			ws.RunWithinContext(childCtx)
		})
	}

	<-ctx.Done()
}

func (app *App) pollMessages(babyUID string, babyStateManager *baby.StateManager) {
	newMessages := app.RestClient.FetchNewMessages(babyUID, app.Opts.EventPolling.MessageTimeout)

	for _, msg := range newMessages {
		switch msg.Type {
		case message.SoundEventMessageType:
			go babyStateManager.NotifySoundSubscribers(babyUID, time.Time(msg.Time))
			break
		case message.MotionEventMessageType:
			go babyStateManager.NotifyMotionSubscribers(babyUID, time.Time(msg.Time))
			break
		}
	}

	// wait for the specified interval
	time.Sleep(app.Opts.EventPolling.PollingInterval)
	app.pollMessages(babyUID, babyStateManager)
}

func (app *App) runWebsocket(babyUID string, conn *client.WebsocketConnection, childCtx utils.GracefulContext) {
	// Process any pending retries from failed commands
	app.processPendingRetries(babyUID, conn)

	// Reading sensor data
	conn.RegisterMessageHandler(func(m *client.Message, conn *client.WebsocketConnection) {
		// Sensor request initiated by us on start (or some other client, we don't care)
		if *m.Type == client.Message_RESPONSE && m.Response != nil {
			if *m.Response.RequestType == client.RequestType_GET_SENSOR_DATA && len(m.Response.SensorData) > 0 {
				processSensorData(babyUID, m.Response.SensorData, app.BabyStateManager)
			} else if *m.Response.RequestType == client.RequestType_GET_CONTROL && m.Response.Control != nil {
				processLight(babyUID, m.Response.Control, app.BabyStateManager)
			} else if *m.Response.RequestType == client.RequestType_GET_SETTINGS && m.Response.Settings != nil {
				processStandby(babyUID, m.Response.Settings, app.BabyStateManager)
			}
		} else

		// Communication initiated from a cam
		// Note: it sends the updates periodically on its own + whenever some significant change occurs
		if *m.Type == client.Message_REQUEST && m.Request != nil {
			if *m.Request.Type == client.RequestType_PUT_SENSOR_DATA && len(m.Request.SensorData_) > 0 {
				processSensorData(babyUID, m.Request.SensorData_, app.BabyStateManager)
			} else if *m.Request.Type == client.RequestType_PUT_CONTROL && m.Request.Control != nil {
				processLight(babyUID, m.Request.Control, app.BabyStateManager)
			} else if *m.Request.Type == client.RequestType_PUT_SETTINGS && m.Request.Settings != nil {
				processStandby(babyUID, m.Request.Settings, app.BabyStateManager)
			}
		}
	})

	// Get the initial state of the light
	conn.SendRequest(client.RequestType_GET_CONTROL, &client.Request{GetControl_: &client.GetControl{
		NightLight: utils.ConstRefBool(true),
	}})

	// Ask for sensor data (initial request)
	conn.SendRequest(client.RequestType_GET_SENSOR_DATA, &client.Request{
		GetSensorData: &client.GetSensorData{
			All: utils.ConstRefBool(true),
		},
	})

	var cleanup func()

	// Local streaming
	if app.Opts.RTMP != nil {
		initializeLocalStreaming := func() {
			requestLocalStreaming(babyUID, app.getLocalStreamURL(babyUID), client.Streaming_STARTED, conn, app.BabyStateManager)
		}

		// Watch for stream liveness change
		unsubscribe := app.BabyStateManager.Subscribe(func(updatedBabyUID string, stateUpdate baby.State) {
			// Do another streaming request if stream just turned unhealthy
			if updatedBabyUID == babyUID && stateUpdate.StreamState != nil && *stateUpdate.StreamState == baby.StreamState_Unhealthy {
				// Prevent duplicate request if we already received failure
				if app.BabyStateManager.GetBabyState(babyUID).GetStreamRequestState() != baby.StreamRequestState_RequestFailed {
					go initializeLocalStreaming()
				}
			}
		})

		cleanup = func() {
			// Stop listening for stream liveness change
			unsubscribe()

			// Stop local streaming
			state := app.BabyStateManager.GetBabyState(babyUID)
			if state.GetIsWebsocketAlive() && state.GetStreamState() == baby.StreamState_Alive {
				requestLocalStreaming(babyUID, app.getLocalStreamURL(babyUID), client.Streaming_STOPPED, conn, app.BabyStateManager)
			}
		}

		// Initialize local streaming upon connection if we know that the stream is not alive
		babyState := app.BabyStateManager.GetBabyState(babyUID)
		if babyState.GetStreamState() != baby.StreamState_Alive {
			if babyState.GetStreamRequestState() != baby.StreamRequestState_Requested || babyState.GetStreamState() == baby.StreamState_Unhealthy {
				go initializeLocalStreaming()
			}
		}
	}

	<-childCtx.Done()
	if cleanup != nil {
		cleanup()
	}
}

func (app *App) getRemoteStreamURL(babyUID string) string {
	return fmt.Sprintf("rtmps://media-secured.nanit.com/nanit/%v.%v", babyUID, app.SessionStore.Session.AuthToken)
}

func (app *App) getLocalStreamURL(babyUID string) string {
	if app.Opts.RTMP != nil {
		tpl := "rtmp://{publicAddr}/local/{babyUid}"
		return strings.NewReplacer("{publicAddr}", app.Opts.RTMP.PublicAddr, "{babyUid}", babyUID).Replace(tpl)
	}

	return ""
}

// Connection registry methods

func (app *App) registerBabyConnection(babyUID string, conn *client.WebsocketConnection) {
	app.babyConnectionsMu.Lock()
	app.babyConnections[babyUID] = conn
	app.babyConnectionsMu.Unlock()
	log.Debug().Str("baby_uid", babyUID).Msg("Registered baby connection")
}

func (app *App) unregisterBabyConnection(babyUID string) {
	app.babyConnectionsMu.Lock()
	delete(app.babyConnections, babyUID)
	app.babyConnectionsMu.Unlock()
	log.Debug().Str("baby_uid", babyUID).Msg("Unregistered baby connection")
}

func (app *App) getBabyConnection(babyUID string) *client.WebsocketConnection {
	app.babyConnectionsMu.RLock()
	conn := app.babyConnections[babyUID]
	app.babyConnectionsMu.RUnlock()
	return conn
}

// Manager registry methods

func (app *App) registerBabyManager(babyUID string, manager *client.WebsocketConnectionManager) {
	app.babyManagersMu.Lock()
	app.babyManagers[babyUID] = manager
	app.babyManagersMu.Unlock()
}

func (app *App) getBabyManager(babyUID string) *client.WebsocketConnectionManager {
	app.babyManagersMu.RLock()
	manager := app.babyManagers[babyUID]
	app.babyManagersMu.RUnlock()
	return manager
}

// Pending retry methods

func (app *App) shouldAttemptReset(babyUID string) bool {
	app.pendingRetriesMu.Lock()
	defer app.pendingRetriesMu.Unlock()
	// Don't queue more retries if we already have one pending for this baby
	for key := range app.pendingRetries {
		if strings.HasPrefix(key, babyUID+":") {
			return false
		}
	}
	return true
}

func (app *App) addPendingRetry(babyUID string, commandType string, command func(conn *client.WebsocketConnection)) {
	key := fmt.Sprintf("%s:%s", babyUID, commandType)
	app.pendingRetriesMu.Lock()
	app.pendingRetries[key] = commandRetry{Command: command}
	app.pendingRetriesMu.Unlock()
	log.Debug().Str("baby_uid", babyUID).Str("command", commandType).Msg("Queued command for retry after reconnect")
}

func (app *App) processPendingRetries(babyUID string, conn *client.WebsocketConnection) {
	app.pendingRetriesMu.Lock()
	var retries []commandRetry
	for key, retry := range app.pendingRetries {
		if strings.HasPrefix(key, babyUID+":") {
			retries = append(retries, retry)
			delete(app.pendingRetries, key)
		}
	}
	app.pendingRetriesMu.Unlock()

	for _, retry := range retries {
		log.Debug().Str("baby_uid", babyUID).Msg("Processing pending retry after reconnect")
		retry.Command(conn)
	}
}
