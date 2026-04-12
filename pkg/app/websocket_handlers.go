package app

import (
	"time"

	"github.com/indiefan/home_assistant_nanit/pkg/baby"
	"github.com/indiefan/home_assistant_nanit/pkg/client"
	"github.com/indiefan/home_assistant_nanit/pkg/utils"
	"github.com/rs/zerolog/log"
)

func processSensorData(babyUID string, sensorData []*client.SensorData, stateManager *baby.StateManager) {
	// Parse sensor update
	stateUpdate := baby.State{}
	for _, sensorDataSet := range sensorData {
		if *sensorDataSet.SensorType == client.SensorType_TEMPERATURE {
			stateUpdate.SetTemperatureMilli(*sensorDataSet.ValueMilli)
		}
		if *sensorDataSet.SensorType == client.SensorType_HUMIDITY {
			stateUpdate.SetHumidityMilli(*sensorDataSet.ValueMilli)
		}
		if *sensorDataSet.SensorType == client.SensorType_NIGHT {
			stateUpdate.SetIsNight(*sensorDataSet.Value == 1)
		}
	}

	stateManager.Update(babyUID, stateUpdate)
}

func requestLocalStreaming(babyUID string, targetURL string, streamingStatus client.Streaming_Status, conn *client.WebsocketConnection, stateManager *baby.StateManager) {
	for {
		switch streamingStatus {
		case client.Streaming_STARTED:
			log.Info().Str("target", targetURL).Msg("Requesting local streaming")
		case client.Streaming_PAUSED:
			log.Info().Str("target", targetURL).Msg("Pausing local streaming")
		case client.Streaming_STOPPED:
			log.Info().Str("target", targetURL).Msg("Stopping local streaming")
		}

		awaitResponse := conn.SendRequest(client.RequestType_PUT_STREAMING, &client.Request{
			Streaming: &client.Streaming{
				Id:       client.StreamIdentifier(client.StreamIdentifier_MOBILE).Enum(),
				RtmpUrl:  utils.ConstRefStr(targetURL),
				Status:   client.Streaming_Status(streamingStatus).Enum(),
				Attempts: utils.ConstRefInt32(1),
			},
		})

		_, err := awaitResponse(30 * time.Second)

		if err != nil {
			if err.Error() == "Forbidden: Number of Mobile App connections above limit, declining connection" {
				log.Warn().Err(err).Msg("Too many app connections, waiting for local connection to become available...")
				stateManager.Update(babyUID, *baby.NewState().SetStreamRequestState(baby.StreamRequestState_RequestFailed))
				time.Sleep(300 * time.Second)
				continue
			} else if err.Error() != "Request timeout" {
				if stateManager.GetBabyState(babyUID).GetStreamState() == baby.StreamState_Alive {
					log.Info().Err(err).Msg("Failed to request local streaming, but stream seems to be alive from previous run")
				} else if stateManager.GetBabyState(babyUID).GetStreamState() == baby.StreamState_Unhealthy {
					log.Error().Err(err).Msg("Failed to request local streaming and stream seems to be dead")
					stateManager.Update(babyUID, *baby.NewState().SetStreamRequestState(baby.StreamRequestState_RequestFailed))
				} else {
					log.Warn().Err(err).Msg("Failed to request local streaming, awaiting stream health check")
					stateManager.Update(babyUID, *baby.NewState().SetStreamRequestState(baby.StreamRequestState_RequestFailed))
				}

				return
			}

			if !stateManager.GetBabyState(babyUID).GetIsWebsocketAlive() {
				return
			}

			log.Warn().Msg("Streaming request timeout, trying again")

		} else {
			log.Info().Msg("Local streaming successfully requested")
			stateManager.Update(babyUID, *baby.NewState().SetStreamRequestState(baby.StreamRequestState_Requested))
			return
		}
	}
}

func processLight(babyUID string, control *client.Control, stateManager *baby.StateManager) {
	if control.NightLight != nil {
		stateUpdate := baby.State{}
		stateUpdate.SetNightLight(*control.NightLight == client.Control_LIGHT_ON)
		stateManager.Update(babyUID, stateUpdate)
	}
}

func sendLightCommand(nightLightState bool, conn *client.WebsocketConnection) {
	nightLight := client.Control_LIGHT_OFF
	if nightLightState {
		nightLight = client.Control_LIGHT_ON
	}
	conn.SendRequest(client.RequestType_PUT_CONTROL, &client.Request{
		Control: &client.Control{
			NightLight: &nightLight,
		},
	})
}

func sendLightCommandWithTimeout(nightLightState bool, conn *client.WebsocketConnection, timeout time.Duration) error {
	nightLight := client.Control_LIGHT_OFF
	if nightLightState {
		nightLight = client.Control_LIGHT_ON
	}
	awaitResponse := conn.SendRequest(client.RequestType_PUT_CONTROL, &client.Request{
		Control: &client.Control{
			NightLight: &nightLight,
		},
	})
	_, err := awaitResponse(timeout)
	return err
}

