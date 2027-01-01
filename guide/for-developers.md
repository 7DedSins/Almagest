# For app developers

[openapi.yaml](../server/internal/api/openapi.yaml) describes every address, field and mistake. Your own server has the file that
fits its version at `/api/v1/openapi.yaml`. In Settings, What the API can do, you can search the addresses and see a curl example for each one.

## Sign in

An app signs in with a token. This gives one, and then asks who it belongs to (PowerShell):

```powershell
$signIn = @{ username = Read-Host "User name"; password = Read-Host "Password"; label = "My phone" } | ConvertTo-Json
$token = (Invoke-RestMethod http://localhost:5200/api/v1/auth/token -Method Post -ContentType "application/json; charset=utf-8" -Body ([Text.Encoding]::UTF8.GetBytes($signIn))).token
Invoke-RestMethod http://localhost:5200/api/v1/auth/me -Headers @{ Authorization = "Bearer $token" }
```

The same in a shell with `curl` and `jq`:

```sh
read -rp "User name: " NAME; read -rsp "Password: " PASS; echo
TOKEN=$(jq -n --arg n "$NAME" --arg p "$PASS" '{username: $n, password: $p, label: "My phone"}' |
  curl -fsS http://localhost:5200/api/v1/auth/token -H 'Content-Type: application/json' --data @- | jq -r .token)
curl -fsS http://localhost:5200/api/v1/auth/me -H "Authorization: Bearer $TOKEN"
```

Never put a token into an address. Almagest does not read it there.

## Start a scan from a program

For example after new books were uploaded. Make an API key with only the Scan right under Settings, API keys. The program then
calls `POST /api/v1/scans` with it. [refresh-then-scan.sh](../scripts/refresh-then-scan.sh) is an example.

## OPDS

The catalog is at `/opds/v1.2/catalog`. It needs an [app password](e-reader-apps.md) with HTTP Basic.

## What can change

Before 1.0, a new version such as 0.2 can change the API. The [changelog](../CHANGELOG.md) says so. Later versions can add fields,
addresses and problem types at any time, so ignore what you do not know.
