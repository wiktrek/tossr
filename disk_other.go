//go:build !unix

package main

func diskStats(string) map[string]int64 { return nil }
