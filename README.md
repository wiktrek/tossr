# tossr

Self-hosted file storage. Keep your files in one place, share them with links, and let people send you files without an account.

- **Files**: folders, previews, thumbnails, search, zip download.
- **Drops**: public upload pages (`/d/name`) with size, type, count and date limits, plus optional webhooks (ntfy, Discord, Slack, Gotify, JSON).
- **Share links**: password, expiry, download limit, QR code. Folder links can also accept uploads.
- **WebDAV**, **roles and quotas**, **two-factor sign-in**, **single sign-on** (OpenID Connect), **activity log**.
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

## Signing in on another device

To sign in on a TV, a shared computer or a new laptop without typing your password there, open **Settings → Devices → Sign in on another device** where you're already signed in. It shows a code and a QR code. On the other device, choose **Use a code from another device** on the login page and enter the code, or scan the QR code. A code works once, for five minutes, and closing the dialog cancels it. It doesn't ask for a two-factor code, because the device that made it already did.

## Single sign-on

Under **Administration → Single sign-on** you can add OpenID Connect providers such as Google, Microsoft Entra ID, Authentik, Keycloak or Authelia. Each one becomes a "Continue with …" button on the login page.

1. Register tossr at the provider as a web application with the redirect address shown for it, `https://your-domain/api/sso/<id>/callback`. Set `TOSSR_BASE_URL` (or the public URL in server settings) so this address is stable.
2. Enter the issuer URL, client ID and client secret. tossr reads the rest from `<issuer>/.well-known/openid-configuration`. For Microsoft, use your tenant's issuer (`https://login.microsoftonline.com/<tenant-id>/v2.0`), not `common`.
3. Choose who gets in:
   - **Create an account on first sign-in** gives new people an account with the default role and quota. Without it, only people who already linked the provider can use it.
   - **Allowed email domains** limits sign-in to verified addresses in those domains.
   - **Sign in to the existing account with the same verified email** links accounts automatically. Only use it with providers that verify addresses.

People with an account link a provider under **Settings → Single sign-on**. Accounts created through single sign-on have no password until their owner sets one. You can also turn off password sign-in for everyone except administrators, who keep it in case the provider is down. Two-factor codes set up in tossr are not asked for when signing in with a provider; the provider handles that step.

## Backups

Under **Administration → Backups** you can:

- turn on automatic backups (daily or weekly, at a chosen hour), with either the database only or the database and all files. The oldest are deleted once there are more than you want to keep,
- start a backup right away, then download or delete saved backups,
- download a fresh backup straight to your computer without keeping a copy on the server.

Backups are saved in `TOSSR_BACKUP_DIR`. By default that is inside the data folder, so a disk failure would also take the backups. Point it at another disk or a NAS, or download backups regularly. The encryption key is never included in a backup (see above). A failed backup shows up under **Administration → Security**.

## Uploads from other people

Drops and folder links that accept uploads have a **Privacy** section where you can:

- remove location and camera details from JPEG, PNG and WebP photos,
- replace file names with random ones,
- skip recording the sender's IP address and device.

Other formats (PDF, Office, video, HEIC) are stored unchanged. Uploads over WebDAV are never modified.

Give public upload pages a password, size limit or closing date. Without one, anyone who has the link can fill your disk.

## Security checklist

tossr checks its own setup under **Administration → Security**.

- Use HTTPS when it's reachable from the internet (`TOSSR_DOMAIN` handles this).
- Turn on two-factor sign-in for admins.
- Set `TOSSR_TRUST_PROXY=true` only when tossr runs behind a proxy, and don't expose its port directly.
- If you enable sign-up, set a default quota.
- Drop webhooks can't reach `localhost`, private networks or cloud metadata addresses unless you set `TOSSR_WEBHOOK_ALLOW_PRIVATE=true`.
- Behind a proxy, tossr takes the visitor's address from the last `X-Forwarded-For` entry, the one your proxy adds. Earlier entries can be forged.

File contents are encrypted on disk, but names, sizes and account details in the database are not.

## WebDAV

Create an app password under **Settings → WebDAV**, then connect to `https://your-server/dav/` with your username and that password. This works with Finder, Windows Explorer (HTTPS only), Linux file managers (`davs://`), rclone and most phone file managers.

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
