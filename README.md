# Tossr
> [!CAUTION]
> Vibe-coded slop for now (I have to review the code). It should be fine but keep that in mind if you have any issues please submit them using github issues.

Self-hosted file storage. Keep your files in one place, share them with links, and let people send you files without an account.
- **Files**: folders, tags, previews, thumbnails, search, zip download.
- **Drops**: public upload pages (`/d/name`) with size, type, count and date limits, plus optional webhooks (ntfy, Discord, Slack, Gotify, JSON).
- **Share links**: password, expiry, download limit, QR code. Folder links can also accept uploads.
- **Sign-in**: two-factor codes, single sign-on (OpenID Connect), and one-time codes to sign in on another device.
- **WebDAV**, **roles and quotas**, **backups**, **activity log**.
- **Encrypted at rest** (AES-256-GCM). It runs as a single binary with SQLite and needs no other services.

## Run it

```sh
docker compose up -d
```

Open http://localhost:8080 and create the admin account.

Settings go in a `.env` file next to `docker-compose.yml`: run `cp .env.example .env` and uncomment what you need. Without one, the defaults are used.

**On a public server:** point a domain at it and open ports 80 and 443, then:

1. In `.env`, set `TOSSR_DOMAIN` to your domain.
2. In `docker-compose.yml`, change the port mapping `8080:8080` to `80:80` and `443:443`.
3. Run `docker compose run --rm tossr key`, paste the output into `TOSSR_ENCRYPTION_KEY` in `.env`, and keep a copy somewhere safe.

tossr gets and renews its HTTPS certificate automatically.

**Without Docker** (needs Go 1.27+ and Node 22+):

```sh
make build                              # builds the web UI, then the binary
./tossr                                 # http://localhost:8080
TOSSR_DOMAIN=files.example.com ./tossr  # public server with automatic HTTPS
```

There is a systemd unit in [`contrib/tossr.service`](contrib/tossr.service). If you already run a reverse proxy, use [`contrib/Caddyfile`](contrib/Caddyfile) and set `TOSSR_TRUST_PROXY=true`.

## Configuration

Environment variables. Most of these can also be changed later under **Administration → Server settings**.

| Variable | Default | |
|---|---|---|
| `TOSSR_DOMAIN` | | Domain for automatic HTTPS |
| `TOSSR_ADDR` | `:8080` | Listen address |
| `TOSSR_DATA` | `./data` | Database and keys (local disk) |
| `TOSSR_STORAGE` | `TOSSR_DATA` | Where file contents go, e.g. a NAS mount |
| `TOSSR_BACKUP_DIR` | `TOSSR_DATA/backups` | Where automatic backups are saved; ideally another disk |
| `TOSSR_ENCRYPTION_KEY` / `_FILE` | generated | Encryption key (`tossr key` makes one) |
| `TOSSR_BASE_URL` | browser address | Public URL used in links |
| `TOSSR_TRUST_PROXY` | `false` | `true` only behind a reverse proxy |
| `TOSSR_TLS_CERT`, `TOSSR_TLS_KEY` | | Use your own certificate |
| `TOSSR_SECURE_COOKIE` | `false` | Force secure cookies |
| `TOSSR_SIGNUP` | `false` | Let anyone create an account |
| `TOSSR_DEFAULT_QUOTA` | `0` | Storage limit for new users, e.g. `20GB` |
| `TOSSR_MAX_FILE_SIZE` | `0` | Largest allowed file (`0` = no limit) |
| `TOSSR_CHUNK_SIZE` | `8MB` | Upload chunk size; keep it below your proxy's limit |
| `TOSSR_APP_NAME` | `tossr` | Name shown in the interface, page titles, 2FA apps and notifications |
| `TOSSR_WEBHOOK_ALLOW_PRIVATE` | `false` | Let drop webhooks reach this machine and the local network (e.g. a LAN ntfy) |

> **Back up the encryption key.** Without it your files can't be decrypted. If you don't set one, tossr creates `data/master.key`. It's safer to pass the key through the environment so it isn't stored next to the data.

**NAS:** mount the share and point `TOSSR_STORAGE` at it. If the share goes away, uploads pause until it's back. [`docker-compose.yml`](docker-compose.yml) has NFS and SMB examples.

## Single sign-on

Add providers under **Administration → Single sign-on**. A few things the form can't tell you:

