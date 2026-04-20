package config

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	Port          string
	DBDSN         string
	JWTSecret     string
	AllowedOrigin string
	AdminEmail    string
	AdminPassword string
	// EncryptionKey is a 32-byte key (hex-encoded in env) used for AES-256-GCM
	// encryption of sensitive config values at rest. Defaults to a zero key in
	// dev — MUST be overridden in production.
	EncryptionKey []byte
}

// Validate returns an error if the config contains insecure default values that
// must be overridden before running in production.
func (c Config) Validate() error {
	var issues []string
	if c.JWTSecret == "change-me-in-production" {
		issues = append(issues, "JWT_SECRET is set to the insecure default — set a strong random value")
	}
	if c.AdminPassword == "changeme" {
		issues = append(issues, "ADMIN_PASSWORD is set to the insecure default — set a strong password")
	}
	if len(issues) > 0 {
		return fmt.Errorf("insecure configuration: %s", strings.Join(issues, "; "))
	}
	return nil
}

func Load() Config {
	return Config{
		Port:          getEnv("PORT", "8080"),
		DBDSN:         getEnv("DB_DSN", "s3video.db"),
		JWTSecret:     getEnv("JWT_SECRET", "change-me-in-production"),
		AllowedOrigin: getEnv("ALLOWED_ORIGIN", "http://localhost:3000"),
		AdminEmail:    getEnv("ADMIN_EMAIL", "admin@example.com"),
		AdminPassword: getEnv("ADMIN_PASSWORD", "changeme"),
		EncryptionKey: loadEncryptionKey(),
	}
}

// loadEncryptionKey reads ENCRYPTION_KEY as a 64-character hex string and
// returns the decoded 32 bytes. Falls back to a zero key if unset (dev only).
func loadEncryptionKey() []byte {
	hex := os.Getenv("ENCRYPTION_KEY")
	if len(hex) == 64 {
		key, err := hexDecode(hex)
		if err == nil && len(key) == 32 {
			return key
		}
	}
	// Dev fallback: all-zero key. Log a warning via stderr.
	_, _ = os.Stderr.WriteString("WARNING: ENCRYPTION_KEY not set — using insecure zero key\n")
	return make([]byte, 32)
}

func hexDecode(s string) ([]byte, error) {
	b := make([]byte, len(s)/2)
	for i := range b {
		hi := hexNibble(s[2*i])
		lo := hexNibble(s[2*i+1])
		if hi < 0 || lo < 0 {
			return nil, fmt.Errorf("invalid hex at %d", i)
		}
		b[i] = byte(hi<<4 | lo)
	}
	return b, nil
}

func hexNibble(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
