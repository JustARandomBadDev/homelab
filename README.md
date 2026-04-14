# Self-Hosted Infrastructure Platform

> A self-hosted media and services platform built on Docker — designed with network isolation, VPN-tunneled download traffic, and a single reverse-proxy entry point.

This project goes beyond a typical homelab setup. It demonstrates deliberate infrastructure design: traffic segmentation, VPN routing through a self-managed VPS, internal Docker networking, and a clean reverse-proxy layer — all orchestrated through modular Compose stacks.

---

## 📐 Architecture Overview

### High-Level Traffic Flow

```mermaid
flowchart TD
    User(["User / Browser"])
    NPM["Nginx Proxy Manager (Reverse Proxy — :443)"]
    
    subgraph Services ["Docker Services (nginx_network)"]
        Jellyfin["Jellyfin :8096"]
        Jellyseerr["Jellyseerr :5055"]
        Radarr["Radarr :7878"]
        Sonarr["Sonarr :8989"]
        Prowlarr["Prowlarr :9696"]
        Homer["Homer Dashboard :8085"]
        PufferPanel["PufferPanel :8086"]
        Portainer["Portainer :9000"]
    end

    subgraph VPN_Stack ["VPN-Isolated Stack (freeflix_network)"]
        Gluetun["Gluetun (OpenVPN Gateway)"]
        qBittorrent["qBittorrent (network_mode: service:gluetun)"]
    end

    subgraph VPS ["Remote VPS"]
        OpenVPN["OpenVPN Server"]
        NAT["iptables NAT (Port Forwarding)"]
        Internet(["Internet"])
    end

    User -->|"HTTPS"| NPM
    NPM --> Jellyfin
    NPM --> Jellyseerr
    NPM --> Radarr
    NPM --> Sonarr
    NPM --> Prowlarr
    NPM --> Homer
    NPM --> PufferPanel
    NPM --> Portainer
    NPM -->|":8080 (proxied)"| Gluetun

    Radarr -->|"Trigger downloads"| qBittorrent
    Sonarr -->|"Trigger downloads"| qBittorrent
    Prowlarr -->|"Index sources"| Radarr
    Prowlarr -->|"Index sources"| Sonarr

    qBittorrent -->|"All traffic via Gluetun namespace"| Gluetun
    Gluetun -->|"OpenVPN tunnel (TUN interface)"| OpenVPN
    OpenVPN --> NAT
    NAT --> Internet
```

---

### Network Isolation Detail

```mermaid
flowchart LR
    subgraph Host ["Local Host"]
        subgraph nginx_net ["nginx_network (bridge)"]
            NPM2["Nginx Proxy Manager"]
            JF["Jellyfin"]
            RD["Radarr"]
            SN["Sonarr"]
            PR["Prowlarr"]
            JS["Jellyseerr"]
            HM["Homer"]
            PP["PufferPanel"]
            PT["Portainer"]
        end

        subgraph freeflix_net ["freeflix_network (bridge)"]
            GT["Gluetun (NET_ADMIN cap)"]
            QB["qBittorrent (shares Gluetun netns)"]
        end
    end

    subgraph VPS_Detail ["VPS (Remote)"]
        OVP["OpenVPN Server"]
        IPT["iptables MASQUERADE (POSTROUTING)"]
        INET["Internet"]
    end

    GT <-->|"tun0 — encrypted tunnel"| OVP
    QB -->|"No direct NIC access only via tun0"| GT
    OVP --> IPT --> INET

    NPM2 -.->|"Proxied via nginx_network"| GT
```

---

## Architecture Deep Dive

### Why VPN Routing?

qBittorrent is configured with `network_mode: "service:gluetun"` — meaning it shares Gluetun's network namespace entirely. **qBittorrent has no direct access to the host NIC.** All its traffic — DNS queries, peer connections, tracker communication — exits exclusively through the OpenVPN tunnel interface (`tun0`). If the VPN drops, traffic stops; it cannot leak.

This is a **kill-switch by design**, not by configuration.

### Why a Self-Managed VPS Instead of a Commercial VPN?

Commercial VPN providers offer limited control over port forwarding, exit IPs, and routing policies. By running an OpenVPN server on a VPS:

