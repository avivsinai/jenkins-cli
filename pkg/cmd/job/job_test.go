package job

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/avivsinai/jenkins-cli/internal/config"
	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
)

func TestJobListStatusOptIn(t *testing.T) {
	t.Setenv("JK_TOKEN", "synthetic-token")
	t.Setenv("JK_CONTEXT", "")
	t.Setenv("JK_URL", "")
	t.Setenv("JK_USER", "")
	for _, tc := range []struct {
		args      []string
		tree, job string
	}{
		{[]string{}, "jobs[name,url]", `{"name":"build","url":"/job/build/"}`},
		{[]string{"--with-status"}, "jobs[name,url,color]", `{"name":"build","url":"/job/build/","color":"blue"}`},
	} {
		t.Run(tc.tree, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/json" {
					http.NotFound(w, r)
					return
				}
				if got := r.URL.Query().Get("tree"); got != tc.tree {
					t.Errorf("tree = %q, want %q", got, tc.tree)
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"jobs":[%s]}`, tc.job)
			}))
			defer srv.Close()
			cmd := newJobListCmd(&cmdutil.Factory{Config: func() (*config.Config, error) {
				return &config.Config{Active: "test", Contexts: map[string]*config.Context{"test": {URL: srv.URL, Username: "u"}}}, nil
			}})
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.PersistentFlags().Bool("json", true, "")
			cmd.SetArgs(tc.args)
			require.NoError(t, cmd.Execute())
			require.JSONEq(t, "["+tc.job+"]", out.String())
		})
	}
}
