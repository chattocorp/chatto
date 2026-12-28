package cmd

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/authn"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/connectapi"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func TestRootDoesNotPrintUsageOnError(t *testing.T) {
	resetOperatorGlobals(t)
	resetCommandFlags(rootCmd)

	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	rootCmd.SetArgs([]string{"user", "create", "ignored", "--login", "alice"})
	t.Cleanup(func() {
		rootCmd.SetOut(os.Stdout)
		rootCmd.SetErr(os.Stderr)
		rootCmd.SetArgs(nil)
	})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("Execute() err = nil, want argument error")
	}
	if strings.Contains(out.String(), "Usage:") {
		t.Fatalf("unexpected usage output on error:\n%s", out.String())
	}
}

func TestOperatorOutputUsesProvidedWriter(t *testing.T) {
	originalJSON := operatorOutputJSON
	t.Cleanup(func() { operatorOutputJSON = originalJSON })

	member := &adminv1.AdminMember{
		Roles:          []string{"admin"},
		VerifiedEmails: []string{"writer@example.com"},
		User: &apiv1.User{
			Id:          "Uwriter",
			Login:       "writer",
			DisplayName: "Writer User",
		},
	}

	operatorOutputJSON = false
	var humanOut bytes.Buffer
	if err := printOperatorOutput(&humanOut, &adminv1.GetMemberResponse{Member: member}, func() {
		printOperatorUserLine(&humanOut, member)
	}); err != nil {
		t.Fatalf("printOperatorOutput human: %v", err)
	}
	if got := humanOut.String(); !strings.Contains(got, "Uwriter\twriter\tWriter User\troles=admin\temails=writer@example.com") {
		t.Fatalf("human output = %q", got)
	}

	operatorOutputJSON = true
	var jsonOut bytes.Buffer
	if err := printOperatorOutput(&jsonOut, &adminv1.GetMemberResponse{Member: member}, func() {
		t.Fatal("human callback should not run for JSON output")
	}); err != nil {
		t.Fatalf("printOperatorOutput JSON: %v", err)
	}
	if got := jsonOut.String(); !strings.Contains(got, `"user"`) || !strings.Contains(got, `"Uwriter"`) {
		t.Fatalf("JSON output = %q", got)
	}
}

type operatorCLITestEnv struct {
	ctx    context.Context
	core   *core.ChattoCore
	server *http.Server
	url    string
}

func newOperatorCLITestEnv(t testing.TB) *operatorCLITestEnv {
	return newOperatorCLITestEnvWithConfig(t, config.ChattoConfig{})
}

func newOperatorCLITestEnvWithConfig(t testing.TB, cfg config.ChattoConfig) *operatorCLITestEnv {
	t.Helper()
	resetOperatorGlobals(t)

	_, nc := testutil.StartSharedNATS(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	c, err := core.NewChattoCore(ctx, nc, config.CoreConfig{
		Accounts:  cfg.Core.Accounts,
		SecretKey: "test-core-secret",
		Assets: config.AssetsConfig{
			SigningSecret: "test-signing-secret",
		},
	})
	if err != nil {
		t.Fatalf("NewChattoCore: %v", err)
	}
	startOperatorCLITestCore(t, c)
	if _, err := c.CreateServerRole(ctx, core.SystemActorID, "cli-test-role", "CLI Test Role", ""); err != nil {
		t.Fatalf("CreateServerRole cli-test-role: %v", err)
	}
	if _, err := c.CreateServerRole(ctx, core.SystemActorID, "cli-extra-role", "CLI Extra Role", ""); err != nil {
		t.Fatalf("CreateServerRole cli-extra-role: %v", err)
	}

	mux := http.NewServeMux()
	for _, handler := range connectapi.New(c, cfg, "test").Handlers() {
		mux.Handle(connectapi.Prefix+handler.ServicePath, http.StripPrefix(connectapi.Prefix, handler.Handler))
	}
	server := &http.Server{Handler: mux}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-cli" {
			http.Error(w, "authentication required", 401)
			return
		}
		ctx := authctx.WithSystem(r.Context(), "cli-test")
		principal, _ := authctx.PrincipalForContext(ctx)
		server.Handler.ServeHTTP(w, r.WithContext(authn.SetInfo(ctx, principal)))
	}))
	t.Cleanup(ts.Close)
	t.Setenv("CHATTO_SERVER_URL", ts.URL)
	t.Setenv("CHATTO_API_KEY", "test-cli")
	env := &operatorCLITestEnv{ctx: ctx, core: c, server: server, url: ts.URL}
	operatorOutputJSON = false
	return env
}

