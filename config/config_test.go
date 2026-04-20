package config_test

import (
	"testing"

	"github.com/org/s3-video-manager/config"
)

func TestValidate_DefaultJWTSecret(t *testing.T) {
	cfg := config.Config{JWTSecret: "change-me-in-production", AdminPassword: "strong-pass"}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for default JWTSecret, got nil")
	}
}

func TestValidate_DefaultAdminPassword(t *testing.T) {
	cfg := config.Config{JWTSecret: "strong-secret", AdminPassword: "changeme"}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for default AdminPassword, got nil")
	}
}

func TestValidate_BothDefaults(t *testing.T) {
	cfg := config.Config{JWTSecret: "change-me-in-production", AdminPassword: "changeme"}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error when both defaults are set, got nil")
	}
}

func TestValidate_SecureValues(t *testing.T) {
	cfg := config.Config{JWTSecret: "s3cr3t-k3y-abc123", AdminPassword: "h@rdP@ssw0rd!"}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected nil for secure config, got: %v", err)
	}
}
