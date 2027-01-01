# Almagest

> Ptolemy's *Almagest* was a book that catalogued the sky.
> This one is a sky that catalogues your books.

Almagest is a free, self-hosted server for ebooks and audiobooks. You run one
container, point it at the books you already have, and read, listen to or
download them from any device.

It is built to be safe with slow or unreliable storage, such as a NAS share or
a cloud drive. A storage outage never looks like an empty library, and never
costs you your place in a book.

> **Status: a preview.** Almagest finds your books, shows them in the browser, lets you download them and offers them to
> e-reader apps. **Books cannot be read in the browser yet.** That comes with 0.2.

---

## Install

> **Version 0.1.0 is not published yet**, so the commands below do not work today. There is a trial version:
>
> ```sh
> docker run -d --name almagest -p 5200:8080 -v almagest-data:/data -v /path/to/your/books:/library:ro ghcr.io/7dedsins/almagest:0.1.0-rc.1
> docker exec almagest /almagest setup
> ```

You need Docker. This gets the file `compose.yaml` and starts Almagest:

```sh
mkdir almagest
cd almagest
curl -fLO https://github.com/7DedSins/Almagest/releases/latest/download/compose.yaml
docker compose up -d
```

Open <http://localhost:5200> and make your account. Do this before you let anybody else reach the server:
the first visitor from your own network becomes its owner.

Your books come next: in `compose.yaml`, remove the `#` before the line for your books, put in the path to them, and run
`docker compose up -d` again. Then choose the folder in the page.

On Windows, write `curl.exe` in place of `curl`. A server that runs all day, a NAS, HTTPS and everything else is in **[the guide](guide/README.md)**.

## What works today

- Your library with covers, series, authors and search, on a phone, a tablet and a computer
- Downloads of every listed ebook format. Titles, authors and covers come from inside EPUB and PDF files
- KOReader and other e-reader apps through OPDS (not yet tried with a real app)
- Accounts for other readers
- Cloud drives and a NAS. A drive that is off never makes books disappear
- Daily backups, and a copy before each upgrade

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

A source or format is listed as supported only once a test proves it.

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

## Contributing and security

See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).

## Licence

[MIT](LICENSE). Almagest contains the work of other people. Their licences are in the page under Settings, About.