- **Full control over NAT rules** — specific ports (e.g., `55000/tcp+udp`) are forwarded via `iptables` directly to the local server through the tunnel
- **Custom `.ovpn` profile** — loaded as `torrent_media.ovpn` inside Gluetun's config volume
- **Deterministic exit IP** — useful for allowlisting with trackers or private indexers
- **No third-party logging policies** — the VPS is the only node in the chain

### How NAT / Port Forwarding Works

```txt
Local Server (qBittorrent :55000)
        ↓
Gluetun tun0 (encrypted OpenVPN packet)
        ↓
VPS eth0 receives tunnel traffic
        ↓
OpenVPN server decapsulates → routes to VPS loopback / interface
        ↓
iptables PREROUTING: DNAT  :55000 → tunnel client IP
iptables POSTROUTING: MASQUERADE outbound traffic
        ↓
Internet peers connect to VPS IP:55000 → forwarded back through tunnel → qBittorrent
```

The VPS acts as a **NAT gateway**: inbound torrent connections hit the VPS public IP, get DNAT'd through the tunnel back to qBittorrent on the local server. The local server never needs a public IP or open port on the home router.

### Reverse Proxy as Single Entry Point

Nginx Proxy Manager terminates all inbound HTTPS traffic and routes internally over `nginx_network`. No service (except NPM itself on `:443`) needs to be reachable from outside. This means:

- Jellyfin, Radarr, Sonarr, etc. are only reachable via subdomain routing (e.g., `jellyfin.local`, `radarr.local`)
- qBittorrent's Web UI (`:8080`) is exposed **via Gluetun's network namespace**, then proxied through NPM — never directly from the host
- Let's Encrypt TLS is managed by NPM for all subdomains

---

## Tech Stack

| Component               | Image                             | Role                                                                 |
| ----------------------- | --------------------------------- | -------------------------------------------------------------------- |
| **Nginx Proxy Manager** | `jc21/nginx-proxy-manager`        | Reverse proxy, TLS termination, subdomain routing                    |
| **Jellyfin**            | `jellyfin/jellyfin`               | Self-hosted media server with hardware transcoding (DRI passthrough) |
| **Jellyseerr**          | `fallenbagel/jellyseerr`          | Media request & discovery frontend for Jellyfin                      |
| **Radarr**              | `lscr.io/linuxserver/radarr`      | Movie automation — monitors, grabs, and organises films              |
| **Sonarr**              | `lscr.io/linuxserver/sonarr`      | TV show automation — same model as Radarr for series                 |
| **Prowlarr**            | `lscr.io/linuxserver/prowlarr`    | Indexer aggregator — single source of truth for Radarr/Sonarr        |
| **qBittorrent**         | `ghcr.io/linuxserver/qbittorrent` | Download client, fully isolated inside Gluetun's network namespace   |
| **Gluetun**             | `qmcgaw/gluetun`                  | VPN container gateway using a custom OpenVPN profile                 |
| **Homer**               | `b4bz/homer`                      | Static service dashboard                                             |
| **PufferPanel**         | `pufferpanel/pufferpanel`         | Game server management panel                                         |
| **Portainer**           | `portainer/portainer-ce`          | Docker management UI                                                 |

### Design Decisions & Tradeoffs

- **LinuxServer.io images** are used for the `*arr` stack — they provide consistent `PUID/PGID` environment variables, simplifying bind-mount permission management across all containers without running as root.
- **Shared `/media` volume** across Jellyfin, Radarr, Sonarr, Jellyseerr, qBittorrent, and Gluetun — this enables **hardlinking**: when a download completes, Radarr/Sonarr can hardlink the file into the library without a copy, saving disk I/O and space.
- **Gluetun with `NET_ADMIN`** is the only container requiring elevated capabilities. This is a deliberate isolation point: only one container touches the VPN, and all others that need tunnelling attach to it rather than getting capabilities themselves.
- **Custom DNS per container** (`1.1.1.1`, `1.0.0.1`) — Gluetun has `DOT=off` to prevent DNS-over-TLS interference with the tunnel's DNS handling.

---

## Deployment

### Prerequisites

- Docker Engine ≥ 24 and Docker Compose v2
- A remote VPS with OpenVPN server configured (see VPS Setup below)
- A valid `.ovpn` client profile placed at `freeflix/config/gluetun/torrent_media.ovpn`
- External Docker networks created before first run

