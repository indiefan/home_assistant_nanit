# Stream A: PersistentBroadcaster Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the simple broadcaster in the RTMP server with a PersistentBroadcaster that keeps subscribers connected across publisher reconnections.

**Architecture:** The PersistentBroadcaster sits between RTMP publishers (cameras) and subscribers (HA/Apple Home). When a publisher disconnects and reconnects, subscribers stay connected. Timestamps are remapped to be monotonically increasing across reconnections. Adapted from scgreenhalgh/home_assistant_nanit.

**Tech Stack:** Go, `github.com/notedit/rtmp/av` for packet types

**Spec:** `docs/superpowers/specs/2026-04-11-nanit-enhancements-design.md` — Feature 1

**Reference implementation:** `scgreenhalgh/home_assistant_nanit` — fetch with `gh api repos/scgreenhalgh/home_assistant_nanit/contents/{path} --jq '.content' | base64 -d`

---

### Task 1: Add PersistentBroadcaster

**Files:**
- Create: `pkg/rtmpserver/persistent_broadcaster.go`

We are adapting scgreenhalgh's PersistentBroadcaster but simplified — we do NOT need hot standby, source switching, or stall detection (we're not using HybridStreamPool). We only need:
- Subscriber persistence across publisher reconnections
- Timestamp remapping for stream continuity
- Header packet storage for new subscribers
- Keyframe waiting on new publisher connection

- [ ] **Step 1: Create persistent_broadcaster.go**

Fetch scgreenhalgh's implementation for reference:
```bash
gh api repos/scgreenhalgh/home_assistant_nanit/contents/pkg/rtmpserver/persistent_broadcaster.go --jq '.content' | base64 -d > /tmp/scg_pb.go
```

Create a simplified version at `pkg/rtmpserver/persistent_broadcaster.go`. Keep:
- `PersistentBroadcaster` struct with subscribers map, headerPkts, timestamp remapping state
- `Subscription` struct with packet channel
- `Subscribe()`, `Unsubscribe()`, `Broadcast()`, `Close()`, `SubscriberCount()`
- Timestamp remapping via `remapTimestamp()`
- Header packet handling via `handleHeaderPacket()`

