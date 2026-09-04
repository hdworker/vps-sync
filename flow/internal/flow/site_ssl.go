package flow

import (
	"encoding/base64"
	"fmt"
	"strings"
)

// SiteSSLConfig describes a single nginx site backed by a local ACME
// certificate. Secret values are intentionally absent from this structure.
type SiteSSLConfig struct {
	Domain   string `json:"domain"`
	Email    string `json:"email"`
	WebRoot  string `json:"web_root"`
	Upstream string `json:"upstream"`
}

func BuildSiteSSLSteps(config SiteSSLConfig) ([]BootstrapStep, error) {
	if !validDomain(config.Domain) {
		return nil, fmt.Errorf("invalid domain %q", config.Domain)
	}
	if config.Email == "" || strings.ContainsAny(config.Email, "\r\n \t'") {
		return nil, fmt.Errorf("invalid email")
	}
	if config.WebRoot == "" {
		config.WebRoot = "/var/www/" + config.Domain
	}
	if !strings.HasPrefix(config.WebRoot, "/") || strings.ContainsAny(config.WebRoot, "\r\n") {
		return nil, fmt.Errorf("web root must be an absolute remote path")
	}
	if config.Upstream == "" {
		config.Upstream = "http://127.0.0.1:3000"
	}
	if (!strings.HasPrefix(config.Upstream, "http://") && !strings.HasPrefix(config.Upstream, "https://")) || strings.ContainsAny(config.Upstream, "\r\n \t'") {
		return nil, fmt.Errorf("upstream must be an http(s) URL")
	}

	domain := shellQuote(config.Domain)
	email := shellQuote(config.Email)
	webRoot := shellQuote(config.WebRoot)
	sitePath := shellQuote("/etc/nginx/sites-available/" + config.Domain + ".conf")
	encodedHTTP := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf(`server {
    listen 80;
    listen [::]:80;
    server_name %s;
    root %s;
    location /.well-known/acme-challenge/ { try_files $uri =404; }
    location / { return 404; }
}
`, config.Domain, config.WebRoot)))
	encodedTLS := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf(`server {
    listen 80;
    listen [::]:80;
    server_name %s;
    location /.well-known/acme-challenge/ { root %s; try_files $uri =404; }
    location / { return 301 https://$host$request_uri; }
}

server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name %s;

    ssl_certificate /etc/letsencrypt/live/%s/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/%s/privkey.pem;
    include /etc/letsencrypt/options-ssl-nginx.conf;
    ssl_dhparam /etc/letsencrypt/ssl-dhparams.pem;

    location / {
        proxy_pass %s;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
`, config.Domain, config.WebRoot, config.Domain, config.Domain, config.Domain, config.Upstream)))
	return []BootstrapStep{
		{Name: "preflight", Script: fmt.Sprintf("set -Eeuo pipefail\ntest \"$(id -u)\" -eq 0 || { echo \"site SSL flow must connect as root\" >&2; exit 1; }\ncommand -v apt-get\ncommand -v getent\ngetent hosts %s\n", domain)},
		{Name: "packages", Script: "set -Eeuo pipefail\nexport DEBIAN_FRONTEND=noninteractive\napt-get update\napt-get install -y nginx certbot curl ufw\n"},
		{Name: "firewall", Script: "set -Eeuo pipefail\nufw allow OpenSSH\nufw allow 80/tcp\nufw allow 443/tcp\nufw --force enable\n"},
		{Name: "http_acme", Script: fmt.Sprintf("set -Eeuo pipefail\ninstall -d -m 0755 %s\nprintf '%%s' %s | base64 --decode > %s\nln -sfn %s /etc/nginx/sites-enabled/%s.conf\nnginx -t\nsystemctl enable --now nginx\nsystemctl reload nginx\n", webRoot, shellQuote(encodedHTTP), sitePath, sitePath, config.Domain)},
		{Name: "certificate", Script: fmt.Sprintf("set -Eeuo pipefail\ncertbot certonly --webroot -w %s -d %s --email %s --agree-tos --non-interactive --keep-until-expiring\n", webRoot, domain, email)},
		{Name: "https_config", Script: fmt.Sprintf("set -Eeuo pipefail\nprintf '%%s' %s | base64 --decode > %s\nln -sfn %s /etc/nginx/sites-enabled/%s.conf\ninstall -d -m 0755 /etc/letsencrypt/renewal-hooks/deploy\nprintf '%%s\\n' '#!/bin/sh' 'systemctl reload nginx' > /etc/letsencrypt/renewal-hooks/deploy/flow-nginx-reload\nchmod 0755 /etc/letsencrypt/renewal-hooks/deploy/flow-nginx-reload\nnginx -t\nsystemctl reload nginx\n", shellQuote(encodedTLS), sitePath, sitePath, config.Domain)},
		{Name: "health", Script: fmt.Sprintf("set -Eeuo pipefail\ncurl --fail --silent --show-error --max-time 20 https://%s/ >/dev/null\nprintf 'HTTPS_OK %s\\n' %s\n", config.Domain, config.Domain, domain)},
	}, nil
}

func validDomain(value string) bool {
	if value == "" || strings.HasPrefix(value, ".") || strings.HasSuffix(value, ".") || strings.Contains(value, "..") {
		return false
	}
	for _, char := range value {
		if !(char == '.' || char == '-' || char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9') {
			return false
		}
	}
	return true
}
