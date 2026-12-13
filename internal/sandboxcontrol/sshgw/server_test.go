package sshgw

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"charm.land/ssh"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/config"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/githubauth"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"
)

type fakeSSHGHAuth struct {
	enabled       bool
	snap          githubauth.StatusSnapshot
	loginSandbox  string
	loginOwner    string
	logoutCalled  bool
	logoutSandbox string
}

func (f *fakeSSHGHAuth) Enabled() bool { return f.enabled }
func (f *fakeSSHGHAuth) Status(_ context.Context, _ string) githubauth.StatusSnapshot {
	return f.snap
}
func (f *fakeSSHGHAuth) StartDeviceFlow(_ context.Context, sandboxID, owner string) (githubauth.FlowStatus, <-chan githubauth.FlowStatus, error) {
	f.loginSandbox = sandboxID
	f.loginOwner = owner
	ch := make(chan githubauth.FlowStatus, 1)
	ch <- githubauth.FlowStatus{State: githubauth.FlowStateCompleted, SandboxID: sandboxID}
	close(ch)
	return githubauth.FlowStatus{
		State:           githubauth.FlowStatePending,
		SandboxID:       sandboxID,
		UserCode:        "SSH1-2345",
		VerificationURI: "https://github.com/login/device",
	}, ch, nil
}
func (f *fakeSSHGHAuth) Logout(_ context.Context, sandboxID string) (*githubauth.ProxyStatus, error) {
	f.logoutCalled = true
	f.logoutSandbox = sandboxID
	return &githubauth.ProxyStatus{SandboxID: sandboxID, Mode: "none", AppConfigured: true}, nil
}

func generateTestKeyPair(t *testing.T) (gossh.PublicKey, []byte) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	sshPub, err := gossh.NewPublicKey(pub)
	require.NoError(t, err)
	return sshPub, gossh.MarshalAuthorizedKey(sshPub)
}

func TestKeyStore_GitHubAndGitLabFetchAndFallbackCache(t *testing.T) {
	ghKey, ghAuthorized := generateTestKeyPair(t)
	glKey, glAuthorized := generateTestKeyPair(t)
	otherKey, _ := generateTestKeyPair(t)

	failRemote := false
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failRemote {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		assert.Equal(t, "/alice.keys", r.URL.Path)
		_, _ = w.Write(ghAuthorized)
	}))
	defer ghSrv.Close()

	glSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failRemote {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		assert.Equal(t, "/bob.keys", r.URL.Path)
		_, _ = w.Write(glAuthorized)
	}))
	defer glSrv.Close()

	ks := NewKeyStore(KeyStoreOptions{
		GitHubUsers:   []string{"alice"},
		GitHubBaseURL: ghSrv.URL,
		GitLabUsers:   []string{"bob"},
		GitLabBaseURL: glSrv.URL,
	})

	require.NoError(t, ks.Refresh(t.Context()))
	assert.Equal(t, 2, ks.Count())
	assert.True(t, ks.Authorize(ghKey))
	assert.True(t, ks.Authorize(glKey))
	assert.False(t, ks.Authorize(otherKey))

	// When remote servers fail on refresh, cached keys must still be honored.
	failRemote = true
	require.Error(t, ks.Refresh(t.Context()))
	assert.Equal(t, 2, ks.Count())
	assert.True(t, ks.Authorize(ghKey))
	assert.True(t, ks.Authorize(glKey))
}

type fakeGWService struct {
	cfg           config.Config
	overview      *service.DashboardData
	createdReq    *service.CreateRequest
	suspendedName string
	resumedName   string
	waitedName    string
	deletedName   string
	cpSandbox     string
	execSandbox   string
	execCommand   []string
	lastOwner     string
	execOwner     string
	grantList     []brokerclient.Grant
	grantReq      *brokerclient.GrantRequest
	grantSandbox  string
	grantProvider string
	grantDeleted  string
}

