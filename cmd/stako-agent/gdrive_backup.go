// SPDX-License-Identifier: MIT
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/StakoCP/stako/internal/agentproto"
)

func exchangeGDriveAccessToken(clientID, clientSecret, refreshToken string) (string, error) {
	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	form.Set("refresh_token", refreshToken)
	form.Set("grant_type", "refresh_token")

	client := &http.Client{Timeout: 20 * time.Second}
	res, err := client.PostForm("https://oauth2.googleapis.com/token", form)
	if err != nil {
		return "", fmt.Errorf("oauth token request failed: %w", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 8192))
	if res.StatusCode >= 300 {
		return "", fmt.Errorf("google oauth HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		ErrorDesc   string `json:"error_description"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("parse oauth response: %w", err)
	}
	if parsed.AccessToken == "" {
		return "", fmt.Errorf("google oauth error: %s %s", parsed.Error, parsed.ErrorDesc)
	}
	return parsed.AccessToken, nil
}

func testGDriveConnection(accessToken, folderID string) (string, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	req, err := http.NewRequest(http.MethodGet, "https://www.googleapis.com/drive/v3/about?fields=user(emailAddress,displayName)", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	if res.StatusCode >= 300 {
		return "", fmt.Errorf("gdrive about HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body)))
	}
	var about struct {
		User struct {
			EmailAddress string `json:"emailAddress"`
			DisplayName  string `json:"displayName"`
		} `json:"user"`
	}
	_ = json.Unmarshal(body, &about)

	if folderID != "" {
		fReq, err := http.NewRequest(http.MethodGet, fmt.Sprintf("https://www.googleapis.com/drive/v3/files/%s?fields=id,name,mimeType&supportsAllDrives=true", url.PathEscape(folderID)), nil)
		if err != nil {
			return "", err
		}
		fReq.Header.Set("Authorization", "Bearer "+accessToken)
		fRes, err := client.Do(fReq)
		if err != nil {
			return "", err
		}
		defer fRes.Body.Close()
		fBody, _ := io.ReadAll(io.LimitReader(fRes.Body, 4096))
		if fRes.StatusCode >= 300 {
			return "", fmt.Errorf("gdrive folder check HTTP %d: %s", fRes.StatusCode, strings.TrimSpace(string(fBody)))
		}
	}

	if about.User.EmailAddress != "" {
		return fmt.Sprintf("Connected to Google Drive (%s)", about.User.EmailAddress), nil
	}
	return "Connected to Google Drive", nil
}

func uploadFileToGDrive(accessToken, folderID, filePath, fileName, description string, sizeBytes int64) (string, error) {
	meta := map[string]any{
		"name":        fileName,
		"description": description,
	}
	if folderID != "" {
		meta["parents"] = []string{folderID}
	}
	metaBytes, _ := json.Marshal(meta)

	initReq, err := http.NewRequest(http.MethodPost, "https://www.googleapis.com/upload/drive/v3/files?uploadType=resumable&supportsAllDrives=true", bytes.NewReader(metaBytes))
	if err != nil {
		return "", err
	}
	initReq.Header.Set("Authorization", "Bearer "+accessToken)
	initReq.Header.Set("Content-Type", "application/json; charset=UTF-8")
	initReq.Header.Set("X-Upload-Content-Type", "application/gzip")
	initReq.Header.Set("X-Upload-Content-Length", fmt.Sprintf("%d", sizeBytes))

	initClient := &http.Client{Timeout: 30 * time.Second}
	initRes, err := initClient.Do(initReq)
	if err != nil {
		return "", fmt.Errorf("gdrive upload init failed: %w", err)
	}
	initBody, _ := io.ReadAll(io.LimitReader(initRes.Body, 4096))
	_ = initRes.Body.Close()
	if initRes.StatusCode >= 300 {
		return "", fmt.Errorf("gdrive upload init HTTP %d: %s", initRes.StatusCode, strings.TrimSpace(string(initBody)))
	}
	uploadURL := initRes.Header.Get("Location")
	if uploadURL == "" {
		return "", fmt.Errorf("gdrive upload init missing Location header")
	}

	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	putReq, err := http.NewRequest(http.MethodPut, uploadURL, f)
	if err != nil {
		return "", err
	}
	putReq.ContentLength = sizeBytes
	putReq.Header.Set("Content-Type", "application/gzip")

	uploadClient := &http.Client{Timeout: 14 * time.Minute}
	putRes, err := uploadClient.Do(putReq)
	if err != nil {
		return "", fmt.Errorf("gdrive upload stream failed: %w", err)
	}
	defer putRes.Body.Close()
	putBody, _ := io.ReadAll(io.LimitReader(putRes.Body, 4096))
	if putRes.StatusCode >= 300 {
		return "", fmt.Errorf("gdrive upload HTTP %d: %s", putRes.StatusCode, strings.TrimSpace(string(putBody)))
	}
	var uploaded struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	_ = json.Unmarshal(putBody, &uploaded)
	return uploaded.ID, nil
}

func runBackupGDrive(resp agentproto.Response, dryRun bool, logger *slog.Logger, args map[string]any) agentproto.Response {
	clientID, _ := args["client_id"].(string)
	clientSecret, _ := args["client_secret"].(string)
	refreshToken, _ := args["refresh_token"].(string)
	folderID, _ := args["folder_id"].(string)
	testOnly, _ := args["test_only"].(bool)
	id, _ := args["id"].(string)
	kind, _ := args["kind"].(string)
	encPass, _ := args["encrypt_password"].(string)

	clientID = strings.TrimSpace(clientID)
	clientSecret = strings.TrimSpace(clientSecret)
	refreshToken = strings.TrimSpace(refreshToken)
	folderID = strings.TrimSpace(folderID)

	if clientID == "" || clientSecret == "" || refreshToken == "" {
		resp.Error = "client_id, client_secret, and refresh_token are required"
		return resp
	}

	if testOnly {
		if dryRun {
			resp.OK = true
			resp.Output = "[dry-run] google drive connection test OK"
			return resp
		}
		accessToken, err := exchangeGDriveAccessToken(clientID, clientSecret, refreshToken)
		if err != nil {
			resp.Error = err.Error()
			return resp
		}
		msg, err := testGDriveConnection(accessToken, folderID)
		if err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.OK = true
		resp.Output = msg
		return resp
	}

	if dryRun {
		resp.OK = true
		resp.Output = fmt.Sprintf("[dry-run] google drive backup upload id=%s kind=%s folder=%s", id, kind, folderID)
		return resp
	}

	accessToken, err := exchangeGDriveAccessToken(clientID, clientSecret, refreshToken)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}

	exported, err := exportBackupArchive(logger, args, "stako-gd-bk-*", id, kind, encPass)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	defer os.RemoveAll(exported.TmpDir)

	host, _ := os.Hostname()
	desc := fmt.Sprintf("Stako Backup (%s) | Host: %s | ID: %s | SHA256: %s", kind, host, id, exported.Checksum)
	fileID, err := uploadFileToGDrive(accessToken, folderID, exported.FilePath, exported.FileName, desc, exported.SizeBytes)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}

	resp.OK = true
	resp.Output = fmt.Sprintf("Uploaded %s (%.2f MB) to Google Drive (file_id=%s)", exported.FileName, float64(exported.SizeBytes)/(1024*1024), fileID)
	resp.Data = map[string]any{"file_id": fileID, "file_name": exported.FileName, "size_bytes": exported.SizeBytes}
	return resp
}
