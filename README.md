# Background

This is a fork of [indiefan/home_assistant_nanit](https://github.com/indiefan/home_assistant_nanit), which is itself a fork of the original [nanit project](https://gitlab.com/adam.stanek/nanit) by Adam Stanek. Credit to both for the foundational work.

## What this fork changes

- **Automatic stream recovery on reconnection**: The upstream container maintains a websocket to Nanit's cloud and asks the camera to push its RTMP stream locally. After websocket disconnections, it would reconnect but never re-request the stream — leaving the RTMP server running with no publisher. This fork resets stream state on disconnect so the stream is always re-requested after reconnection.
- **Persistent broadcaster**: Subscribers (HA/Apple Home) stay connected across publisher reconnections. No more visible stream interruptions when the camera briefly disconnects.
- **go2rtc bundling**: Bundles go2rtc for RTSP output, enabling UniFi Protect and other RTSP-based consumers.
- **Multi-camera MQTT routing**: Global connection registry routes MQTT commands to the correct camera by baby UID (from tanvach PR #33).
- **MQTT device control**: Control night light brightness, sound playback, and volume via MQTT.
- **HA MQTT auto-discovery**: Automatically registers sensors, binary sensors, and switches in Home Assistant.
- **Notification event polling**: Polls Nanit REST API for events (motion, sound, crying, standing, alerts) and publishes to MQTT.
- **Sleep tracking**: Polls for sleep events and statistics, publishes sleep state and daily stats to MQTT.
- **Health endpoint with grace period**: HTTP health endpoint on port 8080 (`/health`) with 3-minute grace period for stream recovery.
- **Docker HEALTHCHECK**: Built-in health check (every 3 minutes, 2 retries) with automatic container restart.

# Installation (Docker)

## Pull the Docker Image

```bash
docker pull ghcr.io/stuart22/home_assistant_nanit
```

## Authentication

Nanit requires 2FA authentication. Before starting, acquire a refresh token:

```bash
docker run -it -v /path/to/data:/data --entrypoint=/app/scripts/init-nanit.sh ghcr.io/stuart22/home_assistant_nanit
```

**Security Note:** The refresh token provides complete access to your Nanit account. Protect your system accordingly.

## Docker Compose

```yaml
version: '3'
services:
  nanit:
    container_name: nanit
    image: ghcr.io/stuart22/home_assistant_nanit:latest
    volumes:
      - /path/to/data:/data
      - /etc/localtime:/etc/localtime:ro
    environment:
      - NANIT_RTMP_ADDR=192.168.1.x:1935
      - NANIT_LOG_LEVEL=info
      - TZ=America/New_York
      # MQTT (optional)
      - NANIT_MQTT_ENABLED=true
      - NANIT_MQTT_BROKER_URL=mqtt://192.168.1.x:1883
      # Notifications (optional, requires MQTT)
      - NANIT_NOTIFICATIONS_ENABLED=true
    ports:
      - "1935:1935"   # RTMP
      - "8554:8554"   # RTSP (go2rtc)
    restart: unless-stopped
```

## Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `NANIT_EMAIL` | — | Nanit account email (for initial login) |
| `NANIT_PASSWORD` | — | Nanit account password (for initial login) |
| `NANIT_REFRESH_TOKEN` | — | Refresh token (alternative to email/password) |
| `NANIT_SESSION_FILE` | `/data/session.json` | Path to session file |
| `NANIT_RTMP_ENABLED` | `true` | Enable RTMP streaming |
| `NANIT_RTMP_ADDR` | — | Public IP:port for RTMP (e.g., `192.168.1.x:1935`) |
| `NANIT_RTSP_ENABLED` | `true` | Enable go2rtc RTSP output |
| `NANIT_LOG_LEVEL` | `info` | Log level (trace, debug, info, warn, error) |
| `NANIT_MQTT_ENABLED` | `false` | Enable MQTT integration |
| `NANIT_MQTT_BROKER_URL` | — | MQTT broker URL (e.g., `mqtt://192.168.1.x:1883`) |
| `NANIT_MQTT_CLIENT_ID` | `nanit` | MQTT client ID |
| `NANIT_MQTT_USERNAME` | — | MQTT username |
| `NANIT_MQTT_PASSWORD` | — | MQTT password |
| `NANIT_MQTT_PREFIX` | `nanit` | MQTT topic prefix |
| `NANIT_MQTT_DISCOVERY` | `true` | Enable HA MQTT auto-discovery |
| `NANIT_MQTT_RESET_WHEN_FAILED` | `false` | Auto-reconnect websocket on failed MQTT commands |
| `NANIT_WEBSOCKET_TIMEOUT` | `1` | Command response timeout in seconds |
| `NANIT_NOTIFICATIONS_ENABLED` | `false` | Enable notification event polling |
| `NANIT_NOTIFICATIONS_POLL_INTERVAL` | `10` | Event poll interval in seconds |
| `NANIT_NOTIFICATIONS_MAX_BACKOFF` | `300` | Max backoff on API errors in seconds |
| `NANIT_SLEEP_TRACKING_ENABLED` | `true` | Enable sleep tracking (requires notifications) |
| `NANIT_SLEEP_EVENT_POLL_INTERVAL` | `30` | Sleep event poll interval in seconds |
| `NANIT_STATS_POLL_INTERVAL` | `60` | Sleep stats poll interval in seconds |

## Home Assistant

### Camera Entity (RTMP)

```yaml
camera:
  - name: Nanit
    platform: ffmpeg
    input: rtmp://192.168.1.x:1935/local/[baby_uid]
```

### Camera Entity (RTSP via go2rtc)

```yaml
camera:
  - name: Nanit
    platform: ffmpeg
    input: rtsp://192.168.1.x:8554/[baby_name]
```

### MQTT Auto-Discovery

When MQTT is enabled with discovery, entities are automatically created in HA:

- **Sensors**: Temperature, Humidity, Last Motion, Last Sound, Stream URL
- **Binary Sensors**: Night, Stream Active, Camera Online, Crying, Standing, Left Bed, Alert Zone, Alerts (temp/humidity/breathing), Low Battery, Asleep, In Bed
- **Switches**: Night Light, Standby Mode

### UniFi Protect

Add cameras via RTSP: `rtsp://192.168.1.x:8554/[baby_name]`

## Credits

- [adam.stanek/nanit](https://gitlab.com/adam.stanek/nanit) — original project
- [indiefan/home_assistant_nanit](https://github.com/indiefan/home_assistant_nanit) — HA integration fork
- [tanvach](https://github.com/tanvach/home_assistant_nanit) — multi-camera MQTT routing (PR #33)
- [combmag](https://github.com/combmag/home_assistant_nanit) — device control (playback, volume, brightness)
- [scgreenhalgh](https://github.com/scgreenhalgh/home_assistant_nanit) — MQTT discovery, notifications, sleep tracking
