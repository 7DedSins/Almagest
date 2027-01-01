# Install

You need Docker with Compose. Almagest itself is a download of about 13 MB. It runs on amd64 (most computers) and arm64 (a
Raspberry Pi 4 or newer with a 64-bit system, and similar boards).

**Version 0.1.0 is not published yet.** Until then, use the [trial version in the README](../README.md#install). The commands on this page work from 0.1.0 on.

## The quick way

Make a folder for the file `compose.yaml`, and get the file from the newest release:

```sh
mkdir almagest
cd almagest
curl -fLO https://github.com/7DedSins/Almagest/releases/latest/download/compose.yaml
```

On Windows, write `curl.exe` in place of `curl`.

Open `compose.yaml` in an editor. Remove the `#` before the line for your books, and put in the path to your books:

```yaml
      - /path/to/your/books:/library:ro
```

`:ro` means that Almagest can only read them. Then start it:

```sh
docker compose up -d
```

Open <http://localhost:5200>, or `http://<address of the computer>:5200` from another device.

## Make your account

Choose a user name and a password of at least 8 characters. The email is optional: Almagest sends no mail, and only you see it.

The first account owns the server, so make it right after the first start. The page for it works only from your own network, from
the computer itself and through a VPN such as Tailscale. Somebody on the internet cannot use it. Docker Desktop is an exception: it
can show every visitor as an address at home. So make your account before you open the port to the internet.

Then the page asks where your books are. It shows the folders below `/library`. Choose one, and Almagest reads the titles and
covers while you watch.

## A server that runs all day

Use the strict file. It has limits on memory and processors, and only the computer itself can open the page, so put
[a reverse proxy with HTTPS or a VPN](reverse-proxy.md) in front.

```sh
curl -fLO https://github.com/7DedSins/Almagest/releases/latest/download/compose.hardened.yaml
docker compose -f compose.hardened.yaml up -d
```

It takes over the data of the quick way. Enter your books in this file too. Keep `-f compose.hardened.yaml` in every later
command. A plain `docker compose up` goes back to the quick way, which every device in your network can open.

## Everyday commands

| To | Run |
|---|---|
| Stop it and keep the data | `docker compose down` |
| [Update it](backup-and-update.md) | `docker compose pull`, then `docker compose up -d` |
| Read its log | `docker compose logs` |
| See the version | `docker compose exec almagest /almagest version` |

**`docker compose down -v` deletes everything Almagest saved.** Leave out the `-v`.

## Your data in a folder of your own

Everything Almagest saves is in `/data`, in a Docker volume with the name `almagest-data`. To use a folder instead, create it
first. In `compose.yaml`, replace `almagest-data:/data` with `./data:/data`, and set `user:` to the numbers of the folder's
owner, for example `user: "1000:1000"`. On Linux, `id` prints your own numbers.

If Almagest cannot use the folder, it stops and says how to fix it. Use a folder on a disk of the same computer. A database
on a network or cloud drive can break.

## On a NAS

Almagest was not tried on a NAS yet. If you do, [tell us how it went](https://github.com/7DedSins/Almagest/issues/new/choose).

Any NAS that can run Docker Compose files should do, for example with Container Manager on Synology or Compose Manager on Unraid. Two
things differ from a computer:

- Paths are written in full, for example `/volume1/books:/library:ro`.
- Shared folders often belong to one user only. Almagest must be allowed to read the books. Set `user:` to a user who may, and use
  a data folder that belongs to the same user.

Almagest has no `PUID` and `PGID`. Docker's own `user:` does the same.

## On Windows and Mac

Docker Desktop works. Write a Windows path with `/`, and in quotation marks when it has a space in it: `- "D:/My Books:/library:ro"`.

Docker Desktop can show all visitors as one address. Then they share the 10 tries for a wrong password.

## Without Compose

```sh
docker run -d --name almagest -p 5200:8080 -v almagest-data:/data -v /path/to/your/books:/library:ro ghcr.io/7dedsins/almagest:0.1
```

Without the part `-v almagest-data:/data`, the data goes away with the container.

## Which version?

| Name of the image | What you get |
|---|---|
| `0.1` | The newest repair of 0.1. This is in the Compose files |
| `0.1.0` | Exactly this version, for ever |
| `latest` | The newest version, also when it changes how things work |

Each image has a proof that GitHub built it from this repository. With [GitHub's program](https://cli.github.com), you can check it:

```sh
gh attestation verify oci://ghcr.io/7dedsins/almagest:0.1 --repo 7DedSins/Almagest
```

## Build it yourself

```sh
git clone https://github.com/7DedSins/Almagest.git
cd Almagest
docker build -t almagest .
```

Then write `image: almagest` in the Compose file.