Remove (not needed without HybridStreamPool):
- All `activeSourceID` / `activeSourceSet` / source filtering logic
- `RequestSourceSwitch()` and keyframe-aligned switching between sources
- `StallConfig` and stall detection
- `SetActiveSource()`, `IsPendingSwitch()`, `ActiveSourceID()`
- `GetBroadcastFunc()` (we'll call Broadcast directly)
- Source IDs — use a single constant `SourceIDLocal = 1`

The simplified `Broadcast()` should:
1. Handle header packets (type > 2) by storing them
2. Wait for first keyframe before forwarding to subscribers
3. Remap timestamps for continuity after publisher reconnections
4. Distribute to all subscribers, dropping packets if buffer full

- [ ] **Step 2: Verify it compiles**

```bash
cd /tmp/home_assistant_nanit && docker run --rm -v $(pwd):/app -w /app golang:1.24.0 go build ./pkg/rtmpserver/
```

- [ ] **Step 3: Commit**

```bash
git add pkg/rtmpserver/persistent_broadcaster.go
git commit -m "Add PersistentBroadcaster for subscriber persistence across reconnections"
```

---

### Task 2: Integrate PersistentBroadcaster into RTMP Server

**Files:**
- Modify: `pkg/rtmpserver/server.go`

The current server creates a `broadcaster` per publisher connection and destroys it on disconnect. We need to change it to use a persistent broadcaster per baby UID that outlives individual publisher connections.

- [ ] **Step 1: Modify server.go**

Fetch scgreenhalgh's server.go for reference:
```bash
gh api repos/scgreenhalgh/home_assistant_nanit/contents/pkg/rtmpserver/server.go --jq '.content' | base64 -d > /tmp/scg_server.go
```

Changes to `rtmpHandler`:
- Change `broadcastersByUID map[string]*broadcaster` to `broadcastersByUID map[string]*PersistentBroadcaster`
- Remove `getNewPublisher()` (no longer creates/replaces broadcasters)
- Remove `closePublisher()` (persistent broadcasters don't close on publisher disconnect)

Changes to `handleConnection()` for publishers (`c.Publishing`):
1. Get or create a `PersistentBroadcaster` for the baby UID
2. Set `StreamState_Alive` on the baby state manager
3. Read packets in a loop and call `pb.Broadcast(pkt, SourceIDLocal)`
4. On publisher disconnect: set `StreamState_Unhealthy` (the PersistentBroadcaster keeps subscribers connected)

Changes to `handleConnection()` for subscribers:
1. Get the `PersistentBroadcaster` for the baby UID (return nil/"no broadcaster" if none exists)
2. Call `pb.Subscribe()` to get a `Subscription`
3. Read from `subscription.Packets()` channel and write to RTMP connection
4. On disconnect, call `subscription.Unsubscribe()`

- [ ] **Step 2: Verify it compiles**

```bash
cd /tmp/home_assistant_nanit && docker run --rm -v $(pwd):/app -w /app golang:1.24.0 go build ./cmd/nanit/
```

- [ ] **Step 3: Commit**

```bash
git add pkg/rtmpserver/server.go
git commit -m "Integrate PersistentBroadcaster into RTMP server"
```

---

### Task 3: Update StartRTMPServer Signature

**Files:**
- Modify: `pkg/rtmpserver/server.go`
- Modify: `pkg/app/app.go`

The current `StartRTMPServer` is a standalone blocking function. We need it to return an `*RTMPServer` handle so the health endpoint can query broadcaster state later (and for go2rtc integration in Stream B).

- [ ] **Step 1: Update server.go**

Add an `RTMPServer` wrapper struct:
```go
type RTMPServer struct {
    handler *rtmpHandler
}
```

Change `StartRTMPServer` to return `*RTMPServer`:
```go
func StartRTMPServer(addr string, babyStateManager *baby.StateManager) *RTMPServer {
    srv := &RTMPServer{handler: newRtmpHandler(babyStateManager)}
    // ... existing listen + serve code using srv.handler.handleConnection ...
    return srv // Note: this blocks, so caller must use `go`
}
```

Actually, since it blocks, split into create + run:
```go
func NewRTMPServer(babyStateManager *baby.StateManager) *RTMPServer { ... }
func (srv *RTMPServer) Run(addr string) { ... } // blocking
```

- [ ] **Step 2: Update app.go**

Change:
```go
go rtmpserver.StartRTMPServer(app.Opts.RTMP.ListenAddr, app.BabyStateManager)
```
To:
```go
rtmpServer := rtmpserver.NewRTMPServer(app.BabyStateManager)
go rtmpServer.Run(app.Opts.RTMP.ListenAddr)
```

- [ ] **Step 3: Verify it compiles and push**

```bash
cd /tmp/home_assistant_nanit && docker run --rm -v $(pwd):/app -w /app golang:1.24.0 go build ./cmd/nanit/
git add pkg/rtmpserver/server.go pkg/app/app.go
git commit -m "Refactor RTMP server to return handle for health/go2rtc integration"
git push origin main
```

---

### Task 4: Verify End-to-End

- [ ] **Step 1: Push and wait for CI build**

```bash
git push origin main
gh run watch --repo stuart22/home_assistant_nanit
```

- [ ] **Step 2: Wait for Portainer to deploy**

Portainer polls every 5 minutes. Check:
```bash
ssh linuxserver "docker inspect nanit-abby --format '{{.Config.Image}} {{.Created}}'"
```

- [ ] **Step 3: Verify streams are working**

```bash
ssh linuxserver "docker logs nanit-abby --tail 20"
```

Look for:
- `Created persistent broadcaster` for each baby UID
- `New local stream publisher connected` for each camera
- `Local streaming successfully requested` for each camera

- [ ] **Step 4: Verify subscriber persistence**

The real test is when a camera reconnects. Monitor logs for the next natural websocket disconnection, or force one:
```bash
ssh linuxserver "docker exec nanit-abby curl -s http://localhost:8080/health"
```

After a reconnection, Apple Home should NOT show a stream interruption.