func (app *App) sendLightCommandWithReset(babyUID string, nightLightState bool) {
	conn := app.getBabyConnection(babyUID)
	if conn == nil {
		log.Warn().Str("baby_uid", babyUID).Msg("No active connection for baby, cannot send light command")
		return
	}

	if !app.Opts.WebSocketReset.Enabled {
		sendLightCommand(nightLightState, conn)
		return
	}

	err := sendLightCommandWithTimeout(nightLightState, conn, app.Opts.WebSocketReset.CommandTimeout)
	if err != nil {
		log.Warn().Str("baby_uid", babyUID).Err(err).Msg("Light command failed, attempting websocket reset")
		if app.shouldAttemptReset(babyUID) {
			app.addPendingRetry(babyUID, "light", func(c *client.WebsocketConnection) {
				sendLightCommand(nightLightState, c)
			})
			manager := app.getBabyManager(babyUID)
			if manager != nil {
				manager.ForceReconnect()
			}
		}
	}
}

func processStandby(babyUID string, settings *client.Settings, stateManager *baby.StateManager) {
	if settings.SleepMode != nil {
		stateUpdate := baby.State{}
		stateUpdate.SetStandby(*settings.SleepMode)
		stateManager.Update(babyUID, stateUpdate)
	}
}

func sendStandbyCommand(standbyState bool, conn *client.WebsocketConnection) {
	conn.SendRequest(client.RequestType_PUT_SETTINGS, &client.Request{
		Settings: &client.Settings{
			SleepMode: &standbyState,
		},
	})
}

func sendStandbyCommandWithTimeout(standbyState bool, conn *client.WebsocketConnection, timeout time.Duration) error {
	awaitResponse := conn.SendRequest(client.RequestType_PUT_SETTINGS, &client.Request{
		Settings: &client.Settings{
			SleepMode: &standbyState,
		},
	})
	_, err := awaitResponse(timeout)
	return err
}

func (app *App) sendStandbyCommandWithReset(babyUID string, standbyState bool) {
	conn := app.getBabyConnection(babyUID)
	if conn == nil {
		log.Warn().Str("baby_uid", babyUID).Msg("No active connection for baby, cannot send standby command")
		return
	}

	if !app.Opts.WebSocketReset.Enabled {
		sendStandbyCommand(standbyState, conn)
		return
	}

	err := sendStandbyCommandWithTimeout(standbyState, conn, app.Opts.WebSocketReset.CommandTimeout)
	if err != nil {
		log.Warn().Str("baby_uid", babyUID).Err(err).Msg("Standby command failed, attempting websocket reset")
		if app.shouldAttemptReset(babyUID) {
			app.addPendingRetry(babyUID, "standby", func(c *client.WebsocketConnection) {
				sendStandbyCommand(standbyState, c)
			})
			manager := app.getBabyManager(babyUID)
			if manager != nil {
				manager.ForceReconnect()
			}
		}
	}
}

// sendBrightnessCommand sends a brightness setting to the camera
func sendBrightnessCommand(brightness int32, conn *client.WebsocketConnection) {
	conn.SendRequest(client.RequestType_PUT_SETTINGS, &client.Request{
		Settings: &client.Settings{
			Brightness: &brightness,
		},
	})
}

func (app *App) sendBrightnessCommandRouted(babyUID string, brightness int32) {
	conn := app.getBabyConnection(babyUID)
	if conn == nil {
		log.Warn().Str("baby_uid", babyUID).Msg("No active connection for baby, cannot send brightness command")
		return
	}
	sendBrightnessCommand(brightness, conn)
}

// sendPlaybackCommand sends a playback command (start/stop) to the camera
func sendPlaybackCommand(action string, soundtrack string, duration int32, conn *client.WebsocketConnection) {
	var status client.Playback_Status
	switch action {
	case "start":
		status = client.Playback_STARTED
	case "stop":
		status = client.Playback_STOPPED
	default:
		log.Warn().Str("action", action).Msg("Unknown playback action")
		return
	}

	req := &client.Request{
		Playback: &client.Playback{
			Status: &status,
		},
	}

	if action == "start" && soundtrack != "" {
		storage := client.SoundtrackStorage_FACTORY
		req.Playback.Soundtrack = &client.Soundtrack{
			Filename: &soundtrack,
			Storage:  &storage,
		}
		if duration > 0 {
			req.Playback.Duration = &duration
		}
	}

	conn.SendRequest(client.RequestType_PUT_PLAYBACK, req)
}

func (app *App) sendPlaybackCommandRouted(babyUID string, action string, soundtrack string, duration int32) {
	conn := app.getBabyConnection(babyUID)
	if conn == nil {
		log.Warn().Str("baby_uid", babyUID).Msg("No active connection for baby, cannot send playback command")
		return
	}
	sendPlaybackCommand(action, soundtrack, duration, conn)
}

// sendVolumeCommand sends a volume setting to the camera
func sendVolumeCommand(volume int32, conn *client.WebsocketConnection) {
	conn.SendRequest(client.RequestType_PUT_SETTINGS, &client.Request{
		Settings: &client.Settings{
			Volume: &volume,
		},
	})
}

func (app *App) sendVolumeCommandRouted(babyUID string, volume int32) {
	conn := app.getBabyConnection(babyUID)
	if conn == nil {
		log.Warn().Str("baby_uid", babyUID).Msg("No active connection for baby, cannot send volume command")
		return
	}
	sendVolumeCommand(volume, conn)
}
