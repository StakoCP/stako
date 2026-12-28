// SPDX-License-Identifier: MIT
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type exportedBackupArchive struct {
	TmpDir    string
	FilePath  string
	FileName  string
	Checksum  string
	SizeBytes int64
	Encrypted bool
}

// exportBackupArchive dumps a restic snapshot by tag to a .tar.gz archive,
// optionally encrypts it with AES-256-CBC (PBKDF2), and computes a short SHA-256 digest.
func exportBackupArchive(logger *slog.Logger, args map[string]any, tmpPrefix, id, kind, encPass string) (*exportedBackupArchive, error) {
	resticArgs, resticEnv, err := ensureResticRepo(logger, args)
	if err != nil {
		return nil, err
	}

	tmpDir, err := os.MkdirTemp("", tmpPrefix)
	if err != nil {
		return nil, err
	}
	cleanupOnErr := true
	defer func() {
		if cleanupOnErr {
			_ = os.RemoveAll(tmpDir)
		}
	}()

	if kind == "" {
		kind = "backup"
	}
	rawUser, _ := args["username"].(string)
	safeUser := sanitizeArchiveSegment(rawUser)
	ts := time.Now().UTC().Format("20060102-150405")
	var baseName string
	if safeUser != "" {
		baseName = fmt.Sprintf("stako-%s-%s-%s-%s.tar.gz", safeUser, kind, id, ts)
	} else {
		baseName = fmt.Sprintf("stako-%s-%s-%s.tar.gz", kind, id, ts)
	}
	archivePath := filepath.Join(tmpDir, baseName)

	dumpArgs := append(resticArgs, "dump", "--tag", id, "latest", "/", "--archive", "tar")
	cmd := exec.Command("restic", dumpArgs...)
	if len(resticEnv) > 0 {
		cmd.Env = append(os.Environ(), resticEnv...)
	}

	outFile, err := os.Create(archivePath)
	if err != nil {
		return nil, err
	}
	gz := gzip.NewWriter(outFile)
	cmd.Stdout = gz
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	runErr := cmd.Run()
	_ = gz.Close()
	_ = outFile.Close()
	if runErr != nil {
		errOut := strings.TrimSpace(stderrBuf.String())
		if strings.Contains(errOut, "no snapshot found") {
			return nil, fmt.Errorf("restic dump failed: no snapshot found for backup %s (the initial backup may have failed or not completed yet): %s", id, errOut)
		}
		return nil, fmt.Errorf("restic dump failed: %v: %s", runErr, errOut)
	}

	uploadPath := archivePath
	uploadName := baseName
	encrypted := false
	if strings.TrimSpace(encPass) != "" {
		encPath := archivePath + ".enc"
		encCmd := exec.Command("openssl", "enc", "-aes-256-cbc", "-pbkdf2", "-salt", "-in", archivePath, "-out", encPath, "-pass", "env:STAKO_BK_PASS")
		encCmd.Env = append(os.Environ(), "STAKO_BK_PASS="+encPass)
		if out, err := encCmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("openssl encrypt failed: %v: %s", err, strings.TrimSpace(string(out)))
		}
		uploadPath = encPath
		uploadName = baseName + ".enc"
		encrypted = true
	}

	sumFile, err := os.Open(uploadPath)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	_, _ = io.Copy(h, sumFile)
	_ = sumFile.Close()
	checksum := hex.EncodeToString(h.Sum(nil))[:16]

	st, err := os.Stat(uploadPath)
	if err != nil {
		return nil, err
	}

	cleanupOnErr = false
	return &exportedBackupArchive{
		TmpDir:    tmpDir,
		FilePath:  uploadPath,
		FileName:  uploadName,
		Checksum:  checksum,
		SizeBytes: st.Size(),
		Encrypted: encrypted,
	}, nil
}

func sanitizeArchiveSegment(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
