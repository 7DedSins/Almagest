# Settings

None are required. Make libraries in Settings, Libraries and folders. Choose Folders to sort by where you put the books, or What the books say to use the series saved inside them. With a settings file you can do more: several folders in one library, a
timetable, and rules for cloud drives.

## The settings file

Write a file `almagest.yml` beside `compose.yaml`:

```yaml
libraries:
  - id: novels          # short, and never changed later
    name: Novels
    kind: ebooks        # or audiobooks
    folders:
      - /library/Novels
```

In `compose.yaml`, remove the `#` before the line for the settings file and before the two lines with `ALMAGEST_CONFIG`. Then run
`docker compose up -d`.

Almagest does not start with a setting it does not know, so a typing mistake is not missed. The log says which one it is.

## All settings

A setting can come from an environment variable, or from the file. The variable wins.

| Variable | In the file | Default | Meaning |
|---|---|---|---|
| `ALMAGEST_CONFIG` | | none | The full path of the settings file |
| `ALMAGEST_SERVER_LISTEN` | `server.listen` | `:8080` | Address and port to listen on |
| `ALMAGEST_SERVER_TRUSTED_PROXIES` | `server.trusted_proxies` | none | [Your reverse proxies](reverse-proxy.md): addresses or ranges. In the variable with commas between them |
| `ALMAGEST_DATA_DIR` | `data.dir` | `/data` | Folder for everything Almagest saves. A full path to a folder that exists |

Only the file can have these:

| In the file | Meaning |
|---|---|
| `libraries` | Your libraries, each with `id`, `kind` and `folders`. `name` is what people see. `text_files: true` also lists `.txt`, `.md` and `.html`. `sort_by: books` sorts by the series written inside the books. Without it, the folders are the series |
| `library_roots` | Folders below which you can make libraries in the web page, without this file. Default `/library` |
| `storages` | [Cloud and network drives](cloud-drives.md), by name, with `speed` (`slow` or `fast`), `type` and `scan` |
| `scan` | When to scan by itself: `off`, `every 6h` or `daily 02:00`. Default `off` |
| `cache` | Space for [copies of books](e-reader-apps.md): `max_size` (default `4GiB`) and `min_free` (default `2GiB`) |
| `backup` | `keep`: how many [daily copies of the database](backup-and-update.md) stay. Default `7`, `0` for none |

## Scans

**Almagest scans by itself only when you say when:**

```yaml
scan: daily 02:00       # or: every 6h
```

The time is UTC unless you set the variable `TZ`, for example to `Europe/Berlin`.

You can start a scan in the page under Settings, Scans, or with a command:

```sh
docker compose exec almagest /almagest scan
```

It prints how many files are new, changed or gone. `--files` prints their names too. Then Almagest opens each new or changed ebook
once and reads its title, author and cover. `--books` prints the titles. It never changes, moves or deletes your files.

A book without its own cover gets the picture `cover.jpg` from its folder, if there is one (`.jpeg`, `.png`, `.webp` and `.gif`
work too).

**A file is missing only when two scans did not find it**, at least 10 minutes apart. When many files are gone at once, for example
because a disk is off, nothing is marked. The command then says how many are gone and how to confirm it.

## Libraries in the file and in the page

The file wins: what is in it can only be changed there. A library that you remove from the file is not scanned any more, and nothing
about it is deleted. A library that you remove in the page is only hidden. The same folder brings it back, with all its books.

With two folders or more in a library, each new one needs an own `id`:

```yaml
    folders:
      - /library/Novels
      - id: more
        path: /library/More
```
