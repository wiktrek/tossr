# tossr

Self-hosted file storage. Keep your files in one place, share them with links, and let other people send you files without an account.

## Features

- **Files**: folders, drag and drop, previews, image thumbnails, search, zip download.
- **Drops**: public upload pages (`/d/name`) with limits on size, file types, number of uploads and a closing date. Optional webhook when someone sends files (ntfy, Discord, Slack, Gotify or JSON).
- **Share links**: for files or folders, with optional password, expiry, download limit and QR code. Folder links can also accept uploads.
- **WebDAV**: mount your files as a network drive at `/dav/`.
- **Users and roles**: quotas, two-factor sign-in, and roles that control who can upload, delete, share and so on.
- **Activity log**: sign-ins, downloads, uploads and deletions.
- **Encrypted**: every file is stored encrypted (AES-256-GCM).

It's a single binary with SQLite. No external services needed.

## Quick start

With Docker:

```sh
docker compose up -d
```

Or build it yourself (Go 1.27+):

```sh
make build
./tossr
```

Open http://localhost:8080. The first account you create is the admin.

For a server install there's a systemd unit in [`contrib/tossr.service`](contrib/tossr.service) and a Caddy example in [`contrib/Caddyfile`](contrib/Caddyfile).

## Configuration

Set these as environment variables. Most can be changed later in **Administration → Server settings**.

| Variable | Default | What it does |
|---|---|---|
| `TOSSR_ADDR` | `:8080` | Address to listen on |
| `TOSSR_DATA` | `./data` | Database and keys (keep on a local disk) |
| `TOSSR_STORAGE` | same as `TOSSR_DATA` | Where file contents go, for example a NAS |
| `TOSSR_ENCRYPTION_KEY` | generated | 32-byte key (`openssl rand -base64 32`) |
| `TOSSR_BASE_URL` | browser address | Public URL used in links |
| `TOSSR_TRUST_PROXY` | `false` | Set to `true` behind a reverse proxy |
| `TOSSR_TLS_CERT`, `TOSSR_TLS_KEY` | | Serve HTTPS directly |
| `TOSSR_SECURE_COOKIE` | `false` | Force secure cookies |
| `TOSSR_SIGNUP` | `false` | Allow anyone to create an account |
| `TOSSR_DEFAULT_QUOTA` | `0` | Storage limit for new users, e.g. `20GB` (`0` = none) |
| `TOSSR_MAX_FILE_SIZE` | `0` | Largest allowed file (`0` = no limit) |
| `TOSSR_CHUNK_SIZE` | `8MB` | Upload chunk size; keep it below your proxy's limit |

### The encryption key

If you don't set `TOSSR_ENCRYPTION_KEY`, a key is created in `data/master.key`. **Back it up.** Without it your files can't be decrypted. For better security, pass the key through the environment instead of keeping it next to the data.

### Files on a NAS

Mount the share on the host and point `TOSSR_STORAGE` at it. The database stays in `TOSSR_DATA` on local disk.

```sh
TOSSR_DATA=/var/lib/tossr TOSSR_STORAGE=/mnt/nas/tossr ./tossr
```

If the share isn't mounted, tossr won't start, and if it disappears while running, uploads and downloads pause until it's back. [`docker-compose.yml`](docker-compose.yml) has NFS and SMB examples.

## WebDAV

1. Go to **Settings → WebDAV** and create an app password.
2. Connect to `https://your-server/dav/` with your username and that password.

This works with Finder (Go → Connect to Server), Windows Explorer (Map network drive, HTTPS only), Linux file managers (`davs://your-server/dav/`), rclone and most phone file managers.

## Command line

```sh
tossr user list
tossr user add alice [--admin]   # prints a temporary password
tossr user passwd alice          # reset a password
tossr user admin alice on|off
tossr user role alice Guest
tossr user 2fa-off alice         # turn off two-factor sign-in
tossr user enable|disable alice
```

In Docker, prefix commands with `docker compose exec tossr /tossr`.

## Backups

Both commands are safe while tossr is running:

```sh
tossr backup backup.db           # database only
tossr backup --full backup.tar   # database and all files
```

The encryption key is **not** included, so back it up separately.

To check that all stored files are intact:

```sh
tossr verify          # full check
tossr verify --quick  # only checks that files exist
```

To restore a full backup:

```sh
tar xf backup.tar -C /srv/tossr   # creates data/ and storage/
cp master.key /srv/tossr/data/    # skip if you use TOSSR_ENCRYPTION_KEY
TOSSR_DATA=/srv/tossr/data TOSSR_STORAGE=/srv/tossr/storage tossr
```