func (f *fakeGWService) Config() config.Config { return f.cfg }
func (f *fakeGWService) Overview(context.Context) (*service.DashboardData, error) {
	return f.overview, nil
}
func (f *fakeGWService) OverviewFor(_ context.Context, requester string) (*service.DashboardData, error) {
	f.lastOwner = requester
	return f.overview, nil
}
func (f *fakeGWService) Create(_ context.Context, req service.CreateRequest) (*service.CreateResult, error) {
	f.createdReq = &req
	f.lastOwner = req.Owner
	return &service.CreateResult{Name: req.Name, Kind: "Sandbox", Template: req.Template}, nil
}
func (f *fakeGWService) Suspend(_ context.Context, requester, name string) error {
	f.suspendedName = name
	f.lastOwner = requester
	return nil
}
func (f *fakeGWService) Resume(_ context.Context, requester, name string) error {
	f.resumedName = name
	f.lastOwner = requester
	return nil
}
func (f *fakeGWService) EnsureRunningAndReady(_ context.Context, requester, name string) (*k8s.SandboxInfo, error) {
	f.waitedName = name
	f.lastOwner = requester
	return &k8s.SandboxInfo{Name: name, Ready: true}, nil
}
func (f *fakeGWService) CreateCheckpoint(_ context.Context, requester, sb, cp string) (string, error) {
	f.cpSandbox = sb
	f.lastOwner = requester
	if cp == "" {
		return sb + "-cp", nil
	}
	return cp, nil
}
func (f *fakeGWService) DeleteCheckpoint(_ context.Context, requester, _ string) error {
	f.lastOwner = requester
	return nil
}
func (f *fakeGWService) Delete(_ context.Context, requester, name string) error {
	f.deletedName = name
	f.lastOwner = requester
	return nil
}
func (f *fakeGWService) Exec(_ context.Context, requester, sb string, opts k8s.ExecOptions) error {
	f.execSandbox = sb
	f.execOwner = requester
	f.execCommand = opts.Command
	if opts.Stdout != nil {
		_, _ = opts.Stdout.Write([]byte("attached:" + sb + "\n"))
	}
	return nil
}
func (f *fakeGWService) ListGrants(_ context.Context, requester, sandboxName string) ([]brokerclient.Grant, error) {
	f.lastOwner = requester
	f.grantSandbox = sandboxName
	return f.grantList, nil
}
func (f *fakeGWService) PutGrant(_ context.Context, requester, sandboxName, providerName string, req brokerclient.GrantRequest) (*brokerclient.Grant, error) {
	f.lastOwner = requester
	f.grantSandbox = sandboxName
	f.grantProvider = providerName
	f.grantReq = &req
	return &brokerclient.Grant{SandboxID: sandboxName, Provider: providerName, Owner: req.Owner}, nil
}
func (f *fakeGWService) DeleteGrant(_ context.Context, requester, sandboxName, providerName string) error {
	f.lastOwner = requester
	f.grantSandbox = sandboxName
	f.grantDeleted = providerName
	return nil
}

