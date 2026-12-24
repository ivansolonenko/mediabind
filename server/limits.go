package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Limits are the filesystem limits a link path has to respect, in bytes (not
// characters: a CJK character is three bytes).
type Limits struct {
	Name int // longest single path component
	Path int // longest whole path, including the data directory
}

const (
	// Most filesystems and file sharing protocols stop at 255, so a filesystem
	// that reports more is still held to this.
	nameMaxCap = 255
	// Linux refuses paths of PATH_MAX (4096) bytes or more.
	defaultPathMax = 4095
	// Values below this are ignored: nothing useful fits in them.
	minLimit = 32
)

// withDefaults fills in zero values, so a zero Limits means "the defaults".
func (l Limits) withDefaults() Limits {
	if l.Name <= 0 {
		l.Name = nameMaxCap
	}
	if l.Path <= 0 {
		l.Path = defaultPathMax
	}
	return l
}

// loadLimits asks the filesystem of the data directory for its name limit
// (eCryptfs, for example, reports about 143). MAX_NAME_BYTES and MAX_PATH_BYTES
// can only lower the limits, for example for Windows readers that stop at 260.
func loadLimits(root string) Limits {
	l := Limits{Name: fsNameMax(root), Path: defaultPathMax}
	if l.Name <= 0 || l.Name > nameMaxCap {
		l.Name = nameMaxCap
	}
	if v := envBytes("MAX_NAME_BYTES"); v >= minLimit && v < l.Name {
		l.Name = v
	}
	if v := envBytes("MAX_PATH_BYTES"); v >= minLimit && v < l.Path {
		l.Path = v
	}
	return l
}

func envBytes(key string) int {
	v, err := strconv.Atoi(strings.TrimSpace(os.Getenv(key)))
	if err != nil {
		return 0
	}
	return v
}

// check verifies a link path (relative to the data directory, slash separated):
// every component and the whole path including the data directory.
func (l Limits) check(rootLen int, dest string) error {
	l = l.withDefaults()
	for _, comp := range strings.Split(dest, "/") {
		if len(comp) > l.Name {
			return fmt.Errorf("%q is %d bytes, limit %d (%d over)", ellipsize(comp, 24), len(comp), l.Name, len(comp)-l.Name)
		}
	}
	if total := rootLen + 1 + len(dest); total > l.Path {
		return fmt.Errorf("path is %d bytes, limit %d (%d over); shorten the library path or the folder formats",
			total, l.Path, total-l.Path)
	}
	return nil
}

func ellipsize(s string, runes int) string {
	r := []rune(s)
	if len(r) <= runes {
		return s
	}
	return string(r[:runes]) + ellipsis
}