func startOperatorCLITestCore(t testing.TB, c *core.ChattoCore) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("core.Run did not stop within timeout")
		}
	})

	bootCtx, bootCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer bootCancel()
	if err := c.WaitForBoot(bootCtx); err != nil {
		t.Fatalf("WaitForBoot: %v", err)
	}
}

func (env *operatorCLITestEnv) run(t testing.TB, args ...string) string {
	t.Helper()
	out, err := env.execute(t, args...)
	if err != nil {
		t.Fatalf("chatto %s: %v", args[0], err)
	}
	return out
}

func (env *operatorCLITestEnv) execute(t testing.TB, args ...string) (string, error) {
	t.Helper()
	resetCommandFlags(rootCmd)
	oldStdin := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	if _, err := w.WriteString("password123\n"); err != nil {
		t.Fatalf("write stdin password: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close stdin writer: %v", err)
	}
	os.Stdin = r
	defer func() {
		os.Stdin = oldStdin
		_ = r.Close()
	}()

	t.Setenv("CHATTO_SERVER_URL", env.url)
	operatorOutputJSON = false

	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	rootCmd.SetArgs(args)
	defer func() {
		rootCmd.SetOut(os.Stdout)
		rootCmd.SetErr(os.Stderr)
		rootCmd.SetArgs(nil)
		operatorOutputJSON = false
	}()
	err = rootCmd.Execute()
	return out.String(), err
}

func resetCommandFlags(cmd *cobra.Command) {
	resetFlagSet(cmd.Flags())
	resetFlagSet(cmd.PersistentFlags())
	for _, child := range cmd.Commands() {
		resetCommandFlags(child)
	}
}

func resetFlagSet(flags *pflag.FlagSet) {
	flags.VisitAll(func(flag *pflag.Flag) {
		if replacer, ok := flag.Value.(interface{ Replace([]string) error }); ok {
			_ = replacer.Replace(nil)
		} else {
			_ = flag.Value.Set(flag.DefValue)
		}
		flag.Changed = false
	})
}

func resetOperatorGlobals(t testing.TB) {
	t.Helper()
	t.Setenv("CHATTO_SERVER_URL", "")
	t.Setenv("CHATTO_API_KEY", "")
}

func TestAPIDestination(t *testing.T) {
	t.Setenv("CHATTO_API_KEY", "test-key")
	for _, bad := range []string{"", "http://example.org", "http://localhost", "https://user:password@example.org", "https://example.org?q", "https://example.org#", "https://example.org/path", "https://example.org:65536", "https://[::1%25lo0]"} {
		t.Setenv("CHATTO_SERVER_URL", bad)
		if _, _, err := apiDestination(); err == nil || strings.Contains(err.Error(), "password") {
			t.Fatal("expected safe URL error")
		}
	}
	for raw, want := range map[string]string{"HTTPS://EXAMPLE.ORG:443/": "https://example.org", "http://[::1]:80": "http://[::1]", "http://127.0.0.1:8080/": "http://127.0.0.1:8080"} {
		t.Setenv("CHATTO_SERVER_URL", raw)
		if got, _, err := apiDestination(); err != nil || got != want {
			t.Fatalf("destination %q: %v", got, err)
		}
	}
	t.Setenv("CHATTO_API_KEY", "")
	if _, _, err := apiDestination(); err == nil {
		t.Fatal("accepted missing key")
	}
}

func TestCLIRefusesRedirects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirected" {
			t.Error("followed redirect")
		}
		http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	t.Setenv("CHATTO_SERVER_URL", server.URL)
	t.Setenv("CHATTO_API_KEY", "test-key")
	c, base, err := newOperatorHTTPClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Get(base); err == nil || strings.Contains(err.Error(), "test-key") {
		t.Fatal("expected safe redirect error")
	}
}

// A process may have both destinations configured during the 0.7.x migration.
// A missing local socket must never redirect legacy commands to the live URL.
func TestOperatorCommandDoesNotFallBackToPublicAPI(t *testing.T) {
	env := newOperatorCLITestEnv(t)
	t.Setenv("CHATTO_OPERATOR_API_SOCKET_PATH", t.TempDir()+"/missing.sock")
	if _, err := env.execute(t, "operator", "user", "list", "--json"); err == nil || !strings.Contains(err.Error(), "missing.sock") {
		t.Fatalf("legacy command did not attempt the configured socket: %v", err)
	}
	env.run(t, "user", "list", "--json")
}
