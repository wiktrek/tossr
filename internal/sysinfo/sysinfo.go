// Package sysinfo answers questions about the disks tossr stores data on.
package sysinfo

// IsNetworkFS reports whether an FSType result is a network share.
func IsNetworkFS(t string) bool {
	switch t {
	case "nfs", "smb", "cifs", "fuse":
		return true
	}
	return false
}
