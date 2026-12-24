# Tossr
> [!CAUTION]
> Vibe-coded slop for now (I have to review the code). It should be fine but keep that in mind if you have any issues please submit them using github issues.

Self-hosted file storage. Keep your files in one place, share them with links, and let people send you files without an account.
- **Files**: folders, tags, previews, thumbnails, search, zip download.
- **Drops**: public upload pages (`/d/name`) with size, type, count and date limits, plus optional webhooks (ntfy, Discord, Slack, Gotify, JSON).
- **Share links**: custom title and message, password, preset or exact expiry, download limit, QR code. Edit settings without changing the URL or resetting downloads. Folder links can also accept uploads.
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

## File tools

Open **File tools** on the Files page to see favorites, pinned folders, recent files, storage usage and the recycle bin. The file and folder menus include the corresponding favorite and pin actions. File descriptions and comments are private to the owner.

- Files and folders deleted through Files or WebDAV stay in the recycle bin for 30 days by default. **Set retention** accepts 1–3650 days or 0 to disable expiry. Hourly cleanup uses the current setting, including for previously deleted items. Recycled files count toward quota until purged.
- Restore returns an item to its original folder or to the root if that folder is gone. Conflicting names receive a suffix. Restore preserves existing tags but does not reactivate deleted share links.
- **Duplicates** compares SHA-256 hashes of equal-sized files in your account. Review each path before recycling a copy. Purge it to reclaim space immediately.
- **Search contents** scans text, Markdown, JSON and XML files for a case-insensitive phrase. Both content search and duplicate detection read encrypted storage on demand, so large libraries can take longer.
- **Largest folders** includes nested files. Administrators can also compare user totals, including recycled files.
- Select multiple items and choose **Bulk rename**. For example, `Trip-{n}{ext}` numbers files from 1 and preserves extensions. Use `{name}` for the original base name. Changes run sequentially and stop on error.
- Choose **Browse ZIP** from a ZIP file’s menu to list entries and download individual files.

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

### Managing shared files

- Open **Share** on a file to see its owner, direct links and access through parent folders. Anyone with a public link can pass it on, so individual visitors cannot be listed.
- Choose **One-time download** under Options for a single transfer. Limited links send the whole file, disable full previews and count a ZIP as one download. An interrupted transfer still uses a slot.
- Edit a file link and search for another file in your library to replace its target. The URL, restrictions and counters stay with that link. Other links and the original file stay unchanged.
- Set a bandwidth limit in KiB/s shared across simultaneous transfers on that server. Blank or zero means unlimited.
- The optional watermark overlays PDF and text previews in the web interface. It can be removed by the viewer and does not change original files.
- Expand a link’s download count in **Shared links** for the past 30 UTC days. Daily totals start when the feature is installed and remain available even with activity logging off. Deleting the link removes its history.

### Restricting shared links

Use Roles to control account features. For a file or folder, choose **Selected accounts only** in the share dialog and enter up to 50 usernames. Recipients can open the link from **Shared with me** after signing in. The owner retains access. Passwords and expiry still apply.

Restrictions apply per link. Check **Shared links** for other links to the same files or parent folders. Existing links remain unchanged. Removing a recipient blocks future requests but cannot recall downloaded copies or cancel upload slots already issued.

### Security and access management

- **Settings → Devices** shows active sessions. Sign out a single device or all other devices. WebDAV app passwords are managed separately.
- A security banner checks every 30 seconds while the app is open. It alerts on three or more recorded failures of one kind for an account within ten minutes. It covers sign-in, WebDAV sign-in, denied share access and incorrect share passwords. Administrators see alerts across accounts. Review **Activity → Security failures** for details.
- **Activity** filters by category, username, target, IP and inclusive local dates. **Export JSON** downloads every matching retained event in the current account or administrator view. Protect exports because they can contain usernames, file names and IP addresses.
- **Administration → Public links** lists active public shares, including password-protected links. Expand a folder to see the files exposed by that link. A file can appear under more than one link.
- **Revoke all public links** asks for confirmation, then permanently removes all public shares, including expired shares, and disables all enabled drops. Re-enabling a drop restores its existing URL. Account-only links, stored files and previously issued upload slots remain intact. Users with sharing permission can create new links afterwards.

### Teams and inherited access

Administrators manage membership in **Administration → Teams**. Enter usernames or @team names when sharing. Direct grants override team membership. Multiple team grants combine. View allows previews, which can expose original bytes even without a download button. Edit permits renaming shared files. Delete moves a file to the owner's bin. Invite viewers adds a view-only account to the same link. Upload requires an upload-enabled folder link. Account roles also constrain changes.

Use **Inherited access** in an item's menu to exclude it and its descendants from parent links. Direct links remain independent. Check the public inventory for other routes to a file.

### Authentication and notifications

Configure an HTTPS public URL before registering a discoverable passkey in Settings. Registration requires the current password and browser support for WebAuthn JSON methods. Trusted devices suppress new-device alerts for 90 days without bypassing MFA. Set up an authenticator before enforcing enrollment in **Administration → Server settings**. Enrollment signs out other sessions. Idle timeout zero disables inactivity expiry.

IP rules accept addresses and CIDRs. Country rules require TOSSR_TRUST_PROXY=true and a proxy that overwrites X-Tossr-Country with a two-letter code from a trusted geolocation source. Prevent direct access to the backend. Missing country headers deny access when a country policy is configured. Ten counted authentication failures from an address trigger a temporary block for the remainder of the ten-minute window. Counters are process-local.

Optional server-wide security notifications use these environment variables. Keep endpoint URLs and credentials secret.

- TOSSR_ALERT_WEBHOOK for JSON and TOSSR_ALERT_DISCORD for a Discord webhook.
- TOSSR_ALERT_TO, TOSSR_SMTP_ADDR (host:465, implicit TLS), TOSSR_SMTP_FROM and optionally TOSSR_SMTP_USER and TOSSR_SMTP_PASSWORD for mail.

Delivery is best effort. The bell lists recent account events. Read state and language are local to the browser. Ctrl+K or Cmd+K opens navigation and the English/Polish language selector. Polish covers navigation and common file actions. Install the app from a supported browser over HTTPS. Offline file access is disabled.

### Transfers

Settings → Upload recovery opts into saving pending signed-in uploads, including original file data and upload tokens, in IndexedDB. Reopen the app with the same account and browser profile to resume. Browser storage limits, clearing site data or expired upload slots can prevent recovery. Public uploads use the existing in-page retry flow. Parallel transfer limits are per client IP. The hourly cleanup task expires inactive slots after 168 hours by default. Image thumbnails are queued in the background.

### Public upload scanning

Set `TOSSR_CLAMAV=clamd:3310` to scan Drops and writable share uploads before publishing. Use a private network because clamd receives plaintext. Match its stream and scan limits to your upload limits. Scanner errors block completion. Leave unset to disable.

### Quick Send

Drop files on /send to copy a direct download link. One-time links are consumed by the first GET, including link scanners. Files remain in Files until hourly cleanup, even if renamed or moved. Links expire after one or 24 hours from upload start.

### Devices

Open Devices on both browsers. Deliveries use one-hour, single-download transfers through the server. Clipboard text arrives as clipboard.txt. The QR link grants receive-only access for ten minutes to anyone who scans it. Keep the receiver page open.

### Drop review

Set a display brand and choose tags for incoming files. Senders can save a private receipt link after upload. Approving or rejecting a completed submission updates its receipt and keeps the files. Use Delete with files to remove them.
