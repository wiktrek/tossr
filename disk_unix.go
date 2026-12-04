//go:build unix

package main

import "syscall"

func diskStats(dir string) map[string]int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return nil
	}
	return map[string]int64{
		"total": int64(st.Blocks) * int64(st.Bsize),
		"free":  int64(st.Bavail) * int64(st.Bsize),
	}
}
