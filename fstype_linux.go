//go:build linux

package main

import "syscall"

// fsType names the filesystem holding dir, for the few types worth telling
// apart (network shares). Everything else is reported as "local".
func fsType(dir string) string {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return ""
	}
	switch uint32(st.Type) {
	case 0x6969:
		return "nfs"
	case 0x517b, 0xfe534d42:
		return "smb"
	case 0xff534d42:
		return "cifs"
	case 0x65735546:
		return "fuse" // sshfs, rclone mount, …
	}
	return "local"
}
