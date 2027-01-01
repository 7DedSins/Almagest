# Common problems

Look at the log first. It says what is wrong, and mostly how to fix it: `docker compose logs --tail 50`

| You see | Why | What to do |
|---|---|---|
| Docker says `denied` when it gets the image | This computer has an old or limited sign-in for `ghcr.io`. The image is public and needs none | `docker logout ghcr.io`, unless another image needs that sign-in |
| Almagest does not start, and the log says `cannot write to /data` | The data folder belongs to somebody else | Set `user:` to the owner of the folder, see [Install](install.md#your-data-in-a-folder-of-your-own) |
| It does not start, and the log names a setting | A typing mistake in `almagest.yml` | Compare it with [all settings](settings.md#all-settings) |
| It does not start, and the log says `upgraded by a newer Almagest` | The image is older than the one you had | Use the newer one again, or [go back](backup-and-update.md#go-back-to-an-older-version) |
| The first account can only be made from your own network | The page was opened from an internet address, or through a proxy that does not say who the visitor is | Open `http://<address of the computer>:5200` at home or through a VPN. For a proxy, see [Reverse proxy](reverse-proxy.md) |
| There is no folder to choose | No books are connected | Remove the `#` before the line with your books in the Compose file, then `docker compose up -d` |
| The folder is there but empty | Docker made a new empty folder, because the path has a mistake | Correct the path in the Compose file |
| A folder cannot be read | The user of the container may not | Let others read the books, or set `user:` |
| New books do not show | Almagest scans only when you say so | Start a scan in Settings, Scans, or set [a timetable](settings.md#scans) |
| New books on a cloud drive do not show, also after a scan | rclone remembers an old list | See [New uploads](cloud-drives.md#new-uploads) |
| A notice says that the storage cannot be reached | The drive is off, or not connected | Your books are safe. Connect the drive, and the notice goes |
| Many files are gone, and the scan asks you | The list is much shorter than last time | Look whether the drive shows all folders. Confirm only when you really removed the files |
| Every request fails behind your proxy | The proxy is not in the settings | See [the proxy rule](reverse-proxy.md#tell-almagest-about-the-proxy) |
| Too many wrong passwords | 10 in 15 minutes | Wait, or use `docker compose exec almagest /almagest reset-password` |
| A book has only its file name as title | Titles come from inside EPUB and PDF files. Some have none, and other formats are not read yet | Nothing yet. You can set the series by hand |
| A book is listed as damaged or locked | It has DRM, or the file is broken | Almagest does not remove DRM |

Nothing fits? [Tell us](https://github.com/7DedSins/Almagest/issues/new/choose), with the version and the log. Everybody can read it, so
leave out names and addresses.
