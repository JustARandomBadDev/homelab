# Homelab

A Debian server running four Docker Compose stacks from `/opt/homelab`. Docker Compose is the main interface. Dockge reads the same files and is available through an SSH tunnel.

## How it fits together

```mermaid
flowchart LR
    Client["Web clients"] -->|HTTP and HTTPS| NPM["Nginx Proxy Manager"]
    LAN["LAN clients"] -->|DNS| DNS["AdGuard Home"]
    Remote["Remote clients"] -->|WireGuard| WG["wg-easy"] --> LAN
    CLI["SSH / Compose CLI"] --> Files["/opt/homelab"]
    CLI -->|Local tunnel| Dockge
    Dockge --> Files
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
| `admin` | Nginx Proxy Manager, AdGuard Home, wg-easy, Dockge, Matterbridge and Backrest |
| `freeflix` | Jellyfin, Seerr, Radarr, Sonarr, Prowlarr and qBittorrent through Gluetun |
| `bookorbit` | BookOrbit and PostgreSQL with pgvector on a private Docker network |
| `services` | Homer, PufferPanel, Boot Selector and its Wake-on-LAN relay |

```text
/opt/homelab/
├── admin/           # Compose, env example, Matterbridge and Backrest build source
├── freeflix/        # Compose, env example, mounted media at data/
├── bookorbit/       # Compose and env example
├── services/        # Compose, env example, Boot Selector build source
├── docs/            # Recovery and migration notes
├── AGENTS.md
└── LICENSE
```

## Bring up or recover a host

1. Use a Linux host with Docker Engine and Compose, systemd, and mergerfs. The current host runs Debian. Compose needs support for `interface_name` and `bind.create_host_path`; Dockge uses the same Compose plugin as the host.
2. Place the checkout at `/opt/homelab`. Restore each stack’s `.env` from backup, or copy its `.env.example` on a fresh setup and fill in the values locally. Protect the real files with mode `0600`.
3. Restore the persistent paths below and the external Docker networks `nginx_network`, `freeflix_network` and `wireguard_network`. Restore or create the external volumes named in the Freeflix and Services `.env` files. Keep the existing paths, names and ownership when recovering this host.
4. Load or pull the pinned images before starting. Build the local images from `admin/matterbridge`, `admin/backrest` and `services/boot-selector` using their Compose definitions. Jellyfin uses `/dev/dri` for hardware acceleration on this host.
5. Check the four Compose files. Start BookOrbit first so its private network is available to Backrest. Start Admin and Services when their mounts are ready. Start Freeflix once the pool is mounted.

```sh
cd /opt/homelab
for stack in admin freeflix bookorbit services; do
  docker compose --project-directory "$stack" config --quiet
done
```

Start an individual stack from its directory with `docker compose up -d --no-build --pull never`. Use `docker compose ps` to check its status.

For Dockge, run `ssh -N -L 5001:127.0.0.1:5001 home` from your workstation and open `http://localhost:5001`. Use the host CLI for operations that stop Dockge itself.

## Persistent data

| Stack | Host paths |
| --- | --- |
| `admin` | `/opt/admin/data/{npm,wg-easy,dockge,backrest}`, `/opt/admin/adguardhome/{conf,work}`, `/opt/admin/matterbridge/data` |
| `freeflix` | `/opt/freeflix/config`, the external Jellyfin cache volume, and `/opt/homelab/freeflix/data` |
| `bookorbit` | `/home/home/bookorbit/{books,data/app,data/postgres}` |
| `services` | `/opt/services/assets`, `/opt/services/boot-selector/{state,secrets,wol-socket}`, `/opt/services/config/pufferpanel`, `/var/lib/pufferpanel` and the external PufferPanel log volume |

Matterbridge also reads Boot Selector’s token file from `/opt/services/boot-selector/secrets`. Keep secrets, databases, certificates, backup files and media outside Git.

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

Run `ssh -N -L 9898:127.0.0.1:9898 home` and open `http://localhost:9898`. See [Restore the homelab](docs/restore.md) for the full recovery steps and [checkpoint 2 recovery](docs/rollback-checkpoint-2.md) for the earlier safety copy.

## Roadmap

- [x] Inventory the existing host and services.
- [x] Clean up Docker, move Compose to `/opt/homelab`, move the mergerfs mount and replace Portainer with Dockge.
- [x] Synchronize the configuration and documentation with GitHub.
- [x] Set up Backrest / Restic and test a restore.
- [ ] Finish DNS, HTTPS, firewall rules and public/private access.
- [ ] Centralize SSH access through the homelab and WireGuard.
- [ ] Set up Beszel and Uptime Kuma, then retire Performance Co-Pilot.
- [ ] Replace Homer with Homepage.
- [ ] Check security, backups and reproducibility.
