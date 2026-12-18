package config

import (
	"os"
	"path/filepath"
	"testing"
)

const devYAML = "env: dev\nhttp:\n  addr: 127.0.0.1:8080\n"

func TestLoad(t *testing.T) {
	tests := []struct {
		name        string
		yaml        string
		env         map[string]string
		wantEnv     Environment
		wantAddr    string
		wantInbound bool
	}{
		{
			name:    "file only",
			yaml:    devYAML,
			wantEnv: Dev, wantAddr: "127.0.0.1:8080", wantInbound: true,
		},
		{
			name:    "environment variables win over the file",
			yaml:    devYAML,
			env:     map[string]string{"RELTIX_ENV": "prod", "RELTIX_HTTP__ADDR": "127.0.0.1:9000"},
			wantEnv: Prod, wantAddr: "127.0.0.1:9000", wantInbound: false,
		},
		{
			name:    "inbound cannot be enabled in prod",
			yaml:    "env: prod\nhttp:\n  addr: 127.0.0.1:8080\ngateway:\n  EnableInbound: true\n",
			env:     map[string]string{"RELTIX_GATEWAY__ENABLEINBOUND": "true"},
			wantEnv: Prod, wantAddr: "127.0.0.1:8080", wantInbound: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			cfg, err := Load(writeConfig(t, tt.yaml))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}

			if cfg.Env != tt.wantEnv {
				t.Errorf("Env = %q, want %q", cfg.Env, tt.wantEnv)
			}
			if cfg.HTTP.Addr != tt.wantAddr {
				t.Errorf("HTTP.Addr = %q, want %q", cfg.HTTP.Addr, tt.wantAddr)
			}
			if cfg.Gateway.EnableInbound != tt.wantInbound {
				t.Errorf("Gateway.EnableInbound = %v, want %v", cfg.Gateway.EnableInbound, tt.wantInbound)
			}
		})
	}
}

func TestLoadReadsDatabaseURLFromEnvironment(t *testing.T) {
	const want = "postgres://user:secret@localhost:5432/db?sslmode=disable"
	t.Setenv("RELTIX_INQUIRY__DATABASE_URL", want)

	cfg, err := Load(writeConfig(t, devYAML))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Inquiry.DatabaseURL != want {
		t.Errorf("Inquiry.DatabaseURL = %q, want %q", cfg.Inquiry.DatabaseURL, want)
	}
}

func TestLoadReadsTelegramBotTokenFromEnvironment(t *testing.T) {
	t.Setenv("RELTIX_GATEWAY__TELEGRAM_BOT_TOKEN", "secret")

	cfg, err := Load(writeConfig(t, devYAML))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Gateway.TelegramBotToken != "secret" {
		t.Errorf("Gateway.TelegramBotToken = %q, want secret", cfg.Gateway.TelegramBotToken)
	}
}

func TestLoadReadsLLMSettingsFromEnvironment(t *testing.T) {
	t.Setenv("RELTIX_LLM__API_KEY", "secret")
	t.Setenv("RELTIX_AGENT__INQUIRY_SUMMARY__MODEL", "test-model")
	t.Setenv("RELTIX_AGENT__INQUIRY_SUMMARY__MAX_TOKENS", "2048")

	cfg, err := Load(writeConfig(t, devYAML))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.LLM.APIKey != "secret" {
		t.Errorf("LLM.APIKey = %q, want secret", cfg.LLM.APIKey)
	}
	if s := cfg.Agent.InquirySummary; s.Model != "test-model" || s.MaxTokens != 2048 {
		t.Errorf("Agent.InquirySummary = %+v, want model test-model and max tokens 2048", s)
	}
}

func TestLoadRejectsInvalidConfig(t *testing.T) {
	tests := []struct {
		name string
		yaml string
	}{
		{"unknown environment", "env: staging\nhttp:\n  addr: 127.0.0.1:8080\n"},
		{"missing environment", "http:\n  addr: 127.0.0.1:8080\n"},
		{"missing address", "env: dev\n"},
		{"malformed YAML", "env: [dev\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Load(writeConfig(t, tt.yaml)); err == nil {
				t.Error("Load succeeded, want an error")
			}
		})
	}

	t.Run("missing file", func(t *testing.T) {
		if _, err := Load(filepath.Join(t.TempDir(), "config.yml")); err == nil {
			t.Error("Load succeeded, want an error")
		}
	})
}

func writeConfig(t *testing.T, yaml string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
