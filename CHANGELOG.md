# Changelog

What changes for people who run Almagest, newest first. A version starts with a line such
as `## 0.1.0 - 2027-01-31`.

## Unreleased

Almagest is in early development. It finds your ebooks, shows them in the web page and lets you
download them. EPUB and KEPUB books can be read in the browser.

### Added

- **Your place on every device.** The web reader saves where you stopped, lets you choose when another device has a newer place, and resumes from the home or book page.

- **Read EPUB books in the browser.** Open an EPUB or KEPUB from its book page, and choose the paper, letters and how to turn pages.

- Settings are grouped into pages, with API keys and a searchable list of API addresses. Owners can see problems with books, check disk use, clear copies and make backups from the browser.

- **Download books.** The page of a book has a Download button for each file, in every listed ebook format. A
  book is copied into `/data` once and checked. After that it also downloads while its storage is off. A broken
  copy never arrives as a whole book. The new setting `cache` says how much room the copies may take.
- **E-reader apps** can browse and download your library through OPDS, at `/opds/v1.2/catalog`. They sign in with an
  app password that you make under Settings, E-reader apps. It opens the catalog and nothing else. There is no search
  in the catalog, so that searched words never stand in an address.
- **Reading places for apps.** An app can save where a person is in a book, the status and a favourite, over the
  API. When another device saved a newer place, nothing is overwritten and the app is told. The web page shows saved places and reading status.
- **Daily backups** of the database in `/data/backups`, the newest 7. `almagest backup` makes one at once, and
  `almagest restore` brings one back while the server is stopped. A restore ends all sign-ins and app passwords.
- **Going back to an older version is safe.** Almagest does not start with a database that a newer version has upgraded. It
  changes nothing and says how to go back: `almagest restore` with the copy from before the upgrade.
- Settings show which version runs, and the licences of everything inside Almagest.
- A script for cloud drives: `scripts/refresh-then-scan.sh` makes new uploads show up and starts a scan.
- The web page leads you through the first start: your account, then the folder
  with your books, and the first scan while you watch. It works on a phone, on a tablet, with the keyboard
  only, and with large text.
- The library looks like a night sky: stars that move slowly, covers joined by a line like a constellation, and
  your newest book in the middle of the home page. It stands still when your device asks for less motion, and the
  theme Paper has no sky. A book without a picture gets a small drawn cover of its own.
- Your library is sorted like your folders. A folder with books is a series, and a folder of folders is a shelf.
  Three views show folders, series or single books. When a storage is off, you still see the books, and a notice
  says why the list may be old.
- A page for each book, author and series, and a search that answers while you type. Its words are never in an address
  or in a log.
- You can set the series of a book by hand, also for PDF and MOBI files. A scan does not change it again, and your
  files stay as they are.
- Accounts for other readers. Almagest makes the password and shows it once. A reader sees all libraries and nothing
  about the server. You can block a reader and undo it, with all places in the books kept, or delete the account.
- Pages for your libraries, scans, devices and password. When many files are gone at once, the page asks you before
  anything changes.
- Four themes: dark blue, black, light, or like your device.
- One image for amd64 and arm64. It runs as a normal user, never as root.
- `docker compose up -d` starts it. `compose.hardened.yaml` is a stricter way, for a server
  that runs all day.
- Everything it saves is in `/data`. Before an upgrade changes the database, a copy is saved
  beside it, and the newest three are kept.
- A wrong setting, or a data folder it cannot use, stops the start with a message that says
  how to fix it.
- `almagest version` says which build you run.
- `almagest scan` lists the ebooks and audiobooks in your folders. The settings file says which
  folders belong to which library.
- Almagest can scan by itself, every few hours or once a day. Without a time in the settings, it
  does not.
- A scan opens each new ebook once and names the ones that are damaged. When you stop it, the next
  scan goes on from there.
- Titles, authors and series come from inside EPUB files. `almagest scan --books` prints them. A
  book that a shop has locked is listed with its title and the reason why it cannot be opened.
- The number of pages, the title and the author come from inside PDF files. Titles such as
  "Microsoft Word - final3.doc" are left out, and the file name stays.
- Covers come from inside EPUB files, or from a picture such as `cover.jpg` in the folder of the
  book. Small copies are saved in `/data/derived`.
- A renamed or moved ebook keeps its book, with your place in it. A renamed folder does too.
- Your account: you choose a user name and a password on the first visit, without a command. That page works
  only from your own network or a VPN. The password is saved as an Argon2id hash.
- Browsers and apps can sign in, and you can end each device. An API key lets a program look, read or
  start scans, with an end if you want one. After 10 wrong passwords in 15 minutes, an address has to wait.
- `almagest reset-password` gives you a new password when you forgot yours.
- Apps can ask for your libraries, books, authors, series and covers, and search in them. Every list says
  whether its storage can be reached, so a drive that is off never looks like an empty shelf.
- Libraries can be made, renamed and removed over the API, from folders below `/library`. A cloud or
  network drive is noticed by itself on Linux. Libraries from the settings file are changed only there.
- Scans can be started, watched and stopped over the API. When many files are gone at once, you see how
  many before you say that they are really gone.
- Live events tell an app at once when a scan moves on or the library changes, also after a scan with the
  command.
- An API reference (OpenAPI) for people who build apps, at `/api/v1/openapi.yaml`.
- Everything under `/api` needs an account. A reverse proxy must be named in the setting
  `server.trusted_proxies`.
- A disk or cloud drive that is off never empties your library. A file is missing only after
  two scans, and when many are gone at once, you are asked first.
