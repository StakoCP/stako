// SPDX-License-Identifier: MIT
package main

import "testing"

func TestParseNginxAccessLine(t *testing.T) {
	cases := []struct {
		line       string
		wantIP     string
		wantStatus int
		wantBytes  int64
		wantOK     bool
	}{
		{
			line:       `203.0.113.42 - - [02/Dec/2026:22:10:15 +0700] "GET /api/v1/health HTTP/2.0" 200 1842 "https://example.com/" "Mozilla/5.0"`,
			wantIP:     "203.0.113.42",
			wantStatus: 200,
			wantBytes:  1842,
			wantOK:     true,
		},
		{
			line:       `2001:db8::1 - mad [02/Dec/2026:22:11:00 +0700] "POST /upload?name=test%20file HTTP/1.1" 413 512 "-" "curl/8.5.0"`,
			wantIP:     "2001:db8::1",
			wantStatus: 413,
			wantBytes:  512,
			wantOK:     true,
		},
		{
			line:   "invalid line without quotes",
			wantOK: false,
		},
	}

	for _, tc := range cases {
		ip, st, bs, ok := parseNginxAccessLine(tc.line)
		if ok != tc.wantOK {
			t.Fatalf("parse(%q) ok=%v want %v", tc.line, ok, tc.wantOK)
		}
		if !ok {
			continue
		}
		if ip != tc.wantIP || st != tc.wantStatus || bs != tc.wantBytes {
			t.Fatalf("parse(%q) = (%q, %d, %d), want (%q, %d, %d)", tc.line, ip, st, bs, tc.wantIP, tc.wantStatus, tc.wantBytes)
		}
	}
}

func TestSanitizeGoAccessJSON(t *testing.T) {
	raw := " [PARSING /home/mad/web/blog.madxion.biz.id/logs/access.log] {0} @ {0/s}\n{\"general\": {\"total_requests\": 271, \"unique_visitors\": 51}}\n"
	got := sanitizeGoAccessJSON(raw)
	want := `{"general": {"total_requests": 271, "unique_visitors": 51}}`
	if got != want {
		t.Fatalf("sanitizeGoAccessJSON = %q, want %q", got, want)
	}
}

func TestNormalizePostgresCIDR(t *testing.T) {
	if got := normalizePostgresCIDR("127.0.0.1"); len(got) != 0 {
		t.Fatalf("expected nil for 127.0.0.1, got %v", got)
	}
	if got := normalizePostgresCIDR("172.17.0.1"); len(got) != 2 || got[0] != "172.17.0.1/32" || got[1] != "172.16.0.0/12" {
		t.Fatalf("unexpected docker gateway cidrs: %v", got)
	}
	if got := normalizePostgresCIDR("10.3.0.96"); len(got) != 1 || got[0] != "10.3.0.96/32" {
		t.Fatalf("unexpected ip cidr: %v", got)
	}
}
