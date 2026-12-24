// Package database opens the SQLite database and keeps its schema up to date.
package database

import (
	"database/sql"
	"fmt"
	"net/url"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id            TEXT PRIMARY KEY,
	username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
	password_hash TEXT NOT NULL,
	is_admin      INTEGER NOT NULL DEFAULT 0,
	quota_bytes   INTEGER NOT NULL DEFAULT 0,
	created_at    INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	expires_at INTEGER NOT NULL,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS folders (
	id         TEXT PRIMARY KEY,
	user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	parent_id  TEXT REFERENCES folders(id) ON DELETE CASCADE,
	name       TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS folders_parent ON folders(user_id, parent_id);

CREATE TABLE IF NOT EXISTS drops (
	id              TEXT PRIMARY KEY,
	user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	slug            TEXT NOT NULL UNIQUE,
	title           TEXT NOT NULL,
	description     TEXT NOT NULL DEFAULT '',
	folder_id       TEXT REFERENCES folders(id) ON DELETE SET NULL,
	password_hash   TEXT NOT NULL DEFAULT '',
	expires_at      INTEGER NOT NULL DEFAULT 0,
	max_file_size   INTEGER NOT NULL DEFAULT 0,
	max_files       INTEGER NOT NULL DEFAULT 0,
	max_submissions INTEGER NOT NULL DEFAULT 0,
	max_total_size  INTEGER NOT NULL DEFAULT 0,
	allowed_types   TEXT NOT NULL DEFAULT '',
	require_name    INTEGER NOT NULL DEFAULT 0,
	require_email   INTEGER NOT NULL DEFAULT 0,
	allow_message   INTEGER NOT NULL DEFAULT 1,
	subfolders      INTEGER NOT NULL DEFAULT 1,
	active          INTEGER NOT NULL DEFAULT 1,
	created_at      INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS submissions (
	id         TEXT PRIMARY KEY,
	drop_id    TEXT NOT NULL REFERENCES drops(id) ON DELETE CASCADE,
	token_hash TEXT NOT NULL,
	folder_id  TEXT REFERENCES folders(id) ON DELETE SET NULL,
	name       TEXT NOT NULL DEFAULT '',
	email      TEXT NOT NULL DEFAULT '',
	message    TEXT NOT NULL DEFAULT '',
	ip         TEXT NOT NULL DEFAULT '',
	status     TEXT NOT NULL DEFAULT 'pending',
	file_count INTEGER NOT NULL DEFAULT 0,
	total_size INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS submissions_drop ON submissions(drop_id);

CREATE TABLE IF NOT EXISTS files (
	id            TEXT PRIMARY KEY,
	user_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	folder_id     TEXT REFERENCES folders(id) ON DELETE CASCADE,
	name          TEXT NOT NULL,
	size          INTEGER NOT NULL,
	mime          TEXT NOT NULL DEFAULT 'application/octet-stream',
	drop_id       TEXT REFERENCES drops(id) ON DELETE SET NULL,
	submission_id TEXT REFERENCES submissions(id) ON DELETE SET NULL,
	created_at    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS files_folder ON files(user_id, folder_id);
CREATE INDEX IF NOT EXISTS files_submission ON files(submission_id);

CREATE TABLE IF NOT EXISTS uploads (
	id            TEXT PRIMARY KEY,
	token_hash    TEXT NOT NULL,
	user_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	folder_id     TEXT REFERENCES folders(id) ON DELETE SET NULL,
	drop_id       TEXT REFERENCES drops(id) ON DELETE CASCADE,
	submission_id TEXT REFERENCES submissions(id) ON DELETE CASCADE,
	name          TEXT NOT NULL,
	size          INTEGER NOT NULL,
	received      INTEGER NOT NULL DEFAULT 0,
	created_at    INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS shares (
	id            TEXT PRIMARY KEY,
	token         TEXT NOT NULL UNIQUE,
	user_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	file_id       TEXT REFERENCES files(id) ON DELETE CASCADE,
	folder_id     TEXT REFERENCES folders(id) ON DELETE CASCADE,
	password_hash TEXT NOT NULL DEFAULT '',
	expires_at    INTEGER NOT NULL DEFAULT 0,
	max_downloads INTEGER NOT NULL DEFAULT 0,
	downloads     INTEGER NOT NULL DEFAULT 0,
	created_at    INTEGER NOT NULL
);
`

// Open opens (creating if needed) the database at path and applies pending migrations.
func Open(path string) (*sql.DB, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_txlock=immediate",
		url.PathEscape(path))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if err := migrate(db); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return db, nil
}

// migrations are applied in order; PRAGMA user_version records how many ran.
var migrations = []string{
	// 1: richer accounts, permissions, server settings, session metadata
	`ALTER TABLE users ADD COLUMN display_name TEXT NOT NULL DEFAULT '';
	ALTER TABLE users ADD COLUMN email TEXT NOT NULL DEFAULT '';
	ALTER TABLE users ADD COLUMN disabled INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE users ADD COLUMN must_change_password INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE users ADD COLUMN can_upload INTEGER NOT NULL DEFAULT 1;
	ALTER TABLE users ADD COLUMN can_drops INTEGER NOT NULL DEFAULT 1;
	ALTER TABLE users ADD COLUMN can_share INTEGER NOT NULL DEFAULT 1;
	ALTER TABLE users ADD COLUMN last_login_at INTEGER NOT NULL DEFAULT 0;
	CREATE UNIQUE INDEX users_email ON users(email COLLATE NOCASE) WHERE email <> '';
	ALTER TABLE sessions ADD COLUMN ip TEXT NOT NULL DEFAULT '';
	ALTER TABLE sessions ADD COLUMN user_agent TEXT NOT NULL DEFAULT '';
	ALTER TABLE sessions ADD COLUMN last_seen_at INTEGER NOT NULL DEFAULT 0;
	CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);`,
	// 2: activity log
	`CREATE TABLE events (
		id       INTEGER PRIMARY KEY AUTOINCREMENT,
		at       INTEGER NOT NULL,
		actor_id TEXT NOT NULL DEFAULT '',
		owner_id TEXT NOT NULL DEFAULT '',
		kind     TEXT NOT NULL,
		target   TEXT NOT NULL DEFAULT '',
		detail   TEXT NOT NULL DEFAULT '',
		ip       TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX events_owner ON events(owner_id, id);
	CREATE INDEX events_actor ON events(actor_id, id);
	CREATE INDEX events_at ON events(at);`,
	// 3: roles replace per-user permission switches (data is converted by ensureRoles)
	`CREATE TABLE roles (
		id             TEXT PRIMARY KEY,
		name           TEXT NOT NULL UNIQUE COLLATE NOCASE,
		perms          TEXT NOT NULL DEFAULT '{}',
		max_share_days INTEGER NOT NULL DEFAULT 0,
		created_at     INTEGER NOT NULL
	);
	ALTER TABLE users ADD COLUMN role_id TEXT REFERENCES roles(id) ON DELETE SET NULL;`,
	// 4: drop webhooks; notified makes sure each upload is announced once
	`ALTER TABLE drops ADD COLUMN webhook_url TEXT NOT NULL DEFAULT '';
	ALTER TABLE drops ADD COLUMN webhook_format TEXT NOT NULL DEFAULT 'auto';
	ALTER TABLE submissions ADD COLUMN notified INTEGER NOT NULL DEFAULT 0;
	UPDATE submissions SET notified=1;`,
	// 5: two-factor sign-in
	`ALTER TABLE users ADD COLUMN totp_secret TEXT NOT NULL DEFAULT '';
	ALTER TABLE users ADD COLUMN totp_pending TEXT NOT NULL DEFAULT '';
	ALTER TABLE users ADD COLUMN totp_last INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE users ADD COLUMN recovery_codes TEXT NOT NULL DEFAULT '';`,
	// 6: thumbnails (0 = not tried, -1 = none, otherwise the thumbnail's size)
	`ALTER TABLE files ADD COLUMN thumb INTEGER NOT NULL DEFAULT 0;`,
	// 7: share links that accept uploads
	`ALTER TABLE shares ADD COLUMN allow_upload INTEGER NOT NULL DEFAULT 0;`,
	// 8: app passwords for WebDAV clients
	`CREATE TABLE app_passwords (
		id           TEXT PRIMARY KEY,
		user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		name         TEXT NOT NULL,
		token_hash   TEXT NOT NULL UNIQUE,
		created_at   INTEGER NOT NULL,
		last_used_at INTEGER NOT NULL DEFAULT 0,
		last_ip      TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX app_passwords_user ON app_passwords(user_id);`,
	// 9: privacy options for uploads from other people (and your own)
	`ALTER TABLE drops ADD COLUMN strip_metadata INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE drops ADD COLUMN random_names INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE drops ADD COLUMN hide_ip INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE shares ADD COLUMN strip_metadata INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE shares ADD COLUMN random_names INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE shares ADD COLUMN hide_ip INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE uploads ADD COLUMN strip_metadata INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE users ADD COLUMN strip_metadata INTEGER NOT NULL DEFAULT 0;`,
	// 10: share links can opt out of logging each download
	`ALTER TABLE shares ADD COLUMN log_downloads INTEGER NOT NULL DEFAULT 1;`,
	// 11: single sign-on: accounts at identity providers linked to users
	`CREATE TABLE identities (
		id           TEXT PRIMARY KEY,
		user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		provider     TEXT NOT NULL,
		subject      TEXT NOT NULL,
		email        TEXT NOT NULL DEFAULT '',
		created_at   INTEGER NOT NULL,
		last_used_at INTEGER NOT NULL DEFAULT 0,
		UNIQUE(provider, subject),
		UNIQUE(user_id, provider)
	);`,
	// 12: one-time codes made on a signed-in device to sign in on another
	`CREATE TABLE login_codes (
		code_hash  TEXT PRIMARY KEY,
		user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		expires_at INTEGER NOT NULL,
		created_at INTEGER NOT NULL
	);`,
	// 13: tags that people put on their own files and folders
	`CREATE TABLE tags (
		id         TEXT PRIMARY KEY,
		user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		name       TEXT NOT NULL COLLATE NOCASE,
		color      TEXT NOT NULL DEFAULT 'gray',
		created_at INTEGER NOT NULL,
		UNIQUE(user_id, name)
	);
	CREATE TABLE file_tags (
		file_id TEXT NOT NULL REFERENCES files(id) ON DELETE CASCADE,
		tag_id  TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
		PRIMARY KEY(file_id, tag_id)
	) WITHOUT ROWID;
	CREATE INDEX file_tags_tag ON file_tags(tag_id);
	CREATE TABLE folder_tags (
		folder_id TEXT NOT NULL REFERENCES folders(id) ON DELETE CASCADE,
		tag_id    TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
		PRIMARY KEY(folder_id, tag_id)
	) WITHOUT ROWID;
	CREATE INDEX folder_tags_tag ON folder_tags(tag_id);`,
	// 14: indexes for foreign keys (deletes cascade through them) and common lookups
	`CREATE INDEX sessions_user ON sessions(user_id);
	CREATE INDEX sessions_expires ON sessions(expires_at);
	CREATE INDEX login_codes_user ON login_codes(user_id);
	CREATE INDEX users_role ON users(role_id);
	CREATE INDEX folders_parent_id ON folders(parent_id);
	CREATE INDEX files_folder_id ON files(folder_id);
	CREATE INDEX files_drop ON files(drop_id);
	CREATE INDEX drops_user ON drops(user_id, created_at);
	CREATE INDEX drops_folder ON drops(folder_id);
	CREATE INDEX submissions_folder ON submissions(folder_id);
	CREATE INDEX uploads_user ON uploads(user_id);
	CREATE INDEX uploads_drop ON uploads(drop_id);
	CREATE INDEX uploads_submission ON uploads(submission_id);
	CREATE INDEX uploads_folder ON uploads(folder_id);
	CREATE INDEX shares_user ON shares(user_id, created_at);
	CREATE INDEX shares_file ON shares(file_id);
	CREATE INDEX shares_folder ON shares(folder_id);
	ANALYZE;`,
	// 15: smart folders, saved tag rules that list matching files and folders from anywhere
	`CREATE TABLE smart_folders (
		id         TEXT PRIMARY KEY,
		user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		name       TEXT NOT NULL,
		rule       TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE INDEX smart_folders_user ON smart_folders(user_id);`,
	// 16: smart folders and searches list newest files first across all folders
	`CREATE INDEX files_user_created ON files(user_id, created_at);
	CREATE INDEX folders_user_name ON folders(user_id, name COLLATE NOCASE);
	ANALYZE;`,
	`ALTER TABLE uploads ADD COLUMN public_upload INTEGER NOT NULL DEFAULT 1;`,
	`CREATE TABLE transfers (
 token TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 expires INTEGER NOT NULL, once_only INTEGER NOT NULL, used INTEGER NOT NULL DEFAULT 0
);
ALTER TABLE uploads ADD COLUMN transfer TEXT REFERENCES transfers(token) ON DELETE CASCADE;
ALTER TABLE files ADD COLUMN transfer TEXT REFERENCES transfers(token) ON DELETE CASCADE;
CREATE INDEX transfer_files ON files(transfer);
CREATE INDEX transfer_slots ON uploads(transfer);`,
	`CREATE TABLE devices (
 id TEXT PRIMARY KEY, secret TEXT UNIQUE NOT NULL, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 name TEXT NOT NULL, seen INTEGER NOT NULL, expires INTEGER NOT NULL
);
ALTER TABLE transfers ADD COLUMN device TEXT;
CREATE INDEX device_transfers ON transfers(device);`,
	`ALTER TABLE drops ADD COLUMN brand TEXT NOT NULL DEFAULT '';
ALTER TABLE submissions ADD COLUMN decision TEXT NOT NULL DEFAULT '';
CREATE TABLE drop_tags (
 drop_id TEXT NOT NULL REFERENCES drops(id) ON DELETE CASCADE,
 tag_id TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
 PRIMARY KEY(drop_id, tag_id)
);`,
	// 21: optional recipient-facing text for each share
	`ALTER TABLE shares ADD COLUMN title TEXT NOT NULL DEFAULT '';
	ALTER TABLE shares ADD COLUMN message TEXT NOT NULL DEFAULT '';`,

	`ALTER TABLE shares ADD COLUMN recipients TEXT NOT NULL DEFAULT '{}';`,
	`ALTER TABLE shares ADD COLUMN rights TEXT NOT NULL DEFAULT '{}';
 ALTER TABLE folders ADD COLUMN private INTEGER NOT NULL DEFAULT 0;
 ALTER TABLE files ADD COLUMN private INTEGER NOT NULL DEFAULT 0;
 CREATE TABLE teams(id TEXT PRIMARY KEY,name TEXT UNIQUE COLLATE NOCASE);
 CREATE TABLE team_users(team TEXT REFERENCES teams(id) ON DELETE CASCADE,user_id TEXT REFERENCES users(id) ON DELETE CASCADE,PRIMARY KEY(team,user_id));
 CREATE TABLE trusted_devices(hash TEXT PRIMARY KEY,user_id TEXT REFERENCES users(id) ON DELETE CASCADE,expires INTEGER NOT NULL);
 CREATE TABLE passkeys(id BLOB PRIMARY KEY,user_id TEXT REFERENCES users(id) ON DELETE CASCADE,data TEXT NOT NULL);
 CREATE TABLE ceremonies(hash TEXT PRIMARY KEY,subject TEXT NOT NULL,data TEXT NOT NULL,expires INTEGER NOT NULL);
 ALTER TABLE sessions ADD COLUMN pending INTEGER NOT NULL DEFAULT 0;
 ALTER TABLE uploads ADD COLUMN touched INTEGER NOT NULL DEFAULT 0;
 UPDATE uploads SET touched=created_at;`,
	`ALTER TABLE users ADD COLUMN trash_days INTEGER DEFAULT 30;
 CREATE TABLE bin(id TEXT PRIMARY KEY,user_id TEXT REFERENCES users(id) ON DELETE CASCADE,batch TEXT,parent TEXT,name TEXT,created INTEGER,private INTEGER,deleted INTEGER,size INTEGER,mime TEXT,thumb INTEGER);
 CREATE INDEX bin_owner ON bin(user_id,batch);
 CREATE TABLE notes(owner TEXT REFERENCES users(id) ON DELETE CASCADE,item TEXT,star INTEGER DEFAULT 0,seen INTEGER DEFAULT 0,description TEXT DEFAULT '',PRIMARY KEY(owner,item));
 CREATE TABLE comments(owner TEXT REFERENCES users(id) ON DELETE CASCADE,item TEXT,body TEXT,at INTEGER);
 CREATE INDEX comment_item ON comments(owner,item);
 CREATE TABLE bin_tags(item TEXT REFERENCES bin(id) ON DELETE CASCADE,tag TEXT REFERENCES tags(id) ON DELETE CASCADE,PRIMARY KEY(item,tag));
 CREATE TABLE bin_sources(item TEXT PRIMARY KEY REFERENCES bin(id) ON DELETE CASCADE,drop_id TEXT REFERENCES drops(id) ON DELETE SET NULL,submission_id TEXT REFERENCES submissions(id) ON DELETE SET NULL,transfer TEXT REFERENCES transfers(token) ON DELETE CASCADE);
 CREATE TRIGGER bin_metadata AFTER INSERT ON bin BEGIN
 INSERT INTO bin_tags SELECT file_id,tag_id FROM file_tags WHERE file_id=NEW.id;
 INSERT INTO bin_tags SELECT folder_id,tag_id FROM folder_tags WHERE folder_id=NEW.id;
 INSERT INTO bin_sources SELECT id,drop_id,submission_id,transfer FROM files WHERE id=NEW.id AND (drop_id IS NOT NULL OR submission_id IS NOT NULL OR transfer IS NOT NULL);
 END;`,
	`ALTER TABLE shares ADD COLUMN bandwidth INTEGER NOT NULL DEFAULT 0;
 ALTER TABLE shares ADD COLUMN watermark TEXT NOT NULL DEFAULT '';
 CREATE TABLE share_daily(share_id TEXT REFERENCES shares(id) ON DELETE CASCADE, day TEXT, downloads INTEGER NOT NULL, PRIMARY KEY(share_id,day));
 CREATE TRIGGER share_download_day AFTER UPDATE OF downloads ON shares WHEN NEW.downloads=OLD.downloads+1 BEGIN
 INSERT INTO share_daily VALUES(NEW.id,date('now'),1)
 ON CONFLICT(share_id,day) DO UPDATE SET downloads=downloads+1;
 END;`,
	`DROP INDEX files_folder;
	DROP INDEX folders_parent;
	CREATE INDEX files_folder ON files(user_id, folder_id, name COLLATE NOCASE);
	CREATE INDEX folders_parent ON folders(user_id, parent_id, name COLLATE NOCASE);`,
}

func migrate(db *sql.DB) error {
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
