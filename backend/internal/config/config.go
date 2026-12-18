// Package config loads the server's configuration. Packages declare their own
// Config struct and receive it from cmd/server; they never import this package.
package config

import (
	"errors"
	"fmt"
	"strings"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env/v2"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"

	"github.com/ShapedTime/reltix-case-study/backend/internal/agent"
	"github.com/ShapedTime/reltix-case-study/backend/internal/gateway"
	"github.com/ShapedTime/reltix-case-study/backend/internal/inbox"
	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

const envPrefix = "RELTIX_"

type Environment string

const (
	Dev  Environment = "dev"
	Prod Environment = "prod"
)

type Config struct {
	Env     Environment    `koanf:"env"`
	HTTP    HTTP           `koanf:"http"`
	Gateway gateway.Config `koanf:"gateway"`
	Inquiry inquiry.Config `koanf:"inquiry"`
	Inbox   inbox.Config   `koanf:"inbox"`
	LLM     llm.Config     `koanf:"llm"`
	Agent   agent.Config   `koanf:"agent"`
}

type HTTP struct {
	Addr string `koanf:"addr"`
}

// Load reads the YAML file at path, then applies RELTIX_* environment variables on top.
func Load(path string) (Config, error) {
	k := koanf.New(".")
	if err := k.Load(file.Provider(path), yaml.Parser()); err != nil {
		return Config{}, fmt.Errorf("read config file %q: %w", path, err)
	}
	if err := k.Load(env.Provider(".", env.Opt{Prefix: envPrefix, TransformFunc: envKey}), nil); err != nil {
		return Config{}, fmt.Errorf("read config from environment: %w", err)
	}

	var cfg Config
	if err := k.Unmarshal("", &cfg); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}
	if err := cfg.validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}

	cfg.Gateway.EnableInbound = cfg.Env == Dev
	return cfg, nil
}

// envKey maps RELTIX_HTTP__ADDR to http.addr. Nesting takes a double underscore
// so that keys can contain single ones.
func envKey(name, value string) (string, any) {
	key := strings.ToLower(strings.TrimPrefix(name, envPrefix))
	return strings.ReplaceAll(key, "__", "."), value
}

func (c Config) validate() error {
	if c.Env != Dev && c.Env != Prod {
		return fmt.Errorf("env must be %q or %q, got %q", Dev, Prod, c.Env)
	}
	// net/http treats an empty address as port 80 on all interfaces.
	if c.HTTP.Addr == "" {
		return errors.New("http.addr is required")
	}
	return nil
}
