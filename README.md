# tossr

Self-hosted file storage. Keep your files in one place, share them with links, and let other people send you files without an account.

## Features

- **Files**: folders, drag and drop, previews, image thumbnails, search, zip download.
- **Drops**: public upload pages (`/d/name`) with limits on size, file types, number of uploads and a closing date. Optional webhook when someone sends files (ntfy, Discord, Slack, Gotify or JSON).
- **Share links**: for files or folders, with optional password, expiry, download limit and QR code. Folder links can also accept uploads.
- **WebDAV**: mount your files as a network drive at `/dav/`.
- **Users and roles**: quotas, two-factor sign-in, and roles that control who can upload, delete, share and so on.
- **Privacy options**: remove location and camera details from photos, replace file names with random ones, and don't record senders' IP addresses.
- **Activity log**: sign-ins, downloads, uploads and deletions.
- **Encrypted**: every file is stored encrypted (AES-256-GCM).

It's a single binary with SQLite. No external services needed.

## Quick start

### On your own computer or home network

```sh
docker compose up -d
```

Open http://localhost:8080 and create the admin account.

### On a public server

You need a domain name pointing to the server, with ports 80 and 443 open. In `docker-compose.yml`:

1. Uncomment `TOSSR_DOMAIN` and set your domain.
2. Swap the `8080:8080` port for `80:80` and `443:443`.
3. Run `docker compose run --rm tossr key` and paste the result into `TOSSR_ENCRYPTION_KEY`. Save a copy of it somewhere safe.

Then `docker compose up -d` and open `https://your-domain`. tossr gets and renews its HTTPS certificate by itself.

### Without Docker

```sh
make build                              # needs Go 1.27+
./tossr                                 # local: http://localhost:8080
TOSSR_DOMAIN=files.example.com ./tossr  # public server with automatic HTTPS
```

To use ports 80 and 443 without running as root, run `sudo setcap cap_net_bind_service=+ep ./tossr` once after building.

For a permanent install there's a systemd unit in [`contrib/tossr.service`](contrib/tossr.service). If you already run a reverse proxy, see [`contrib/Caddyfile`](contrib/Caddyfile) and set `TOSSR_TRUST_PROXY=true`.

## Configuration

Set these as environment variables. Most can be changed later in **Administration → Server settings**.

| Variable | Default | What it does |
|---|---|---|
| `TOSSR_DOMAIN` | | Your domain; turns on automatic HTTPS (ports 80 and 443) |
| `TOSSR_ADDR` | `:8080` | Address to listen on (`:443` with `TOSSR_DOMAIN`) |
| `TOSSR_DATA` | `./data` | Database and keys (keep on a local disk) |
| `TOSSR_STORAGE` | same as `TOSSR_DATA` | Where file contents go, for example a NAS |
| `TOSSR_ENCRYPTION_KEY` | generated | Encryption key; create one with `tossr key` |
| `TOSSR_ENCRYPTION_KEY_FILE` | | Read the key from a file instead (Docker secrets) |
| `TOSSR_BASE_URL` | browser address | Public URL used in links |
| `TOSSR_TRUST_PROXY` | `false` | Set to `true` behind a reverse proxy |
| `TOSSR_TLS_CERT`, `TOSSR_TLS_KEY` | | Serve HTTPS with your own certificate |
| `TOSSR_SECURE_COOKIE` | `false` | Force secure cookies |
| `TOSSR_SIGNUP` | `false` | Allow anyone to create an account |
| `TOSSR_DEFAULT_QUOTA` | `0` | Storage limit for new users, e.g. `20GB` (`0` = none) |
| `TOSSR_MAX_FILE_SIZE` | `0` | Largest allowed file (`0` = no limit) |
| `TOSSR_CHUNK_SIZE` | `8MB` | Upload chunk size; keep it below your proxy's limit |

### The encryption key

If you don't set `TOSSR_ENCRYPTION_KEY`, a key is created in `data/master.key`. **Back it up.** Without it your files can't be decrypted, and there's no way to recover them. For better security, create a key with `tossr key` and pass it through the environment, so it isn't stored next to the data it protects.

### Files on a NAS

Mount the share on the host and point `TOSSR_STORAGE` at it. The database stays in `TOSSR_DATA` on local disk.

```sh
TOSSR_DATA=/var/lib/tossr TOSSR_STORAGE=/mnt/nas/tossr ./tossr
```

If the share isn't mounted, tossr won't start, and if it disappears while running, uploads and downloads pause until it's back. [`docker-compose.yml`](docker-compose.yml) has NFS and SMB examples.

## Privacy

When you create a drop, or a share link that accepts uploads, open **Privacy** to:

- **Remove location and camera details from photos.** GPS position, phone model, owner name and similar data are removed from JPEG, PNG and WebP images. The picture itself isn't changed.
- **Replace file names with random ones**, so names like `IMG_John_Smith_passport.jpg` don't reveal anything.
- **Not record senders' IP addresses or devices.**

You can also clean the photos you upload yourself under **Settings → Privacy**.

> **Limits:** only JPEG, PNG and WebP photos are cleaned. PDFs, Office documents, videos and iPhone HEIC photos are stored as they are and can still contain names, locations or other details. Uploads over WebDAV are never changed.

## Security

tossr checks its own setup. Admins can see the results under **Administration → Security**, and the most important ones are printed when it starts. Things to get right:

- **Use HTTPS** when tossr is reachable from the internet. Without it, passwords and files can be read on the way. `TOSSR_DOMAIN` sets it up for you.
- **Keep the encryption key separate from the data** and back it up (see above).
- **Turn on two-factor sign-in** for admin accounts (**Settings → Two-factor sign-in**).
- **Only set `TOSSR_TRUST_PROXY=true` behind a proxy**, and don't expose tossr's own port. Otherwise people can fake their address and get around sign-in limits.
- **Limit public uploads.** A drop or upload link without a password, size limit or closing date lets anyone fill your disk.
- **Public sign-up** (`TOSSR_SIGNUP`) lets strangers create accounts. Set a default quota if you turn it on.

Files are encrypted on disk, but file names, sizes and account details in the database are not. Use disk encryption if that matters to you.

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

`tossr key` prints a new encryption key.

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