func TestServer_ManagementCommands(t *testing.T) {
	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	cfg.SSHOwner = "alice"
	fsvc := &fakeGWService{
		cfg: cfg,
		overview: &service.DashboardData{
			WarmPools:   []k8s.WarmPoolInfo{{Name: "opencode-ephemeral-pool", TemplateName: "opencode-ephemeral", DesiredReplicas: 1, ReadyReplicas: 1}},
			Sandboxes:   []k8s.SandboxInfo{{Name: "dev-1", Phase: "Running", TemplateName: "opencode-persistent", Persistent: true}},
			Checkpoints: []k8s.CheckpointInfo{{Name: "cp-1", SourcePVC: "workspace-dev-1", ReadyToUse: true}},
		},
	}
	gh := &fakeSSHGHAuth{
		enabled: true,
		snap: githubauth.StatusSnapshot{
			DeviceFlowEnabled: true,
			Proxy:             &githubauth.ProxyStatus{Mode: "app_installation", AppConfigured: true},
		},
	}
	ks := NewKeyStore(KeyStoreOptions{InsecureAllowAny: true})
	srv, err := NewServer(fsvc, ks, gh, nil)
	require.NoError(t, err)

	var buf bytes.Buffer
	assert.Equal(t, 0, srv.runManagementCommand(t.Context(), "alice", []string{"ls"}, &buf))
	assert.Contains(t, buf.String(), "opencode-ephemeral-pool")
	assert.Contains(t, buf.String(), "dev-1")
	assert.Contains(t, buf.String(), "cp-1")
	assert.Equal(t, "alice", fsvc.lastOwner)

	buf.Reset()
	assert.Equal(t, 0, srv.runManagementCommand(t.Context(), "alice", []string{"new", "--template=opencode-persistent", "--ttl=2h", "--from=cp-1", "fork-1"}, &buf))
	require.NotNil(t, fsvc.createdReq)
	assert.Equal(t, "fork-1", fsvc.createdReq.Name)
	assert.Equal(t, "cp-1", fsvc.createdReq.Checkpoint)
	assert.Equal(t, "alice", fsvc.createdReq.Owner)

	buf.Reset()
	assert.Equal(t, 0, srv.runManagementCommand(t.Context(), "alice", []string{"checkpoint", "dev-1", "cp-2"}, &buf))
	assert.Equal(t, "dev-1", fsvc.cpSandbox)

	buf.Reset()
	assert.Equal(t, 0, srv.runManagementCommand(t.Context(), "alice", []string{"suspend", "dev-1"}, &buf))
	assert.Equal(t, "dev-1", fsvc.suspendedName)

	buf.Reset()
	assert.Equal(t, 0, srv.runManagementCommand(t.Context(), "alice", []string{"resume", "--wait", "dev-1"}, &buf))
	assert.Equal(t, "dev-1", fsvc.waitedName)

	buf.Reset()
	assert.Equal(t, 0, srv.runManagementCommand(t.Context(), "alice", []string{"rm", "dev-1"}, &buf))
	assert.Equal(t, "dev-1", fsvc.deletedName)

	fsvc.grantList = []brokerclient.Grant{{Provider: "github", Profile: "dev-coder", AllowedTools: []string{"get_file_contents"}}}
	buf.Reset()
	assert.Equal(t, 0, srv.runManagementCommand(t.Context(), "alice", []string{"grant", "list", "dev-1"}, &buf))
	assert.Contains(t, buf.String(), "github")
	assert.Contains(t, buf.String(), "dev-coder")
	assert.Equal(t, "dev-1", fsvc.grantSandbox)

	buf.Reset()
	assert.Equal(t, 0, srv.runManagementCommand(t.Context(), "alice", []string{
		"grant", "put", "dev-1", "github",
		"--profile=dev-coder", "--ttl=10m", "--repositories=o/r", "--permissions=contents=write",
		"--allowed-tools=get_file_contents,create_pull_request",
	}, &buf))
	require.NotNil(t, fsvc.grantReq)
	assert.Equal(t, "dev-coder", fsvc.grantReq.Profile)
	assert.Equal(t, int64(600), fsvc.grantReq.TTLSeconds)
	assert.Equal(t, []string{"o/r"}, fsvc.grantReq.Repositories)
	assert.Equal(t, "write", fsvc.grantReq.Permissions["contents"])
	assert.Equal(t, []string{"get_file_contents", "create_pull_request"}, fsvc.grantReq.AllowedTools)
	assert.Equal(t, "github", fsvc.grantProvider)

	buf.Reset()
	assert.Equal(t, 0, srv.runManagementCommand(t.Context(), "alice", []string{"grant", "rm", "dev-1", "github"}, &buf))
	assert.Equal(t, "github", fsvc.grantDeleted)
	assert.Equal(t, "alice", fsvc.lastOwner)

	buf.Reset()
	assert.Equal(t, 0, srv.runManagementCommand(t.Context(), "alice", []string{"github", "status", "dev-1"}, &buf))
	assert.Contains(t, buf.String(), "mode: app_installation")

	buf.Reset()
	assert.Equal(t, 0, srv.runManagementCommand(t.Context(), "alice", []string{"github", "login", "dev-1"}, &buf))
	assert.Contains(t, buf.String(), "SSH1-2345")
	assert.Contains(t, buf.String(), "GitHub authentication completed")
	assert.Equal(t, "dev-1", gh.loginSandbox)
	assert.Equal(t, "alice", gh.loginOwner)

	buf.Reset()
	assert.Equal(t, 0, srv.runManagementCommand(t.Context(), "alice", []string{"github", "logout", "dev-1"}, &buf))
	assert.True(t, gh.logoutCalled)
	assert.Equal(t, "dev-1", gh.logoutSandbox)
	assert.Contains(t, buf.String(), "mode: none")
}

