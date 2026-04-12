# Nanit Fork Enhancements — Design Spec

**Date:** 2026-04-11
**Repo:** stuart22/home_assistant_nanit
**Related issues:** stuart22/homelab#46, #47, #48

## Context

Our fork of `indiefan/home_assistant_nanit` currently fixes the RTMP stream recovery bug, adds a health endpoint, and supports multiple cameras. We want to pull in the best features from three community forks (scgreenhalgh, tanvach, combmag) and add UniFi Protect support, making this a comprehensive Nanit integration.

Home Assistant runs at 192.168.1.166 and bridges cameras to Apple Home via HomeKit. An MQTT broker is not yet set up but all MQTT features will be gated behind env vars so they can be enabled later.

Two Nanit cameras are active:
- Abby: baby_uid `ddedb8f1`, camera `N301CMN23260RE`, IP 192.168.1.119
- Emilia: baby_uid `6086057e`, camera `N301BKN211184B`, IP 192.168.1.149

Nanit limits concurrent app connections per camera. An iPad with the Nanit app is always connected, so we cannot add a cloud relay (rules out scgreenhalgh's HybridStreamPool).

## Architecture Overview

```
Nanit Cloud (wss://api.nanit.com)
        │
        ▼
┌─────────────────────────────────────────┐
│  nanit-abby container                   │
│                                         │
│  Go binary:                             │
│    ├─ Websocket mgr (per camera)        │
│    ├─ RTMP server (:1935)               │
│    │   └─ PersistentBroadcaster         │
│    ├─ Health server (:8080)             │
│    ├─ MQTT client (optional)            │
│    │   ├─ Auto-discovery                │
│    │   ├─ Device control                │
│    │   └─ Notification events           │
│    └─ REST API poller (optional)        │
│                                         │
│  go2rtc binary:                         │
│    ├─ RTSP server (:8554)               │
│    └─ ONVIF/HomeKit server              │
│                                         │
│  Entrypoint script:                     │
│    └─ Starts both processes             │
└────────────────────────────��────────────┘
        │                    │
        ▼                    ▼
  HA (RTMP/RTSP)      UniFi Protect (ONVIF)
  192.168.1.166        192.168.1.1
```

## Feature 1: PersistentBroadcaster

**Source:** scgreenhalgh/home_assistant_nanit — `pkg/rtmpserver/persistent_broadcaster.go`

**Problem:** When the camera's RTMP publisher disconnects and reconnects (even briefly during our websocket reconnect fix), all RTMP subscribers (HA/Apple Home) get disconnected and must reconnect. This causes a visible stream interruption.

**Solution:** Insert a PersistentBroadcaster between publishers and subscribers in the RTMP server. Subscribers connect to the PersistentBroadcaster once and stay connected across publisher reconnections.

**Behavior:**
- On new publisher: waits for first keyframe (I-frame) before forwarding to subscribers
- On publisher disconnect: holds subscriber connections open, stops forwarding packets
- On publisher reconnect: waits for keyframe, resumes forwarding with remapped timestamps (monotonically increasing across switches)
- Stall detection: if no packets arrive for 3 seconds, marks stream as unhealthy

**Files to create/modify:**
- `pkg/rtmpserver/persistent_broadcaster.go` — new, adapted from scgreenhalgh
- `pkg/rtmpserver/server.go` — modify `handleConnection` to use PersistentBroadcaster instead of direct broadcaster
- `pkg/rtmpserver/broadcaster.go` — may need interface adjustments

**No new env vars.** Always active.

## Feature 2: go2rtc Bundling (RTSP + ONVIF for UniFi Protect)

**Source:** Inspired by tombaxley/nanit-unifi-protect, but integrated into our container.

**Problem:** UniFi Protect requires ONVIF or RTSP cameras. Our container only outputs RTMP.

**Solution:** Bundle the go2rtc binary in the Docker image. go2rtc reads from the local RTMP server and exposes RTSP and ONVIF endpoints. A wrapper entrypoint script starts both the nanit Go binary and go2rtc.

**Dockerfile changes:**
- Download go2rtc binary in build stage (static binary, ~15MB)
- Add go2rtc config template
- New entrypoint script that starts both processes
- Expose ports 8554 (RTSP) and 2121 (ONVIF, or configurable)

**go2rtc config** (generated at startup from env vars):
```yaml
streams:
  nanit-abby:
    - rtmp://127.0.0.1:1935/local/{baby_uid_1}
  nanit-emilia:
    - rtmp://127.0.0.1:1935/local/{baby_uid_2}

rtsp:
  listen: ":8554"

homekit: {}  # optional, disabled by default
```

The config is generated dynamically by reading baby UIDs from `session.json` at container startup.

**Entrypoint script** (`scripts/entrypoint.sh`):
```bash
#!/bin/bash
# Generate go2rtc config from session.json
python3 /app/scripts/gen-go2rtc-config.py || true

# Start go2rtc in background
/app/bin/go2rtc -config /data/go2rtc.yaml &

# Start nanit (foreground, PID 1 for signal handling)
exec /app/bin/nanit
```

Wait — we don't have Python in the image. Use jq instead (already installed):
```bash
#!/bin/bash
# Generate go2rtc config from session.json baby UIDs
BABIES=$(jq -r '.babies[].uid' /data/session.json 2>/dev/null)
CONFIG="streams:\n"
for uid in $BABIES; do
  CONFIG+="  nanit-${uid}:\n    - rtmp://127.0.0.1:1935/local/${uid}\n"
done
CONFIG+="rtsp:\n  listen: \":8554\"\n"
echo -e "$CONFIG" > /data/go2rtc.yaml

# Start go2rtc in background
/app/bin/go2rtc -config /data/go2rtc.yaml &
GO2RTC_PID=$!

# Start nanit as main process
/app/bin/nanit &
NANIT_PID=$!

# Wait for either to exit
wait -n $GO2RTC_PID $NANIT_PID
# If either exits, kill the other and exit
kill $GO2RTC_PID $NANIT_PID 2>/dev/null
exit 1
```

**New env vars:**
- `NANIT_RTSP_ENABLED` (default: true) — enable go2rtc RTSP output
- `NANIT_GO2RTC_CONFIG` (optional) — path to custom go2rtc config

**Compose changes** (`stacks/nanit/docker-compose.yml`):
```yaml
ports:
  - "1935:1935"   # RTMP
  - "8554:8554"   # RTSP
```

**UniFi Protect setup:**
After deploy, add the cameras in Protect via ONVIF discovery or manually with `rtsp://192.168.1.121:8554/nanit-{baby_uid}`.

## Feature 3: Multi-camera MQTT Routing (tanvach)

**Source:** tanvach/home_assistant_nanit — PR #33

**Problem:** Upstream registers MQTT command handlers inside each websocket connection callback. In multi-camera setups, only the last-connected camera receives commands.

**Solution:** Global connection registry that routes MQTT commands to the correct camera by baby UID.

**Changes:**
- `pkg/app/app.go` — add `babyConnections` map (baby UID → websocket connection), `babyManagers` map (baby UID → connection manager), `pendingRetries` map. Move MQTT handler registration from `runWebsocket` to `Run()`. Handlers now take `(babyUID string, enabled bool)` instead of `(enabled bool)`.
- `pkg/mqtt/mqtt.go` — handler signatures change to include `babyUID`. Parse baby UID from MQTT topic.
- `pkg/app/websocket_handlers.go` — add `sendLightCommandWithReset`, `sendStandbyCommandWithReset` with timeout-based failure detection and auto-reconnect.
- `pkg/client/websocket.go` — add `ForceReconnect()`, `ShouldSkipCooldown` callback.
- `pkg/client/websocket_conn.go` — add `Close()` method.
- `pkg/utils/attempter.go` — add `ShouldSkipCooldown` to `PerseverenceOpts`.
- `pkg/app/opts.go` — add `WebSocketResetOpts` struct.

**New env vars:**
- `NANIT_MQTT_RESET_WHEN_FAILED` (default: false) — enable auto-reconnect on failed MQTT commands
- `NANIT_WEBSOCKET_TIMEOUT` (default: 500ms) — command response timeout

**Gated behind** `NANIT_MQTT_ENABLED=true`.

## Feature 4: MQTT Device Control (combmag)

**Source:** combmag/home_assistant_nanit

**Problem:** Can't control night light brightness, sound playback, or volume from HA.

**Solution:** Add MQTT handlers for playback, volume, and night light brightness. Extend protobuf schema.

**Changes:**
- `pkg/mqtt/mqtt.go` — new subscription handlers for `{prefix}/babies/{uid}/playback`, `{prefix}/babies/{uid}/volume`, `{prefix}/babies/{uid}/light`
- `pkg/app/websocket_handlers.go` — new command senders: `sendPlaybackCommand`, `sendVolumeCommand`, extended `sendLightCommand` with brightness
- Protobuf schema — add `brightness` field to `Settings`, `duration` and `Soundtrack` to `Playback`, `SoundtrackStorage` enum

**Important:** combmag uses a global websocket accessor. We refactor this onto tanvach's connection registry pattern instead.

**Gated behind** `NANIT_MQTT_ENABLED=true`.

## Feature 5: HA MQTT Auto-Discovery (scgreenhalgh)

**Source:** scgreenhalgh/home_assistant_nanit — `pkg/mqtt/discovery.go`

**Problem:** Users must manually configure HA YAML for each sensor/switch. Multi-camera makes this tedious.

**Solution:** On MQTT connect, publish auto-discovery messages to `homeassistant/` topics. HA automatically creates entities.

**Entities registered per camera:**
- **Sensors:** Temperature, Humidity, Last Motion, Last Sound, Stream URL
- **Binary Sensors:** Crying, Standing, Camera Online, Left Bed, Alert Zone, Temp/Humidity/Breathing Alerts, Low Battery, Stream Active
- **Switches:** Night Light, Standby Mode

**New env var:** `NANIT_MQTT_DISCOVERY` (default: true when MQTT enabled)

**Gated behind** `NANIT_MQTT_ENABLED=true`.

## Feature 6: Notification Event Polling (scgreenhalgh)

**Source:** scgreenhalgh/home_assistant_nanit — `pkg/notification/`

**Problem:** No visibility into camera events (crying, motion, standing, etc.) in HA.

**Solution:** Poll Nanit REST API for events, publish to MQTT. Includes message deduplication and jitter.

**Changes:**
- `pkg/notification/` — new package (poller, event types, dedup)
- `pkg/client/rest.go` — expanded with new API methods (`FetchLastEvent`, `FetchBabyWithCamera`, `FetchNotificationSettings`, etc.)
- `pkg/app/app.go` — start notification poller in `Run()`

**New env vars:**
- `NANIT_NOTIFICATIONS_ENABLED` (default: false)
- `NANIT_NOTIFICATIONS_POLL_INTERVAL` (default: 10s)
- `NANIT_NOTIFICATIONS_JITTER` (default: 0.3)
- `NANIT_NOTIFICATIONS_MAX_BACKOFF` (default: 300s)

## Feature 7: Sleep Tracking (scgreenhalgh)

**Source:** Part of scgreenhalgh's `pkg/notification/` package.

**Problem:** No sleep data in HA.

**Solution:** Poll Nanit API for sleep events and statistics. Publish `is_asleep`, `in_bed`, and sleep stats to MQTT.

**Changes:**
- Part of `pkg/notification/` — `SleepEventPoller`, `StatsPoller`, `SleepStateTracker`
- `pkg/client/rest.go` — `FetchSleepEvents`, `FetchSleepStats`

**Gated behind** `NANIT_NOTIFICATIONS_ENABLED=true`.

## Implementation Order

1. **PersistentBroadcaster** — no dependencies, improves stream stability immediately
2. **Multi-camera MQTT routing** (tanvach) — foundation for all MQTT features
3. **MQTT device control** (combmag, refactored) — builds on tanvach's registry
4. **MQTT auto-discovery** (scgreenhalgh) — builds on MQTT infrastructure
5. **Notification events + sleep tracking** (scgreenhalgh) — builds on MQTT + REST client
6. **go2rtc bundling** — independent, can be done in parallel with MQTT work
7. **Compose + README updates** — final step

## Env Var Summary

| Variable | Default | Feature |
|----------|---------|---------|
| `NANIT_RTSP_ENABLED` | `true` | go2rtc RTSP/ONVIF output |
| `NANIT_MQTT_ENABLED` | `false` | All MQTT features |
| `NANIT_MQTT_BROKER_URL` | — | MQTT broker address |
| `NANIT_MQTT_CLIENT_ID` | `nanit` | MQTT client ID |
| `NANIT_MQTT_USERNAME` | — | MQTT auth |
| `NANIT_MQTT_PASSWORD` | — | MQTT auth |
| `NANIT_MQTT_PREFIX` | `nanit` | MQTT topic prefix |
| `NANIT_MQTT_DISCOVERY` | `true` | HA auto-discovery |
| `NANIT_MQTT_RESET_WHEN_FAILED` | `false` | Auto-reconnect on failed commands |
| `NANIT_WEBSOCKET_TIMEOUT` | `500ms` | Command response timeout |
| `NANIT_NOTIFICATIONS_ENABLED` | `false` | Event polling + sleep tracking |
| `NANIT_NOTIFICATIONS_POLL_INTERVAL` | `10s` | Polling interval |
| `NANIT_NOTIFICATIONS_JITTER` | `0.3` | Polling jitter |
| `NANIT_NOTIFICATIONS_MAX_BACKOFF` | `300s` | Max backoff on API errors |

## Compose Changes

```yaml
version: '3'
services:
  nanit:
    container_name: nanit-abby
    image: ghcr.io/stuart22/home_assistant_nanit:latest
    volumes:
      - /docker-fs/nanit/data:/data
      - /etc/localtime:/etc/localtime:ro
    environment:
      - NANIT_RTMP_ADDR=192.168.1.121:1935
      - NANIT_LOG_LEVEL=info
      - TZ=America/New_York
      # MQTT (enable when broker is ready)
      # - NANIT_MQTT_ENABLED=true
      # - NANIT_MQTT_BROKER_URL=mqtt://192.168.1.166:1883
      # - NANIT_NOTIFICATIONS_ENABLED=true
    ports:
      - "1935:1935"
      - "8554:8554"
    restart: unless-stopped
```

## Verification

1. **PersistentBroadcaster:** Restart camera or simulate disconnect → Apple Home stream should not drop
2. **go2rtc:** Access `rtsp://192.168.1.121:8554/nanit-ddedb8f1` from VLC → stream plays. Add to UniFi Protect → camera shows up.
3. **MQTT (when enabled):** Check HA → auto-discovered sensors/switches appear. Toggle night light via HA → camera responds.
4. **Notifications (when enabled):** Trigger motion → HA binary sensor updates.

## What We're NOT Pulling In

- **HybridStreamPool / RTMPRelay** — adds cloud connection, would trigger Nanit rate limits (iPad already uses one connection)
- **RTMP IP access control** — unnecessary on trusted LAN
- **Separate publisher/subscriber ports** — no benefit on flat network
- **Non-root user** (scgreenhalgh) — would require volume permission changes on existing `/docker-fs/nanit/data`
