# Homelab

A Debian server running four Docker Compose stacks from `/opt/homelab`. Docker Compose is the main interface. Dockge reads the same files and is available on the private HTTPS network.

## How it fits together

```mermaid
flowchart LR
    Internet["Internet"] -->|Public HTTPS| NPM["Nginx Proxy Manager"]
    LAN["LAN clients"] -->|Private HTTPS| NPM
    LAN -->|DNS| DNS["AdGuard Home"]
    Remote["Admin VPN client"] -->|WireGuard| WG["wg-easy"] --> NPM
    WG --> DNS
    CLI["SSH / Compose CLI"] --> Files["/opt/homelab"]
    NPM --> Admin["Dockge, Backrest, Beszel, Uptime Kuma, AdGuard Home, wg-easy and Cockpit"]
    Admin -. Dockge reads .-> Files
    Backrest -->|Encrypted Restic snapshots over SFTP| VPS
    NPM --> Web["Homer, Boot Selector and PufferPanel"]
    NPM --> Media["Jellyfin, Seerr and the media tools"]
    NPM --> Books["BookOrbit"] --> DB["PostgreSQL / pgvector"]
    Media --> Pool["mergerfs media pool"]
    Torrent["qBittorrent"] --> Gluetun --> VPN["Outbound OpenVPN"]
    Torrent --> Pool
    Matter["Matterbridge"] --> Boot["Boot Selector"] --> WoL["Wake-on-LAN relay"]
```

| Stack | Services |
| --- | --- |
| `admin` | Nginx Proxy Manager, AdGuard Home, wg-easy, Dockge, Matterbridge, Backrest, Beszel and Uptime Kuma |
| `freeflix` | Jellyfin, Seerr, Radarr, Sonarr, Prowlarr and qBittorrent through Gluetun |
| `bookorbit` | BookOrbit and PostgreSQL with pgvector on a private Docker network |
| `services` | Homer, PufferPanel, Boot Selector and its Wake-on-LAN relay |

```text
/opt/homelab/
├── admin/           # Compose, build sources and local data/
├── freeflix/        # Compose, local config/ and media mounted at data/
├── bookorbit/       # Compose, books and databases under data/
├── services/        # Compose, Boot Selector source and local data/
├── docs/            # Recovery and migration notes
├── AGENTS.md
└── LICENSE
```

## Bring up or recover a host

1. Use a Linux host with Docker Engine and Compose, systemd, and mergerfs. The current host runs Debian. Compose needs support for `interface_name` and `bind.create_host_path`; Dockge uses the same Compose plugin as the host.
2. Place the checkout at `/opt/homelab`. Restore each stack’s `.env` from backup, or copy its `.env.example` on a fresh setup and fill in the values locally. Protect the real files with mode `0600`.
3. Restore the persistent paths below and the external Docker networks `nginx_network`, `freeflix_network` and `wireguard_network`. Create the cache and log bind directories listed below if they are missing. Keep the existing paths, names and ownership when recovering this host.
4. Load or pull the pinned images before starting. Build the local images from `admin/matterbridge`, `admin/backrest` and `services/boot-selector` using their Compose definitions. Jellyfin uses `/dev/dri` for hardware acceleration on this host.
5. Check the four Compose files. Start BookOrbit first so its private network is available to Backrest. Start Nginx Proxy Manager before the other Admin services so it claims its fixed `172.18.0.4` address. Start Services when its mounts are ready and Freeflix once the pool is mounted.

```sh
cd /opt/homelab
for stack in admin freeflix bookorbit services; do
  docker compose --project-directory "$stack" config --quiet
done
```

Start an individual stack from its directory with `docker compose up -d --no-build --pull never`. Use `docker compose ps` to check its status.

## Network access

Jellyfin, Seerr and BookOrbit are public over HTTPS. The other web services use the LAN or the administrator WireGuard client. Go to `https://dockge.home.le-fur.com` to manage stacks. Use the host CLI for operations that stop Dockge itself. See [Monitoring](docs/monitoring.md) for the monitoring setup and [Network and access](docs/network.md) for all hostnames, firewall rules and the emergency Nginx tunnel.

## Persistent data

| Stack | Host paths |
| --- | --- |
| `admin` | `admin/data/{npm,dockge,adguardhome,wg-easy,backrest,matterbridge,beszel,uptime-kuma}` |
| `freeflix` | `freeflix/config/` with `jellyfin-cache/`, and mergerfs at `freeflix/data/` |
| `bookorbit` | `bookorbit/data/{books,app,postgres}` |
| `services` | `services/data/{homer,boot-selector,pufferpanel}`. PufferPanel uses `config/`, `data/` and `logs/` under its directory. |

These paths are relative to `/opt/homelab`. Matterbridge reads Boot Selector’s token from `services/data/boot-selector/secrets`. The PufferPanel Docker root points to the host data directory so game containers can mount their own files. Keep secrets, databases, certificates, backup files and media outside Git.

## Mount the media pool

The three ext4 disks mount at `/mnt/disk1`, `/mnt/disk2` and `/mnt/disk3`. The current `/etc/fstab` entry for the pool is:

```fstab
/mnt/disk1:/mnt/disk2:/mnt/disk3 /opt/homelab/freeflix/data fuse.mergerfs defaults,allow_other,nonempty,use_ino,moveonenospc=true,dropcacheonclose=true,category.create=mfs,minfreespace=20G,fsname=mergerfs 0 0
```

The media containers use one bind of the pool at `/media` to keep hardlinks working. Every Freeflix container also requires a read-only bind of the pool’s `movies` directory. Docker refuses to start the container if the directory is missing. Keep the mount point empty before the pool is mounted.

On this host, systemd mounts the pool as part of the local filesystems before Docker starts. Docker restarts existing Freeflix containers with `restart: unless-stopped`. On a fresh setup or after removing the containers, run Compose once the pool is mounted.

```sh
findmnt --mountpoint /opt/homelab/freeflix/data --types fuse.mergerfs
docker compose --project-directory /opt/homelab/freeflix ps -a
```

## Backups

Backrest sends one encrypted, deduplicated Restic snapshot to the VPS each day at 03:20. The plan keeps 7 daily, 4 weekly and 6 monthly snapshots. It checks part of the repository weekly and prunes monthly. The media pool is excluded and masked inside the container.

Open `https://backrest.home.le-fur.com` from the LAN or the administrator VPN. See [Restore the homelab](docs/restore.md) for the full recovery steps.

## Roadmap

- [x] Inventory the existing host and services.
- [x] Clean up Docker, move Compose to `/opt/homelab`, move the mergerfs mount and replace Portainer with Dockge.
- [x] Synchronize the configuration and documentation with GitHub.
- [x] Set up Backrest / Restic and test a restore.
- [x] Configure network, DNS, Nginx, HTTPS and security.
- [ ] Centralize SSH access through the homelab and WireGuard (postponed).
- [x] Set up Beszel and Uptime Kuma, then retire Performance Co-Pilot.
- [ ] Replace Homer with Homepage.
- [ ] Check security, backups and reproducibility.
