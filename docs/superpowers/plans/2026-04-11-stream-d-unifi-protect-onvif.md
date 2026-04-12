# Stream D: UniFi Protect ONVIF Adoption Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Get both Nanit cameras adopted into UniFi Protect as ONVIF cameras so they appear in the Protect app, dashboards, and ViewPort devices.

**Architecture:** UniFi Protect requires each camera to have its own IP address and speak ONVIF on port 80. We add two ONVIF sidecar containers to the nanit compose stack, each with a dedicated IP via Docker macvlan networking. Each ONVIF container points to the go2rtc RTSP stream for its camera. Protect discovers and adopts them by their individual IPs.

**Tech Stack:** Docker macvlan networking, `danimal4326/onvif-server` container, iptables NAT (port 80→8081)

**Spec:** `docs/superpowers/specs/2026-04-11-nanit-enhancements-design.md` — Feature 2 (UniFi Protect portion)

**Reference:** [tombaxley/nanit-unifi-protect](https://github.com/tombaxley/nanit-unifi-protect)

**Prerequisites:** Stream B (go2rtc bundling) must be deployed so RTSP is available at `rtsp://192.168.1.121:8554/{stream_name}`

**Network context:**
- Linux VM (linuxserver): 192.168.1.121
- UDM Pro: 192.168.1.1
- LAN subnet: 192.168.1.0/24
- Gateway: 192.168.1.1
- Two cameras:
  - Abby: baby_uid `ddedb8f1`, camera_uid `N301CMN23260RE`, go2rtc stream name `abby`
  - Emilia: baby_uid `6086057e`, camera_uid `N301BKN211184B`, go2rtc stream name `emilia`

---

### Task 1: Reserve IP Addresses for ONVIF Endpoints

Before any Docker changes, we need 2 static IPs on the LAN for the ONVIF containers. These should be outside the DHCP range to avoid conflicts.

- [ ] **Step 1: Pick 2 IPs**

Check the UDM Pro DHCP range to find available static IPs. Suggested:
- `192.168.1.201` — ONVIF endpoint for Abby camera
- `192.168.1.202` — ONVIF endpoint for Emilia camera

Verify these are unused:
```bash
ssh linuxserver "ping -c 1 -W 1 192.168.1.201 && echo IN USE || echo AVAILABLE"
ssh linuxserver "ping -c 1 -W 1 192.168.1.202 && echo IN USE || echo AVAILABLE"
```

Optionally reserve them as fixed IPs in the UDM Pro DHCP settings so nothing else grabs them.

- [ ] **Step 2: Identify the host network interface**

```bash
ssh linuxserver "ip route | grep default"
```

Note the interface name (likely `ens18` or `eth0`). This is needed for the macvlan network.

---

### Task 2: Create Docker Macvlan Network

Docker macvlan lets containers have their own IPs on the physical LAN, so Protect's UNVR can reach them directly.

- [ ] **Step 1: Create the macvlan network on linuxserver**

```bash
ssh linuxserver "docker network create -d macvlan \
  --subnet=192.168.1.0/24 \
  --gateway=192.168.1.1 \
  -o parent=<INTERFACE_NAME> \
  nanit-onvif-net"
```

Replace `<INTERFACE_NAME>` with the interface from Task 1 Step 2.

**Important:** Containers on a macvlan network cannot communicate with the Docker host by default. Since the ONVIF containers need to reach go2rtc on the host (port 8554), we need a macvlan shim interface on the host:

```bash
ssh linuxserver "ip link add nanit-shim link <INTERFACE_NAME> type macvlan mode bridge"
ssh linuxserver "ip addr add 192.168.1.200/32 dev nanit-shim"
ssh linuxserver "ip link set nanit-shim up"
ssh linuxserver "ip route add 192.168.1.201/32 dev nanit-shim"
ssh linuxserver "ip route add 192.168.1.202/32 dev nanit-shim"
```

The ONVIF containers will use `192.168.1.200` (the shim) as the route back to the host's go2rtc. Actually, they can just use `192.168.1.121` (the host's real IP) since macvlan containers can reach other IPs on the LAN — the restriction is only host-to-container on the same parent interface. But the shim lets the host reach the ONVIF containers for debugging.

