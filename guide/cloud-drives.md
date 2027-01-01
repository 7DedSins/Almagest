# Cloud and network drives

Almagest reads folders. A program such as [rclone](https://rclone.org) makes a cloud drive look like a folder, and your system
does the same for a NAS. Almagest never signs in to your cloud account and never needs its password.

Three rules hold for every storage:

- **A drive that is off never empties your library.** You still see the books, and a notice says why the list may be old.
- **A file is missing only when two scans did not find it**, at least 10 minutes apart. When many files are gone at once,
  nothing is marked until you confirm it.
- **Almagest only reads.** Connect the folder with `:ro`, and nothing can go wrong there either.

This was tested with rclone and a local folder that was cut off in the middle of a scan and of a copy, not yet with a real cloud drive.

## Tell Almagest which drive it is

On Linux, Almagest notices most cloud and network drives by itself when you add a folder in the page. With a
[settings file](settings.md) you say it yourself:

```yaml
libraries:
  - id: novels
    name: Novels
    kind: ebooks
    folders:
      - path: /library/cloud/Novels
        storage: cloud

storages:
  cloud:
    speed: slow
    type: fuse.rclone   # the kind of storage that must be there (Linux only)
    scan: off           # scan it only by hand
```

- `speed: slow` reads one thing at a time.
- `type` is what stops an unconnected drive from looking like an empty folder. This command shows the right word for your
  folder: `findmnt -T /path/to/your/books`, in the column FSTYPE.
- Folders on the same drive should name the same storage.

## Give Almagest the folder above the drive

When rclone starts again, it connects the drive anew. A container that holds the old connection then sees nothing until you
restart it. Connect the folder **above** the drive, and the new connection shows up by itself:

```yaml
    volumes:
      - type: bind
        source: /mnt/rclone        # the drive itself is at /mnt/rclone/cloud
        target: /library
        read_only: true
        bind:
          propagation: rslave
          create_host_path: false
```

Put nothing else into that folder, because Almagest can read all of it.

## Options of rclone that matter

| Option | Why |
|---|---|
| `--read-only` | The connection itself cannot change your files |
| `--allow-other` | Lets the user of the container read. Needs `user_allow_other` in `/etc/fuse.conf` |
| `--vfs-cache-mode full` | Reading parts of a file works properly |
| `--vfs-cache-max-size 5G` | Without a limit, the copies that rclone keeps can fill your disk |
| `--dir-cache-time` | How long rclone remembers its lists. Long is kind to slow drives, and then new books need the step below |
| `--rc --rc-addr 127.0.0.1:5572` | Lets a program on this computer ask rclone to read its lists again |

Use one rclone for one account. Some providers end the sign-in of the first one when a second one comes.

## New uploads

New uploads often do not show until rclone reads its list again. The script
[scripts/refresh-then-scan.sh](../scripts/refresh-then-scan.sh) does that, waits until the upload is complete and starts a scan. Run
it on the computer with the drive, by hand or from a timer. rclone must run with its remote control (`--rc`) on an address that only
this computer can reach. The settings are explained at the top of the script.
