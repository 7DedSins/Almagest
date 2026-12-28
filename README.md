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
> The server starts and shows a placeholder page. It cannot list or open books.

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

Nothing in this table works yet. A source or format is listed as supported only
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

Then open <http://localhost:5200>. You will see the placeholder page.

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
| `ALMAGEST_DATA_DIR` | `data.dir` | `/data` | Folder for everything Almagest saves. A full path to a folder that exists |

Almagest does not start with a setting it does not know, so a typing mistake is
not missed.

## Contributing and security

See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).

## Licence

[MIT](LICENSE).
