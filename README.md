# tossr

Self-hosted file storage with **drops**: public upload links that let anyone send you files, within limits you set.

- **Files**: folders, drag & drop (including folders), list or grid view with image thumbnails, previews, search, zip download.
- **Drops**: share `https://files.example.com/d/name` and receive files without the sender needing an account. Limits: file size, files per upload, total size, number of uploads, file types, closing date, password, required name/email.
- **Drop notifications**: a webhook per drop fires when someone finishes sending files. ntfy, Discord, Slack and Gotify URLs get a readable message; any other URL gets JSON (`event`, `drop`, `submission`, `files`, `link`). Retried for a few minutes; failures show up in the activity log.
- **Share links**: files or folders, with optional password, expiry and download limit. A folder link can also accept uploads, so people can add files to it without an account (needs the role permission).
- **WebDAV**: mount your files as a network drive at `/dav/` (Finder, Windows Explorer, davfs2, rclone, phone file managers), signing in with per-device app passwords.
- **Accounts**: two-factor sign-in (authenticator app codes, with recovery codes), admin panel, quotas, disable/enable, password reset with forced change, device sessions.
- **Roles**: define roles such as "Family" or "Guest" with exactly what they may do: upload, organize, delete, drops, drop webhooks, share links, share links that accept uploads, WebDAV, and the longest allowed share link lifetime. Administrators can do everything.
- **Activity log**: sign-ins and failed attempts, share link downloads, drop uploads, deletions and admin changes, with client addresses. Each user sees their own; admins see everything.
- **Encrypted at rest**: every file is stored with AES-256-GCM.
- **Resumable chunked uploads**: works behind proxies with body-size limits (Cloudflare etc.).

Single static binary with the UI embedded and SQLite storage. No CGO, no external services, no third-party requests.

## Run

### Docker

```sh
docker compose up -d
```

Open http://localhost:8080. The first visit creates the admin account.

Multi-arch images (amd64, arm64, armv7) are built by `.github/workflows/docker.yml` and pushed to `ghcr.io/<owner>/tossr`.

### Binary

```sh
make build && ./tossr     # listens on :8080, data in ./data
make release              # linux amd64/arm64/armv7, macOS, Windows, FreeBSD
```

A hardened systemd unit is in [`contrib/tossr.service`](contrib/tossr.service).

## Configuration

Environment variables set the initial values. Most of them can be changed later under **Administration → Server settings**; after that the saved values are used.

| Variable | Default | |
|---|---|---|
| `TOSSR_ADDR` | `:8080` | listen address |
| `TOSSR_DATA` | `./data` | database and keys; keep on local disk |
| `TOSSR_STORAGE` | `$TOSSR_DATA` | where file contents go, e.g. a NAS share (see below) |
| `TOSSR_ENCRYPTION_KEY` | generated | 32-byte key, base64 or hex (`openssl rand -base64 32`) |
| `TOSSR_TLS_CERT` / `TOSSR_TLS_KEY` | | serve HTTPS directly |
| `TOSSR_TRUST_PROXY` | `false` | trust `X-Forwarded-For` / `X-Forwarded-Proto` |
| `TOSSR_SECURE_COOKIE` | `false` | force `Secure` cookies |
| `TOSSR_BASE_URL` | browser origin | public URL in copied links |
| `TOSSR_SIGNUP` | `false` | public sign-up |
| `TOSSR_DEFAULT_QUOTA` | `0` | quota for new users (`20GB`, `0` = unlimited) |
| `TOSSR_MAX_FILE_SIZE` | `0` | per-file cap (`0` = unlimited) |
| `TOSSR_CHUNK_SIZE` | `8MB` | upload chunk size, 256 KB–512 MB; keep under your proxy's body limit |

## Storing files on a NAS

Mount the share (NFS or SMB) on the host and point `TOSSR_STORAGE` at a directory on it. Uploaded files and in-progress uploads go there; the database stays in `TOSSR_DATA`, which must be on local disk because SQLite isn't safe on network filesystems.

```sh
TOSSR_DATA=/var/lib/tossr TOSSR_STORAGE=/mnt/nas/tossr ./tossr
```

On first start tossr writes a `.tossr-storage` file into the storage directory and records its ID in the database. From then on:

- If the share isn't mounted at startup, tossr refuses to start instead of writing into the empty mountpoint.
- If the share goes away while running, uploads and downloads return `503`, `/healthz` reports unhealthy, and the cleanup job skips the storage until it's back. It's checked every 10 seconds.
- Pointing two databases at the same storage directory is refused.

Files are encrypted before they leave tossr, so the NAS only ever sees ciphertext.

**Moving existing files to a NAS**: stop tossr, copy `files/` and `.tossr-storage` from the data directory to the new location, set `TOSSR_STORAGE`, start again.

