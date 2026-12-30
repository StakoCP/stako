//go:build !windows

// SPDX-License-Identifier: MIT
package main

import (
	"os"
	"syscall"
)

type fileOwnership struct {
	mode os.FileMode
	uid  int
	gid  int
	ok   bool
}

func captureFileOwnership(p string) fileOwnership {
	info, err := os.Stat(p)
	if err != nil {
		return fileOwnership{}
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileOwnership{mode: info.Mode().Perm()}
	}
	return fileOwnership{
		mode: info.Mode().Perm(),
		uid:  int(st.Uid),
		gid:  int(st.Gid),
		ok:   true,
	}
}

func restoreFileOwnership(p string, own fileOwnership) {
	if own.mode != 0 {
		_ = os.Chmod(p, own.mode)
	}
	if own.ok {
		_ = os.Chown(p, own.uid, own.gid)
	}
}
