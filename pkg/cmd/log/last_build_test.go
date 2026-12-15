package logcmd

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/avivsinai/jenkins-cli/internal/config"
	"github.com/avivsinai/jenkins-cli/internal/jenkins"
	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
)

func TestLogWithoutBuildNumberUsesLastBuild(t *testing.T) {
	var paths []string
	client, cfg := logTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/job/main/api/json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"lastBuild":{"number":7}}`)
		case "/job/main/7/api/json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"building":false,"result":"SUCCESS"}`)
		case "/job/main/7/consoleText":
			_, _ = io.WriteString(w, "hello\n")
		default:
			http.NotFound(w, r)
		}
	}))
	f := &cmdutil.Factory{Config: func() (*config.Config, error) { return cfg, nil }, JenkinsClient: func(context.Context, string, ...jenkins.ClientOption) (*jenkins.Client, error) { return client, nil }}
	cmd := NewCmdLog(f)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"main", "--tail", "5", "--plain"})
	require.NoError(t, cmd.Execute())
	require.Equal(t, "hello\n", out.String())
	require.Equal(t, []string{"/job/main/api/json", "/job/main/7/api/json", "/job/main/7/consoleText"}, paths)
}

func TestLogWithoutBuildNumberNoBuilds(t *testing.T) {
	client, cfg := logTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"lastBuild":null}`)
	}))
	f := &cmdutil.Factory{Config: func() (*config.Config, error) { return cfg, nil }, JenkinsClient: func(context.Context, string, ...jenkins.ClientOption) (*jenkins.Client, error) { return client, nil }}
	cmd := NewCmdLog(f)
	cmd.SetOut(io.Discard)
	cmd.SetArgs([]string{"main"})
	require.ErrorContains(t, cmd.Execute(), "job main has no builds")
}
