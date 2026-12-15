package shared

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/avivsinai/jenkins-cli/internal/config"
	"github.com/avivsinai/jenkins-cli/internal/jenkins"
	"github.com/avivsinai/jenkins-cli/internal/secret"
)

func lastBuildClient(t *testing.T, handler http.Handler) *jenkins.Client {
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
	return client
}

func TestResolveBuildNumberUsesLastBuild(t *testing.T) {
	client := lastBuildClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/job/app/job/main/api/json", r.URL.Path)
		require.Equal(t, "lastBuild[number]", r.URL.Query().Get("tree"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"lastBuild":{"number":42}}`))
	}))
	n, err := ResolveBuildNumber(client, "app/main", "")
	require.NoError(t, err)
	require.Equal(t, int64(42), n)

	n, err = ResolveBuildNumber(client, "app/main", "7")
	require.NoError(t, err)
	require.Equal(t, int64(7), n)
}

func TestResolveBuildNumberNoBuilds(t *testing.T) {
	client := lastBuildClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"lastBuild":null}`))
	}))
	_, err := ResolveBuildNumber(client, "app/main", "")
	require.ErrorContains(t, err, "job app/main has no builds")
}
