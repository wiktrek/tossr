# tossr

Self-hosted file storage with **drops**: public upload links that let anyone send you files, within limits you set.

- **Files**: folders, drag & drop (including folders), previews, search, zip download.
- **Drops**: share `https://files.example.com/d/name` and receive files without the sender needing an account. Limits: file size, files per upload, total size, number of uploads, file types, closing date, password, required name/email.
- **Share links**: files or folders, with optional password, expiry and download limit.
- **Accounts**: admin panel with roles, per-user permissions (upload / drops / share links), quotas, disable/enable, password reset with forced change, device sessions.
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
| `TOSSR_DATA` | `./data` | data directory |
| `TOSSR_ENCRYPTION_KEY` | generated | 32-byte key, base64 or hex (`openssl rand -base64 32`) |
| `TOSSR_TLS_CERT` / `TOSSR_TLS_KEY` | | serve HTTPS directly |
| `TOSSR_TRUST_PROXY` | `false` | trust `X-Forwarded-For` / `X-Forwarded-Proto` |
| `TOSSR_SECURE_COOKIE` | `false` | force `Secure` cookies |
| `TOSSR_BASE_URL` | browser origin | public URL in copied links |
| `TOSSR_SIGNUP` | `false` | public sign-up |
| `TOSSR_DEFAULT_QUOTA` | `0` | quota for new users (`20GB`, `0` = unlimited) |
| `TOSSR_MAX_FILE_SIZE` | `0` | per-file cap (`0` = unlimited) |
| `TOSSR_CHUNK_SIZE` | `8MB` | upload chunk size, 256 KB–512 MB; keep under your proxy's body limit |

## Security

- **At rest**: files and in-progress uploads are encrypted with AES-256-GCM in 64 KiB segments, with a unique key per file derived from the master key. Every segment is authenticated, so tampered or truncated files are rejected. Plaintext never touches the disk.
- **Keep the key separate**: without `TOSSR_ENCRYPTION_KEY`, the key is generated in `data/master.key`. Anyone who copies the whole data directory then has the key too. Pass the key through the environment or a secret for real protection, and **back it up**: without it the files can't be recovered.
- **Not encrypted**: database metadata (file names, sizes, users). Use disk encryption if that matters to you.
- **In transit**: use built-in TLS (`TOSSR_TLS_CERT`/`TOSSR_TLS_KEY`) or a TLS-terminating proxy. HSTS is sent over HTTPS.
- **Accounts**: passwords are hashed with bcrypt. Sessions are random tokens stored hashed. Login, drop and share passwords are rate-limited. Disabling an account signs it out and turns off its drops and links. The last admin can't be demoted, disabled or deleted.
- **Web**: CSRF header check on all API writes; `HttpOnly` and `SameSite` cookies; strict CSP. Uploaded files are never rendered as HTML.
- **Container**: distroless, non-root, read-only root filesystem, all capabilities dropped.

## CLI

```sh
tossr user list
tossr user add alice [--admin]      # prints a temporary password
tossr user passwd alice             # reset (also re-enables the account)
tossr user admin alice on|off
tossr user enable|disable alice
tossr healthcheck
```

In Docker: `docker compose exec tossr /tossr user list`.

## Backups

Back up the data directory (`tossr.db`, `files/`) **and** your encryption key.