**Docker**: either bind-mount a directory that's already mounted on the host, or let Docker mount the share itself; [`docker-compose.yml`](docker-compose.yml) has NFS and SMB examples. The container runs as uid 65532, so the share must be writable by that user (`uid=65532,gid=65532` for SMB, or matching ownership/squash settings on the NFS export).

**systemd**: add `RequiresMountsFor=/mnt/nas/tossr` and the path to `ReadWritePaths`; see [`contrib/tossr.service`](contrib/tossr.service).

## WebDAV

In **Settings → WebDAV**, create an app password for each device, then connect to `https://files.example.com/dav/` with your username and that password. Your role needs the WebDAV permission, and the usual permissions apply: uploading, overwriting (needs delete too), renaming/moving and deleting.

- **macOS**: Finder → Go → Connect to Server.
- **Windows**: Explorer → This PC → Map network drive, or use a client such as RaiDrive or WinSCP. Windows only allows Basic auth over HTTPS.
- **Linux**: `davs://files.example.com/dav/` in Files/Dolphin, or davfs2.
- **rclone**: `rclone config create tossr webdav url=https://files.example.com/dav/ vendor=other user=you pass=$(rclone obscure APP-PASSWORD)`.

Files written over WebDAV are encrypted like any other upload. Overwriting a file keeps it under the same share links. An upload that is cut off midway is discarded and the previous version stays. If your proxy limits request body size, large WebDAV uploads need that limit raised; the browser upload uses chunks and isn't affected.

## Security

- **At rest**: files and in-progress uploads are encrypted with AES-256-GCM in 64 KiB segments, with a unique key per file derived from the master key. Every segment is authenticated, so tampered or truncated files are rejected. Plaintext never touches the disk.
- **Keep the key separate**: without `TOSSR_ENCRYPTION_KEY`, the key is generated in `data/master.key`. Anyone who copies the whole data directory then has the key too. Pass the key through the environment or a secret for real protection, and **back it up**: without it the files can't be recovered.
- **Not encrypted**: database metadata (file names, sizes, users). Use disk encryption if that matters to you.
- **In transit**: use built-in TLS (`TOSSR_TLS_CERT`/`TOSSR_TLS_KEY`) or a TLS-terminating proxy. HSTS is sent over HTTPS.
- **Accounts**: passwords are hashed with bcrypt. Optional two-factor sign-in uses standard TOTP codes; secrets are stored encrypted, a code can't be used twice, and recovery codes are stored hashed. If someone loses their phone and codes, an admin can turn it off for them (or `tossr user 2fa-off <name>`). Sessions are random tokens stored hashed. Login, drop and share passwords and WebDAV sign-ins are rate-limited. App passwords are random, stored hashed, and can't be used to sign in to the web interface. Disabling an account signs it out and turns off its drops and links. The last admin can't be demoted, disabled or deleted.
- **Web**: CSRF header check on all API writes; `HttpOnly` and `SameSite` cookies; strict CSP. Uploaded files are never rendered as HTML.
- **Container**: distroless, non-root, read-only root filesystem, all capabilities dropped.

## CLI

```sh
tossr user list
tossr user add alice [--admin]      # prints a temporary password
tossr user passwd alice             # reset (also re-enables the account)
tossr user admin alice on|off
tossr user 2fa-off alice            # lost phone and recovery codes
tossr user roles                    # list roles
tossr user role alice Guest
tossr user enable|disable alice
tossr healthcheck
```

In Docker: `docker compose exec tossr /tossr user list`.

## Backups

Copying `tossr.db` while the server runs can give a broken copy. Use the built-in commands instead; both are safe while the server is running:

```sh
tossr backup /backups/tossr-$(date +%F).db         # database only (small; pair it with rsync of the storage dir)
tossr backup --full /backups/tossr-$(date +%F).tar # database plus every stored file
tossr backup --full - | ssh nas 'cat > tossr.tar'  # stream it elsewhere
```

A full backup takes a database snapshot first and then copies exactly the files that snapshot refers to, so the two always match. Files stay encrypted in the archive.

**The encryption key is never included.** Keep a separate copy of `TOSSR_ENCRYPTION_KEY` or `data/master.key`; without it the files can't be read.

To restore a full backup, extract it and point tossr at the two directories:

```sh
tar xf tossr.tar -C /srv/tossr        # creates data/ and storage/
cp master.key /srv/tossr/data/        # unless you use TOSSR_ENCRYPTION_KEY
TOSSR_DATA=/srv/tossr/data TOSSR_STORAGE=/srv/tossr/storage tossr
```

### Checking stored files

```sh
tossr verify          # decrypts every file and checks its authentication tags
tossr verify --quick  # only checks each file is present with the right size
```

It lists files whose content is missing, truncated or damaged (or encrypted with a different key), and exits with status 1 if there are any. Useful after moving storage to a NAS, restoring a backup, or a disk scare.
