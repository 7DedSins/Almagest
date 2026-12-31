# Almagest

> Ptolemy's *Almagest* was a book that catalogued the sky.
> This one is a sky that catalogues your books.

Almagest is a free, self-hosted server for ebooks and audiobooks. You run one
container, point it at the books you already have, and read, listen to or
download them from any device.

It is built to be safe with slow or unreliable storage, such as a NAS share or
a cloud drive. A storage outage never looks like an empty library, and never
costs you your place in a book.

> **Status: early development. There is nothing to install yet.**
> Almagest finds your books, and offers them to apps over an API. In the web page you make
> your account, add your books, look through them and download them. Books cannot be read in the browser yet.

---

## What is planned

| Release | What you can do with it |
|---|---|
| **0.1** preview | Install it with one command, list your library, search, download, and connect e-reader apps through OPDS |
| **0.2** | Read EPUB books in the browser, with your place saved |
| **0.3** | Read PDF files in the browser |
| **0.4** | Listen to audiobooks (M4B, M4A, MP3) in the browser, with your place saved |
| **0.5** | Use WebDAV, S3, SFTP and cloud drives without mounting them first |
| **0.6** | Read MOBI, AZW3, FB2, TXT, HTML, Markdown, DOCX, ODT and RTF, by converting them to EPUB |
| **0.7** | KOReader sync, highlights and notes, search inside books |
| **1.0** | Hardened, documented, with a tested upgrade path |

Of this table, only the list, the search and the download work. A source or format is listed as supported only
once a test proves it.

## Why another book server

Most book servers assume the library is a fast local folder. On a cloud drive
or a sleepy NAS, three things can go wrong:

| Problem | What Almagest is designed to do |
|---|---|
| Scans read too much over a slow link | Scans use folder listings and a few small reads per file |
| Reading waits on the network for every page | A book is copied to a capped local cache once, when first opened, and read from there |
| A dropped mount looks like deleted books | **Failed is not empty. Missing is not deleted.** A failed or sharply smaller listing changes nothing, and your progress and notes survive a file's absence |
| Fear of losing the originals | The library is mounted read-only, and there is no code that writes to it |

## What it will not do

Comics and video are out of scope. Almagest will also not remove DRM, find or
download books for you, or send anything about you to
anyone. It serves files you already have.

## How it fits together

```
your books, read-only                      local disk, NAS, or cloud mount
        │
        ▼
   almagest ──── one container, one SQLite database in /data
        │
        ├── web app             browse, search, read, listen
        ├── OPDS                KOReader and other e-reader apps
        └── REST API            anyone's app

   Everything is in one image. Nothing else to install.
```

## Build it yourself

You need Docker with Compose. No image is published yet, so the first start builds one.
That takes a few minutes.

```sh
git clone https://github.com/7DedSins/Almagest.git
cd Almagest
docker compose up -d
```

Then open <http://localhost:5200>. The page asks for a code first.

### Make your account

The first account needs a code, so that no stranger can be faster than you. Only somebody who
can run commands on your server gets one:

```sh
docker compose exec almagest /almagest setup
```

The code is valid for 1 hour and for one account. Lost it? Run the command again. Open the page,
enter the code, and choose a user name and a password of at least 8 characters.

Then the page asks where your books are. It shows the folders below `/library`, so connect one first:
remove the `#` before the line for your books in `compose.yaml`, put in the path to your books, and run
`docker compose up -d` again. Choose a folder, and Almagest reads the titles and covers while you watch.

An app signs in with a token. This gives one, and then asks who it belongs to:

```powershell
$signIn = @{ username = Read-Host "User name"; password = Read-Host "Password"; label = "My phone" } | ConvertTo-Json
$token = (Invoke-RestMethod http://localhost:5200/api/v1/auth/token -Method Post -ContentType "application/json; charset=utf-8" -Body ([Text.Encoding]::UTF8.GetBytes($signIn))).token
Invoke-RestMethod http://localhost:5200/api/v1/auth/me -Headers @{ Authorization = "Bearer $token" }
```

**For app developers:** [openapi.yaml](server/internal/api/openapi.yaml) describes every address, field and mistake. Your
own server has the file that fits its version at `/api/v1/openapi.yaml`. A test compares it with the
real answers.

| | |
|---|---|
| A browser | is signed out after 30 days without a visit, and after one year in any case |
| An app | stays signed in until you end it |
| A lost phone | end it under Settings, Your devices |
| Other readers | make their accounts under Settings, Readers. They see all libraries, and nothing about the server |
| A forgotten password | `docker compose exec almagest /almagest reset-password` prints a new one and signs all devices out |
| Wrong passwords | after 10 in 15 minutes, that address has to wait. Devices that are signed in do not notice |

Docker on Windows and Mac can show all visitors as one address. Then they share the 10 tries.

### Protect it

