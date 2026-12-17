// SPDX-License-Identifier: MIT
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/StakoCP/stako/internal/agentproto"
)

const telegramChunkLimit = 45 * 1024 * 1024 // 45 MB per document (Telegram Bot API max is 50 MB)

func sendTelegramText(botToken, chatID, threadID, text string) error {
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", botToken)
	form := url.Values{}
	form.Set("chat_id", chatID)
	form.Set("text", text)
	if threadID != "" {
		form.Set("message_thread_id", threadID)
	}
	client := &http.Client{Timeout: 20 * time.Second}
	r, err := client.PostForm(endpoint, form)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
	if r.StatusCode >= 300 {
		return fmt.Errorf("telegram HTTP %d: %s", r.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if json.Unmarshal(body, &parsed) == nil && !parsed.OK {
		return fmt.Errorf("telegram error: %s", parsed.Description)
	}
	return nil
}

func sendTelegramDocument(botToken, chatID, threadID, filePath, fileName, caption string) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	errCh := make(chan error, 1)

	go func() {
		var wErr error
		defer func() {
			_ = mw.Close()
			_ = pw.CloseWithError(wErr)
			errCh <- wErr
		}()
		if wErr = mw.WriteField("chat_id", chatID); wErr != nil {
			return
		}
		if threadID != "" {
			if wErr = mw.WriteField("message_thread_id", threadID); wErr != nil {
				return
			}
		}
		if caption != "" {
			if wErr = mw.WriteField("caption", caption); wErr != nil {
				return
			}
		}
		part, err := mw.CreateFormFile("document", fileName)
		if err != nil {
			wErr = err
			return
		}
		if _, err := io.Copy(part, f); err != nil {
			wErr = err
			return
		}
	}()

	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendDocument", botToken)
	req, err := http.NewRequest(http.MethodPost, endpoint, pr)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())

	client := &http.Client{Timeout: 10 * time.Minute}
	res, reqErr := client.Do(req)
	writeErr := <-errCh
	if reqErr != nil {
		return reqErr
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	if writeErr != nil {
		return writeErr
	}
	if res.StatusCode >= 300 {
		return fmt.Errorf("telegram HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if json.Unmarshal(body, &parsed) == nil && !parsed.OK {
		return fmt.Errorf("telegram error: %s", parsed.Description)
	}
	return nil
}

func runBackupTelegram(resp agentproto.Response, dryRun bool, logger *slog.Logger, args map[string]any) agentproto.Response {
	botToken, _ := args["bot_token"].(string)
	chatID, _ := args["chat_id"].(string)
	threadID, _ := args["thread_id"].(string)
	testOnly, _ := args["test_only"].(bool)
	id, _ := args["id"].(string)
	kind, _ := args["kind"].(string)
	encPass, _ := args["encrypt_password"].(string)

	botToken = strings.TrimSpace(botToken)
	chatID = strings.TrimSpace(chatID)
	threadID = strings.TrimSpace(threadID)
	if botToken == "" || chatID == "" {
		resp.Error = "bot_token and chat_id are required"
		return resp
	}

	if testOnly {
		if dryRun {
			resp.OK = true
			resp.Output = "[dry-run] telegram test message sent to " + chatID
			return resp
		}
		host, _ := os.Hostname()
		if err := sendTelegramText(botToken, chatID, threadID, fmt.Sprintf("Stako Backup: Telegram delivery test OK on %s (%s)", host, time.Now().UTC().Format(time.RFC3339))); err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.OK = true
		resp.Output = "Telegram test message sent"
		return resp
	}

	if dryRun {
		resp.OK = true
		resp.Output = fmt.Sprintf("[dry-run] telegram backup upload id=%s kind=%s chat=%s", id, kind, chatID)
		return resp
	}

	resticArgs, resticEnv, err := ensureResticRepo(logger, args)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}

	tmpDir, err := os.MkdirTemp("", "stako-tg-bk-*")
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	defer os.RemoveAll(tmpDir)

	if kind == "" {
		kind = "backup"
	}
	baseName := fmt.Sprintf("stako-%s-%s-%s.tar.gz", kind, id, time.Now().UTC().Format("20060102-150405"))
	archivePath := filepath.Join(tmpDir, baseName)

	dumpArgs := append(resticArgs, "dump", "--tag", id, "latest", "/", "--archive", "tar")
	cmd := exec.Command("restic", dumpArgs...)
	if len(resticEnv) > 0 {
		cmd.Env = append(os.Environ(), resticEnv...)
	}

	outFile, err := os.Create(archivePath)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	gz := gzip.NewWriter(outFile)
	cmd.Stdout = gz
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	runErr := cmd.Run()
	_ = gz.Close()
	_ = outFile.Close()
	if runErr != nil {
		resp.Error = fmt.Sprintf("restic dump failed: %v: %s", runErr, strings.TrimSpace(stderrBuf.String()))
		return resp
	}

	uploadPath := archivePath
	uploadName := baseName
	encrypted := false
	if strings.TrimSpace(encPass) != "" {
		encPath := archivePath + ".enc"
		encCmd := exec.Command("openssl", "enc", "-aes-256-cbc", "-pbkdf2", "-salt", "-in", archivePath, "-out", encPath, "-pass", "env:STAKO_BK_PASS")
		encCmd.Env = append(os.Environ(), "STAKO_BK_PASS="+encPass)
		if out, err := encCmd.CombinedOutput(); err != nil {
			resp.Error = fmt.Sprintf("openssl encrypt failed: %v: %s", err, strings.TrimSpace(string(out)))
			return resp
		}
		uploadPath = encPath
		uploadName = baseName + ".enc"
		encrypted = true
	}

	// Compute SHA-256 checksum
	sumFile, err := os.Open(uploadPath)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	h := sha256.New()
	_, _ = io.Copy(h, sumFile)
	_ = sumFile.Close()
	checksum := hex.EncodeToString(h.Sum(nil))[:16]

	st, err := os.Stat(uploadPath)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	host, _ := os.Hostname()
	encLabel := "plain"
	if encrypted {
		encLabel = "AES-256-CBC (openssl)"
	}

	if st.Size() <= telegramChunkLimit {
		caption := fmt.Sprintf("Stako Backup (%s)\nHost: %s\nID: %s\nSize: %.2f MB\nEncryption: %s\nSHA256: %s",
			kind, host, id, float64(st.Size())/(1024*1024), encLabel, checksum)
		if err := sendTelegramDocument(botToken, chatID, threadID, uploadPath, uploadName, caption); err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.OK = true
		resp.Output = fmt.Sprintf("Sent %s (%.2f MB) to Telegram", uploadName, float64(st.Size())/(1024*1024))
		return resp
	}

	// Split into <= 45 MB parts for Telegram Bot API compatibility
	totalParts := int((st.Size() + telegramChunkLimit - 1) / telegramChunkLimit)
	src, err := os.Open(uploadPath)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	defer src.Close()

	buf := make([]byte, 1024*1024)
	for partIdx := 1; partIdx <= totalParts; partIdx++ {
		partName := fmt.Sprintf("%s.part_%03d", uploadName, partIdx)
		partPath := filepath.Join(tmpDir, partName)
		pf, err := os.Create(partPath)
		if err != nil {
			resp.Error = err.Error()
			return resp
		}
		var written int64
		for written < telegramChunkLimit {
			toRead := len(buf)
			if int64(toRead) > telegramChunkLimit-written {
				toRead = int(telegramChunkLimit - written)
			}
			n, rErr := src.Read(buf[:toRead])
			if n > 0 {
				if _, wErr := pf.Write(buf[:n]); wErr != nil {
					_ = pf.Close()
					resp.Error = wErr.Error()
					return resp
				}
				written += int64(n)
			}
			if rErr == io.EOF {
				break
			}
			if rErr != nil {
				_ = pf.Close()
				resp.Error = rErr.Error()
				return resp
			}
		}
		_ = pf.Close()
		caption := fmt.Sprintf("Stako Backup (%s) — Part %d/%d\nHost: %s\nID: %s\nEncryption: %s\nSHA256: %s\nMerge: cat %s.part_* > %s",
			kind, partIdx, totalParts, host, id, encLabel, checksum, uploadName, uploadName)
		if err := sendTelegramDocument(botToken, chatID, threadID, partPath, partName, caption); err != nil {
			resp.Error = err.Error()
			return resp
		}
		_ = os.Remove(partPath)
	}

	resp.OK = true
	resp.Output = fmt.Sprintf("Sent %s in %d parts (total %.2f MB) to Telegram", uploadName, totalParts, float64(st.Size())/(1024*1024))
	return resp
}
