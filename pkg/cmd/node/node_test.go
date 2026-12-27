package node

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/avivsinai/jenkins-cli/internal/config"
	"github.com/avivsinai/jenkins-cli/internal/jenkins"
	"github.com/avivsinai/jenkins-cli/internal/secret"
	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
)

func TestRepeatedCordonAndUncordonKeepTheNodeState(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("KEYRING_BACKEND", "file")
	t.Setenv("KEYRING_FILE_DIR", tmp+"/secrets")
	t.Setenv("JK_ALLOW_INSECURE_STORE", "1")
	t.Setenv("JK_KEYRING_PASSPHRASE", "test-pass")
	t.Setenv("KEYRING_FILE_PASSWORD", "test-pass")
	store, err := secret.Open(secret.WithAllowFileFallback(true))
	require.NoError(t, err)
	require.NoError(t, store.Set(secret.TokenKey("test"), "token"))

	// Like Jenkins 2.541.3: toggleOffline flips the state and ignores "offline".
	cordoned, cause := false, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/crumbIssuer/api/json":
			_, _ = w.Write([]byte(`{"crumb":"c","crumbRequestField":"Jenkins-Crumb"}`))
		case "/computer/agent-01/api/json":
			_, _ = fmt.Fprintf(w, `{"temporarilyOffline":%t}`, cordoned)
		case "/computer/agent-01/toggleOffline":
			cordoned = !cordoned
			cause = r.URL.Query().Get("offlineMessage")
		case "/computer/agent-01/changeOfflineCause":
			cause = r.URL.Query().Get("offlineMessage")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{}
	cfg.SetContext("test", &config.Context{URL: srv.URL, Username: "alice", AllowInsecureStore: true})
	client, err := jenkins.NewClient(context.Background(), cfg, "test", jenkins.WithDisableWarn(true))
	require.NoError(t, err)
	f := &cmdutil.Factory{
		Config:        func() (*config.Config, error) { return cfg, nil },
		JenkinsClient: func(context.Context, string, ...jenkins.ClientOption) (*jenkins.Client, error) { return client, nil },
	}

	for _, step := range []struct {
		args     []string
		cordoned bool
		cause    string
		out      string
	}{
		{[]string{"cordon", "agent-01", "--message", "disk"}, true, "disk", "Node agent-01 marked cordoned\n"},
		{[]string{"cordon", "agent-01"}, true, "disk", "Node agent-01 is already cordoned\n"},
		{[]string{"cordon", "agent-01", "--message", "new disk"}, true, "new disk", "Node agent-01 marked cordoned\n"},
		{[]string{"uncordon", "agent-01"}, false, "", "Node agent-01 marked online\n"},
		{[]string{"uncordon", "agent-01"}, false, "", "Node agent-01 is already online\n"},
	} {
		var out bytes.Buffer
		cmd := NewCmdNode(f)
		cmd.SetOut(&out)
		cmd.SetArgs(step.args)
		require.NoError(t, cmd.Execute(), step.args)
		require.Equal(t, step.cordoned, cordoned, step.args)
		require.Equal(t, step.cause, cause, step.args)
		require.Equal(t, step.out, out.String(), step.args)
	}
}