Almagest works over plain HTTP. Then everybody on the way, for example in the same Wi-Fi, can read
your password. That is your decision at home. From outside, use a VPN such as Tailscale or
WireGuard, or a reverse proxy with HTTPS, and do not open the port to the internet.

**A reverse proxy must be in the settings.** Otherwise Almagest cannot tell your visitors apart, so it
refuses every request to its API that comes through the proxy. The log then shows the address to enter:

```yaml
server:
  trusted_proxies:
    - 172.18.0.2          # one address, or a range such as 172.18.0.0/16
```

The proxy must send the headers `X-Forwarded-For` and `X-Forwarded-Proto`, as most do by themselves.
`tailscale serve` is a reverse proxy too. The normal Tailscale address of your server needs no setting.
Enter only addresses that nobody but your proxy can use: Almagest believes what they say.

### Libraries in a settings file

The page can make your libraries. With a settings file you can do more: several folders in one library, a
timetable, and rules for cloud drives. Write a file `almagest.yml` beside `compose.yaml`:

```yaml
libraries:
  - id: novels          # short, and never changed later
    name: Novels
    kind: ebooks        # or audiobooks
    folders:
      - /library/Novels
```

In `compose.yaml`, remove the `#` before the lines for your books, for the settings
file and for `ALMAGEST_CONFIG`, and put in the path to your books. Then:

```sh
docker compose up -d
docker compose exec almagest /almagest scan
```

It prints how many files are new, changed or gone. `--files` prints their names too.
Then Almagest opens each new or changed ebook once and reads its title, author and cover.
`--books` prints the titles. It never changes, moves or deletes your files.

A book without its own cover gets the picture `cover.jpg` from its folder, if there is one
(`.jpeg`, `.png`, `.webp` and `.gif` work too). Small copies of all covers are in
`/data/derived`. You may delete that folder: the next scan makes them again.

**A file is missing only when two scans did not find it**, at least 10 minutes apart. When many
files are gone at once, for example because a disk is off, nothing is marked. The command
then says how many are gone and how to confirm it. With two folders or more in a library,
each new one needs an own `id`.

Almagest scans by itself only when you say when:

```yaml
scan: daily 02:00       # or: every 6h
```

The time is UTC unless you set the variable `TZ`, for example to `Europe/Berlin`.

**Cloud and network drives** need one entry more, so that Almagest reads them slowly and
notices when they are not connected:

```yaml
libraries:
  - id: listening
    kind: audiobooks
    folders:
      - path: /library/cloud/Audiobooks
        storage: cloud

storages:
  cloud:
    speed: slow
    type: fuse.rclone   # the kind of storage that must be there (Linux only)
    scan: off           # scan it only by hand
```

Folders on the same drive should name the same storage. This was tested with a pretend slow
storage, not yet with a real cloud drive.

### Download a book

The page of a book has a Download button for each of its files. The first time, Almagest copies the file into
`/data/blobs` and then sends the copy. Later downloads do not touch your storage, so they also work while a
drive is off. A download that stopped can be continued.

The copies take at most 4 GiB, and Almagest keeps 2 GiB free on the disk of `/data`. When there is no more room,
the copy that was used longest ago is deleted first. You can change both in the settings file:

```yaml
cache:
  max_size: 20GiB
  min_free: 5GiB
```

You may delete `/data/blobs` while Almagest is stopped. Books are copied again when somebody asks for them.

### Use an e-reader app

Apps that read OPDS, such as KOReader, can show your library and download books.

1. In Almagest, open Settings, Your devices, and make an app password. It is shown once.
2. In the app, add a catalog with the address `http://<this computer>:5200/opds/v1.2/catalog` (or your HTTPS
   address), your user name and the app password.

An app password opens the catalog and nothing else. Each account makes its own, and each can be ended by itself.
**Over plain HTTP it is sent with every request without protection**, so use HTTPS or a VPN. The catalog has no
search, because the standard puts the searched words in the address, where logs can keep them. Browse by title,
author, series or library instead. This was not yet tried with a real e-reader app.

| To | Run |
|---|---|
| Stop it and keep the data | `docker compose down` |
| Update it | `git pull`, then `docker compose up -d --build` |
| Read its log | `docker compose logs` |

**`docker compose down -v` deletes everything Almagest saved.** Leave out the `-v`.

For a server that runs all day, use the strict file. It has limits on memory and
processors, and only the computer itself can open the page, so put a reverse proxy with
HTTPS or a VPN in front. It takes over the data of the quick start:

```sh
docker compose -f compose.hardened.yaml up -d
```

Keep `-f compose.hardened.yaml` in every later command. A plain `docker compose up`
goes back to the quick start, which every device in your network can open.

### Without Compose

```sh
docker build -t almagest .
docker run --rm -p 5200:8080 -v almagest-data:/data almagest
```

