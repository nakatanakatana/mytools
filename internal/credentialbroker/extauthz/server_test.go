package extauthz

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"testing"

	corev3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	authv3 "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	typev3 "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	"github.com/nakatanakatana/mytools/internal/credentialbroker/caller"
	"github.com/nakatanakatana/mytools/internal/credentialbroker/provider"
	"github.com/nakatanakatana/mytools/internal/credentialbroker/store"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/test/bufconn"
)

type fakeResolver struct {
	id  *caller.Identity
	err error
}

func (f fakeResolver) Resolve(context.Context, string) (*caller.Identity, error) {
	return f.id, f.err
}

type fakeGrantStore struct {
	grant *store.Grant
	err   error
}

func (f fakeGrantStore) GetGrant(context.Context, string, string) (*store.Grant, error) {
	return f.grant, f.err
}

type fakeProvider struct {
	name   string
	result *provider.Result
	err    error
}

func (f *fakeProvider) Name() string {
	if f.name != "" {
		return f.name
	}
	return provider.GitHubName
}
func (f *fakeProvider) Authorize(context.Context, provider.Request, *store.Grant) (*provider.Result, error) {
	return f.result, f.err
}

func checkRequest(ip, method, path string) *authv3.CheckRequest {
	return &authv3.CheckRequest{Attributes: &authv3.AttributeContext{
		Source: &authv3.AttributeContext_Peer{Address: &corev3.Address{Address: &corev3.Address_SocketAddress{SocketAddress: &corev3.SocketAddress{Address: ip}}}},
		Request: &authv3.AttributeContext_Request{Http: &authv3.AttributeContext_HttpRequest{
			Method: method, Path: path, Host: "agentgateway.proxy.svc", Scheme: "http",
		}},
	}}
}

func testGrant() *store.Grant {
	return &store.Grant{
		SandboxID: "sb-1", Owner: "alice@example.com", Provider: provider.GitHubName,
		Profile: "dev-coder", AllowedTools: []string{"get_file_contents"},
	}
}

func TestCheckAllowsAndInjectsScopedHeaderAndMetadata(t *testing.T) {
	var audit bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&audit, nil))
	srv, err := New(Options{
		Resolver: fakeResolver{id: &caller.Identity{SandboxID: "sb-1", Owner: "alice@example.com", Namespace: "sandbox", PodName: "sb-1-pod"}},
		Grants:   fakeGrantStore{grant: testGrant()},
		Providers: provider.NewRegistry(&fakeProvider{result: &provider.Result{
			Authorization: "Bearer super-secret-token",
			Metadata:      provider.BaseMetadata(testGrant()),
		}}),
		Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}

	resp, err := srv.Check(t.Context(), checkRequest("10.0.0.1", "GET", "/github/o/r.git/info/refs"))
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if resp.GetStatus().GetCode() != int32(codes.OK) {
		t.Fatalf("status = %v", resp.GetStatus())
	}
	ok := resp.GetOkResponse()
	if ok == nil {
		t.Fatal("missing OkResponse")
	}
	if len(ok.GetHeaders()) != 1 {
		t.Fatalf("headers = %+v", ok.GetHeaders())
	}
	h := ok.GetHeaders()[0]
	if h.GetHeader().GetKey() != "authorization" || h.GetHeader().GetValue() != "Bearer super-secret-token" {
		t.Fatalf("injected header = %+v", h)
	}
	if h.GetAppendAction() != corev3.HeaderValueOption_OVERWRITE_IF_EXISTS_OR_ADD {
		t.Fatalf("append action = %v", h.GetAppendAction())
	}
	if len(ok.GetHeadersToRemove()) != 0 {
		t.Fatalf("headers_to_remove must be empty when injecting Authorization, got %v", ok.GetHeadersToRemove())
	}
	fields := resp.GetDynamicMetadata().GetFields()
	if fields["sandbox_id"].GetStringValue() != "sb-1" || fields["provider"].GetStringValue() != provider.GitHubName {
		t.Fatalf("metadata = %v", fields)
	}
	if len(fields["github_allowed_tools"].GetListValue().GetValues()) != 1 {
		t.Fatalf("allowed tools metadata = %v", fields["github_allowed_tools"])
	}
	if bytes.Contains(audit.Bytes(), []byte("super-secret-token")) {
		t.Fatalf("audit log leaked a token: %s", audit.String())
	}
	if !bytes.Contains(audit.Bytes(), []byte(`"decision":"allow"`)) {
		t.Fatalf("missing allow audit entry: %s", audit.String())
	}
}

