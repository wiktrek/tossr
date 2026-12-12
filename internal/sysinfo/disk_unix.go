//go:build unix

package sysinfo

import (
	"path/filepath"
	"syscall"
)

// DiskStats returns the total and free bytes ("total", "free") of the filesystem holding dir, or nil.
func DiskStats(dir string) map[string]int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return nil
	}
	return map[string]int64{
		"total": int64(st.Blocks) * int64(st.Bsize),
		"free":  int64(st.Bavail) * int64(st.Bsize),
	}
}

// SameDisk reports whether two paths are on the same filesystem. A path that
// doesn't exist yet is judged by its nearest existing parent.
func SameDisk(a, b string) bool {
	dev := func(p string) (uint64, bool) {
		for {
			var st syscall.Stat_t
			if err := syscall.Stat(p, &st); err == nil {
				return uint64(st.Dev), true
			}
			parent := filepath.Dir(p)
			if parent == p {
				return 0, false
			}
			p = parent
		}
	}
	da, ok1 := dev(a)
	db, ok2 := dev(b)
	return ok1 && ok2 && da == db
}
