# Stream C: MQTT Features Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add multi-camera MQTT routing, device control (night light brightness, playback, volume), HA auto-discovery, notification event polling, and sleep tracking.

**Architecture:** All MQTT features are gated behind `NANIT_MQTT_ENABLED=true`. When enabled, the app connects to an MQTT broker and publishes state/discovery messages. Device control subscribes to command topics and routes them to the correct camera via a connection registry. Notification polling hits the Nanit REST API on an interval and publishes events to MQTT.

**Tech Stack:** Go, Eclipse Paho MQTT, Nanit REST API, Home Assistant MQTT Discovery protocol

**Spec:** `docs/superpowers/specs/2026-04-11-nanit-enhancements-design.md` — Features 3-7

**Reference implementations** (fetch with `gh api repos/{owner}/home_assistant_nanit/contents/{path} --jq '.content' | base64 -d`):
- tanvach: multi-camera routing, websocket reset (PR #33)
- combmag: device control (playback, volume, brightness)
- scgreenhalgh: MQTT discovery, notification polling, sleep tracking

**MQTT broker:** `mqtt://192.168.1.166:1883` (Mosquitto on Home Assistant)

**Important context:**
- Two cameras: Abby (uid `ddedb8f1`) and Emilia (uid `6086057e`)
- MQTT is already running on HA at 192.168.1.166
- Do NOT add Claude as a coauthor on commits

---

### Task 1: Multi-camera MQTT Routing (from tanvach)

**Files:**
- Modify: `pkg/app/app.go` — add connection registry, manager registry, pending retries, global MQTT handlers
- Modify: `pkg/app/opts.go` — add WebSocketResetOpts
- Modify: `pkg/app/websocket_handlers.go` — add command-with-reset wrappers
- Modify: `pkg/mqtt/mqtt.go` — change handler signatures to include babyUID
- Modify: `pkg/client/websocket.go` — add ForceReconnect(), ShouldSkipCooldown
- Modify: `pkg/client/websocket_conn.go` — add Close() method
- Modify: `pkg/utils/attempter.go` — add ShouldSkipCooldown callback

This is the foundation for all MQTT features. Fetch tanvach's full PR diff for reference:
```bash
gh api repos/indiefan/home_assistant_nanit/pulls/33/files --jq '.[].patch'
```

Key changes:
1. **Connection registry** in `app.go`: `babyConnections map[string]*client.WebsocketConnection` with mutex. Register in `runWebsocket()`, unregister on context done.
2. **Manager registry** in `app.go`: `babyManagers map[string]*client.WebsocketConnectionManager` with mutex. Register in `handleBaby()`.
3. **Global MQTT handlers** in `app.go:Run()`: Move light/standby handler registration from `runWebsocket()` (per-connection) to `Run()` (global). Handlers look up connection via registry.
4. **Handler signatures** in `mqtt.go`: `func(babyUID string, enabled bool)` — parse baby UID from MQTT topic.
5. **ForceReconnect()** in `websocket.go`: Sets forced flag, closes connection. Attempter skips cooldown on forced reconnect.
6. **Command retry** in `app.go`: `pendingRetries` map queues failed commands. `processPendingRetries()` replays them after reconnection.

- [ ] Step 1: Apply tanvach's changes across all files listed above
- [ ] Step 2: Verify compilation: `docker run --rm -v $(pwd):/app -w /app golang:1.24.0 go build ./cmd/nanit/`
- [ ] Step 3: Commit: `git commit -m "Add multi-camera MQTT routing and websocket reset (from tanvach PR #33)"`

---

### Task 2: MQTT Device Control (from combmag, refactored)

**Files:**
- Modify: `pkg/mqtt/mqtt.go` — add playback, volume, brightness handlers
- Modify: `pkg/app/websocket_handlers.go` — add sendPlaybackCommand, sendVolumeCommand, extended sendLightCommand with brightness
- Modify: protobuf generated files — extend schemas (or modify proto source if available)

Fetch combmag's changes for reference:
```bash
gh api repos/combmag/home_assistant_nanit/contents/pkg/mqtt/mqtt.go --jq '.content' | base64 -d > /tmp/combmag_mqtt.go
gh api repos/combmag/home_assistant_nanit/contents/pkg/app/websocket_handlers.go --jq '.content' | base64 -d > /tmp/combmag_handlers.go
```

Key changes:
1. **Night light brightness**: Extend light command to accept brightness value (0-100). Add `brightness` field to protobuf Settings message.
2. **Sound playback**: Subscribe to `{prefix}/babies/{uid}/playback` topic. Parse JSON payload with `action` (start/stop), `soundtrack` (filename), `duration` (seconds). Send via websocket.
3. **Volume control**: Subscribe to `{prefix}/babies/{uid}/volume` topic. Send volume level via websocket.

**Important:** Do NOT use combmag's global `GetWebsocketConnection()` pattern. Route all commands through the connection registry from Task 1.

- [ ] Step 1: Add MQTT subscriptions for playback, volume, brightness
- [ ] Step 2: Add websocket command senders
- [ ] Step 3: Update protobuf schemas if needed (check `pkg/client/*.proto` or generated `.go` files)
- [ ] Step 4: Verify compilation
- [ ] Step 5: Commit: `git commit -m "Add MQTT device control: night light brightness, playback, volume"`

---

### Task 3: HA MQTT Auto-Discovery (from scgreenhalgh)

**Files:**
- Create: `pkg/mqtt/discovery.go`
- Modify: `pkg/mqtt/mqtt.go` — call discovery on connect

Fetch scgreenhalgh's discovery implementation:
```bash
gh api repos/scgreenhalgh/home_assistant_nanit/contents/pkg/mqtt/discovery.go --jq '.content' | base64 -d > /tmp/scg_discovery.go
```

Key changes:
1. **Discovery publisher**: On MQTT connect, publish discovery configs to `homeassistant/{component}/nanit_{baby_uid}_{entity}/config` topics.
2. **Entity registration per camera**:
   - Sensors: temperature, humidity, last_motion, last_sound, stream_url
   - Binary sensors: crying, standing, camera_online, left_bed, alert_zone, temp_alert, humidity_alert, breathing_alert, low_battery, stream_active
   - Switches: night_light, standby
3. **Device info**: Each baby is a device with name, manufacturer "Nanit", model "Baby Monitor"
4. **Gated behind** `NANIT_MQTT_DISCOVERY` env var (default true when MQTT enabled)

Adapt the import paths from `scgreenhalgh/home_assistant_nanit` to `indiefan/home_assistant_nanit` (our fork keeps the original module path).

- [ ] Step 1: Create discovery.go adapted from scgreenhalgh
- [ ] Step 2: Wire into mqtt.go — call publishAllDiscovery() on connect
- [ ] Step 3: Add `NANIT_MQTT_DISCOVERY` env var to opts and main.go
- [ ] Step 4: Verify compilation
- [ ] Step 5: Commit: `git commit -m "Add HA MQTT auto-discovery for sensors, switches, and binary sensors"`

---

### Task 4: Notification Event Polling (from scgreenhalgh)

**Files:**
- Create: `pkg/notification/types.go` — event type definitions
- Create: `pkg/notification/poller.go` — event poller with backoff/jitter
- Create: `pkg/notification/manager.go` — coordinates all pollers
- Create: `pkg/notification/publisher.go` — publishes events to MQTT
- Create: `pkg/notification/dedup.go` — message deduplication
- Modify: `pkg/client/rest.go` — add FetchLastEvent, FetchBabyWithCamera, FetchNotificationSettings
- Modify: `pkg/app/app.go` — start notification manager in Run()
- Modify: `pkg/app/opts.go` — add notification opts
- Modify: `cmd/nanit/main.go` — add notification env vars

Fetch scgreenhalgh's notification package:
```bash
for f in types.go poller.go manager.go publisher.go dedup.go mqtt_adapter.go event.go; do
  gh api repos/scgreenhalgh/home_assistant_nanit/contents/pkg/notification/$f --jq '.content' | base64 -d > /tmp/scg_notif_$f
done
gh api repos/scgreenhalgh/home_assistant_nanit/contents/pkg/client/rest.go --jq '.content' | base64 -d > /tmp/scg_rest.go
```

Key changes:
1. **Event types**: MOTION, SOUND, STANDING, CRYING, LEFT_BED, ALERT_ZONE, CAMERA_ONLINE/OFFLINE, TEMP_ALERT, HUMIDITY_ALERT, BREATHING_ALERT, LOW_BATTERY
2. **Poller**: Polls Nanit REST API `/events` endpoint on configurable interval with jitter and exponential backoff on errors
3. **Deduplication**: Track seen message IDs to avoid double-publishing
4. **Publisher**: Maps event types to MQTT topics and publishes state updates
5. **Manager**: Creates per-baby pollers, coordinates startup/shutdown

Adapt import paths from `scgreenhalgh` to `indiefan`.

New env vars: `NANIT_NOTIFICATIONS_ENABLED`, `NANIT_NOTIFICATIONS_POLL_INTERVAL`, `NANIT_NOTIFICATIONS_JITTER`, `NANIT_NOTIFICATIONS_MAX_BACKOFF`

- [ ] Step 1: Create notification package files
- [ ] Step 2: Expand REST client with new API methods
- [ ] Step 3: Wire notification manager into app.go
- [ ] Step 4: Add env vars to opts.go and main.go
- [ ] Step 5: Verify compilation
- [ ] Step 6: Commit: `git commit -m "Add notification event polling: motion, sound, crying, standing, alerts"`

---

### Task 5: Sleep Tracking (from scgreenhalgh)

**Files:**
- Create: `pkg/notification/sleep_event.go` — sleep event types
- Create: `pkg/notification/sleep_event_poller.go` — sleep event poller
- Create: `pkg/notification/sleep_state_tracker.go` — consolidated sleep state
- Create: `pkg/notification/stats.go` — sleep stats types
- Create: `pkg/notification/stats_poller.go` — sleep stats poller
- Modify: `pkg/notification/manager.go` — add sleep pollers
- Modify: `pkg/client/rest.go` — add FetchSleepEvents, FetchSleepStats

Fetch scgreenhalgh's sleep tracking files:
```bash
for f in sleep_event.go sleep_event_poller.go sleep_state_tracker.go stats.go stats_poller.go; do
  gh api repos/scgreenhalgh/home_assistant_nanit/contents/pkg/notification/$f --jq '.content' | base64 -d > /tmp/scg_$f
done
```

Key changes:
1. **Sleep event poller**: Polls `/events` for sleep-specific events (FELL_ASLEEP, WOKE_UP, PUT_IN_BED, REMOVED)
2. **State tracker**: Maintains `is_asleep`, `in_bed`, `times_woke_up`, `interventions`, `last_event` state
3. **Stats poller**: Polls `/stats/latest` for daily sleep statistics with change detection
4. **Integration**: Sleep pollers are created per-baby by the notification manager

- [ ] Step 1: Create sleep tracking files
- [ ] Step 2: Add REST client methods for sleep endpoints
- [ ] Step 3: Wire into notification manager
- [ ] Step 4: Verify compilation
- [ ] Step 5: Commit: `git commit -m "Add sleep tracking: events, state, and statistics"`

---

### Task 6: Update Compose and README

**Files:**
- Modify (homelab repo): `stacks/nanit/docker-compose.yml` — add MQTT env vars
- Modify: `README.md` — document new features and env vars

- [ ] **Step 1: Update compose with MQTT vars**

```yaml
environment:
  - NANIT_RTMP_ADDR=192.168.1.121:1935
  - NANIT_LOG_LEVEL=info
  - TZ=America/New_York
  - NANIT_MQTT_ENABLED=true
  - NANIT_MQTT_BROKER_URL=mqtt://192.168.1.166:1883
  - NANIT_NOTIFICATIONS_ENABLED=true
```

- [ ] **Step 2: Update README with new features and env var table**

- [ ] **Step 3: Commit both repos and push**

---

### Task 7: Verify End-to-End

- [ ] **Step 1: Wait for CI build and Portainer deploy**

- [ ] **Step 2: Check MQTT connection in logs**

```bash
ssh linuxserver "docker logs nanit-abby 2>&1 | grep -i mqtt"
```

- [ ] **Step 3: Check HA for auto-discovered entities**

In HA, go to Settings → Devices & Services → MQTT. The Nanit devices should appear with all sensors and switches.

- [ ] **Step 4: Test device control**

Toggle the night light switch in HA → verify camera responds.

- [ ] **Step 5: Test notifications**

Trigger motion in front of camera → check HA for motion sensor state change.
