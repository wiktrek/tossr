//go:build !unix

package sysinfo

func DiskStats(string) map[string]int64 { return nil }

func SameDisk(string, string) bool { return false }
