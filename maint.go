package main

import (
	"archive/tar"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// encSize is the on-disk size of an encrypted file holding size plaintext bytes.
func encSize(size int64) int64 {
	segs := (size + segSize - 1) / segSize
	return hdrSize + size + segs*tagSize
}

// snapshotDB writes a consistent copy of the database to dst using VACUUM
// INTO, which is safe while the server is running.
func (a *App) snapshotDB(dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("%s already exists", dst)
	}
	tmp := dst + ".partial"
	_ = os.Remove(tmp)
	if _, err := a.db.Exec(`VACUUM INTO ?`, tmp); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// runBackup implements `tossr backup [--full] <dest>`.
func (a *App) runBackup(args []string) error {
	full := false
	var dest string
	for _, arg := range args {
		switch {
		case arg == "--full":
			full = true
		case dest == "" && (arg == "-" || !strings.HasPrefix(arg, "-")):
			dest = arg
		default:
			return fmt.Errorf("unexpected argument %q", arg)
		}
	}
	if dest == "" {
		return errors.New("usage: tossr backup <file.db> | tossr backup --full <file.tar|->")
	}
	if !full {
		if err := a.snapshotDB(dest); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "database saved to %s\n", dest)
		a.keyReminder()
		return nil
	}

	// Full backup: snapshot the database first, then copy exactly the blobs
	// that snapshot references, so the archive is consistent even if files
	// change meanwhile.
	tmpDir, err := os.MkdirTemp(a.cfg.DataDir, "backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	snap := filepath.Join(tmpDir, "tossr.db")
	if err := a.snapshotDB(snap); err != nil {
		return err
	}
	sdb, err := sql.Open("sqlite", "file:"+snap+"?mode=ro")
	if err != nil {
		return err
	}
	defer sdb.Close()

	var out io.Writer = os.Stdout
	if dest != "-" {
		f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		out = f
	}
	tw := tar.NewWriter(out)
	add := func(name, src string) error {
		f, err := os.Open(src)
		if err != nil {
			return err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: st.Size(), ModTime: st.ModTime(), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		_, err = io.Copy(tw, f)
		return err
	}
	if err := add("data/tossr.db", snap); err != nil {
		return err
	}
	if err := add("storage/"+storageMarker, a.stor.marker()); err != nil {
		return err
	}
	rows, err := sdb.Query(`SELECT id FROM files`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	var missing int
	for i, id := range ids {
		rel, _ := filepath.Rel(a.stor.root, a.filePath(id))
		if err := add("storage/"+filepath.ToSlash(rel), a.filePath(id)); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				missing++ // deleted after the snapshot, or already missing (see tossr verify)
				continue
			}
			return err
		}
		for _, p := range a.extraBlobs(id) {
			rel, _ := filepath.Rel(a.stor.root, p)
			if err := add("storage/"+filepath.ToSlash(rel), p); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		if (i+1)%1000 == 0 {
			fmt.Fprintf(os.Stderr, "%d/%d files\n", i+1, len(ids))
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "backed up the database and %d files", len(ids)-missing)
	if dest != "-" {
		fmt.Fprintf(os.Stderr, " to %s", dest)
	}
	fmt.Fprintln(os.Stderr)
	if missing > 0 {
		fmt.Fprintf(os.Stderr, "warning: %d files had no stored content; run tossr verify\n", missing)
	}
	a.keyReminder()
	return nil
}

func (a *App) keyReminder() {
	if os.Getenv("TOSSR_ENCRYPTION_KEY") != "" {
		fmt.Fprintln(os.Stderr, "the encryption key (TOSSR_ENCRYPTION_KEY) is not part of the backup: keep a copy of it")
	} else {
		fmt.Fprintf(os.Stderr, "the encryption key is not part of the backup: keep a copy of %s\n", filepath.Join(a.cfg.DataDir, "master.key"))
	}
}

// extraBlobs lists files derived from a file's content that are stored alongside it.
func (a *App) extraBlobs(id string) []string { return []string{a.thumbPath(id)} }

type verifyProblem struct {
	id, name, owner, problem string
}

// runVerify implements `tossr verify [--quick]`: every file in the database
// must have stored content of the right size that decrypts and authenticates.
func (a *App) runVerify(args []string) (bool, error) {
	quick := len(args) > 0 && args[0] == "--quick"
	if !a.stor.probe() {
		return false, fmt.Errorf("storage %s is not available", a.stor.root)
	}
	rows, err := a.db.Query(`SELECT f.id, f.name, f.size, u.username FROM files f JOIN users u ON u.id=f.user_id`)
	if err != nil {
		return false, err
	}
	type item struct {
		id, name, owner string
		size            int64
	}
	var items []item
	known := map[string]bool{}
	var totalBytes int64
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.name, &it.size, &it.owner); err != nil {
			rows.Close()
			return false, err
		}
		items = append(items, it)
		known[it.id] = true
		totalBytes += it.size
	}
	rows.Close()

	var (
		mu       sync.Mutex
		problems []verifyProblem
		done     atomic.Int64
		next     atomic.Int64
		wg       sync.WaitGroup
	)
	report := func(it item, p string) {
		mu.Lock()
		problems = append(problems, verifyProblem{it.id, it.name, it.owner, p})
		mu.Unlock()
	}
	start := time.Now()
	workers := min(4, runtime.NumCPU())
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := next.Add(1) - 1
				if i >= int64(len(items)) {
					return
				}
				it := items[i]
				p := a.filePath(it.id)
				st, err := os.Stat(p)
				switch {
				case errors.Is(err, os.ErrNotExist):
					report(it, "missing")
				case err != nil:
					report(it, err.Error())
				case st.Size() != encSize(it.size):
					report(it, fmt.Sprintf("wrong size (%d bytes on disk, expected %d)", st.Size(), encSize(it.size)))
				case !quick:
					blob, err := a.openBlob(p, it.size)
					if err == nil {
						_, err = io.Copy(io.Discard, blob)
						blob.Close()
					}
					if err != nil {
						report(it, "failed to decrypt: damaged, or encrypted with another key")
					}
				}
				if n := done.Add(1); n%500 == 0 {
					fmt.Fprintf(os.Stderr, "%d/%d files checked\n", n, len(items))
				}
			}
		}()
	}
	wg.Wait()

	// content with no database entry: harmless, removed by the hourly cleanup after 2 hours
	var orphans int
	var orphanBytes int64
	_ = filepath.WalkDir(a.stor.filesDir(), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !known[d.Name()] {
			orphans++
			if info, err := d.Info(); err == nil {
				orphanBytes += info.Size()
			}
		}
		return nil
	})

	mode := "decrypted and authenticated"
	if quick {
		mode = "checked for presence and size"
	}
	fmt.Printf("%d files (%s) %s in %s\n", len(items), formatSize(totalBytes), mode, time.Since(start).Round(time.Second))
	for _, p := range problems {
		fmt.Printf("  %s  %-12s %s: %s\n", p.id, p.owner, p.name, p.problem)
	}
	if orphans > 0 {
		fmt.Printf("%d stored files (%s) have no database entry; the cleanup job removes them\n", orphans, formatSize(orphanBytes))
	}
	if len(problems) == 0 {
		fmt.Println("no problems found")
		return true, nil
	}
	fmt.Printf("%d problems found\n", len(problems))
	return false, nil
}
