//go:build !linux

package main

// fsNameMax is only implemented on Linux; elsewhere the default limit applies.
func fsNameMax(string) int { return 0 }
