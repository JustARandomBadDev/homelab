# Working on the homelab

- Use the four Compose projects under `/opt/homelab` as the deployment source of truth. Keep the project and network names. Check the resolved configuration before applying a change. Keep persistent application data under the stack directories and stop a service before moving its live data.
- Keep real `.env` files, keys, certificates, application data, backups and media outside Git. Keep `freeflix/data/` out of file scans and Git operations. Stage only the exact files intended for publication. Keep any credentials in command output and reports redacted.
- Check the mergerfs mount before starting Freeflix. Keep the Compose mount guard and Docker restart policies. Preserve the existing hardlinks and media paths.
- Keep the Restic password recoverable from outside the homelab. Keep the backup sources explicit. Mask the media mount, exclude raw PostgreSQL data and the Backrest state from the checkout source, and use the database hook for SQLite snapshots and the PostgreSQL dump. Verify a restore after changes that affect recovery.
- Publish web apps through the one Nginx Proxy Manager instance, with private access by default. Keep the database network private and preserve the original WireGuard client address for the reverse proxy. Validate web access from the LAN, WireGuard and a separate internet connection. Keep the tested access policy and recovery path in `docs/network.md`.
- Keep changes within the requested checkpoint. Prepare a recovery path before removing or moving data. Confirm with the owner before pushing to a public repository.
- Keep the README, roadmap and deployment notes short and in plain English. Document what is running today.
- For libraries, tools and APIs, use `npx ctx7@latest library` to resolve the project and `npx ctx7@latest docs` to get its current documentation. Keep secrets out of queries. If the quota is exhausted, report it and suggest signing in or setting `CONTEXT7_API_KEY`.
