package config

import (
	"fmt"
	"strings"

	"github.com/caarlos0/env/v11"
)

// Config holds runtime configuration for the nostr-client server.
type Config struct {
	ListenAddr        string   `env:"NOSTR_CLIENT_LISTEN_ADDR" envDefault:":8080"`
	AppName           string   `env:"NOSTR_CLIENT_APP_NAME" envDefault:"Nostr Client"`
	DevProxyURL       string   `env:"NOSTR_CLIENT_DEV_PROXY_URL"`
	BootstrapRelays   []string `env:"NOSTR_CLIENT_BOOTSTRAP_RELAYS" envSeparator:"," envDefault:"wss://purplepag.es,wss://indexer.coracle.social,wss://relay.damus.io,wss://nos.lol"`
	DefaultRelays     []string `env:"NOSTR_CLIENT_DEFAULT_RELAYS" envSeparator:"," envDefault:"wss://relay.damus.io,wss://nos.lol,wss://relay.nostr.band,wss://yabu.me"`
	Nip46Relays       []string `env:"NOSTR_CLIENT_NIP46_RELAYS" envSeparator:"," envDefault:"wss://relay.nsec.app,wss://relay.damus.io,wss://nos.lol"`
	BlossomServers    []string `env:"NOSTR_CLIENT_BLOSSOM_SERVERS" envSeparator:"," envDefault:"https://blossom.primal.net,https://cdn.satellite.earth"`
	DefaultNip96URL   string   `env:"NOSTR_CLIENT_DEFAULT_NIP96_URL" envDefault:"https://nostr.build/api/v2/nip96/upload"`
	MaxOutboxRelays   int      `env:"NOSTR_CLIENT_MAX_OUTBOX_RELAYS" envDefault:"12"`
}

// PublicConfig is exposed to the browser via GET /api/config.
type PublicConfig struct {
	AppName         string   `json:"appName"`
	BootstrapRelays []string `json:"bootstrapRelays"`
	DefaultRelays   []string `json:"defaultRelays"`
	Nip46Relays     []string `json:"nip46Relays"`
	BlossomServers  []string `json:"blossomServers"`
	DefaultNip96URL string   `json:"defaultNip96Url"`
	MaxOutboxRelays int      `json:"maxOutboxRelays"`
}

// Load parses Config from environment variables.
func Load() (Config, error) {
	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return Config{}, fmt.Errorf("parse environment config: %w", err)
	}
	cfg.BootstrapRelays = cleanList(cfg.BootstrapRelays)
	cfg.DefaultRelays = cleanList(cfg.DefaultRelays)
	cfg.Nip46Relays = cleanList(cfg.Nip46Relays)
	cfg.BlossomServers = cleanList(cfg.BlossomServers)
	if cfg.MaxOutboxRelays <= 0 {
		cfg.MaxOutboxRelays = 12
	}
	return cfg, nil
}

// Public returns the browser-safe subset of configuration.
func (c Config) Public() PublicConfig {
	return PublicConfig{
		AppName:         c.AppName,
		BootstrapRelays: c.BootstrapRelays,
		DefaultRelays:   c.DefaultRelays,
		Nip46Relays:     c.Nip46Relays,
		BlossomServers:  c.BlossomServers,
		DefaultNip96URL: c.DefaultNip96URL,
		MaxOutboxRelays: c.MaxOutboxRelays,
	}
}

func cleanList(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		trimmed := strings.TrimSpace(s)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
