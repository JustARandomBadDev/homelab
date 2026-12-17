# Network and access

Nginx Proxy Manager is the only web entry point. It uses the existing DNS-01 Let’s Encrypt certificate for `home.le-fur.com` and `*.home.le-fur.com`. The private Access List allows the LAN (`192.168.1.0/24`) and one WireGuard administrator (`10.77.157.2/32`). It uses the TCP peer address. The proxy ignores client-supplied forwarding headers when deciding access.

| Access | HTTPS hosts |
| --- | --- |
| Public | `jellyfin.home.le-fur.com`, `seerr.home.le-fur.com`, `bookorbit.home.le-fur.com` |
| Private | `home.le-fur.com`, plus `nginx`, `adguard`, `dockge`, `backrest`, `beszel`, `uptime`, `wireguard`, `cockpit`, `matterbridge`, `boot`, `pufferpanel`, `qbittorrent`, `prowlarr`, `radarr` and `sonarr` under `home.le-fur.com` |

Nginx reaches the web apps over Docker networks. PostgreSQL stays on the BookOrbit private network. Cockpit and Matterbridge use the reverse proxy’s bridge gateway (`172.18.0.1`) on ports `9090` and `8283`. The host firewall lets only the proxy at `172.18.0.4` reach those bridge listeners. Performance Co-Pilot has been removed. The existing LAN filter still covers Matter and mDNS.

Matterbridge sends its administrative password in the WebSocket query string. Keep access logging disabled on that proxy host to keep the password out of the access log.

Docker publishes TCP `80` and `443`, and TCP/UDP `53` on `192.168.1.100`. WireGuard still publishes UDP `51820`. Gluetun keeps TCP/UDP `55000`. SSH runs on the host. Docker publishes no web admin ports.

## DNS and WireGuard

AdGuard answers for both the base domain and its subdomains with `192.168.1.100`. Its DNS allowlist covers the LAN and the administrator tunnel IP. Distribute `192.168.1.100` as DNS via the router’s LAN DHCP settings or configure it per device. Check the router’s IPv6 DNS advertisement too, since clients can otherwise choose another resolver.

The administrator profile uses `192.168.1.100` for DNS. On an existing client, apply that DNS setting or refresh the client profile. The wg-easy hooks skip NAT for this administrator’s TCP `53`, `80`, `443` and UDP `53` traffic to `192.168.1.100`. The host service installs the return route via the WireGuard container at `172.22.0.2`. Other WireGuard peers keep their existing routes and access limits.

On the router, keep TCP `443` forwarded to the homelab and keep external UDP `15783` forwarded to UDP `51820`. TCP `80` is optional for public HTTP-to-HTTPS redirects with DNS-01. Keep DNS and direct administration ports closed to the internet. Keep the current SSH access until the SSH checkpoint.

## Recovery

Restore the Docker networks and their existing subnets before starting Admin. Restore `/etc/nftables.d/{homelab-network,matterbridge-lan}.nft`, `/etc/systemd/system/{homelab-network,matterbridge-lan}.service` and the Cockpit configuration and socket override from the system backup. The tracked host policy and unit are in `admin/host-network/`. Enable `homelab-network.service` after Docker is ready.

Restore the Nginx database and certificates from backup. The Nginx custom policy is also backed up in `/data/nginx/custom/server_proxy.conf` inside the container. To reinstall it from Git, run these commands from `/opt/homelab`:

```sh
docker exec nginx-proxy-manager mkdir -p /data/nginx/custom
docker cp admin/nginx/server_proxy.conf nginx-proxy-manager:/data/nginx/custom/server_proxy.conf
docker exec nginx-proxy-manager nginx -t
docker exec nginx-proxy-manager nginx -s reload
```

If the private Nginx host is down, open a temporary SSH tunnel and visit `http://127.0.0.1:8181`. Close the tunnel when finished.

```sh
ssh -N -L 127.0.0.1:8181:172.18.0.4:81 home
```
