package config

import (
	"strings"
	"testing"
	"time"
)

func setMinimalEnv(t *testing.T) {
	t.Helper()
	t.Setenv("CREDENTIAL_BROKER_KEK", strings.Repeat("k", 32))
}

func TestDefaults(t *testing.T) {
	setMinimalEnv(t)
	cfg, err := Parse()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DBPath != DefaultDBPath || cfg.Namespace != DefaultNamespace || cfg.GRPCAddr != DefaultGRPCAddr || cfg.AdminAddr != DefaultAdminAddr {
		t.Fatalf("defaults = %+v", cfg)
	}
	if cfg.ResyncPeriod != DefaultResyncPeriod || cfg.CleanupInterval != DefaultCleanupInterval {
		t.Fatalf("intervals = %+v", cfg)
	}
}

func TestEnvOverrides(t *testing.T) {
	setMinimalEnv(t)
	t.Setenv("CREDENTIAL_BROKER_DB_PATH", "/tmp/broker.db")
	t.Setenv("CREDENTIAL_BROKER_NAMESPACE", "sandboxes")
	t.Setenv("CREDENTIAL_BROKER_GRPC_ADDR", ":19001")
	t.Setenv("CREDENTIAL_BROKER_ADMIN_ADDR", ":19002")
	t.Setenv("CREDENTIAL_BROKER_RESYNC_PERIOD", "45s")
	t.Setenv("CREDENTIAL_BROKER_CLEANUP_INTERVAL", "2m")
	t.Setenv("GITHUB_APP_ID", "123")
	t.Setenv("GITHUB_APP_INSTALLATION_ID", "456")
	t.Setenv("GITHUB_APP_PRIVATE_KEY_PATH", "/etc/github/app.pem")
	t.Setenv("GITHUB_OAUTH_CLIENT_ID", "client")
	t.Setenv("GITHUB_OAUTH_CLIENT_SECRET", "secret")
	t.Setenv("GCP_WIF_AUDIENCE", "//iam.googleapis.com/projects/p/locations/global/workloadIdentityPools/w/providers/pocket")
	t.Setenv("GCP_OIDC_TOKEN_FILE", "/var/run/secrets/pocket/token")
	t.Setenv("SLACK_CLIENT_ID", "slack-client")
	t.Setenv("SLACK_CLIENT_SECRET", "slack-secret")
	t.Setenv("SLACK_TOKEN_URL", "https://slack.example/api/oauth.v2.access")

	cfg, err := Parse()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DBPath != "/tmp/broker.db" || cfg.Namespace != "sandboxes" || cfg.GRPCAddr != ":19001" || cfg.AdminAddr != ":19002" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if cfg.ResyncPeriod != 45*time.Second || cfg.CleanupInterval != 2*time.Minute {
		t.Fatalf("intervals = %+v", cfg)
	}
	if cfg.GitHubAppID != 123 || cfg.GitHubInstallationID != 456 {
		t.Fatalf("github ids = %+v", cfg)
	}
	if cfg.GitHubPrivateKeyPath == "" || cfg.GitHubOAuthClientID != "client" || cfg.GCPWIFAudience == "" {
		t.Fatalf("provider config = %+v", cfg)
	}
	if cfg.SlackClientID != "slack-client" || cfg.SlackClientSecret != "slack-secret" || cfg.SlackTokenURL == "" {
		t.Fatalf("slack config = %+v", cfg)
	}
}

func TestValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
	}{
		{name: "missing KEK", env: map[string]string{"CREDENTIAL_BROKER_KEK": ""}},
		{name: "invalid namespace", env: map[string]string{"CREDENTIAL_BROKER_NAMESPACE": "BAD_NS"}},
		{name: "invalid resync", env: map[string]string{"CREDENTIAL_BROKER_RESYNC_PERIOD": "0s"}},
		{name: "incomplete GitHub app", env: map[string]string{"GITHUB_APP_ID": "1"}},
		{name: "incomplete GitHub OAuth", env: map[string]string{"GITHUB_OAUTH_CLIENT_ID": "client"}},
		{name: "incomplete GCP", env: map[string]string{"GCP_WIF_AUDIENCE": "audience"}},
		{name: "incomplete Slack OAuth", env: map[string]string{"SLACK_CLIENT_ID": "client"}},
		{name: "invalid app id", env: map[string]string{"GITHUB_APP_ID": "not-a-number"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setMinimalEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if _, err := Parse(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