func TestServer_EndToEndSSHAuthAndRouting(t *testing.T) {
	allowedPub, allowedPriv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	allowedSSHPub, err := gossh.NewPublicKey(allowedPub)
	require.NoError(t, err)
	allowedSigner, err := gossh.NewSignerFromKey(allowedPriv)
	require.NoError(t, err)

	_, deniedPriv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	deniedSigner, err := gossh.NewSignerFromKey(deniedPriv)
	require.NoError(t, err)

	ks := NewKeyStore(KeyStoreOptions{
		AuthorizedKeysInline: string(gossh.MarshalAuthorizedKey(allowedSSHPub)),
	})
	require.NoError(t, ks.Refresh(t.Context()))

	cfg := config.Default()
	cfg.SSHAddr = "127.0.0.1:0"
	cfg.SSHOwner = "alice"
	cfg.SSHAuthorizedKeys = string(gossh.MarshalAuthorizedKey(allowedSSHPub))

	fsvc := &fakeGWService{
		cfg: cfg,
		overview: &service.DashboardData{
			Sandboxes: []k8s.SandboxInfo{{Name: "dev-1", Phase: "Running"}},
		},
	}

	srv, err := NewServer(fsvc, ks, nil, nil)
	require.NoError(t, err)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = ln.Close() }()

	go func() {
		if serveErr := srv.wishServer.Serve(ln); serveErr != nil && serveErr != ssh.ErrServerClosed {
			t.Logf("ssh serve error: %v", serveErr)
		}
	}()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	// Unauthorized key must be rejected.
	_, err = gossh.Dial("tcp", ln.Addr().String(), &gossh.ClientConfig{
		User:            "admin",
		Auth:            []gossh.AuthMethod{gossh.PublicKeys(deniedSigner)},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
		Timeout:         2 * time.Second,
	})
	require.Error(t, err)

	// Authorized key + management command: ssh admin@sandbox-ctl ls
	client, err := gossh.Dial("tcp", ln.Addr().String(), &gossh.ClientConfig{
		User:            "admin",
		Auth:            []gossh.AuthMethod{gossh.PublicKeys(allowedSigner)},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
		Timeout:         2 * time.Second,
	})
	require.NoError(t, err)
	sess, err := client.NewSession()
	require.NoError(t, err)
	out, err := sess.CombinedOutput("ls")
	require.NoError(t, err)
	assert.Contains(t, string(out), "dev-1")
	_ = sess.Close()
	_ = client.Close()

	// Authorized key + direct shell attach: ssh dev-1@sandbox-ctl
	client2, err := gossh.Dial("tcp", ln.Addr().String(), &gossh.ClientConfig{
		User:            "dev-1",
		Auth:            []gossh.AuthMethod{gossh.PublicKeys(allowedSigner)},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
		Timeout:         2 * time.Second,
	})
	require.NoError(t, err)
	sess2, err := client2.NewSession()
	require.NoError(t, err)
	out2, err := sess2.CombinedOutput("")
	require.NoError(t, err)
	assert.Equal(t, "attached:dev-1\n", string(out2))
	assert.Equal(t, "dev-1", fsvc.execSandbox)
	assert.Equal(t, "alice", fsvc.execOwner)
	_ = sess2.Close()
	_ = client2.Close()
}
