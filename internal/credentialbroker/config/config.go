// Package config parses credential-broker environment configuration.
package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultDBPath          = "/var/lib/credential-broker/broker.db"
	DefaultNamespace       = "sandbox"
	DefaultGRPCAddr        = ":9001"
	DefaultAdminAddr       = ":9002"
	DefaultResyncPeriod    = 30 * time.Second
	DefaultCleanupInterval = 5 * time.Minute
)

var namespaceRe = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

// Config holds credential-broker runtime settings.
type Config struct {
	DBPath          string
	KEK             string
	KEKFile         string
	Namespace       string
	GRPCAddr        string
	AdminAddr       string
	ResyncPeriod    time.Duration
	CleanupInterval time.Duration

	GitHubAppID             int64
	GitHubInstallationID    int64
	GitHubPrivateKeyPath    string
	GitHubOAuthClientID     string
	GitHubOAuthClientSecret string
	GitHubAPIURL            string
	GitHubOAuthTokenURL     string

	GCPWIFAudience       string
	GCPOIDCTokenFile     string
	GCPSTSURL            string
	GCPIAMCredentialsURL string

	SlackClientID     string
	SlackClientSecret string
	SlackTokenURL     string

	RunnerAuthToken string
	AdminAuthToken  string
	TLSCertFile     string
	TLSKeyFile      string
	TLSClientCAFile string
}

