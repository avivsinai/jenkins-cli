package root

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/avivsinai/jenkins-cli/internal/config"
	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
	"github.com/avivsinai/jenkins-cli/pkg/iostreams"
)

func TestCommandsRequestOnlyWhatTheyUse(t *testing.T) {
	const build = "/job/app/7/api/json"
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"run ls", []string{"run", "ls", "app"}, []string{"GET /job/app/api/json"}},
		{"run view --result", []string{"run", "view", "app", "7", "--result"}, []string{"GET " + build}},
		{"artifact ls", []string{"artifact", "ls", "app", "7"}, []string{"GET " + build}},
		{"artifact download", []string{"artifact", "download", "app", "7", "-o", t.TempDir()}, []string{"GET " + build, "GET /job/app/7/artifact/out.txt"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var requests []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests = append(requests, r.Method+" "+r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/job/app/api/json":
					_, _ = io.WriteString(w, `{"allBuilds":[]}`)
				case build:
					_, _ = io.WriteString(w, `{"number":7,"result":"SUCCESS","artifacts":[{"fileName":"out.txt","relativePath":"out.txt"}]}`)
				case "/job/app/7/artifact/out.txt":
					_, _ = io.WriteString(w, "data")
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(srv.Close)
			t.Setenv("JK_CONTEXT", "")
			t.Setenv("JK_URL", srv.URL)
			t.Setenv("JK_USER", "alice")
			t.Setenv("JK_TOKEN", "token")

			ios, _, _, _ := iostreams.Test()
			cmd, err := NewCmdRoot(&cmdutil.Factory{
				ExecutableName: "jk",
				IOStreams:      ios,
				Config:         func() (*config.Config, error) { return &config.Config{}, nil },
			})
			require.NoError(t, err)
			cmd.SetArgs(tt.args)
			cmd.SetOut(&bytes.Buffer{})
			cmd.SetErr(&bytes.Buffer{})
			require.NoError(t, cmd.Execute())
			require.Equal(t, tt.want, requests)
		})
	}
}
