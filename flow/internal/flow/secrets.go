package flow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ReadConfigSecret resolves a reference such as config.conf:VPS_PASS.
// It is intentionally small and compatible with the existing shell config.
func ReadConfigSecret(ref string) (string, error) {
	parts := strings.SplitN(ref, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", fmt.Errorf("invalid secret reference %q", ref)
	}
	path := parts[0]
	if !filepath.IsAbs(path) {
		cwd, _ := os.Getwd()
		path = filepath.Join(cwd, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read secret file: %w", err)
	}
	key := parts[1]
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, key+"=") {
			value := strings.TrimSpace(strings.TrimPrefix(line, key+"="))
			return strings.Trim(value, "\"'"), nil
		}
	}
	return "", fmt.Errorf("secret key %q not found", key)
}