To make this persist across reboots, add to `/etc/rc.local` or a systemd service on linuxserver.

- [ ] **Step 2: Verify the network exists**

```bash
ssh linuxserver "docker network inspect nanit-onvif-net --format '{{.IPAM.Config}}'"
```

---

### Task 3: Create ONVIF Server Configs

Each ONVIF server needs a config file with unique serial numbers and the correct RTSP URL.

- [ ] **Step 1: Create config directories on linuxserver**

```bash
ssh linuxserver "mkdir -p /docker-fs/nanit/onvif-abby /docker-fs/nanit/onvif-emilia"
```

- [ ] **Step 2: Create Abby ONVIF config**

```bash
ssh linuxserver "cat > /docker-fs/nanit/onvif-abby/config.yaml << 'EOF'
server:
  SerialNumber: \"N301CMN23260RE\"
  HardwareID: \"N301CMN23260RE\"
  Manufacturer: \"Nanit\"
  Model: \"Baby Monitor\"
  FirmwareVersion: \"1.0\"
  port: 8081

streams:
  - name: \"abby\"
    rtsp_url: \"rtsp://192.168.1.121:8554/abby\"
    snapshot_url: \"http://192.168.1.121:1984/api/frame.jpeg?src=abby\"
EOF"
```

- [ ] **Step 3: Create Emilia ONVIF config**

```bash
ssh linuxserver "cat > /docker-fs/nanit/onvif-emilia/config.yaml << 'EOF'
server:
  SerialNumber: \"N301BKN211184B\"
  HardwareID: \"N301BKN211184B\"
  Manufacturer: \"Nanit\"
  Model: \"Baby Monitor\"
  FirmwareVersion: \"1.0\"
  port: 8081

streams:
  - name: \"emilia\"
    rtsp_url: \"rtsp://192.168.1.121:8554/emilia\"
    snapshot_url: \"http://192.168.1.121:1984/api/frame.jpeg?src=emilia\"
EOF"
```

Note: The serial numbers use the actual Nanit camera UIDs for uniqueness.

---

### Task 4: Update Compose File

**Files:**
- Modify (homelab repo): `stacks/nanit/docker-compose.yml`

- [ ] **Step 1: Add ONVIF sidecar containers**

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
      - "1984:1984"
    restart: unless-stopped

  onvif-abby:
    container_name: nanit-onvif-abby
    image: danimal4326/onvif-server
    volumes:
      - /docker-fs/nanit/onvif-abby/config.yaml:/config/config.yaml
    networks:
      nanit-onvif-net:
        ipv4_address: 192.168.1.201
    cap_add:
      - NET_ADMIN
    entrypoint: ["/bin/sh", "-c", "iptables -t nat -A PREROUTING -p tcp --dport 80 -j REDIRECT --to-port 8081 && exec /app/onvif-server"]
    restart: unless-stopped

  onvif-emilia:
    container_name: nanit-onvif-emilia
    image: danimal4326/onvif-server
    volumes:
      - /docker-fs/nanit/onvif-emilia/config.yaml:/config/config.yaml
    networks:
      nanit-onvif-net:
        ipv4_address: 192.168.1.202
    cap_add:
      - NET_ADMIN
    entrypoint: ["/bin/sh", "-c", "iptables -t nat -A PREROUTING -p tcp --dport 80 -j REDIRECT --to-port 8081 && exec /app/onvif-server"]
    restart: unless-stopped

networks:
  nanit-onvif-net:
    external: true