`docker run --rm almagest version` says which Almagest you have. Add it when you
report a problem.

Everything Almagest saves is in `/data`. The `-v almagest-data:/data` part keeps
that folder in a Docker volume, so it survives when the container is replaced.
Without it, the data goes away with the container.

To use a folder of your own, create it first and run Almagest as its owner. On
Linux:

```sh
mkdir data
docker run --rm -p 5200:8080 --user "$(id -u):$(id -g)" -v "$PWD/data:/data" almagest
```

With Compose, create the folder too. Then replace `almagest-data:/data` with `./data:/data`
and set `user:` to your own numbers, for example `"1000:1000"`.

If Almagest cannot use the folder, it stops and says how to fix it.

### Backups

Once a day, Almagest copies its database to `/data/backups` and keeps the newest 7. The database has your
accounts, reading places and what you set by hand. Books are not in it. `backup.keep` in the settings file
changes the number, and `0` turns the daily copy off. To make one now:

```sh
docker compose exec almagest /almagest backup
```

**The copies are on the same disk.** They help against mistakes and a damaged database, not against a dead
disk, so copy them somewhere else too.

To restore one, stop Almagest first:

```sh
docker compose stop
docker compose run --rm almagest restore /data/backups/almagest-20270101T020000.000Z.db
docker compose up -d
```

The database of before is kept beside the new one, with `before-restore` in its name. **A restore ends all
sign-ins and app passwords**, because an old copy would bring back ones that you ended. Passwords stay the same.
A reader that you blocked after the copy was made can sign in again.

### Go back after an upgrade

Before an upgrade changes the database, Almagest saves a copy beside it, for
example `almagest.db.20261227T101530.123Z.before-0001_init.snap`. The time is in
UTC. The newest three copies are kept. A failed upgrade changes nothing, so you
can fix the cause and start again.

To go back, stop Almagest and find the copy you want:

```sh
docker run --rm -v almagest-data:/data alpine ls -l /data/db
```

Then move the current database aside and put the copy in its place. Use the name
you found, and the same user Almagest runs as (65532 unless you chose another):

```sh
docker run --rm --user 65532:65532 -v almagest-data:/data -w /data/db alpine sh -c '
  mkdir replaced && mv almagest.db* replaced/ &&
  cp replaced/almagest.db.20261227T101530.123Z.before-0001_init.snap almagest.db'
```

Start the Almagest version you used before the upgrade. A newer one would upgrade
the database again. Everything saved after the copy was made is only in
`replaced`. Delete that folder when you no longer need it.

### Settings

None are required. A setting can come from an environment variable, or from a
YAML file named by `ALMAGEST_CONFIG`. The variable wins over the file.

| Variable | In the file | Default | Meaning |
|---|---|---|---|
| `ALMAGEST_SERVER_LISTEN` | `server.listen` | `:8080` | Address and port to listen on |
| `ALMAGEST_SERVER_TRUSTED_PROXIES` | `server.trusted_proxies` | none | Your reverse proxies: addresses or ranges. In the variable with commas between them |
| `ALMAGEST_DATA_DIR` | `data.dir` | `/data` | Folder for everything Almagest saves. A full path to a folder that exists |

Only the file can have these:

| In the file | Meaning |
|---|---|
| `libraries` | Your libraries, each with `id`, `kind` and `folders`. `name` is what people see. `text_files: true` also lists `.txt`, `.md` and `.html` |
| `library_roots` | Folders below which you can make libraries in the web page, without this file. Default `/library` |
| `storages` | Cloud and network drives, by name, with `speed` (`slow` or `fast`), `type` and `scan` |
| `scan` | When to scan by itself: `off`, `every 6h` or `daily 02:00`. Default `off` |
| `cache` | Space for copies of books: `max_size` (default `4GiB`) and `min_free` (default `2GiB`) |
| `backup` | `keep`: how many daily copies of the database stay. Default `7`, `0` for none |

A library that you remove from the file is not scanned any more. Nothing about it is deleted.

Libraries can also be made in the web page while Almagest runs. The file wins: what is in it can only be
changed there. A library that you remove in the page is only hidden. The same folder brings it back,
with all its books.

**A program can start a scan**, for example after new books were uploaded. Make a token that can do nothing
else under Settings, Your devices. The program then calls `POST /api/v1/scans` with it.

**New uploads on a cloud drive** often do not show in an rclone mount until rclone reads its list again. The
script [scripts/refresh-then-scan.sh](scripts/refresh-then-scan.sh) does that, waits until the upload is
complete and starts a scan. Run it on the computer with the mount, by hand or from a timer. rclone must run with
its remote control (`--rc`) on an address that only this computer can reach. The settings are explained at the
top of the script.

Almagest does not start with a setting it does not know, so a typing mistake is
not missed.

## Contributing and security

See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).

## Licence

[MIT](LICENSE).
