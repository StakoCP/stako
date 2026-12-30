//go:build windows

// SPDX-License-Identifier: MIT
package main

import "os"

type fileOwnership struct {
	mode os.FileMode
}

func captureFileOwnership(p string) fileOwnership {
	info, err := os.Stat(p)
	if err != nil {
		return fileOwnership{}
	}
	return fileOwnership{mode: info.Mode().Perm()}
}

func restoreFileOwnership(p string, own fileOwnership) {
	if own.mode != 0 {
		_ = os.Chmod(p, own.mode)
	}
}
