package flow

import (
	"encoding/base64"
	"regexp"
	"strings"
	"testing"
)

func TestBuildSiteSSLSteps(t *testing.T) {
	steps, err := BuildSiteSSLSteps(SiteSSLConfig{
		Domain:   "example.com",
		Email:    "ops@example.com",
		Upstream: "http://127.0.0.1:3000",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 8 {
		t.Fatalf("steps = %d, want 8", len(steps))
	}
	if steps[3].Name != "replace_conflicts" {
		t.Fatalf("step 4 = %q, want replace_conflicts", steps[3].Name)
	}
	all := ""
	for _, step := range steps {
		all += step.Script + "\n"
	}
	for _, want := range []string{
		"apt-get install -y nginx certbot curl ufw",
		"ufw allow 80/tcp",
		"ufw allow 443/tcp",
		"/etc/nginx/.flow-backup-example.com",
		"certbot certonly --webroot",
		"flow-nginx-reload",
		"trap restore_nginx_site ERR",
		"mv -f \"$tmp_path\" \"$site_path\"",
		"curl --fail --silent --show-error --max-time 20 https://example.com/",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("generated flow does not contain %q", want)
		}
	}
	decoded := ""
	for _, encoded := range regexp.MustCompile(`'([A-Za-z0-9+/=]+)'`).FindAllStringSubmatch(all, -1) {
		value, err := base64.StdEncoding.DecodeString(encoded[1])
		if err == nil {
			decoded += string(value)
		}
	}
	for _, want := range []string{"listen 443 ssl", "https://$host$request_uri", "ssl_certificate /etc/letsencrypt/live/example.com/fullchain.pem"} {
		if !strings.Contains(decoded, want) {
			t.Errorf("decoded generated config does not contain %q", want)
		}
	}
}

func TestBuildSiteSSLRejectsUnsafeInputs(t *testing.T) {
	cases := []SiteSSLConfig{
		{Domain: "example.com; id", Email: "ops@example.com"},
		{Domain: "example.com", Email: "ops@example.com", Upstream: "http://127.0.0.1:3000; id"},
		{Domain: "example.com", Email: "ops@example.com", WebRoot: "relative"},
	}
	for _, config := range cases {
		if _, err := BuildSiteSSLSteps(config); err == nil {
			t.Errorf("config %+v was accepted", config)
		}
	}
}

func TestBuildSiteSSLRejectsDuplicateAlias(t *testing.T) {
	_, err := BuildSiteSSLSteps(SiteSSLConfig{
		Domain:  "example.com",
		Aliases: []string{"example.com"},
		Email:   "ops@example.com",
	})
	if err == nil {
		t.Fatal("duplicate primary domain alias was accepted")
	}
}
