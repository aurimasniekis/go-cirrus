# Backup and restore

Everything Cirrus keeps is in its data directory, apart from the
configuration you give it. A complete backup has three parts.

| What | Where | Why |
|---|---|---|
| The database | `<data.dir>/cirrus.db` (or `data.database`), with `cirrus.db-wal` | Locations, providers, weather history, forecast snapshots, warnings, rules, MCP clients, webhooks, users, settings, the audit log. |
| The master key | `<data.dir>/master.key`, or wherever `secrets.master_key` comes from | Opens the database's encryption keys. Without it, Cirrus does not start on the database. |
| The configuration | `cirrus.yaml`, environment variables, `deploy/cirrus.env`, the Compose file, TLS files | How Cirrus is started: listener, external URL, OIDC. |

Not needed:

- `cirrus.db-shm` and `cirrus.db.lock` are recreated at start.
- `snapshots/` holds copies taken before migrations (see
  [below](#pre-migration-snapshots)). Keep them if you like, but they are
  not a backup schedule.

Keep the master key apart from the database backups. Together they open
every stored secret (provider API keys, webhook secrets, Pulse
credentials); apart, a stolen database backup does not reveal them.

## Taking a backup

Cirrus has no backup command or endpoint. The database is SQLite in WAL
mode, so a consistent copy needs one of the methods below. **Do not copy
`cirrus.db` alone while Cirrus runs**: recent changes may still be in
`cirrus.db-wal`, and a copy of the two files taken at different moments
can be inconsistent.

### Online, with the sqlite3 tool

SQLite's `VACUUM INTO` writes a consistent, compacted copy while Cirrus
keeps running. Run it with the `sqlite3` command line tool on a machine
that can read and write the data directory (the container image has no
shell or `sqlite3`):

```sh
sqlite3 /srv/cirrus/data/cirrus.db "VACUUM INTO '/backups/cirrus-$(date +%Y%m%d-%H%M).db'"
```

The target file must not exist yet. The copy is a single file with no
`-wal`; restore it as `cirrus.db`.

With Docker Compose and the named volume, find the volume's directory on
the host with:

```sh
docker volume inspect cirrus_cirrus-data --format '{{ .Mountpoint }}'
```

Cirrus's lock file only keeps a second Cirrus process away; `sqlite3`
reading the database alongside it is fine.

### Offline

Stop Cirrus, copy the data directory, start Cirrus:

```sh
docker compose -f deploy/docker-compose.yml stop cirrus
tar -C /var/lib/docker/volumes/cirrus_cirrus-data/_data -czf /backups/cirrus-data.tar.gz .
docker compose -f deploy/docker-compose.yml start cirrus
```

(Use the `Mountpoint` from `docker volume inspect` above.) Copy
`cirrus.db` together with `cirrus.db-wal` if it exists.

### Filesystem snapshots

An atomic snapshot of the whole data directory (ZFS, Btrfs, LVM) also
works while Cirrus runs: SQLite recovers from the WAL as after a power
cut. The database, its `-wal` file and `master.key` must be in the same
snapshot.

### Pre-migration snapshots

Before Cirrus applies database migrations (on the first start and after an
upgrade that brings new ones), it writes a consistent copy to
`snapshots/` next to the database:

```
snapshots/pre-migrate-20261221T100209.715968Z-v0-to-v2.db
```

The name says when and from which schema version to which. The newest 3
are kept. Such a copy is a way back after a failed upgrade, used with the
previous version of Cirrus. It is not a replacement for regular backups:
it is only taken when the schema changes.

## Restoring

Before you stop anything, you can
[try the backup on a copy](#trying-a-restore-on-a-copy).

1. **Stop Cirrus.**
2. **Move the current files away:** `cirrus.db`, `cirrus.db-wal` and
   `cirrus.db-shm`.
3. **Put the backup in place** as `cirrus.db`. A backup may be an
   encrypted or compressed file with a dated name, such as
   `cirrus-20261227-1800.db`, or the archive of the offline method.
   Decrypt or unpack it first, into an empty directory, and name the
   database file `cirrus.db`. If the backup has a `cirrus.db-wal`, put
   it in place too.
4. **Check the master key.** The data directory must hold the
   `master.key` that belongs to this database, or `secrets.master_key`
   must be that key. If neither is there, Cirrus creates a new
   `master.key` and refuses the database; replace that file with the
   right key.
5. **Check ownership.** In the container the files must belong to UID
   65532. A `master.key` put back by hand needs the same owner and must
   not be readable by anyone else: Cirrus refuses a key that another user
   owns or that group or others can read. Run these in the data
   directory; they also work when there is no `master.key`:

   ```sh
   chown 65532:65532 cirrus.db*
   if [ -e master.key ]; then
     chown 65532:65532 master.key && chmod 600 master.key
   fi
   ```

6. **Start Cirrus** with the same version that made the backup, or a
   newer one. A newer version migrates the database, taking a
   pre-migration snapshot first. An older version refuses a database
   whose schema is newer than it knows.

   From this moment the restored Cirrus acts on other systems. It sends
   the events still waiting in the restored outbox and pending webhook
   deliveries again; they keep their event IDs, so consumers that
   deduplicate by ID ignore repeats. It also starts collecting weather
   from the providers.

7. **Check it:** `/readyz` answers 200, you can sign in, and **Verify**
   under Settings → Audit Logs (`POST /api/v1/audit-events/verify`)
   reports an intact audit log.

   If you cannot sign in, stop Cirrus, make a local administrator, start
   Cirrus again, and delete the account afterwards under Settings →
   Users & Access. With Compose, read a password of at least 12
   characters first (in bash or zsh; it is not shown as you type), then
   create the account:

   ```sh
   read -rs password
   ```

   ```sh
   printf '%s\n' "$password" |
     docker compose -f deploy/docker-compose.yml run --rm -T cirrus \
     create-admin -username restore-check
   unset password
   ```

After a restore:

- Everything changed after the backup is gone: weather collected since,
  new users, API tokens and MCP client tokens issued since, and sessions
  started since. Collection catches up where providers keep history
  (backfills can be started from the web interface or `/api/v1/backfills`);
  forecasts from the gap are not recoverable.
- Access removed after the backup was made works again: API tokens, MCP
  client tokens, disabled or deleted users and old passwords. Remove it
  again.
- Clients of the [change feed](integrations.md#change-feed) receive a
  `gap` event and re-read what they cache.

### Trying a restore on a copy

The copy runs on an internal Docker network. It cannot reach the
providers, Pulse or webhooks elsewhere, only services on the Docker host
that listen on all addresses (through `172.31.250.1`). The host can open
the copy. This needs Linux and a Docker daemon that runs as root, not
Docker Desktop or rootless Docker.

Run these as root on the Docker host. **Copy** the backup, and
`master.key`, into the new directory `/restore/data` as in steps 3 and 4;
keep the originals. The copy changes while it runs, so use the original
backup for the real restore.

If the master key comes from `secrets.master_key`, save it as
`/restore/data/master.key` for this test. Copy it from its file or paste
it in an editor; don't type it on a command line. Then:

```sh
chown -R 65532:65532 /restore/data
if [ -e /restore/data/master.key ]; then chmod 600 /restore/data/master.key; fi
docker network create --internal --subnet 172.31.250.0/24 cirrus-test
```

Use another subnet and addresses if this one is taken. To sign in you
need a password of an account in the backup; single sign-on does not work
on the copy. Without one, make a local administrator now, with a
password of at least 12 characters and a name that is not taken yet
(usernames ignore case):

```sh
read -rs password
```

```sh
printf '%s\n' "$password" |
  docker run --rm -i --network none -v /restore/data:/data \
  ghcr.io/aurimasniekis/cirrus:<version> \
  create-admin -username restore-check
unset password
```

Start the copy. The external URL must be the address you open, or
signing in fails with `403 csrf_failed`:

```sh
docker run -d --name cirrus-test --network cirrus-test --ip 172.31.250.10 \
  -e CIRRUS_HTTP_EXTERNAL_URL=http://172.31.250.10:8090 \
  -v /restore/data:/data ghcr.io/aurimasniekis/cirrus:<version>
```

After a few seconds, open `http://172.31.250.10:8090` in a browser on
the host and check it as in step 7.
`curl http://172.31.250.10:8090/readyz` answers 200 with the status
`ready`. If the backup has Pulse configured, the copy cannot reach it,
and the status may be `degraded`, still with 200.

Then remove the copy, which holds your data and the master key. Check
first that the original backup and key are still where you keep them:

```sh
docker rm -f cirrus-test
docker network rm cirrus-test
rm -rf /restore/data
```

## Retention

Cirrus deletes old data by itself, as **Settings → Retention** says (see
[configuration](configuration.md#retention)). By default it keeps
observations forever, forecast snapshots for 180 days and ended warnings
for a year. A backup only holds what was still there when it was taken,
so if you need longer history, keep observations longer or keep old
backups.

How long to keep backups is up to you. A daily online copy, kept for a few
weeks, plus the master key stored once in a password manager or secret
store, covers most homes and small installations.

## Without the master key

Cirrus refuses to start on a database whose keys were made with another
master key (`load encryption keys: keyring: keys are not wrapped by this
key wrapper`). There is no way around this.

- **Gone for good:** provider API keys, webhook signing secrets, Pulse
  credentials and two-factor secrets, which are sealed with keys only the
  master key opens.
- **Unusable:** every session, API token, MCP client token and recovery
  code, because they are checked with keyed digests.
- **Not encrypted, but unreachable through Cirrus:** weather history,
  locations, rules and settings are plain SQLite rows. Tools such as
  `sqlite3` can still read them, but Cirrus cannot open the database.

To run Cirrus again without the key, start with an empty data directory
and set it up anew: new provider keys, new webhook secrets (receivers must
be given them), new MCP client tokens, new API tokens.
