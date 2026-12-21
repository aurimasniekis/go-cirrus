# Upgrading

Cirrus is one binary or container image and one SQLite database. An upgrade replaces the binary or the image; the
database is migrated by the new version when it starts.

1. **Take a backup** of the database and keep the master key: [Backup and restore](/operators/backup#taking-a-backup).
2. **Replace the binary or rebuild the image**, then start it. With Docker Compose from a checkout of the
   repository: update the checkout, then `docker compose -f deploy/docker-compose.yml up -d --build`
   ([installation](/operators/install#docker-compose)). Release tags (`v*`) also publish multi-arch images; see
   [Publishing and releasing](/development/publishing).
3. **Check it**: `/readyz` answers 200 and you can sign in.

## What happens to the database

Before Cirrus applies database migrations, it writes a consistent copy to `snapshots/` next to the database and keeps
the newest 3 ([pre-migration snapshots](/operators/backup#pre-migration-snapshots)). A newer version migrates an older
database; an older version refuses a database whose schema is newer than it knows.

To go back after a failed upgrade, stop Cirrus, restore the snapshot or your backup as described in
[Restoring](/operators/backup#restoring), and start the previous version.

## Settings that arrive with a new version

A new version can add providers or settings. Existing installations keep their configuration, so a provider added to new
installations is not added to an existing one automatically. Add it under **Settings → Providers**, as Via Lietuva needs
for nearby road sensors. Meteo.lt instances pick up the river and lake gauges by themselves
([nearby readings](/guide/providers#nearby-readings)). Read the release notes ([Release notes](/development/changelog))
before upgrading.
