package run

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/avivsinai/jenkins-cli/internal/config"
	"github.com/avivsinai/jenkins-cli/internal/jenkins"
	"github.com/avivsinai/jenkins-cli/internal/secret"
	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
)

func runViewTestClient(t *testing.T, handler http.Handler) (*jenkins.Client, *config.Config) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("KEYRING_BACKEND", "file")
	t.Setenv("KEYRING_FILE_DIR", tmp+"/secrets")
	t.Setenv("JK_ALLOW_INSECURE_STORE", "1")
	t.Setenv("JK_KEYRING_PASSPHRASE", "test-pass")
	t.Setenv("KEYRING_FILE_PASSWORD", "test-pass")
	store, err := secret.Open(secret.WithAllowFileFallback(true))
	require.NoError(t, err)
	require.NoError(t, store.Set(secret.TokenKey("test"), "token"))
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	cfg := &config.Config{}
	cfg.SetContext("test", &config.Context{URL: srv.URL, Username: "alice", AllowInsecureStore: true})
	client, err := jenkins.NewClient(context.Background(), cfg, "test", jenkins.WithSkipCapabilityProbe(), jenkins.WithDisableWarn(true))
	require.NoError(t, err)
	return client, cfg
}

func TestRunViewWithoutBuildNumberUsesLastBuild(t *testing.T) {
	var paths []string
	client, cfg := runViewTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/job/app/job/main/api/json":
			_, _ = io.WriteString(w, `{"lastBuild":{"number":7}}`)
		case "/job/app/job/main/7/api/json":
			_, _ = io.WriteString(w, `{"number":7,"building":false,"result":"SUCCESS"}`)
		case "/job/app/job/main/7/testReport/api/json":
			_, _ = io.WriteString(w, `{"failCount":0,"passCount":1,"skipCount":0}`)
		default:
			http.NotFound(w, r)
		}
	}))
	f := &cmdutil.Factory{Config: func() (*config.Config, error) { return cfg, nil }, JenkinsClient: func(context.Context, string, ...jenkins.ClientOption) (*jenkins.Client, error) { return client, nil }}
	cmd := newRunViewCmd(f)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"app/main", "--result"})
	require.NoError(t, cmd.Execute())
	require.Equal(t, "SUCCESS\n", out.String())
	require.Equal(t, []string{"/job/app/job/main/api/json", "/job/app/job/main/7/api/json", "/job/app/job/main/7/testReport/api/json"}, paths)
}