```

**Notes:**
- `cap_add: NET_ADMIN` is needed for the iptables NAT rule inside the container
- The entrypoint wraps the ONVIF server with iptables port redirect (80→8081) since Protect expects ONVIF on port 80
- The macvlan network is external (created in Task 2) because Portainer can't create macvlan networks via compose
- The nanit container stays on the default bridge network (no change needed)
- Port 1984 is exposed for go2rtc's API (needed for ONVIF snapshot URLs)

- [ ] **Step 2: Verify the danimal4326/onvif-server image and entrypoint**

Before committing, check the actual image:
```bash
ssh linuxserver "docker pull danimal4326/onvif-server"
ssh linuxserver "docker inspect danimal4326/onvif-server --format '{{.Config.Entrypoint}} {{.Config.Cmd}}'"
```

Adjust the entrypoint command if the binary path differs. Also check if the image has iptables:
```bash
ssh linuxserver "docker run --rm --cap-add NET_ADMIN danimal4326/onvif-server iptables --version"
```

If iptables isn't available, we'll need a different approach (custom Dockerfile or a wrapper image).

- [ ] **Step 3: Commit to homelab repo**

```bash
cd /Users/stuarthall/_dev/worktrees/nanit-2qp
git add stacks/nanit/docker-compose.yml
git commit -m "Add ONVIF sidecar containers for UniFi Protect adoption"
```

---

### Task 5: Deploy and Test

- [ ] **Step 1: Push and let Portainer deploy**

```bash
git push origin <branch>
# Create PR and merge, or push to main
```

- [ ] **Step 2: Verify containers are running**

```bash
ssh linuxserver "docker ps --filter name=nanit"
```

Should show 3 containers: `nanit-abby`, `nanit-onvif-abby`, `nanit-onvif-emilia`

- [ ] **Step 3: Verify ONVIF endpoints are reachable**

From linuxserver (via the shim interface):
```bash
ssh linuxserver "curl -s http://192.168.1.201:8081/onvif/device_service || echo 'not reachable on 8081'"
ssh linuxserver "curl -s http://192.168.1.201:80/onvif/device_service || echo 'not reachable on 80'"
```

- [ ] **Step 4: Adopt in UniFi Protect**

In the UniFi Protect UI:
1. Go to **Settings → Devices → Add Device**
2. Select **Add Third-Party Camera (ONVIF)**
3. Enter IP: `192.168.1.201`
4. If prompted for credentials, check danimal4326/onvif-server docs for defaults
5. Protect should discover "Nanit Baby Monitor" with serial `N301CMN23260RE`
6. Adopt the camera
7. Repeat with `192.168.1.202` for Emilia

- [ ] **Step 5: Verify streams in Protect**

Both cameras should appear in the Protect dashboard with live video. Check:
- Live view works
- Timeline recording works (if enabled)
- ViewPort displays work (may need reboot of ViewPort device)

---

### Task 6: Persist Macvlan Shim Across Reboots

The macvlan shim interface from Task 2 is lost on reboot. Make it persistent.

- [ ] **Step 1: Create a systemd service**

```bash
ssh linuxserver "cat > /etc/systemd/system/nanit-macvlan-shim.service << 'EOF'
[Unit]
Description=Macvlan shim for nanit ONVIF containers
After=network-online.target docker.service
Wants=network-online.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/bash -c '\
  ip link add nanit-shim link <INTERFACE_NAME> type macvlan mode bridge; \
  ip addr add 192.168.1.200/32 dev nanit-shim; \
  ip link set nanit-shim up; \
  ip route add 192.168.1.201/32 dev nanit-shim; \
  ip route add 192.168.1.202/32 dev nanit-shim'
ExecStop=/bin/bash -c 'ip link del nanit-shim'

