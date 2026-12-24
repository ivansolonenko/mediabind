//go:build linux

package main

import "syscall"

// fsNameMax returns the longest file name the filesystem of dir allows, or 0.
func fsNameMax(dir string) int {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0
	}
	return int(st.Namelen)
}
