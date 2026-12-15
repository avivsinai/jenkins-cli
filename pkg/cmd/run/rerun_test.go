package run

import (
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRerunPostsEveryMultiValueParameter(t *testing.T) {
	var posted url.Values
	client, cfg := watchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/job/app/api/json":
			_, _ = io.WriteString(w, `{"_class":"hudson.model.FreeStyleProject"}`)
		case "/job/app/7/api/json":
			_, _ = io.WriteString(w, `{"number":7,"parameters":[{"name":"DOMAINS","value":["a","b c","d"]}]}`)
		case "/job/app/buildWithParameters":
			require.NoError(t, r.ParseForm())
			posted = r.PostForm
			w.WriteHeader(http.StatusCreated)
		case "/crumbIssuer/api/json":
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	})
	cmd, _, _ := newWatchTestCommand(client, cfg)
	cmd.SetArgs([]string{"run", "rerun", "app", "7"})
	require.NoError(t, cmd.Execute())
	require.Equal(t, []string{"a", "b c", "d"}, posted["DOMAINS"], "rerun must post each prior selection as its own form value")
}