### 1. Create Shared Networks

```bash
docker network create nginx_network
docker network create freeflix_network
```

These networks are declared `external: true` in all Compose files and must exist before any stack is brought up.

### 2. Environment Setup

Create a `.env` file at the root of each stack (or a shared root `.env`):

```dotenv
# User/group IDs for LinuxServer containers
PUID=1000
PGID=1000

# Timezone
TZ=Europe/Paris

# Gluetun VPN settings
VPN_SERVICE_PROVIDER=custom
OPENVPN_CUSTOM_CONFIG=/config/torrent_media.ovpn
FIREWALL_VPN_INPUT_PORTS=55000

# qBittorrent
WEBUI_PORT=8080
```

### 3. VPS OpenVPN Setup (High-Level)

On your VPS, after installing OpenVPN:

```bash
# Enable IP forwarding
echo "net.ipv4.ip_forward=1" >> /etc/sysctl.conf
sysctl -p

# NAT rule — replace eth0 with your VPS public interface
iptables -t nat -A POSTROUTING -o eth0 -j MASQUERADE

# Forward port 55000 through the tunnel to the client
iptables -t nat -A PREROUTING -i eth0 -p tcp --dport 55000 -j DNAT --to-destination <VPN_CLIENT_IP>:55000
iptables -t nat -A PREROUTING -i eth0 -p udp --dport 55000 -j DNAT --to-destination <VPN_CLIENT_IP>:55000

# Persist rules
iptables-save > /etc/iptables/rules.v4
```

Generate a client `.ovpn` profile from your OpenVPN server and place it at:

```txt
freeflix/config/gluetun/torrent_media.ovpn
```

### 4. Start the Stacks

Order matters — the admin stack (with NPM and Portainer) should come up first so the `nginx_network` proxy is ready:

```bash
# Admin stack (NPM, Portainer)
cd admin && docker compose up -d

# Dashboard & game panel
cd ../services && docker compose up -d

# Media + VPN stack
cd ../freeflix && docker compose up -d
```

### 5. Configure Nginx Proxy Manager

Access NPM at `http://<host-ip>:81` and create proxy hosts for each service:

| Subdomain                    | Forward Host  | Forward Port |
| ---------------------------- | ------------- | ------------ |
| `jellyfin.yourdomain.com`    | `jellyfin`    | `8096`       |
| `radarr.yourdomain.com`      | `radarr`      | `7878`       |
| `sonarr.yourdomain.com`      | `sonarr`      | `8989`       |
| `prowlarr.yourdomain.com`    | `prowlarr`    | `9696`       |
| `jellyseerr.yourdomain.com`  | `jellyseer`   | `5055`       |
| `qbittorrent.yourdomain.com` | `gluetun`     | `8080`       |
| `homer.yourdomain.com`       | `homer`       | `8080`       |
| `pufferpanel.yourdomain.com` | `pufferpanel` | `8080`       |
| `portainer.yourdomain.com`   | `portainer`   | `9000`       |

Enable Let's Encrypt on each for automatic HTTPS.

---

## Networking & Security

### Docker Network Segmentation

Two networks are used deliberately:

| Network            | Purpose                        | Members                                |
| ------------------ | ------------------------------ | -------------------------------------- |
| `nginx_network`    | Service-to-proxy communication | NPM, all user-facing services, Gluetun |
| `freeflix_network` | Internal service communication | Jellyfin, *arr stack, Gluetun          |

qBittorrent is **on neither network**. It uses `network_mode: "service:gluetun"` — it lives inside Gluetun's network namespace and can only communicate through Gluetun. It has no route to `nginx_network` or `freeflix_network` directly.

### VPN Kill Switch

Gluetun's built-in firewall (`FIREWALL=on`) drops all non-VPN traffic automatically. If the OpenVPN connection fails:

- qBittorrent loses all connectivity — **no leak possible**
- Gluetun does not fall back to the host network
- The only exception is the explicitly whitelisted `FIREWALL_VPN_INPUT_PORTS=55000` for inbound peer connections through the tunnel

### Port Exposure Audit

