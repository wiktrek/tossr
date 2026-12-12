//go:build !linux

package sysinfo

func FSType(string) string { return "" }