func TestCheckFailsClosed(t *testing.T) {
	tests := []struct {
		name      string
		resolver  fakeResolver
		grants    fakeGrantStore
		providers *provider.Registry
		path      string
	}{
		{
			name:      "unknown IP",
			resolver:  fakeResolver{err: caller.ErrNotFound},
			grants:    fakeGrantStore{grant: testGrant()},
			providers: provider.NewRegistry(&fakeProvider{result: &provider.Result{}}),
			path:      "/github/o/r",
		},
		{
			name:      "missing grant",
			resolver:  fakeResolver{id: &caller.Identity{SandboxID: "sb-1"}},
			grants:    fakeGrantStore{err: store.ErrNotFound},
			providers: provider.NewRegistry(&fakeProvider{result: &provider.Result{}}),
			path:      "/github/o/r",
		},
		{
			name:      "provider error",
			resolver:  fakeResolver{id: &caller.Identity{SandboxID: "sb-1"}},
			grants:    fakeGrantStore{grant: testGrant()},
			providers: provider.NewRegistry(&fakeProvider{err: errors.New("provider down")}),
			path:      "/github/o/r",
		},
		{
			name:      "unknown target",
			resolver:  fakeResolver{id: &caller.Identity{SandboxID: "sb-1"}},
			grants:    fakeGrantStore{grant: testGrant()},
			providers: provider.NewRegistry(&fakeProvider{result: &provider.Result{}}),
			path:      "/unknown/target",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv, err := New(Options{Resolver: tc.resolver, Grants: tc.grants, Providers: tc.providers})
			if err != nil {
				t.Fatal(err)
			}
			resp, err := srv.Check(t.Context(), checkRequest("10.0.0.1", "GET", tc.path))
			if err != nil {
				t.Fatalf("Check returned gRPC error: %v", err)
			}
			if resp.GetStatus().GetCode() != int32(codes.PermissionDenied) {
				t.Fatalf("status = %v", resp.GetStatus())
			}
			denied := resp.GetDeniedResponse()
			if denied == nil || denied.GetStatus().GetCode() != typev3.StatusCode_Forbidden {
				t.Fatalf("denied response = %+v", denied)
			}
			if resp.GetOkResponse() != nil {
				t.Fatal("denied response carried OkResponse")
			}
		})
	}
}

