# Stream B: go2rtc Bundling for RTSP/ONVIF Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Bundle go2rtc into the nanit Docker image so the container exposes RTSP and ONVIF endpoints for UniFi Protect integration, in addition to RTMP.

**Architecture:** go2rtc runs as a second process inside the container, reading from the local RTMP server and exposing RTSP on port 8554. A wrapper entrypoint script starts both processes and generates go2rtc config from `session.json` baby UIDs. The nanit Go binary remains PID 1 behavior via `exec`.

**Tech Stack:** go2rtc binary (static, downloaded in Dockerfile), bash entrypoint script, jq for config generation

**Spec:** `docs/superpowers/specs/2026-04-11-nanit-enhancements-design.md` — Feature 2

**Reference:** [tombaxley/nanit-unifi-protect](https://github.com/tombaxley/nanit-unifi-protect) for go2rtc config patterns

---

### Task 1: Create Entrypoint Script

**Files:**
- Create: `scripts/entrypoint.sh`

- [ ] **Step 1: Write entrypoint.sh**

```bash
#!/bin/bash
set -e

# Generate go2rtc config from session.json baby UIDs
SESSION_FILE="${NANIT_SESSION_FILE:-/data/session.json}"
GO2RTC_CONFIG="/data/go2rtc.yaml"

if [ -f "$SESSION_FILE" ] && [ "${NANIT_RTSP_ENABLED:-true}" = "true" ]; then
    echo "Generating go2rtc config from session..."

    # Build streams config from baby UIDs and names
    echo "streams:" > "$GO2RTC_CONFIG"
    jq -r '.babies[] | "\(.uid) \(.name // .uid)"' "$SESSION_FILE" 2>/dev/null | while read -r uid name; do
        # Sanitize name for use as stream key (lowercase, replace spaces with hyphens)
        key=$(echo "$name" | tr '[:upper:]' '[:lower:]' | tr ' ' '-' | tr -cd 'a-z0-9-')
        echo "  ${key}:" >> "$GO2RTC_CONFIG"
        echo "    - rtmp://127.0.0.1:1935/local/${uid}" >> "$GO2RTC_CONFIG"
    done

    # RTSP listener
    echo "" >> "$GO2RTC_CONFIG"
    echo "rtsp:" >> "$GO2RTC_CONFIG"
    echo "  listen: \":8554\"" >> "$GO2RTC_CONFIG"

    # API listener (needed for ONVIF and health checks)
    echo "" >> "$GO2RTC_CONFIG"
    echo "api:" >> "$GO2RTC_CONFIG"
    echo "  listen: \":1984\"" >> "$GO2RTC_CONFIG"

    cat "$GO2RTC_CONFIG"

    # Start go2rtc in background
    echo "Starting go2rtc..."
    /app/bin/go2rtc -config "$GO2RTC_CONFIG" &
    GO2RTC_PID=$!
else
    echo "RTSP disabled or no session file, skipping go2rtc"
fi

# Start nanit as main process
echo "Starting nanit..."
/app/bin/nanit &
NANIT_PID=$!

# Handle signals — forward to both processes
trap 'kill $NANIT_PID $GO2RTC_PID 2>/dev/null; exit 0' SIGTERM SIGINT

# Wait for either to exit
wait -n $NANIT_PID ${GO2RTC_PID:-} 2>/dev/null
EXIT_CODE=$?

echo "Process exited with code $EXIT_CODE, shutting down..."
kill $NANIT_PID $GO2RTC_PID 2>/dev/null
wait
exit $EXIT_CODE
```

- [ ] **Step 2: Commit**

```bash
chmod +x scripts/entrypoint.sh
git add scripts/entrypoint.sh
git commit -m "Add entrypoint script for nanit + go2rtc process management"
```

---

### Task 2: Update Dockerfile

**Files:**
- Modify: `Dockerfile`

- [ ] **Step 1: Add go2rtc download and update entrypoint**

The Dockerfile needs to:
1. Download the go2rtc static binary in the build stage
2. Copy it to the runtime image
3. Change ENTRYPOINT from the nanit binary to the entrypoint script
4. Expose port 8554 for RTSP
5. Update HEALTHCHECK to also account for the entrypoint wrapper

```dockerfile
FROM --platform=$BUILDPLATFORM golang:1.24.0 AS build
ADD cmd /app/cmd
ADD pkg /app/pkg
ADD go.mod /app/
ADD go.sum /app/
ADD scripts /app/scripts
WORKDIR /app
ARG CI_COMMIT_SHORT_SHA
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -ldflags "-X main.GitCommit=$CI_COMMIT_SHORT_SHA" -o ./bin/nanit ./cmd/nanit/*.go

# Download go2rtc
FROM --platform=$BUILDPLATFORM debian:bookworm-slim AS go2rtc-download
ARG TARGETARCH
RUN apt-get -yqq update && apt-get install -yq --no-install-recommends curl ca-certificates && \
    GO2RTC_VERSION="1.9.8" && \
    ARCH=$(case "$TARGETARCH" in "amd64") echo "amd64" ;; "arm64") echo "arm64" ;; *) echo "$TARGETARCH" ;; esac) && \
    curl -fsSL "https://github.com/AlexxIT/go2rtc/releases/download/v${GO2RTC_VERSION}/go2rtc_linux_${ARCH}" -o /go2rtc && \
    chmod +x /go2rtc

FROM debian:bookworm-slim

COPY --from=build /app/bin/nanit /app/bin/nanit
COPY --from=build /app/scripts /app/scripts
COPY --from=go2rtc-download /go2rtc /app/bin/go2rtc

RUN apt-get -yqq update && \
    apt-get install -yq --no-install-recommends ca-certificates ffmpeg bash curl jq && \
    apt-get autoremove -y && \
    apt-get clean -y

RUN mkdir -p /data && \
    chmod +x /app/scripts/*.sh

WORKDIR /app
EXPOSE 1935 8080 8554
HEALTHCHECK --interval=180s --timeout=5s --start-period=120s --retries=2 \
  CMD curl -f http://localhost:8080/health || (kill 1 && exit 1)
ENTRYPOINT ["/app/scripts/entrypoint.sh"]
```

Note: The HEALTHCHECK `kill 1` now targets the entrypoint script (PID 1), which traps SIGTERM and shuts down both processes.

- [ ] **Step 2: Verify Dockerfile builds**

Test locally if Docker is available, or push and let CI build:
```bash
git add Dockerfile
git commit -m "Bundle go2rtc for RTSP/ONVIF output, update entrypoint"
git push origin main
gh run watch --repo stuart22/home_assistant_nanit
```

---

### Task 3: Update Compose File

**Files:**
- Modify (in homelab repo): `stacks/nanit/docker-compose.yml`

- [ ] **Step 1: Add RTSP port**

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
    ports:
      - "1935:1935"
      - "8554:8554"
    restart: unless-stopped
```

- [ ] **Step 2: Commit to homelab repo**

```bash
cd /Users/stuarthall/_dev/worktrees/nanit-2qp
git add stacks/nanit/docker-compose.yml
git commit -m "Expose RTSP port 8554 for go2rtc/UniFi Protect"
```

---

### Task 4: Verify End-to-End

- [ ] **Step 1: Wait for CI and Portainer deploy**

- [ ] **Step 2: Check go2rtc is running**

```bash
ssh linuxserver "docker logs nanit-abby 2>&1 | head -20"
```

Look for:
- `Generating go2rtc config from session...`
- `Starting go2rtc...`
- `Starting nanit...`

- [ ] **Step 3: Test RTSP stream**

```bash
ssh linuxserver "docker exec nanit-abby curl -s http://localhost:1984/api/streams" 
```

Should show the configured streams. Then test with ffprobe:
```bash
ssh linuxserver "docker exec nanit-abby ffprobe -v quiet -print_format json -show_streams rtsp://localhost:8554/abby"
```

- [ ] **Step 4: Add to UniFi Protect**

In the UniFi Protect UI, add a new camera via RTSP:
- URL: `rtsp://192.168.1.121:8554/abby`
- URL: `rtsp://192.168.1.121:8554/emilia`

The stream names come from the baby names in session.json (lowercased, hyphenated).
