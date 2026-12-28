# Changelog

What changes for people who run Almagest, newest first. A version starts with a line such
as `## 0.1.0 - 2027-01-31`.

## Unreleased

Almagest is in early development. It starts and shows a placeholder page. It cannot list
or open books yet.

### Added

- One image for amd64 and arm64. It runs as a normal user, never as root.
- `docker compose up -d` starts it. `compose.hardened.yaml` is a stricter way, for a server
  that runs all day.
- Everything it saves is in `/data`. Before an upgrade changes the database, a copy is saved
  beside it, and the newest three are kept.
- A wrong setting, or a data folder it cannot use, stops the start with a message that says
  how to fix it.
- `almagest version` says which build you run.
