// SPDX-License-Identifier: MIT
package api

import (
	"net/http"
	"time"

	"github.com/StakoCP/stako/internal/agentproto"
)

func (s *Server) handleTrafficAnalytics(w http.ResponseWriter, r *http.Request) {
	ac := GetAuth(r)
	if ac.User.Role != "admin" {
		WriteProblem(w, http.StatusForbidden, "forbidden", "Admin only", "")
		return
	}

	users, _, _ := s.store.ListUsers(r.Context(), nil, "", 500, 0)
	userMap := make(map[string]string, len(users))
	for _, u := range users {
		userMap[u.ID] = u.Username
	}

	domains, _, _ := s.store.ListDomains(r.Context(), nil, nil, "", 500, 0)
	domSpecs := make([]map[string]string, 0, len(domains))
	for _, d := range domains {
		uname := userMap[d.UserID]
		if uname == "" {
			uname = "admin"
		}
		domSpecs = append(domSpecs, map[string]string{
			"domain":   d.Domain,
			"username": uname,
		})
	}

	resp, err := s.agent.Call(r.Context(), agentproto.CmdTrafficAnalytics, map[string]any{
		"domains": domSpecs,
	})
	if err != nil || !resp.OK {
		msg := ""
		if err != nil {
			msg = err.Error()
		} else {
			msg = resp.Error
		}
		WriteProblem(w, http.StatusInternalServerError, "internal", "Failed to collect VPS traffic analytics", msg)
		return
	}

	now := time.Now().UTC()
	if resp.DryRun && resp.Data["interfaces"] == nil {
		domSample := make([]map[string]any, 0, len(domSpecs))
		var sumReq, sum2xx, sum3xx, sum4xx, sum5xx int
		var sumBytes int64
		for i, ds := range domSpecs {
			reqs := 1240 - (i * 210)
			if reqs < 85 {
				reqs = 85
			}
			bs := int64(reqs) * 24576
			s2 := int(float64(reqs) * 0.90)
			s3 := int(float64(reqs) * 0.06)
			s4 := int(float64(reqs) * 0.03)
			s5 := reqs - s2 - s3 - s4
			domSample = append(domSample, map[string]any{
				"domain":     ds["domain"],
				"username":   ds["username"],
				"requests":   reqs,
				"bytes_sent": bs,
				"unique_ips": reqs / 7,
				"status_2xx": s2,
				"status_3xx": s3,
				"status_4xx": s4,
				"status_5xx": s5,
			})
			sumReq += reqs
			sumBytes += bs
			sum2xx += s2
			sum3xx += s3
			sum4xx += s4
			sum5xx += s5
		}

		daily := make([]map[string]any, 0, 7)
		for i := 6; i >= 0; i-- {
			d := now.AddDate(0, 0, -i)
			daily = append(daily, map[string]any{
				"label":    d.Format("2006-01-02"),
				"rx_bytes": int64(420+((7-i)*65)) * 1024 * 1024,
				"tx_bytes": int64(980+((7-i)*140)) * 1024 * 1024,
			})
		}

		monthly := make([]map[string]any, 0, 3)
		for i := 2; i >= 0; i-- {
			m := now.AddDate(0, -i, 0)
			monthly = append(monthly, map[string]any{
				"label":    m.Format("2006-01"),
				"rx_bytes": int64(14+(3-i)*4) * 1024 * 1024 * 1024,
				"tx_bytes": int64(38+(3-i)*9) * 1024 * 1024 * 1024,
			})
		}

		WriteJSON(w, http.StatusOK, map[string]any{
			"primary_interface": "eth0",
			"total_rx_bytes":    int64(24850) * 1024 * 1024,
			"total_tx_bytes":    int64(68420) * 1024 * 1024,
			"total_rx_bps":      185400.0,
			"total_tx_bps":      642800.0,
			"interfaces": []map[string]any{
				{
					"name": "eth0", "is_virtual": false,
					"rx_bytes": int64(24850) * 1024 * 1024, "tx_bytes": int64(68420) * 1024 * 1024,
					"rx_bps": 185400.0, "tx_bps": 642800.0,
					"rx_packets": 18420110, "tx_packets": 22910440,
					"rx_errors": 0, "tx_errors": 0, "rx_drops": 0, "tx_drops": 0,
				},
				{
					"name": "docker0", "is_virtual": true,
					"rx_bytes": int64(1240) * 1024 * 1024, "tx_bytes": int64(3180) * 1024 * 1024,
					"rx_bps": 12400.0, "tx_bps": 34200.0,
					"rx_packets": 920410, "tx_packets": 1104220,
					"rx_errors": 0, "tx_errors": 0, "rx_drops": 0, "tx_drops": 0,
				},
			},
			"connections": map[string]int{
				"total": 64, "established": 38, "time_wait": 14, "listen": 10, "other": 2,
			},
			"vnstat_installed": true,
			"vnstat_interface": "eth0",
			"daily":            daily,
			"monthly":          monthly,
			"domains":          domSample,
			"top_ips": []map[string]any{
				{"ip": "203.0.113.42", "requests": 312, "bytes_sent": 7864320},
				{"ip": "198.51.100.19", "requests": 198, "bytes_sent": 4718592},
			},
			"http_summary": map[string]any{
				"total_requests":   sumReq,
				"total_bytes_sent": sumBytes,
				"unique_ips":       184,
				"status_2xx":       sum2xx,
				"status_3xx":       sum3xx,
				"status_4xx":       sum4xx,
				"status_5xx":       sum5xx,
			},
			"timestamp": now.Format(time.RFC3339),
		})
		return
	}

	out := make(map[string]any, len(resp.Data)+1)
	for k, v := range resp.Data {
		out[k] = v
	}
	out["timestamp"] = now.Format(time.RFC3339)
	WriteJSON(w, http.StatusOK, out)
}
