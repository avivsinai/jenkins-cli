package run

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
)

// triggeredRunHandler starts app #7 without queueing and leaves its status and
// log requests to build.
func triggeredRunHandler(build http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/job/app/api/json":
			_, _ = io.WriteString(w, `{"_class":"hudson.model.FreeStyleProject"}`)
		case "/job/app/build":
			w.Header().Set("Location", "/queue/item/1/")
			w.WriteHeader(http.StatusCreated)
		case "/queue/item/1/api/json":
			_, _ = io.WriteString(w, `{"executable":{"number":7}}`)
		case "/job/app/7/api/json", "/job/app/7/logText/progressiveText":
			build(w, r)
		default:
			http.NotFound(w, r)
		}
	}
}

func TestRunStartFollowPrintsLogToItsEnd(t *testing.T) {
	// The build ends between the first and the second log poll.
	client, cfg := watchTestClient(t, triggeredRunHandler(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/job/app/7/api/json" {
			_, _ = io.WriteString(w, `{"number":7,"building":false,"result":"FAILURE"}`)
			return
		}
		if r.URL.Query().Get("start") == "0" {
			w.Header().Set("X-Text-Size", "9")
			w.Header().Set("X-More-Data", "true")
			_, _ = io.WriteString(w, "building\n")
			return
		}
		_, _ = io.WriteString(w, "ERROR: broken\nFinished: FAILURE\n")
	}))
	cmd, out, _ := newWatchTestCommand(client, cfg)
	cmd.SetArgs([]string{"run", "start", "app", "--follow", "--follow-interval", "50ms"})

	err := cmd.Execute()
	require.Contains(t, out.String(), "building\nERROR: broken\nFinished: FAILURE\n\nRun #7 completed with status FAILURE\n")
	var exit *cmdutil.ExitError
	require.ErrorAs(t, err, &exit)
	require.Equal(t, 11, exit.Code)
}

func TestRunViewWaitToleratesServerError(t *testing.T) {
	var statusRequests atomic.Int32
	client, cfg := watchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/job/app/7/api/json" {
			http.NotFound(w, r)
			return
		}
		switch statusRequests.Add(1) {
		case 1, 2:
			_, _ = io.WriteString(w, `{"number":7,"building":true}`)
		case 3:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			_, _ = io.WriteString(w, `{"number":7,"building":false,"result":"SUCCESS"}`)
		}
	})
	cmd, out, _ := newWatchTestCommand(client, cfg)
	cmd.SetArgs([]string{"run", "view", "app", "7", "--wait", "--result", "--interval", "1ms"})
	require.NoError(t, cmd.Execute(), "one 503 must not end the wait")
	require.Equal(t, "SUCCESS\n", out.String())
}

func TestRunWatchToleratesServerErrors(t *testing.T) {
	requests := map[string]int{}
	client, _ := watchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests[r.URL.Path]++
		if requests[r.URL.Path] == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		switch {
		case r.URL.Path == "/job/app/api/json":
			_ = json.NewEncoder(w).Encode(runListResponse{Builds: []runSummary{watchTestBuild(8)}})
		case r.URL.Path == "/queue/api/json":
			_, _ = io.WriteString(w, `{"items":[]}`)
		case requests[r.URL.Path] == 2:
			_, _ = io.WriteString(w, `{"number":8,"building":true}`)
		default:
			_, _ = io.WriteString(w, `{"number":8,"building":false,"result":"SUCCESS"}`)
		}
	})
	output := runWatchOutput{JobPath: "app", Commit: watchTestSHA}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := watchCommitRun(ctx, client, &runWatchOptions{commit: watchTestSHA, interval: time.Millisecond}, &output, io.Discard)
	require.NoError(t, err, "one 503 per endpoint must not end the watch")
	require.Equal(t, "SUCCESS", output.Result)
}

func TestEmptyFinalResultIsUnknown(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "start follow", args: []string{"start", "app", "--follow", "--result"}, want: "UNKNOWN\n"},
		{name: "start wait", args: []string{"start", "app", "--wait", "--interval", "1ms"}, want: "Build #7 completed: UNKNOWN\n"},
		{name: "view exit status", args: []string{"view", "app", "7", "--exit-status", "--json"}, want: `"result":"UNKNOWN"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, cfg := watchTestClient(t, triggeredRunHandler(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, `{"number":7,"building":false,"result":null}`)
			}))
			cmd, out, _ := newWatchTestCommand(client, cfg)
			cmd.SetArgs(append([]string{"run"}, tc.args...))

			err := cmd.Execute()
			var exit *cmdutil.ExitError
			require.ErrorAs(t, err, &exit, "an empty result must not exit zero")
			require.Equal(t, 1, exit.Code)
			require.Contains(t, out.String(), tc.want)
		})
	}
}
