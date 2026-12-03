// SPDX-License-Identifier: MIT
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/StakoCP/stako/internal/agentproto"
)

type netDevCounter struct {
	Name      string
	IsVirtual bool
	RxBytes   int64
	RxPackets int64
	RxErrors  int64
	RxDrops   int64
	TxBytes   int64
	TxPackets int64
	TxErrors  int64
	TxDrops   int64
}

var (
	netSampleMu   sync.Mutex
	prevNetSample map[string]netDevCounter
	prevNetTime   time.Time
)

func isVirtualNetIface(name string) bool {
	for _, pfx := range []string{"veth", "docker", "br-", "virbr", "cni", "flannel", "cali"} {
		if strings.HasPrefix(name, pfx) {
			return true
		}
	}
	return false
}

func readProcNetDev() []netDevCounter {
	b, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return nil
	}
	var out []netDevCounter
	for i, line := range strings.Split(string(b), "\n") {
		if i < 2 {
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue
		}
		name := strings.TrimSpace(line[:colon])
		if name == "" || name == "lo" {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 12 {
			continue
		}
		parse := func(idx int) int64 {
			v, _ := strconv.ParseInt(fields[idx], 10, 64)
			return v
		}
		out = append(out, netDevCounter{
			Name:      name,
			IsVirtual: isVirtualNetIface(name),
			RxBytes:   parse(0),
			RxPackets: parse(1),
			RxErrors:  parse(2),
			RxDrops:   parse(3),
			TxBytes:   parse(8),
			TxPackets: parse(9),
			TxErrors:  parse(10),
			TxDrops:   parse(11),
		})
	}
	return out
}

func readTCPConnectionStates() map[string]int {
	counts := map[string]int{
		"total":       0,
		"established": 0,
		"time_wait":   0,
		"listen":      0,
		"other":       0,
	}
	for _, p := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for i, line := range strings.Split(string(b), "\n") {
			if i == 0 {
				continue
			}
			f := strings.Fields(line)
			if len(f) < 4 {
				continue
			}
			counts["total"]++
			switch strings.ToUpper(f[3]) {
			case "01":
				counts["established"]++
			case "06":
				counts["time_wait"]++
			case "0A":
				counts["listen"]++
			default:
				counts["other"]++
			}
		}
	}
	return counts
}