[Install]
WantedBy=multi-user.target
EOF"
```

Replace `<INTERFACE_NAME>` with the actual interface.

- [ ] **Step 2: Enable the service**

```bash
ssh linuxserver "systemctl daemon-reload && systemctl enable nanit-macvlan-shim.service"
```

---

---

### Critical Details from tombaxley's README

These specifics are essential — missing any of them will cause silent failures:

**1. ONVIF SerialNumber is CRITICAL:**
The `SerialNumber` and `HardwareID` fields in onvif-server config are **undocumented** but fully supported. Without them, both default to `0.0.0` and `1.0.0`, causing Protect to see ALL instances as the same camera. Use each camera's Nanit camera UID (e.g., `N301CMN23260RE`) — NOT the baby UID.

**2. ONVIF must be on port 80:**
Protect expects ONVIF on port 80 (standard). The onvif-server runs on 8081. The iptables NAT rule redirecting 80→8081 on the container's IP is mandatory. Without it, Protect won't discover the camera.

**3. ONVIF credentials:**
When adding the camera in Protect, it asks for username/password. Check `danimal4326/onvif-server` docs for how auth is configured — typically set in the ONVIF config YAML. If not configured, try `admin`/blank.

**4. Each camera MUST have its own IP:**
Protect conflates multiple ONVIF cameras served from the same host. This is not optional — each camera needs a dedicated IP address that Protect uses for ONVIF discovery.

**5. Use LAN subnet for RTMP firewall rules:**
Nanit cameras get IPs via DHCP. If you use per-IP firewall rules and the camera's IP changes, the stream silently breaks. Always use `192.168.1.0/24` for RTMP allow rules.

**6. go2rtc API port 1984 must be accessible:**
The ONVIF server uses `http://<ip>:1984/api/frame.jpeg?src=<stream>` for snapshot URLs. Protect uses these for thumbnails. If port 1984 is blocked, you get video but no thumbnails.

**7. ViewPort quirks:**
ViewPort devices occasionally show "Unable to stream". Fix: reboot the ViewPort device and ensure its IP has firewall access to ports 8554 and 1984 on the ONVIF container.

---

### Troubleshooting

**Verify ONVIF is responding (SOAP test):**
```bash
curl -s http://192.168.1.201:80/onvif/device_service \
  -H 'Content-Type: application/soap+xml' \
  -d '<?xml version="1.0"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tds="http://www.onvif.org/ver10/device/wsdl"><s:Body><tds:GetDeviceInformation/></s:Body></s:Envelope>'
```
Should return XML with your configured SerialNumber — not `0.0.0`.

**Protect says "Unable to connect":**
- Verify the ONVIF container can reach go2rtc: `docker exec nanit-onvif-abby curl -s http://192.168.1.121:8554/`
- Check ONVIF server logs: `docker logs nanit-onvif-abby`
- Verify iptables NAT is active: `docker exec nanit-onvif-abby iptables -t nat -L`
- Ensure UNVR (192.168.1.1) can reach ports 80, 8081, 8554, and 1984 on the ONVIF container IP

**Protect adopts but no video:**
- Verify RTSP stream works: `docker exec nanit-onvif-abby ffprobe rtsp://192.168.1.121:8554/abby`
- Check go2rtc stream health: `curl -s http://192.168.1.121:1984/api/streams` — look for active `producers` (RTMP from nanit) and `consumers` (RTSP to UNVR)
- Check go2rtc logs: `docker logs nanit-abby 2>&1 | grep go2rtc`

**Protect shows duplicate cameras:**
- Ensure each ONVIF config has unique SerialNumber and HardwareID (use camera_uid, NOT baby_uid)
- Remove both cameras from Protect and re-adopt

**Macvlan containers can't reach host:**
- Verify the shim interface is up: `ip addr show nanit-shim`
- Test from container: `docker exec nanit-onvif-abby ping 192.168.1.121`
- The shim is only needed for host→container communication; container→host should work via 192.168.1.121

**Stream breaks after camera IP changes (DHCP):**
- Use LAN subnet `192.168.1.0/24` for all firewall rules, not individual camera IPs
- Find camera's current IP: `ssh linuxserver "tcpdump -i <INTERFACE> port 1935 -n -c 5"`
