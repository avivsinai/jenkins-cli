package cred

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/avivsinai/jenkins-cli/internal/config"
	"github.com/avivsinai/jenkins-cli/internal/jenkins"
	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
	"github.com/stretchr/testify/require"
)

func TestCreateSecretSubmitsJenkinsForm(t *testing.T) {
	t.Setenv("JK_TOKEN", "test"+"-"+"token")
	var formPayload string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/credentials/store/system/domain/_/createCredentials":
			require.NoError(t, r.ParseForm())
			formPayload = r.PostForm.Get("json")
			w.WriteHeader(http.StatusCreated)
		case "/crumbIssuer/api/json":
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	cfg := &config.Config{}
	cfg.SetContext("test", &config.Context{URL: server.URL})
	require.NoError(t, cfg.SetActive("test"))
	client, err := jenkins.NewClient(context.Background(), cfg, "test",
		jenkins.WithSkipCapabilityProbe(), jenkins.WithDisableWarn(true))
	require.NoError(t, err)
	factory := &cmdutil.Factory{
		Config: func() (*config.Config, error) { return cfg, nil },
		JenkinsClient: func(context.Context, string, ...jenkins.ClientOption) (*jenkins.Client, error) {
			return client, nil
		},
	}
	cmd := NewCmdCred(factory)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"create-secret", "--id", "example", "--secret", "test" + "-" + "value"})
	require.NoError(t, cmd.Execute())

	require.NotEmpty(t, formPayload, "createCredentials must receive the credential payload in the json form field")
	var payload struct {
		Credentials struct {
			ID    string `json:"id"`
			Class string `json:"$class"`
		} `json:"credentials"`
	}
	require.NoError(t, json.Unmarshal([]byte(formPayload), &payload))
	require.Equal(t, "example", payload.Credentials.ID)
	require.Equal(t, "org.jenkinsci.plugins.plaincredentials.impl.StringCredentialsImpl", payload.Credentials.Class)
}
