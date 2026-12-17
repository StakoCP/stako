// SPDX-License-Identifier: MIT
package render

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"
)

const olsVhostTmplRaw = `# Managed by Stako. Do not edit manually.
docRoot                   {{ .Docroot }}
vhDomain                  {{ .Domain }}
{{- if .Aliases }}
vhAliases                 {{ joinSpaces .Aliases }}
{{- end }}
enableGzip                1
enableBr                  1

errorlog /home/{{ .Username }}/web/{{ .Domain }}/logs/error.log {
  useServer               0
  logLevel                ERROR
  rollingSize             10M
}

accesslog /home/{{ .Username }}/web/{{ .Domain }}/logs/access.log {
  useServer               0
  logFormat               "%h %l %u %t \"%r\" %>s %b \"%{Referer}i\" \"%{User-agent}i\""
  logHeaders              5
  rollingSize             20M
  keepDays                30
}

index {
  useServer               0
  indexFiles              index.php, index.html
}

rewrite {
  enable                  1
  autoLoadHtaccess        1
}

{{- if .ProxyTarget }}

extprocessor stako_proxy {
  type                    proxy
  address                 {{ .ProxyTarget }}
  maxConns                100
  pcKeepAliveTimeout      60
  initTimeout             60
  retryTimeout            0
  respBuffer              0
}

context / {
  type                    proxy
  handler                 stako_proxy
  addDefaultCharset       off
}
{{- else if .PHPVersion }}

scripthandler {
  add                     lsapi:lsphp_{{ .Username }} php
}

extprocessor lsphp_{{ .Username }} {
  type                    lsapi
  address                 uds://tmp/lshttpd/lsphp_{{ .Username }}.sock
  maxConns                35
  env                     PHP_LSAPI_CHILDREN=35
  env                     LSAPI_AVOID_FORK=200M
  initTimeout             60
  retryTimeout            0
  persistConn             1
  respBuffer              0
  autoStart               2
  path                    {{ lsphpBin .PHPVersion }}
  backlog                 100
  instances               1
  runOnStartUp            3
  extUser                 {{ .Username }}
  extGroup                {{ .Username }}
  memSoftLimit            2047M
  memHardLimit            2047M
  procSoftLimit           400
  procHardLimit           500
}
{{- end }}

{{- if .SSLEnabled }}

vhssl {
  keyFile                 {{ .SSLKeyPath }}
  certFile                {{ .SSLCertPath }}
  certChain               1
  sslProtocol             24
  enableECDHE             1
  renegProtection         1
  sslSessionCache         1
}
{{- end }}
`

var olsFuncMap = template.FuncMap{
	"joinSpaces": func(s []string) string { return strings.Join(s, ", ") },
	"lsphpBin": func(ver string) string {
		digits := strings.ReplaceAll(strings.TrimSpace(ver), ".", "")
		if digits == "" {
			digits = "83"
		}
		return fmt.Sprintf("/usr/local/lsws/lsphp%s/bin/lsphp", digits)
	},
}

var olsVhostTmpl = template.Must(template.New("ols_vhost").Funcs(olsFuncMap).Parse(olsVhostTmplRaw))

// RenderOLSVhost renders an OpenLiteSpeed standalone vhconf.conf for a domain.
func RenderOLSVhost(d DomainVhostData) (string, error) {
	sanitizeProxyData(&d)
	if d.SSLCertPath == "" {
		d.SSLCertPath = fmt.Sprintf("/etc/letsencrypt/live/%s/fullchain.pem", d.Domain)
	}
	if d.SSLKeyPath == "" {
		d.SSLKeyPath = fmt.Sprintf("/etc/letsencrypt/live/%s/privkey.pem", d.Domain)
	}
	var buf bytes.Buffer
	if err := olsVhostTmpl.Execute(&buf, d); err != nil {
		return "", err
	}
	return buf.String(), nil
}