| Port            | Exposed To          | Service            | Notes                                       |
| --------------- | ------------------- | ------------------ | ------------------------------------------- |
| `443`           | Public              | NPM                | TLS only, all user traffic enters here      |
| `81`            | Local only          | NPM Admin UI       | Should be firewalled externally             |
| `82`            | Local only          | NPM HTTP           | Redirect to HTTPS                           |
| `8080`          | Local (via Gluetun) | qBittorrent Web UI | Proxied through NPM, not directly reachable |
| `55000/tcp+udp` | Via VPS NAT         | qBittorrent peers  | Inbound via VPN tunnel only                 |
| `9000`          | Local only          | Portainer          | Proxy through NPM, restrict externally      |
| `8086 / 5657`   | Local only          | PufferPanel        | Game server control & daemon port           |

**Principle**: Only NPM's port `443` should be reachable from the internet. All others should be blocked at the router/firewall level.

### DNS Strategy

Each container specifies:

```yaml
dns:
  - 1.1.1.1         # Cloudflare primary
  - 1.0.0.1         # Cloudflare secondary
```

Gluetun explicitly disables DNS-over-TLS (`DOT=off`) to prevent the tunnel's DNS handling from conflicting with the container-level DNS config.

---

## 📊 Monitoring *(Planned)*

A monitoring stack is planned for a future iteration. Intended design:

```mermaid
flowchart LR
    Prometheus["Prometheus"] -->|scrape| NodeExporter["Node Exporter"]
    Prometheus -->|scrape| CAdvisor["cAdvisor (container metrics)"]
    Prometheus -->|scrape| GluetunExporter["Gluetun (/v1/metrics)"]
    Grafana["Grafana"] -->|query| Prometheus
    Loki["Loki"] -->|logs| Promtail["Promtail"]
    Grafana -->|query| Loki
```

Targets:

- **Node Exporter** — host CPU, memory, disk, network
- **cAdvisor** — per-container resource usage
- **Gluetun `/v1/metrics`** — VPN tunnel status, bytes in/out (natively exposed by Gluetun)
- **Loki + Promtail** — centralised log aggregation for all containers
- **Grafana** — unified dashboard with alerts on VPN disconnect, disk saturation, or service downtime

---

## 🔭 Future Improvements

| Area                      | Improvement                                                         | Rationale                                                                     |
| ------------------------- | ------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| **Secrets management**    | Migrate from `.env` files to Docker Secrets or Vault                | Avoid plaintext credentials in Compose files                                  |
| **Monitoring**            | Deploy Prometheus + Grafana + Loki stack                            | Visibility into container health, VPN tunnel uptime, and resource usage       |
| **Automated updates**     | Add Watchtower or Renovate for image tracking                       | Keep services patched without manual `docker compose pull`                    |
| **Backup automation**     | Scheduled config volume snapshots (restic to S3/B2)                 | Config data (Radarr DB, Sonarr history, etc.) is not trivially recoverable    |

---

## Repository Structure

```txt
.
├── admin/
│   ├── docker-compose.yml       # Nginx Proxy Manager, Portainer
│   └── data/
│       ├── npm/                 # NPM data & Let's Encrypt certs
│       └── portainer/           # Portainer persistent data
│
├── freeflix/
│   ├── docker-compose.yml       # Jellyfin, *arr stack, qBittorrent, Gluetun
│   ├── config/
│   │   ├── gluetun/             # OpenVPN profile (torrent_media.ovpn)
│   │   ├── jellyfin/
│   │   ├── radarr/
│   │   ├── sonarr/
│   │   ├── prowlarr/
│   │   ├── qbittorrent/
│   │   └── jellyseer/
│   └── data/                    # Shared media volume (hardlink-friendly)
│
└── services/
    ├── docker-compose.yml       # Homer, PufferPanel
    ├── assets/                  # Homer dashboard config
    └── config/
        └── pufferpanel/
```

---

## Notes

- The `freeflix_network` and `nginx_network` Docker networks must be created manually before deploying any stack — they are `external: true` in all Compose files
- Jellyfin is configured with `/dev/dri` device passthrough and supplementary group `992` for Intel/AMD GPU hardware transcoding (VA-API)
- Portainer mounts the Docker socket (`/var/run/docker.sock`) — access should be restricted to trusted users only
- PufferPanel also mounts the Docker socket to spin up game server containers dynamically

---

*This is what actually runs at home — the README exists so future-me doesn't have to reverse-engineer it.*
