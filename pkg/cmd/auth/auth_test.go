package auth

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	"github.com/avivsinai/jenkins-cli/internal/config"
	"github.com/avivsinai/jenkins-cli/internal/jenkins"
	"github.com/avivsinai/jenkins-cli/internal/secret"
	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
)

func TestAuthLoginUsernameHelpMentionsSSOUserID(t *testing.T) {
	cmd := newAuthLoginCmd(&cmdutil.Factory{})

	flag := cmd.Flags().Lookup("username")
	require.NotNil(t, flag)
	require.Contains(t, flag.Usage, "Jenkins user ID")
	require.Contains(t, flag.Usage, "/whoAmI/api/json")
}

func TestAuthLoginInteractivePromptsDisambiguateJenkinsCredentials(t *testing.T) {
	require.Contains(t, usernamePrompt, "Jenkins user ID")
	require.Contains(t, usernamePrompt, "/whoAmI")
	require.Equal(t, "Jenkins API token", tokenPrompt)
}

// loginTestEnv sandboxes config (HOME / XDG_CONFIG_HOME) and the secret store
// (encrypted file backend) into a temp directory.
func loginTestEnv(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("KEYRING_BACKEND", "file")
	t.Setenv("KEYRING_FILE_DIR", tmp+"/secrets")
	t.Setenv("JK_ALLOW_INSECURE_STORE", "1")
	t.Setenv("JK_KEYRING_PASSPHRASE", "test-pass")
	t.Setenv("KEYRING_FILE_PASSWORD", "test-pass")
}

func newLoginCmd(t *testing.T) (*cobra.Command, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	cmd := &cobra.Command{}
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetContext(context.Background())
	return cmd, &out, &errOut
}

func openTestStore(t *testing.T) *secret.Store {
	t.Helper()
	store, err := secret.Open(secret.WithAllowFileFallback(true))
	require.NoError(t, err)
	return store
}

func executeAuthCommand(t *testing.T, cfg *config.Config, args ...string) (string, error) {
	t.Helper()

	f := &cmdutil.Factory{
		Config: func() (*config.Config, error) {
			return cfg, nil
		},
	}
	root := &cobra.Command{Use: "jk", SilenceUsage: true}
	root.PersistentFlags().StringP("context", "c", "", "Active Jenkins context")
	root.AddCommand(NewCmdAuth(f))

	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func authContextConfig(t *testing.T) *config.Config {
	t.Helper()

	cfg := &config.Config{}
	cfg.SetContext("ctx-a", &config.Context{
		URL:                "https://a.example.com",
		Username:           "alice",
		AllowInsecureStore: true,
	})
	cfg.SetContext("ctx-b", &config.Context{
		URL:                "https://b.example.com",
		Username:           "bob",
		AllowInsecureStore: true,
	})
	require.NoError(t, cfg.SetActive("ctx-a"))
	return cfg
}

func TestAuthStatusResolvesContext(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		envContext string
		wantLabel  string
		wantURL    string
	}{
		{
			name:      "active context by default",
			args:      []string{"auth", "status"},
			wantLabel: "Active context: ctx-a",
			wantURL:   "URL: https://a.example.com",
		},
		{
			name:      "context flag",
			args:      []string{"auth", "status", "--context", "ctx-b"},
			wantLabel: "Context: ctx-b",
			wantURL:   "URL: https://b.example.com",
		},
		{
			name:       "environment context",
			args:       []string{"auth", "status"},
			envContext: "ctx-b",
			wantLabel:  "Context: ctx-b",
			wantURL:    "URL: https://b.example.com",
		},
		{
			name:      "positional context",
			args:      []string{"auth", "status", "ctx-b"},
			wantLabel: "Context: ctx-b",
			wantURL:   "URL: https://b.example.com",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loginTestEnv(t)
			t.Setenv("JK_CONTEXT", tt.envContext)

			out, err := executeAuthCommand(t, authContextConfig(t), tt.args...)
			require.NoError(t, err)
			require.Contains(t, out, tt.wantLabel)
			require.Contains(t, out, tt.wantURL)
			if tt.wantLabel == "Context: ctx-b" {
				require.NotContains(t, out, "Active context:")
			}
		})
	}
}