func collectVnstatHistory(primaryIface string) (bool, string, []map[string]any, []map[string]any) {
	daily := []map[string]any{}
	monthly := []map[string]any{}
	if _, err := exec.LookPath("vnstat"); err != nil {
		return false, "", daily, monthly
	}
	out, err := exec.Command("vnstat", "--json").Output()
	if err != nil || len(out) == 0 {
		return true, primaryIface, daily, monthly
	}

	var parsed struct {
		JSONVersion string `json:"jsonversion"`
		Interfaces  []struct {
			Name    string `json:"name"`
			Traffic struct {
				Day []struct {
					Date struct {
						Year  int `json:"year"`
						Month int `json:"month"`
						Day   int `json:"day"`
					} `json:"date"`
					Rx int64 `json:"rx"`
					Tx int64 `json:"tx"`
				} `json:"day"`
				Days []struct {
					Date struct {
						Year  int `json:"year"`
						Month int `json:"month"`
						Day   int `json:"day"`
					} `json:"date"`
					Rx int64 `json:"rx"`
					Tx int64 `json:"tx"`
				} `json:"days"`
				Month []struct {
					Date struct {
						Year  int `json:"year"`
						Month int `json:"month"`
					} `json:"date"`
					Rx int64 `json:"rx"`
					Tx int64 `json:"tx"`
				} `json:"month"`
				Months []struct {
					Date struct {
						Year  int `json:"year"`
						Month int `json:"month"`
					} `json:"date"`
					Rx int64 `json:"rx"`
					Tx int64 `json:"tx"`
				} `json:"months"`
			} `json:"traffic"`
		} `json:"interfaces"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil || len(parsed.Interfaces) == 0 {
		return true, primaryIface, daily, monthly
	}

	mult := int64(1)
	if parsed.JSONVersion == "1" {
		mult = 1024 // vnStat JSON v1 reports KiB
	}

	chosenIdx := 0
	var maxSum int64 = -1
	for idx, iface := range parsed.Interfaces {
		if primaryIface != "" && iface.Name == primaryIface {
			chosenIdx = idx
			break
		}
		var sum int64
		for _, d := range iface.Traffic.Day {
			sum += d.Rx + d.Tx
		}
		for _, d := range iface.Traffic.Days {
			sum += d.Rx + d.Tx
		}
		if !isVirtualNetIface(iface.Name) && sum > maxSum {
			maxSum = sum
			chosenIdx = idx
		}
	}

	chosen := parsed.Interfaces[chosenIdx]
	days := chosen.Traffic.Day
	if len(days) == 0 {
		days = chosen.Traffic.Days
	}
	if len(days) > 14 {
		days = days[len(days)-14:]
	}
	for _, d := range days {
		daily = append(daily, map[string]any{
			"label":    fmt.Sprintf("%04d-%02d-%02d", d.Date.Year, d.Date.Month, d.Date.Day),
			"rx_bytes": d.Rx * mult,
			"tx_bytes": d.Tx * mult,
		})
	}

	months := chosen.Traffic.Month
	if len(months) == 0 {
		months = chosen.Traffic.Months
	}
	if len(months) > 6 {
		months = months[len(months)-6:]
	}
	for _, m := range months {
		monthly = append(monthly, map[string]any{
			"label":    fmt.Sprintf("%04d-%02d", m.Date.Year, m.Date.Month),
			"rx_bytes": m.Rx * mult,
			"tx_bytes": m.Tx * mult,
		})
	}

	return true, chosen.Name, daily, monthly
}

func parseNginxAccessLine(line string) (ip string, status int, bytesSent int64, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return "", 0, 0, false
	}
	sp := strings.IndexByte(line, ' ')
	if sp <= 0 {
		return "", 0, 0, false
	}
	ip = line[:sp]
	q1 := strings.IndexByte(line, '"')
	if q1 < 0 || q1+1 >= len(line) {
		return "", 0, 0, false
	}
	q2 := strings.IndexByte(line[q1+1:], '"')
	if q2 < 0 {
		return "", 0, 0, false
	}
	rest := strings.TrimSpace(line[q1+1+q2+1:])
	fields := strings.Fields(rest)
	if len(fields) < 2 {
		return "", 0, 0, false
	}
	st, err := strconv.Atoi(fields[0])
	if err != nil || st < 100 || st > 599 {
		return "", 0, 0, false
	}
	bs, _ := strconv.ParseInt(fields[1], 10, 64)
	if bs < 0 {
		bs = 0
	}
	return ip, st, bs, true
}

func sanitizeGoAccessJSON(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	start := strings.Index(trimmed, `{"`)
	end := strings.LastIndexByte(trimmed, '}')
	if start >= 0 && end > start {
		return trimmed[start : end+1]
	}
	return trimmed
}

func normalizePostgresCIDR(raw string) []string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "localhost" || s == "127.0.0.1" || s == "::1" {
		return nil
	}
	if s == "%" || s == "*" || s == "0.0.0.0/0" {
		return []string{"0.0.0.0/0"}
	}
	if strings.Contains(s, "/") {
		if _, _, err := net.ParseCIDR(s); err == nil {
			return []string{s}
		}
		return nil
	}
	ip := net.ParseIP(s)
	if ip == nil {
		return nil
	}
	if ip.To4() != nil {
		// If user entered Docker's default gateway 172.17.0.1, also allow Docker bridge subnets 172.16.0.0/12
		if s == "172.17.0.1" {
			return []string{"172.17.0.1/32", "172.16.0.0/12"}
		}
		return []string{s + "/32"}
	}
	return []string{s + "/128"}
}

func applyPostgresRemoteHosts(dbName, dbUser string, rawHosts []any, logger *slog.Logger) {
	seen := map[string]bool{}
	var cidrs []string
	for _, h := range rawHosts {
		hs, _ := h.(string)
		for _, c := range normalizePostgresCIDR(hs) {
			if !seen[c] {
				seen[c] = true
				cidrs = append(cidrs, c)
			}
		}
	}
	if len(cidrs) == 0 {
		return
	}
	tag := "# stako-db:" + dbName
	for _, md := range pgMainDirs() {
		hbaPath := filepath.Join(md, "pg_hba.conf")
		b, err := os.ReadFile(hbaPath)
		if err != nil {
			continue
		}
		var filtered []string
		for _, l := range strings.Split(string(b), "\n") {
			if !strings.Contains(l, tag) {
				filtered = append(filtered, l)
			}
		}
		for _, c := range cidrs {
			filtered = append(filtered, fmt.Sprintf("host %s %s %s scram-sha-256 %s", dbName, dbUser, c, tag))
		}
		if err := os.WriteFile(hbaPath, []byte(strings.Join(filtered, "\n")), 0o640); err != nil && logger != nil {
			logger.Warn("failed to update pg_hba.conf", "path", hbaPath, "err", err)
		}
	}
	_ = exec.Command("systemctl", "reload-or-restart", "postgresql").Run()
}

func removePostgresRemoteHosts(dbName string, logger *slog.Logger) {
	tag := "# stako-db:" + dbName
	for _, md := range pgMainDirs() {
		hbaPath := filepath.Join(md, "pg_hba.conf")
		b, err := os.ReadFile(hbaPath)
		if err != nil {
			continue
		}
		var filtered []string
		changed := false
		for _, l := range strings.Split(string(b), "\n") {
			if strings.Contains(l, tag) {
				changed = true
				continue
			}
			filtered = append(filtered, l)
		}
		if changed {
			if err := os.WriteFile(hbaPath, []byte(strings.Join(filtered, "\n")), 0o640); err != nil && logger != nil {
				logger.Warn("failed to clean pg_hba.conf", "path", hbaPath, "err", err)
			}
		}
	}
	_ = exec.Command("systemctl", "reload-or-restart", "postgresql").Run()
}

func collectDomainHTTPStats(args map[string]any) ([]map[string]any, []map[string]any, map[string]any) {
	type ipAgg struct {
		ip       string
		requests int
		bytes    int64
	}
	type domRow struct {
		domain    string
		username  string
		requests  int
		bytesSent int64
		uniqueIPs int
		s2xx      int
		s3xx      int
		s4xx      int
		s5xx      int
	}

	globalIPs := map[string]*ipAgg{}
	var domRows []domRow
	var totalReq, total2xx, total3xx, total4xx, total5xx int
	var totalBytes int64

	const maxTailBytes = 2 * 1024 * 1024 // Read up to last 2 MB per domain access.log

	rawDomains, _ := args["domains"].([]any)
	for _, item := range rawDomains {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		domain, _ := m["domain"].(string)
		username, _ := m["username"].(string)
		if err := agentproto.ValidateDomain(domain); err != nil {
			continue
		}
		if err := agentproto.ValidateLinuxUsername(username); err != nil {
			continue
		}

		candidates := []string{
			fmt.Sprintf("/home/%s/web/%s/logs/access.log", username, domain),
			fmt.Sprintf("/var/log/nginx/%s.access.log", domain),
		}
		var logFile *os.File
		var fileSize int64
		for _, p := range candidates {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				if f, err := os.Open(p); err == nil {
					logFile = f
					fileSize = st.Size()
					break
				}
			}
		}

		row := domRow{domain: domain, username: username}
		seenDomIPs := map[string]struct{}{}

		if logFile != nil {
			seeked := false
			if fileSize > maxTailBytes {
				if _, err := logFile.Seek(fileSize-maxTailBytes, io.SeekStart); err == nil {
					seeked = true
				}
			}
			sc := bufio.NewScanner(logFile)
			sc.Buffer(make([]byte, 64*1024), 512*1024)
			first := true
			for sc.Scan() {
				line := sc.Text()
				if first && seeked {
					first = false
					continue // skip partial line after seek
				}
				first = false
				ip, st, bs, ok := parseNginxAccessLine(line)
				if !ok {
					continue
				}
				row.requests++
				row.bytesSent += bs
				seenDomIPs[ip] = struct{}{}
				switch {
				case st >= 200 && st < 300:
					row.s2xx++
					total2xx++
				case st >= 300 && st < 400:
					row.s3xx++
					total3xx++
				case st >= 400 && st < 500:
					row.s4xx++
					total4xx++
				case st >= 500:
					row.s5xx++
					total5xx++
				}
				totalReq++
				totalBytes += bs

				agg := globalIPs[ip]
				if agg == nil {
					agg = &ipAgg{ip: ip}
					globalIPs[ip] = agg
				}
				agg.requests++
				agg.bytes += bs
			}
			_ = logFile.Close()
		}
		row.uniqueIPs = len(seenDomIPs)
		domRows = append(domRows, row)
	}

	sort.Slice(domRows, func(i, j int) bool {
		if domRows[i].requests != domRows[j].requests {
			return domRows[i].requests > domRows[j].requests
		}
		if domRows[i].bytesSent != domRows[j].bytesSent {
			return domRows[i].bytesSent > domRows[j].bytesSent
		}
		return domRows[i].domain < domRows[j].domain
	})

	domainsOut := make([]map[string]any, 0, len(domRows))
	for _, r := range domRows {
		domainsOut = append(domainsOut, map[string]any{
			"domain":      r.domain,
			"username":    r.username,
			"requests":    r.requests,
			"bytes_sent":  r.bytesSent,
			"unique_ips":  r.uniqueIPs,
			"status_2xx":  r.s2xx,
			"status_3xx":  r.s3xx,
			"status_4xx":  r.s4xx,
			"status_5xx":  r.s5xx,
		})
	}

	ipList := make([]*ipAgg, 0, len(globalIPs))
	for _, v := range globalIPs {
		ipList = append(ipList, v)
	}
	sort.Slice(ipList, func(i, j int) bool {
		if ipList[i].requests != ipList[j].requests {
			return ipList[i].requests > ipList[j].requests
		}
		return ipList[i].bytes > ipList[j].bytes
	})
	if len(ipList) > 10 {
		ipList = ipList[:10]
	}
	topIPsOut := make([]map[string]any, 0, len(ipList))
	for _, v := range ipList {
		topIPsOut = append(topIPsOut, map[string]any{
			"ip":         v.ip,
			"requests":   v.requests,
			"bytes_sent": v.bytes,
		})
	}

	summary := map[string]any{
		"total_requests":   totalReq,
		"total_bytes_sent": totalBytes,
		"unique_ips":       len(globalIPs),
		"status_2xx":       total2xx,
		"status_3xx":       total3xx,
		"status_4xx":       total4xx,
		"status_5xx":       total5xx,
	}
	return domainsOut, topIPsOut, summary
}