- Set `TOSSR_BASE_URL` (or the public URL in server settings), so the redirect address you register at the provider doesn't change.
- For Microsoft, use your tenant's issuer, `https://login.microsoftonline.com/<tenant-id>/v2.0`, not `common`.
- Signing in through a provider skips two-factor codes set up in tossr; the provider handles that step.

## Backups

Set them up under **Administration → Backups**. They are saved in `TOSSR_BACKUP_DIR`, which is inside the data folder by default, so a disk failure takes the backups too: point it at another disk or download backups regularly. The encryption key is never included.

## Security checklist

tossr checks its own setup under **Administration → Security**.

- Use HTTPS when it's reachable from the internet (`TOSSR_DOMAIN` handles this).
- Turn on two-factor sign-in for admins.
- Set `TOSSR_TRUST_PROXY=true` only when tossr runs behind a proxy, and don't expose its port directly.
- If you enable sign-up, set a default quota.
- Give public upload pages a password, size limit or closing date; otherwise anyone with the link can fill your disk.
- Drop webhooks can't reach `localhost`, private networks or cloud metadata addresses unless you set `TOSSR_WEBHOOK_ALLOW_PRIVATE=true`.
- Behind a proxy, tossr takes the visitor's address from the last `X-Forwarded-For` entry, the one your proxy adds. Earlier entries can be forged.

File contents are encrypted on disk, but names, sizes and account details in the database are not.

## Command line

In Docker, prefix each command with `docker compose exec tossr /tossr`.

```sh
tossr user list | add NAME [--admin] | passwd NAME | admin NAME on|off
tossr user role NAME ROLE | 2fa-off NAME | enable|disable NAME
tossr key                          # new encryption key
tossr backup backup.db             # database only (safe while running)
tossr backup --full backup.tar     # database and files; the key is NOT included
tossr verify [--quick]             # check that stored files are intact
```

Restoring a backup (stop tossr first). Backups made from the admin page have the same format.

```sh
rm -f data/tossr.db-wal data/tossr.db-shm && cp backup.db data/tossr.db   # database only
tar xf backup.tar -C /srv/tossr                  # creates data/ and storage/
cp master.key /srv/tossr/data/                   # skip if you use TOSSR_ENCRYPTION_KEY
TOSSR_DATA=/srv/tossr/data TOSSR_STORAGE=/srv/tossr/storage tossr
```

## Developing

```
cmd/tossr/            entry point
internal/server/      HTTP API, WebDAV, background jobs and the command line
internal/database/    SQLite schema and migrations
internal/encryption/  encryption at rest (AES-256-GCM in 64 KiB segments)
internal/oidc/        single sign-on (OpenID Connect)
internal/imaging/     photo metadata removal, EXIF orientation
internal/webhook/     drop notifications (ntfy, Discord, Slack, Gotify, JSON)
internal/totp/        two-factor codes
internal/size/        "1.5 GB" parsing and formatting
internal/sysinfo/     disk space and filesystem type
web/                  the React UI, embedded into the binary
```

`make test` runs the Go tests and type-checks the UI.

The UI in [`web/`](web/) is React + TypeScript, built with Vite, and uses shadcn/ui components. `make build` embeds the result into the binary.

```sh
./tossr &          # API on :8080
make web-dev       # UI with hot reload on :5173, proxying /api to :8080
```

## Versions

The version is in `internal/version/version.go`. Change it with `scripts/set-version.sh X.Y.Z` (add `--tag` to commit and tag it). Admins see a notice when `main` on GitHub has a newer version.

### Public upload scanning

Set `TOSSR_CLAMAV=clamd:3310` to scan Drops and writable share uploads before publishing. Use a private network because clamd receives plaintext. Match its stream and scan limits to your upload limits. Scanner errors block completion. Leave unset to disable.

### Quick Send

Drop files on /send to copy a direct download link. One-time links are consumed by the first GET, including link scanners. Files remain in Files until hourly cleanup, even if renamed or moved. Links expire after one or 24 hours from upload start.

### Devices

Open Devices on both browsers. Deliveries use one-hour, single-download transfers through the server. Clipboard text arrives as clipboard.txt. The QR link grants receive-only access for ten minutes to anyone who scans it. Keep the receiver page open.

### Drop review

Set a display brand and choose tags for incoming files. Senders can save a private receipt link after upload. Approving or rejecting a completed submission updates its receipt and keeps the files. Use Delete with files to remove them.