func TestAuthStatusRejectsUnknownContext(t *testing.T) {
	loginTestEnv(t)
	t.Setenv("JK_CONTEXT", "")

	_, err := executeAuthCommand(t, authContextConfig(t), "auth", "status", "--context", "bogus")
	require.EqualError(t, err, `context "bogus" not found`)
}

func TestAuthLogoutResolvesContext(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		envContext  string
		wantRemoved string
	}{
		{
			name:        "active context by default",
			args:        []string{"auth", "logout"},
			wantRemoved: "ctx-a",
		},
		{
			name:        "context flag",
			args:        []string{"auth", "logout", "--context", "ctx-b"},
			envContext:  "ctx-a",
			wantRemoved: "ctx-b",
		},
		{
			name:        "global shorthand before subcommand",
			args:        []string{"-c", "ctx-b", "auth", "logout"},
			envContext:  "ctx-a",
			wantRemoved: "ctx-b",
		},
		{
			name:        "environment context",
			args:        []string{"auth", "logout"},
			envContext:  "ctx-b",
			wantRemoved: "ctx-b",
		},
		{
			name:        "positional context",
			args:        []string{"-c", "ctx-a", "auth", "logout", "ctx-b"},
			envContext:  "ctx-a",
			wantRemoved: "ctx-b",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loginTestEnv(t)
			t.Setenv("JK_CONTEXT", tt.envContext)
			cfg := authContextConfig(t)
			store := openTestStore(t)
			require.NoError(t, store.Set(secret.TokenKey("ctx-a"), "token-a"))
			require.NoError(t, store.Set(secret.TokenKey("ctx-b"), "token-b"))

			out, err := executeAuthCommand(t, cfg, tt.args...)
			require.NoError(t, err)
			require.Contains(t, out, "Logged out of context "+tt.wantRemoved)

			_, err = cfg.Context(tt.wantRemoved)
			require.ErrorIs(t, err, config.ErrContextNotFound)
			_, err = store.Get(secret.TokenKey(tt.wantRemoved))
			require.ErrorIs(t, err, os.ErrNotExist)

			wantKept := "ctx-a"
			if tt.wantRemoved == "ctx-a" {
				wantKept = "ctx-b"
			}
			_, err = cfg.Context(wantKept)
			require.NoError(t, err)
			_, err = store.Get(secret.TokenKey(wantKept))
			require.NoError(t, err)
			if tt.wantRemoved == "ctx-a" {
				require.Empty(t, cfg.Active)
			} else {
				require.Equal(t, "ctx-a", cfg.Active)
			}
		})
	}
}

func TestAuthLoginFailedTokenWritePreservesPreviousState(t *testing.T) {
	loginTestEnv(t)
	oldToken := strings.Join([]string{"old", "fixture", "value"}, "-")
	newToken := strings.Join([]string{"new", "fixture", "value"}, "-")
	key := secret.TokenKey("ci")
	store := openTestStore(t)
	require.NoError(t, store.Set(key, oldToken))
	cfg := &config.Config{}
	cfg.SetContext("ci", &config.Context{URL: "https://old.example", Username: "old-user", AllowInsecureStore: true})
	cfg.SetContext("other", &config.Context{URL: "https://other.example", AllowInsecureStore: true})
	require.NoError(t, cfg.SetActive("other"))
	require.NoError(t, cfg.Save())

	// Reuse the real file backend, but make its token directory unusable.
	// The token read above already succeeded before this storage failure.
	blocker := filepath.Join(os.Getenv("KEYRING_FILE_DIR"), "not-a-dir")
	require.NoError(t, os.WriteFile(blocker, []byte("not a directory"), 0o600))
	require.NoError(t, os.Setenv("KEYRING_FILE_DIR", blocker))
	t.Cleanup(func() {
		_ = os.Setenv("KEYRING_FILE_DIR", filepath.Dir(blocker))
	})

	cmd, _, _ := newLoginCmd(t)
	opts := &authLoginOptions{name: "ci", username: "new-user", token: newToken, setActive: true, allowInsecureStore: true, noVerify: true}
	err := runAuthLogin(cmd, cfg, opts, "https://new.example")
	require.Error(t, err, "the re-login must fail when its token cannot be written")

	// Restore backend access to inspect the state a caller would load next.
	require.NoError(t, os.Setenv("KEYRING_FILE_DIR", filepath.Dir(blocker)))
	gotToken, tokenErr := openTestStore(t).Get(key)
	require.NoError(t, tokenErr)
	require.Equal(t, oldToken, gotToken, "a failed re-login must leave the old token intact")
	loaded, loadErr := config.Load()
	require.NoError(t, loadErr)
	saved, ctxErr := loaded.Context("ci")
	require.NoError(t, ctxErr)
	require.Equal(t, "https://old.example", saved.URL, "a failed re-login must leave the persisted old endpoint intact")
	require.Equal(t, "old-user", saved.Username)
	require.Equal(t, "other", loaded.Active, "a failed re-login must leave the active selection intact")
}

