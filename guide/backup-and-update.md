# Backups and updates

## Update

```sh
docker compose pull
docker compose up -d
```

`0.1` in the Compose file stays with the repairs of version 0.1. For the next version, read its
[notes](https://github.com/7DedSins/Almagest/releases) first and then change the number, for example to `0.2`.

Before an upgrade changes the database, Almagest saves a copy beside it, for example
`almagest.db.20261227T101530.123Z.before-0001_init.snap`. The time is in UTC. The newest three copies are kept. A failed upgrade
changes nothing, so you can fix the cause and start again.

## Go back to an older version

An older Almagest does not start with a database that a newer one has upgraded. It says so in the log and changes nothing. Write
the older version into the Compose file, and find the copy from before the upgrade:

```sh
docker compose stop
docker run --rm -v almagest-data:/data alpine ls -l /data/db
docker compose run --rm almagest restore /data/db/almagest.db.20261227T101530.123Z.before-0001_init.snap
docker compose up -d
```

The newer database is kept beside it, with `before-restore` in its name. Everything saved after the copy was made is only in
there. Delete it when you no longer need it.

## Backups

Once a day, Almagest copies its database to `/data/backups` and keeps the newest 7. The database has your accounts, reading
places and what you set by hand. Books are not in it. `backup.keep` in the [settings file](settings.md) changes the number,
and `0` turns the daily copy off. To make one now, open Settings, Backups, or run:

```sh
docker compose exec almagest /almagest backup
```

**The copies are on the same disk.** They help against mistakes and a damaged database, not against a dead disk, so copy them
somewhere else too:

```sh
docker compose cp almagest:/data/backups ./almagest-backups
```

Do not copy the file `almagest.db` itself while Almagest runs. Such a copy can be broken.

## Restore a backup

Stop Almagest first:

```sh
docker compose stop
docker compose run --rm almagest restore /data/backups/almagest-20270101T020000.000Z.db
docker compose up -d
```

The database of before is kept beside the new one, with `before-restore` in its name.

**A restore ends all sign-ins and app passwords**, because an old copy would bring back ones that you ended. Passwords stay the
same. A reader that you blocked after the copy was made can sign in again.

## What is in /data

| Folder | What it is | May you delete it? |
|---|---|---|
| `db` | The database, and the copies from before upgrades | **No** |
| `backups` | The daily copies | Better not |
| `blobs` | Copies of books that somebody opened | Delete finished copies in Settings, Storage and copies |
| `derived` | Small pictures of the covers | Yes. The next scan makes them again |
