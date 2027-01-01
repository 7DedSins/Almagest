# HTTPS and a reverse proxy

Almagest works over plain HTTP. Then everybody on the way, for example in the same Wi-Fi, can read your password. That is your
decision at home. From outside, use a VPN such as Tailscale or WireGuard, or a reverse proxy with HTTPS, and do not open the
port to the internet.

With a VPN alone, you need no setting. The normal Tailscale address of your server works as it is.

## Tell Almagest about the proxy

**A reverse proxy must be in the settings.** Otherwise Almagest cannot tell your visitors apart, so it refuses every request
to its API that comes through the proxy. The log then shows the address to enter. In the [settings file](settings.md):

```yaml
server:
  trusted_proxies:
    - 172.18.0.2          # one address, or a range such as 172.18.0.0/16
```

Or without a settings file, in `compose.yaml`:

```yaml
    environment:
      ALMAGEST_SERVER_TRUSTED_PROXIES: 172.18.0.2
```

Enter only addresses that nobody but your proxy can use: Almagest believes what they say.

The proxy must send the headers `X-Forwarded-For` and `X-Forwarded-Proto`, as most do by themselves. `tailscale serve` is a
reverse proxy too.

## What the proxy must let through

- Almagest needs a name of its own, such as `books.example.org`. An address with a folder, such as `example.org/books`, does
  not work yet.
- Live news from the server come over one long answer, at `/api/v1/events`. The proxy must pass it on at once and must not
  end it after a minute of silence. nginx is told so by Almagest itself.

Caddy needs only this:

```text
books.example.org {
	reverse_proxy 127.0.0.1:5200
}
```

The rules above are tested with a small proxy made for the tests. Caddy, nginx and Traefik were not tried yet.