// Parse reads environment variables and validates the result.
func Parse() (Config, error) {
	appID, err := envInt64("GITHUB_APP_ID")
	if err != nil {
		return Config{}, err
	}
	installationID, err := envInt64("GITHUB_APP_INSTALLATION_ID")
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		DBPath:                  envOrDefault("CREDENTIAL_BROKER_DB_PATH", DefaultDBPath),
		KEK:                     os.Getenv("CREDENTIAL_BROKER_KEK"),
		KEKFile:                 os.Getenv("CREDENTIAL_BROKER_KEK_FILE"),
		Namespace:               envOrDefault("CREDENTIAL_BROKER_NAMESPACE", DefaultNamespace),
		GRPCAddr:                envOrDefault("CREDENTIAL_BROKER_GRPC_ADDR", DefaultGRPCAddr),
		AdminAddr:               envOrDefault("CREDENTIAL_BROKER_ADMIN_ADDR", DefaultAdminAddr),
		ResyncPeriod:            envDuration("CREDENTIAL_BROKER_RESYNC_PERIOD", DefaultResyncPeriod),
		CleanupInterval:         envDuration("CREDENTIAL_BROKER_CLEANUP_INTERVAL", DefaultCleanupInterval),
		GitHubAppID:             appID,
		GitHubInstallationID:    installationID,
		GitHubPrivateKeyPath:    os.Getenv("GITHUB_APP_PRIVATE_KEY_PATH"),
		GitHubOAuthClientID:     os.Getenv("GITHUB_OAUTH_CLIENT_ID"),
		GitHubOAuthClientSecret: os.Getenv("GITHUB_OAUTH_CLIENT_SECRET"),
		GitHubAPIURL:            os.Getenv("GITHUB_API_URL"),
		GitHubOAuthTokenURL:     os.Getenv("GITHUB_OAUTH_TOKEN_URL"),
		GCPWIFAudience:          os.Getenv("GCP_WIF_AUDIENCE"),
		GCPOIDCTokenFile:        os.Getenv("GCP_OIDC_TOKEN_FILE"),
		GCPSTSURL:               os.Getenv("GCP_STS_URL"),
		GCPIAMCredentialsURL:    os.Getenv("GCP_IAM_CREDENTIALS_URL"),
		SlackClientID:           os.Getenv("SLACK_CLIENT_ID"),
		SlackClientSecret:       os.Getenv("SLACK_CLIENT_SECRET"),
		SlackTokenURL:           os.Getenv("SLACK_TOKEN_URL"),
		RunnerAuthToken:         strings.TrimSpace(os.Getenv("RUNNER_AUTH_TOKEN")),
		AdminAuthToken:          strings.TrimSpace(os.Getenv("CREDENTIAL_BROKER_ADMIN_AUTH_TOKEN")),
		TLSCertFile:             strings.TrimSpace(os.Getenv("CREDENTIAL_BROKER_TLS_CERT_FILE")),
		TLSKeyFile:              strings.TrimSpace(os.Getenv("CREDENTIAL_BROKER_TLS_KEY_FILE")),
		TLSClientCAFile:         strings.TrimSpace(os.Getenv("CREDENTIAL_BROKER_TLS_CLIENT_CA_FILE")),
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks configuration consistency.
func (c Config) Validate() error {
	if strings.TrimSpace(c.KEK) == "" && strings.TrimSpace(c.KEKFile) == "" {
		return errors.New("CREDENTIAL_BROKER_KEK or CREDENTIAL_BROKER_KEK_FILE is required")
	}
	if strings.TrimSpace(c.DBPath) == "" {
		return errors.New("database path must not be empty")
	}
	if !namespaceRe.MatchString(c.Namespace) {
		return fmt.Errorf("invalid sandbox namespace %q", c.Namespace)
	}
	if strings.TrimSpace(c.GRPCAddr) == "" || strings.TrimSpace(c.AdminAddr) == "" {
		return errors.New("grpc and admin listen addresses must not be empty")
	}
	if c.ResyncPeriod <= 0 {
		return errors.New("resync period must be positive")
	}
	if c.CleanupInterval <= 0 {
		return errors.New("cleanup interval must be positive")
	}
	appParts := 0
	if c.GitHubAppID > 0 {
		appParts++
	}
	if c.GitHubInstallationID > 0 {
		appParts++
	}
	if strings.TrimSpace(c.GitHubPrivateKeyPath) != "" {
		appParts++
	}
	if appParts != 0 && appParts != 3 {
		return errors.New("GITHUB_APP_ID, GITHUB_APP_INSTALLATION_ID, and GITHUB_APP_PRIVATE_KEY_PATH must be set together")
	}
	oauthParts := 0
	if strings.TrimSpace(c.GitHubOAuthClientID) != "" {
		oauthParts++
	}
	if strings.TrimSpace(c.GitHubOAuthClientSecret) != "" {
		oauthParts++
	}
	if oauthParts == 1 {
		return errors.New("GITHUB_OAUTH_CLIENT_ID and GITHUB_OAUTH_CLIENT_SECRET must be set together")
	}
	gcpParts := 0
	if strings.TrimSpace(c.GCPWIFAudience) != "" {
		gcpParts++
	}
	if strings.TrimSpace(c.GCPOIDCTokenFile) != "" {
		gcpParts++
	}
	if gcpParts == 1 {
		return errors.New("GCP_WIF_AUDIENCE and GCP_OIDC_TOKEN_FILE must be set together")
	}
	slackParts := 0
	if strings.TrimSpace(c.SlackClientID) != "" {
		slackParts++
	}
	if strings.TrimSpace(c.SlackClientSecret) != "" {
		slackParts++
	}
	if slackParts == 1 {
		return errors.New("SLACK_CLIENT_ID and SLACK_CLIENT_SECRET must be set together")
	}
	tlsParts := 0
	if strings.TrimSpace(c.TLSCertFile) != "" {
		tlsParts++
	}
	if strings.TrimSpace(c.TLSKeyFile) != "" {
		tlsParts++
	}
	if tlsParts == 1 {
		return errors.New("CREDENTIAL_BROKER_TLS_CERT_FILE and CREDENTIAL_BROKER_TLS_KEY_FILE must be set together")
	}
	if strings.TrimSpace(c.TLSClientCAFile) != "" && tlsParts != 2 {
		return errors.New("CREDENTIAL_BROKER_TLS_CLIENT_CA_FILE requires CREDENTIAL_BROKER_TLS_CERT_FILE and CREDENTIAL_BROKER_TLS_KEY_FILE")
	}
	return nil
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envDuration(key string, def time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return def
	}
	return d
}

func envInt64(key string) (int64, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	return n, nil
}