func TestAuthLoginVerificationSuccess(t *testing.T) {
	loginTestEnv(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/whoAmI/api/json", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"admin","authenticated":true}`))
	}))
	defer server.Close()

	cmd, out, _ := newLoginCmd(t)
	cfg := &config.Config{}
	opts := &authLoginOptions{name: "t1", username: "admin", token: "tok", setActive: true}

	require.NoError(t, runAuthLogin(cmd, cfg, opts, server.URL))
	require.Contains(t, out.String(), "as admin")

	saved, err := cfg.Context("t1")
	require.NoError(t, err)
	require.Equal(t, server.URL, saved.URL)

	got, err := openTestStore(t).Get(secret.TokenKey("t1"))
	require.NoError(t, err)
	require.Equal(t, "tok", got)
}

func TestAuthLoginWithTokenReadsStdin(t *testing.T) {
	// A script pipes the API token instead of passing --token, which ps shows.
	loginTestEnv(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		require.True(t, ok)
		require.Equal(t, "admin", user)
		require.Equal(t, "piped-token", pass)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"admin","authenticated":true}`))
	}))
	defer server.Close()

	cmd, out, _ := newLoginCmd(t)
	cmd.SetIn(strings.NewReader("piped-token\n"))
	cfg := &config.Config{}
	opts := &authLoginOptions{name: "t1", username: "admin", withToken: true, setActive: true}

	require.NoError(t, runAuthLogin(cmd, cfg, opts, server.URL))
	require.Contains(t, out.String(), "as admin")
	got, err := openTestStore(t).Get(secret.TokenKey("t1"))
	require.NoError(t, err)
	require.Equal(t, "piped-token", got)
}

func TestAuthLoginVerificationRejectedRollsBackNewContext(t *testing.T) {
	loginTestEnv(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Jenkins", "2.440")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	cmd, _, _ := newLoginCmd(t)
	cfg := &config.Config{}
	opts := &authLoginOptions{name: "t1", username: "admin", token: "bad", setActive: true}

	err := runAuthLogin(cmd, cfg, opts, server.URL)
	require.Error(t, err)
	require.Contains(t, err.Error(), "rejected")
	require.Contains(t, err.Error(), "/me/configure")
	require.Contains(t, err.Error(), "/whoAmI/api/json")

	_, ctxErr := cfg.Context("t1")
	require.ErrorIs(t, ctxErr, config.ErrContextNotFound)
	require.Empty(t, cfg.Active)

	_, tokenErr := openTestStore(t).Get(secret.TokenKey("t1"))
	require.ErrorIs(t, tokenErr, os.ErrNotExist)
}

func TestAuthLoginVerificationFrontDoorRejectionHintsFrontDoor(t *testing.T) {
	loginTestEnv(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	cmd, _, _ := newLoginCmd(t)
	cfg := &config.Config{}
	opts := &authLoginOptions{name: "t1", username: "admin", token: "tok", setActive: true}

	err := runAuthLogin(cmd, cfg, opts, server.URL)
	require.Error(t, err)
	require.Contains(t, err.Error(), "front_door")
	require.Contains(t, err.Error(), "#front-door")
	require.Contains(t, err.Error(), "/me/configure")

	_, ctxErr := cfg.Context("t1")
	require.ErrorIs(t, ctxErr, config.ErrContextNotFound)
}

func TestAuthLoginVerificationRejectedRestoresPreviousState(t *testing.T) {
	loginTestEnv(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Jenkins", "2.440")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	cfg := &config.Config{}
	cfg.SetContext("t1", &config.Context{URL: "http://old.example.com", Username: "old-user"})
	require.NoError(t, cfg.SetActive("t1"))
	require.NoError(t, openTestStore(t).Set(secret.TokenKey("t1"), "old-token"))

	cmd, _, _ := newLoginCmd(t)
	opts := &authLoginOptions{name: "t1", username: "admin", token: "bad", setActive: true}

	err := runAuthLogin(cmd, cfg, opts, server.URL)
	require.Error(t, err)
	require.Contains(t, err.Error(), "restored")

	saved, ctxErr := cfg.Context("t1")
	require.NoError(t, ctxErr)
	require.Equal(t, "http://old.example.com", saved.URL)
	require.Equal(t, "old-user", saved.Username)
	require.Equal(t, "t1", cfg.Active)

	got, tokenErr := openTestStore(t).Get(secret.TokenKey("t1"))
	require.NoError(t, tokenErr)
	require.Equal(t, "old-token", got)
}

func TestAuthLoginVerificationSSORedirectRollsBack(t *testing.T) {
	loginTestEnv(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/whoAmI/api/json" {
			http.Redirect(w, r, "/securityRealm/commenceLogin?from=%2F", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	cmd, _, _ := newLoginCmd(t)
	cfg := &config.Config{}
	opts := &authLoginOptions{name: "t1", username: "admin", token: "tok", setActive: true}

	err := runAuthLogin(cmd, cfg, opts, server.URL)
	require.Error(t, err)
	require.ErrorIs(t, err, jenkins.ErrSSORedirect)
	require.Contains(t, err.Error(), "/me/configure")
	require.NotContains(t, err.Error(), "from=")

	_, ctxErr := cfg.Context("t1")
	require.ErrorIs(t, ctxErr, config.ErrContextNotFound)
}

func TestAuthLoginVerificationAnonymousRollsBack(t *testing.T) {
	loginTestEnv(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"anonymous","authenticated":false}`))
	}))
	defer server.Close()

	cmd, _, _ := newLoginCmd(t)
	cfg := &config.Config{}
	opts := &authLoginOptions{name: "t1", username: "admin", token: "tok", setActive: true}

	err := runAuthLogin(cmd, cfg, opts, server.URL)
	require.Error(t, err)
	require.Contains(t, err.Error(), "anonymous")

	_, ctxErr := cfg.Context("t1")
	require.ErrorIs(t, ctxErr, config.ErrContextNotFound)
}