func collectTrafficAnalytics(resp agentproto.Response, dryRun bool, args map[string]any) agentproto.Response {
	if dryRun {
		resp.OK = true
		resp.DryRun = true
		return resp
	}

	// 1. Sample /proc/net/dev and compute live bytes/sec throughput
	netSampleMu.Lock()
	baseMap := prevNetSample
	baseTime := prevNetTime
	now1 := time.Now()
	snap1 := readProcNetDev()

	var curSnap []netDevCounter
	var elapsedSec float64
	if baseMap != nil && now1.Sub(baseTime) >= 150*time.Millisecond && now1.Sub(baseTime) <= 120*time.Second {
		curSnap = snap1
		elapsedSec = now1.Sub(baseTime).Seconds()
		newMap := make(map[string]netDevCounter, len(snap1))
		for _, c := range snap1 {
			newMap[c.Name] = c
		}
		prevNetSample = newMap
		prevNetTime = now1
	} else {
		baseMap = make(map[string]netDevCounter, len(snap1))
		for _, c := range snap1 {
			baseMap[c.Name] = c
		}
		time.Sleep(200 * time.Millisecond)
		now2 := time.Now()
		snap2 := readProcNetDev()
		curSnap = snap2
		elapsedSec = now2.Sub(now1).Seconds()
		newMap := make(map[string]netDevCounter, len(snap2))
		for _, c := range snap2 {
			newMap[c.Name] = c
		}
		prevNetSample = newMap
		prevNetTime = now2
	}
	netSampleMu.Unlock()

	interfaces := make([]map[string]any, 0, len(curSnap))
	var totalRxBytes, totalTxBytes int64
	var totalRxBps, totalTxBps float64
	primaryIface := ""
	var maxPhysTraffic int64 = -1

	hasPhysical := false
	for _, c := range curSnap {
		if !c.IsVirtual {
			hasPhysical = true
			break
		}
	}

	for _, c := range curSnap {
		var rxBps, txBps float64
		if prev, ok := baseMap[c.Name]; ok && elapsedSec > 0 {
			if c.RxBytes >= prev.RxBytes {
				rxBps = float64(c.RxBytes-prev.RxBytes) / elapsedSec
			}
			if c.TxBytes >= prev.TxBytes {
				txBps = float64(c.TxBytes-prev.TxBytes) / elapsedSec
			}
		}
		if !c.IsVirtual || !hasPhysical {
			totalRxBytes += c.RxBytes
			totalTxBytes += c.TxBytes
			totalRxBps += rxBps
			totalTxBps += txBps
			if c.RxBytes+c.TxBytes > maxPhysTraffic {
				maxPhysTraffic = c.RxBytes + c.TxBytes
				primaryIface = c.Name
			}
		}
		interfaces = append(interfaces, map[string]any{
			"name":       c.Name,
			"is_virtual": c.IsVirtual,
			"rx_bytes":   c.RxBytes,
			"tx_bytes":   c.TxBytes,
			"rx_bps":     rxBps,
			"tx_bps":     txBps,
			"rx_packets": c.RxPackets,
			"tx_packets": c.TxPackets,
			"rx_errors":  c.RxErrors,
			"tx_errors":  c.TxErrors,
			"rx_drops":   c.RxDrops,
			"tx_drops":   c.TxDrops,
		})
	}

	// 2. TCP connection state breakdown
	conns := readTCPConnectionStates()

	// 3. Optional vnStat daily & monthly history
	vnInstalled, vnIface, dailyHist, monthlyHist := collectVnstatHistory(primaryIface)
	if vnIface != "" && primaryIface == "" {
		primaryIface = vnIface
	}

	// 4. Per-domain Nginx HTTP access log aggregation
	domStats, topIPs, httpSummary := collectDomainHTTPStats(args)

	resp.OK = true
	resp.Data = map[string]any{
		"primary_interface": primaryIface,
		"total_rx_bytes":    totalRxBytes,
		"total_tx_bytes":    totalTxBytes,
		"total_rx_bps":      totalRxBps,
		"total_tx_bps":      totalTxBps,
		"interfaces":        interfaces,
		"connections":       conns,
		"vnstat_installed":  vnInstalled,
		"vnstat_interface":  vnIface,
		"daily":             dailyHist,
		"monthly":           monthlyHist,
		"domains":           domStats,
		"top_ips":           topIPs,
		"http_summary":      httpSummary,
	}
	return resp
}