func TestCheckStripsInboundAuthorizationWhenNoProviderCredential(t *testing.T) {
	grant := testGrant()
	grant.Provider = provider.GrafanaName
	srv, err := New(Options{
		Resolver:  fakeResolver{id: &caller.Identity{SandboxID: "sb-1"}},
		Grants:    fakeGrantStore{grant: grant},
		Providers: provider.NewRegistry(&fakeProvider{name: provider.GrafanaName, result: &provider.Result{Metadata: provider.BaseMetadata(grant)}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Check(t.Context(), checkRequest("10.0.0.1", "POST", "/mcp/grafana"))
	if err != nil {
		t.Fatal(err)
	}
	ok := resp.GetOkResponse()
	if ok == nil {
		t.Fatalf("missing OkResponse: %+v", resp)
	}
	if len(ok.GetHeaders()) != 0 {
		t.Fatalf("headers = %+v, want none", ok.GetHeaders())
	}
	if len(ok.GetHeadersToRemove()) != 1 || ok.GetHeadersToRemove()[0] != "authorization" {
		t.Fatalf("headers_to_remove = %v, want [authorization]", ok.GetHeadersToRemove())
	}
}

func TestProviderForPathBoundaries(t *testing.T) {
	tests := []struct {
		path     string
		provider string
		ok       bool
	}{
		{path: "/github", provider: provider.GitHubName, ok: true},
		{path: "/github/org/repo.git", provider: provider.GitHubName, ok: true},
		{path: "/github-api", provider: provider.GitHubName, ok: true},
		{path: "/github-api/repos/o/r", provider: provider.GitHubName, ok: true},
		{path: "/mcp/github", provider: provider.GitHubName, ok: true},
		{path: "/mcp/github/tools", provider: provider.GitHubName, ok: true},
		{path: "/github?service=git-upload-pack", provider: provider.GitHubName, ok: true},
		{path: "/mcp/grafana", provider: provider.GrafanaName, ok: true},
		{path: "/mcp/grafana/tools", provider: provider.GrafanaName, ok: true},
		{path: "/grafana/api", provider: provider.GrafanaName, ok: true},
		{path: "/mcp/gcp", provider: provider.GCPName, ok: true},
		{path: "/mcp/gcp/tools", provider: provider.GCPName, ok: true},
		{path: "/gcp/run", provider: provider.GCPName, ok: true},
		{path: "/mcp/slack", provider: provider.SlackName, ok: true},
		{path: "/mcp/slack/tools", provider: provider.SlackName, ok: true},
		{path: "/slack/api", provider: provider.SlackName, ok: true},
		{path: "/mcp/k8s", provider: provider.K8sName, ok: true},
		{path: "/mcp/k8s/tools", provider: provider.K8sName, ok: true},
		{path: "/k8s/api", provider: provider.K8sName, ok: true},
		{path: "/mcp/k8s-evil"},
		{path: "/k8s-evil"},
		{path: "/github-evil"},
		{path: "/githubapifoo"},
		{path: "/mcp/github-evil"},
		{path: "/mcp/grafana2"},
		{path: "/grafana-evil"},
		{path: "/mcp/gcp-evil"},
		{path: "/gcp-evil"},
		{path: "/mcp/slack2"},
		{path: "/slack-evil"},
		{path: ""},
	}
	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			got, ok := providerForPath(tc.path)
			if ok != tc.ok || got != tc.provider {
				t.Fatalf("providerForPath(%q) = %q, %v; want %q, %v", tc.path, got, ok, tc.provider, tc.ok)
			}
		})
	}
}

func TestGRPCRegistrationAndHealth(t *testing.T) {
	srv, err := New(Options{
		Resolver:  fakeResolver{id: &caller.Identity{SandboxID: "sb-1"}},
		Grants:    fakeGrantStore{grant: testGrant()},
		Providers: provider.NewRegistry(&fakeProvider{result: &provider.Result{Authorization: "Bearer t"}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	grpcServer := grpc.NewServer()
	srv.Register(grpcServer)

	lis := bufconn.Listen(1 << 20)
	go func() { _ = grpcServer.Serve(lis) }()
	defer grpcServer.Stop()

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	healthResp, err := healthv1.NewHealthClient(conn).Check(t.Context(), &healthv1.HealthCheckRequest{})
	if err != nil || healthResp.GetStatus() != healthv1.HealthCheckResponse_SERVING {
		t.Fatalf("health = %+v, %v", healthResp, err)
	}
	resp, err := authv3.NewAuthorizationClient(conn).Check(t.Context(), checkRequest("10.0.0.1", "GET", "/github/o/r"))
	if err != nil {
		t.Fatalf("grpc Check: %v", err)
	}
	if resp.GetStatus().GetCode() != int32(codes.OK) {
		t.Fatalf("grpc Check status = %v", resp.GetStatus())
	}
}

func TestCheckK8sAllowedNamespacesHeaderInjectionAndRemoval(t *testing.T) {
	// Non-empty AllowedNamespaces -> injects x-k8s-allowed-namespaces.
	grant := testGrant()
	grant.Provider = provider.K8sName
	grant.AllowedNamespaces = []string{"rook-ceph", "flux-system"}
	srv, err := New(Options{
		Resolver:  fakeResolver{id: &caller.Identity{SandboxID: "sb-1"}},
		Grants:    fakeGrantStore{grant: grant},
		Providers: provider.NewRegistry(provider.NewK8s()),
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Check(t.Context(), checkRequest("10.0.0.1", "POST", "/mcp/k8s"))
	if err != nil {
		t.Fatal(err)
	}
	okResp := resp.GetOkResponse()
	if okResp == nil {
		t.Fatalf("expected OkResponse, got %+v", resp)
	}
	var gotHeader string
	for _, h := range okResp.GetHeaders() {
		if h.GetHeader().GetKey() == "x-k8s-allowed-namespaces" {
			gotHeader = h.GetHeader().GetValue()
		}
	}
	if gotHeader != "rook-ceph,flux-system" {
		t.Fatalf("x-k8s-allowed-namespaces = %q, want rook-ceph,flux-system", gotHeader)
	}

	// Empty AllowedNamespaces -> strips x-k8s-allowed-namespaces to prevent spoofing.
	grantEmpty := testGrant()
	grantEmpty.Provider = provider.K8sName
	grantEmpty.AllowedNamespaces = nil
	srvEmpty, err := New(Options{
		Resolver:  fakeResolver{id: &caller.Identity{SandboxID: "sb-1"}},
		Grants:    fakeGrantStore{grant: grantEmpty},
		Providers: provider.NewRegistry(provider.NewK8s()),
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err = srvEmpty.Check(t.Context(), checkRequest("10.0.0.1", "POST", "/mcp/k8s"))
	if err != nil {
		t.Fatal(err)
	}
	okResp = resp.GetOkResponse()
	if okResp == nil {
		t.Fatalf("expected OkResponse, got %+v", resp)
	}
	foundRemove := false
	for _, k := range okResp.GetHeadersToRemove() {
		if k == "x-k8s-allowed-namespaces" {
			foundRemove = true
		}
	}
	if !foundRemove {
		t.Fatalf("expected x-k8s-allowed-namespaces in HeadersToRemove, got %v", okResp.GetHeadersToRemove())
	}
}

func TestCheckApprovalRouteInjectsSandboxIDAndFailsClosed(t *testing.T) {
	// Valid sandbox IP succeeds without any grant and injects x-sandbox-id.
	srv, err := New(Options{
		Resolver:  fakeResolver{id: &caller.Identity{SandboxID: "run-2026-abc", Owner: "automation"}},
		Grants:    fakeGrantStore{err: store.ErrNotFound},
		Providers: provider.NewRegistry(provider.NewK8s()),
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Check(t.Context(), checkRequest("10.0.0.2", "POST", "/mcp/approval"))
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetStatus().GetCode() != int32(codes.OK) {
		t.Fatalf("approval route status = %v, want OK", resp.GetStatus())
	}
	okResp := resp.GetOkResponse()
	if okResp == nil || len(okResp.GetHeaders()) != 1 ||
		okResp.GetHeaders()[0].GetHeader().GetKey() != "x-sandbox-id" ||
		okResp.GetHeaders()[0].GetHeader().GetValue() != "run-2026-abc" {
		t.Fatalf("unexpected approval headers: %+v", okResp)
	}

	// Unresolved IP fails closed with 403.
	denySrv, err := New(Options{
		Resolver:  fakeResolver{err: errors.New("unknown ip")},
		Grants:    fakeGrantStore{err: store.ErrNotFound},
		Providers: provider.NewRegistry(provider.NewK8s()),
	})
	if err != nil {
		t.Fatal(err)
	}
	denyResp, err := denySrv.Check(t.Context(), checkRequest("10.9.9.9", "POST", "/mcp/approval"))
	if err != nil {
		t.Fatal(err)
	}
	if denyResp.GetStatus().GetCode() != int32(codes.PermissionDenied) {
		t.Fatalf("unknown IP approval status = %v, want PermissionDenied", denyResp.GetStatus())
	}
}

func TestCheckRunnerTokenAuth(t *testing.T) {
	srv, err := New(Options{
		Resolver:        fakeResolver{err: errors.New("not a sandbox pod")},
		Grants:          fakeGrantStore{grant: &store.Grant{SandboxID: "run-durable-1", Provider: "k8s", Owner: "automation", AllowedTools: []string{"k8s_get_pods"}, AllowedNamespaces: []string{"monitoring"}}},
		Providers:       provider.NewRegistry(provider.NewK8s()),
		RunnerAuthToken: "secret-runner-token",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Valid runner token + sandbox ID succeeds and strips runner headers.
	req := checkRequest("10.42.1.50", "POST", "/mcp/k8s")
	req.Attributes.Request.Http.Headers = map[string]string{
		"x-runner-token":      "secret-runner-token",
		"x-runner-sandbox-id": "run-durable-1",
	}
	resp, err := srv.Check(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetStatus().GetCode() != int32(codes.OK) {
		t.Fatalf("runner token status = %v, want OK", resp.GetStatus())
	}
	removed := resp.GetOkResponse().GetHeadersToRemove()
	hasTokenRemoved, hasIDRemoved := false, false
	for _, h := range removed {
		if h == "x-runner-token" {
			hasTokenRemoved = true
		}
		if h == "x-runner-sandbox-id" {
			hasIDRemoved = true
		}
	}
	if !hasTokenRemoved || !hasIDRemoved {
		t.Fatalf("expected runner headers to be stripped, got %v", removed)
	}

	// Wrong runner token fails closed.
	badReq := checkRequest("10.42.1.50", "POST", "/mcp/k8s")
	badReq.Attributes.Request.Http.Headers = map[string]string{
		"x-runner-token":      "wrong-token",
		"x-runner-sandbox-id": "run-durable-1",
	}
	badResp, err := srv.Check(t.Context(), badReq)
	if err != nil {
		t.Fatal(err)
	}
	if badResp.GetStatus().GetCode() != int32(codes.PermissionDenied) {
		t.Fatalf("bad runner token status = %v, want PermissionDenied", badResp.GetStatus())
	}
}

func TestCheckLLMRouteInjectsSessionHeadersAndFailsClosed(t *testing.T) {
	// 1. Sandbox Pod IP caller succeeds without any provider grant and gets session headers injected.
	srv, err := New(Options{
		Resolver:  fakeResolver{id: &caller.Identity{SandboxID: "pi-ephemeral-abc", Owner: "alice@example.com"}},
		Grants:    fakeGrantStore{err: store.ErrNotFound},
		Providers: provider.NewRegistry(provider.NewK8s()),
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Check(t.Context(), checkRequest("10.0.0.5", "POST", "/llm/v1/chat/completions"))
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetStatus().GetCode() != int32(codes.OK) {
		t.Fatalf("sandbox LLM route status = %v, want OK", resp.GetStatus())
	}
	okResp := resp.GetOkResponse()
	if okResp == nil {
		t.Fatalf("expected OkResponse, got %+v", resp)
	}
	headers := map[string]string{}
	for _, h := range okResp.GetHeaders() {
		headers[h.GetHeader().GetKey()] = h.GetHeader().GetValue()
	}
	if headers["x-opencode-session"] != "pi-ephemeral-abc" {
		t.Fatalf("x-opencode-session = %q, want pi-ephemeral-abc", headers["x-opencode-session"])
	}
	if headers["x-bf-lh-sandbox-id"] != "pi-ephemeral-abc" {
		t.Fatalf("x-bf-lh-sandbox-id = %q, want pi-ephemeral-abc", headers["x-bf-lh-sandbox-id"])
	}
	if len(okResp.GetHeadersToRemove()) != 1 || okResp.GetHeadersToRemove()[0] != "authorization" {
		t.Fatalf("headers_to_remove = %v, want [authorization]", okResp.GetHeadersToRemove())
	}
	if resp.GetDynamicMetadata().GetFields()["provider"].GetStringValue() != "llm" {
		t.Fatalf("metadata provider = %v, want llm", resp.GetDynamicMetadata().GetFields()["provider"])
	}

	// 2. Runner token caller succeeds, gets session headers injected, and runner headers stripped.
	runnerSrv, err := New(Options{
		Resolver:        fakeResolver{err: caller.ErrNotFound},
		Grants:          fakeGrantStore{err: store.ErrNotFound},
		Providers:       provider.NewRegistry(provider.NewK8s()),
		RunnerAuthToken: "secret-runner-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	runnerReq := checkRequest("10.42.1.50", "POST", "/llm/v1/chat/completions")
	runnerReq.Attributes.Request.Http.Headers = map[string]string{
		"x-runner-token":      "secret-runner-token",
		"x-runner-sandbox-id": "run-durable-99",
	}
	runnerResp, err := runnerSrv.Check(t.Context(), runnerReq)
	if err != nil {
		t.Fatal(err)
	}
	if runnerResp.GetStatus().GetCode() != int32(codes.OK) {
		t.Fatalf("runner LLM route status = %v, want OK", runnerResp.GetStatus())
	}
	runnerOK := runnerResp.GetOkResponse()
	runnerHeaders := map[string]string{}
	for _, h := range runnerOK.GetHeaders() {
		runnerHeaders[h.GetHeader().GetKey()] = h.GetHeader().GetValue()
	}
	if runnerHeaders["x-opencode-session"] != "run-durable-99" || runnerHeaders["x-bf-lh-sandbox-id"] != "run-durable-99" {
		t.Fatalf("runner injected headers = %+v", runnerHeaders)
	}
	removed := map[string]bool{}
	for _, h := range runnerOK.GetHeadersToRemove() {
		removed[h] = true
	}
	if !removed["authorization"] || !removed["x-runner-token"] || !removed["x-runner-sandbox-id"] {
		t.Fatalf("expected authorization and runner headers removed, got %v", runnerOK.GetHeadersToRemove())
	}

	// 3. Unknown caller fails closed with 403.
	denyResp, err := runnerSrv.Check(t.Context(), checkRequest("10.9.9.9", "POST", "/llm/v1/chat/completions"))
	if err != nil {
		t.Fatal(err)
	}
	if denyResp.GetStatus().GetCode() != int32(codes.PermissionDenied) {
		t.Fatalf("unknown caller LLM status = %v, want PermissionDenied", denyResp.GetStatus())
	}

	// 4. Path boundary: /llm-evil is not an LLM path.
	if isLLMPath("/llm-evil") {
		t.Fatal("isLLMPath(/llm-evil) = true, want false")
	}
	if !isLLMPath("/llm/v1/models?foo=bar") {
		t.Fatal("isLLMPath(/llm/v1/models?foo=bar) = false, want true")
	}
}