func TestAuthLoginVerificationInconclusiveKeepsCredentials(t *testing.T) {
	loginTestEnv(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	cmd, out, errOut := newLoginCmd(t)
	cfg := &config.Config{}
	opts := &authLoginOptions{name: "t1", username: "admin", token: "tok", setActive: true}

	require.NoError(t, runAuthLogin(cmd, cfg, opts, server.URL))
	require.Contains(t, errOut.String(), "could not verify credentials")
	require.Contains(t, out.String(), "Logged in to")

	_, ctxErr := cfg.Context("t1")
	require.NoError(t, ctxErr)
}

func TestAuthLoginNoVerifySkipsCheck(t *testing.T) {
	loginTestEnv(t)

	cmd, out, _ := newLoginCmd(t)
	cfg := &config.Config{}
	// Unreachable URL: --no-verify must not touch the network.
	opts := &authLoginOptions{name: "t1", username: "admin", token: "tok", setActive: true, noVerify: true}

	require.NoError(t, runAuthLogin(cmd, cfg, opts, "http://127.0.0.1:1"))
	require.Contains(t, out.String(), "Logged in to")

	_, ctxErr := cfg.Context("t1")
	require.NoError(t, ctxErr)
}

func TestAuthLoginVerificationUnreachableIsInconclusive(t *testing.T) {
	loginTestEnv(t)

	cmd, _, errOut := newLoginCmd(t)
	cfg := &config.Config{}
	opts := &authLoginOptions{name: "t1", username: "admin", token: "tok", setActive: true}

	require.NoError(t, runAuthLogin(cmd, cfg, opts, "http://127.0.0.1:1"))
	require.Contains(t, errOut.String(), "could not verify credentials")

	_, ctxErr := cfg.Context("t1")
	require.NoError(t, ctxErr)
}

func TestLoginVerificationErrorWithoutPriorContext(t *testing.T) {
	parsed := mustURL(t, "http://jenkins.example.com")
	err := loginVerificationError(errors.New("boom"), parsed, "ctx1", false)
	require.Contains(t, err.Error(), `context "ctx1" was not saved`)
	require.Contains(t, err.Error(), "http://jenkins.example.com/me/configure")
	require.Contains(t, err.Error(), "http://jenkins.example.com/whoAmI/api/json")
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	require.NoError(t, err)
	return u
}

func TestAuthStatusEnvironmentCredentials(t *testing.T) {
	for _, ephemeral := range []bool{false, true} {
		t.Run(map[bool]string{false: "stored context", true: "ephemeral context"}[ephemeral], func(t *testing.T) {
			loginTestEnv(t)
			t.Setenv("JK_CONTEXT", "")
			t.Setenv("JK_URL", "")
			t.Setenv("JK_USER", "")
			t.Setenv("JK_TOKEN", "never-print-this")
			cfg := authContextConfig(t)
			if ephemeral {
				cfg = &config.Config{}
				t.Setenv("JK_URL", "https://ci.example/jenkins")
				t.Setenv("JK_USER", "headless")
			}
			out, err := executeAuthCommand(t, cfg, "auth", "status")
			require.NoError(t, err)
			require.Contains(t, out, "Credential source: environment")
			require.NotContains(t, out, "never-print-this")
			if ephemeral {
				require.Contains(t, out, "URL: https://ci.example/jenkins")
				require.Contains(t, out, "Username: headless")
				require.Empty(t, cfg.Contexts)
			} else {
				require.Contains(t, out, "Active context: ctx-a")
			}
		})
	}
}

func TestEnvironmentAuthRejectsLoginAndLogoutWithoutWrites(t *testing.T) {
	for _, operation := range []string{"login", "logout"} {
		t.Run(operation, func(t *testing.T) {
			loginTestEnv(t)
			t.Setenv("JK_TOKEN", "never-save-this")
			cfg, err := config.Load()
			require.NoError(t, err)
			args := []string{"auth", operation}
			if operation == "login" {
				args = append(args, "https://ci.example", "--username", "headless", "--token", "explicit-token", "--no-verify")
			}
			out, err := executeAuthCommand(t, cfg, args...)
			require.ErrorContains(t, err, "unset JK_URL, JK_USER and JK_TOKEN")
			require.NotContains(t, out, "never-save-this")
			require.Empty(t, cfg.Contexts)
			_, err = os.Stat(cfg.Path())
			require.ErrorIs(t, err, os.ErrNotExist)
		})
	}
}

func TestAuthStatusTokenDoesNotChangeContextPrecedence(t *testing.T) {
	loginTestEnv(t)
	t.Setenv("JK_TOKEN", "never-print-this")
	t.Setenv("JK_CONTEXT", "ctx-a")
	t.Setenv("JK_URL", "")
	t.Setenv("JK_USER", "")
	out, err := executeAuthCommand(t, authContextConfig(t), "auth", "status", "--context", "ctx-b")
	require.NoError(t, err)
	require.Contains(t, out, "Context: ctx-b")
	require.Contains(t, out, "Credential source: environment")
}
