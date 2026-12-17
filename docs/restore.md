# Restore the homelab

Backrest runs the `homelab` plan at 03:20 Europe/Paris each day. The repository is `sftp:backup-vps:/srv/backups/homelab-restic` under the dedicated VPS account `homelab-restic`. Retention is 7 daily, 4 weekly and 6 monthly snapshots, with a weekly 10% data check and monthly prune.

The plan covers the live checkout and environment files, system configuration, application data, books, game worlds, certificates and keys, and Backrest configuration. Its pre-backup hook takes online SQLite snapshots and exports BookOrbit with PostgreSQL 18 tools. It also copies AdGuard statistics and leaves temporary login sessions out. If a database export fails, Backrest cancels the backup. Media, downloads, logs, caches and old archives are outside the plan.

## Recover the repository

The Restic password has an independent copy on the workstation in `~/.local/share/homelab-recovery/homelab-restic-password`. Keep access to this file independent of the server. With your VPS admin access, enroll a replacement public key for the existing SFTP account if the original SSH key was lost. Keep the existing forced-SFTP restriction and pin the VPS host key.

Install Restic on a recovery machine and configure SSH so the `backup-vps` alias uses that account. Restore to a new, empty directory first:

```sh
restic -r sftp:backup-vps:/srv/backups/homelab-restic --password-file /path/to/restic-password snapshots
restic -r sftp:backup-vps:/srv/backups/homelab-restic --password-file /path/to/restic-password restore latest --target /path/to/recovery --verify
```

## Rebuild Debian

1. Install Debian, Docker Engine, Compose and mergerfs. Review the saved `source/etc` against the fresh install. Restore the relevant fstab, SSH, NetworkManager, Docker, firewall and systemd configuration. Match the user and group IDs and point fstab at the correct disks before mounting the original pool.
2. With the stacks stopped, copy the saved application files from `source/opt`, `source/home` and `source/var` into their original paths, preserving owners and modes. The checkout at `source/opt/homelab` includes the real environment files. Keep the old databases and their WAL/SHM files aside if recovering on an existing host.
3. Overlay the SQLite copies from `state/work/databases/sqlite` onto the corresponding host paths. Restore AdGuard's stats file from `state/work/databases/files` the same way. Keep these steps ahead of any application start.
4. Create the required external Docker networks if absent: `nginx_network` on `172.18.0.0/16`, `freeflix_network` on `172.19.0.0/16` and `wireguard_network` on `172.22.0.0/16`. Create the Jellyfin cache and PufferPanel log volumes using the names in the restored environment files. Recreate the Boot Selector socket directory if needed. Pull the pinned images and build the local images from the restored checkout.
5. Boot only PostgreSQL with an empty data directory. Use a temporary Compose override to set `POSTGRES_USER=recovery_admin` and `POSTGRES_DB=postgres` during initialization. In that server, use `psql -U recovery_admin -d postgres -v ON_ERROR_STOP=1` to apply `state/work/databases/postgresql/globals.sql`. Then use `pg_restore -U recovery_admin -d postgres --create --exit-on-error` with `bookorbit.dump`. Switch back to the normal Compose file and validate BookOrbit against the restored database.
6. Restore Backrest's configuration and SSH files from `state/config/config.json` and `state/ssh` into `/opt/admin/data/backrest`. Recreate its `config/restic-password` from the workstation copy with mode `0600`. Start the remaining stacks using the [README](../README.md), checking the mergerfs mount before Freeflix.

Keep the checkpoint 2 safety copy until the new backup and recovery checks are complete.

## Network access after a restore

Restore the Nginx Proxy Manager database and certificates, the AdGuard Home configuration, the wg-easy database, and the matching `/etc` network policy files together. Follow [Network and access](network.md) before opening access from the router.
