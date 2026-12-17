# Checkpoint 2 recovery

The one-off encrypted backup is in the private `.homelab-checkpoint2-*` directory on `/mnt/disk1`. The `key-location` file points to the local GPG key file. Keep the archives and the key until the Backrest / Restic restore test is complete.

1. Stop the projects you need to recover and keep their Docker volumes. For a Freeflix rollback, disable `homelab-freeflix.service`. Restore the old fstab path and verify the mergerfs mount at that path before starting the old stack.
2. Run `sha256sum -c SHA256SUMS` in the backup directory. Decrypt the archive with GPG using `--passphrase-file`, decompress it with `zstd -d` and unpack it into a private staging directory. Preserve file modes and owners when restoring system paths.
3. Recover the old Compose files and environment from `applications.tar.zst.gpg`. Portainer and Ollama have separate data archives. Use `docker image load` with the decrypted and decompressed `images.tar.zst.gpg` if you need their original images.
4. Reuse intact data in place. If a database needs recovery, stop its service and use the matching SQLite snapshot from `state.tar.zst.gpg`. Move the existing database and its WAL/SHM files aside together. For BookOrbit, restore the PostgreSQL dump and use the saved roles if needed.
5. Validate each old Compose file and start the services that were running before. Keep game servers stopped during recovery.

The backup covers infrastructure and application state. Media and downloads stay on the original disks.
