package logcmd

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/avivsinai/jenkins-cli/internal/config"
	"github.com/avivsinai/jenkins-cli/internal/jenkins"
	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
)

func TestLogFollowWaitsForFinalResult(t *testing.T) {
	for _, tc := range []struct {
		name       string
		final      string
		wantStatus string
		completed  bool
		plain      bool
	}{
		{name: "failed build still exits zero", final: `{"building":false,"result":"FAILURE"}`, wantStatus: "FAILURE"},
		{name: "missing result does not reuse stale value", final: `{"building":false}`, wantStatus: "UNKNOWN"},
		{name: "null result does not reuse stale value", final: `{"building":false,"result":null}`, wantStatus: "UNKNOWN"},
		{name: "already finished without result", final: `{"building":false,"result":null}`, wantStatus: "UNKNOWN", completed: true},
		{name: "plain output still waits", final: `{"building":false,"result":"FAILURE"}`, plain: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var statusRequests atomic.Int32
			var logStreamed atomic.Bool
			client, cfg := logTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/job/app/7/api/json":
					w.Header().Set("Content-Type", "application/json")
					switch statusRequests.Add(1) {
					case 1:
						if !tc.completed {
							_, _ = io.WriteString(w, `{"building":true,"result":null}`)
							return
						}
					case 2:
						if !logStreamed.Load() {
							t.Error("status poll started before the progressive log was requested")
						}
						_, _ = io.WriteString(w, `{"building":true,"result":"UNSTABLE"}`)
						return
					}
					_, _ = io.WriteString(w, tc.final)
				case "/job/app/7/logText/progressiveText":
					logStreamed.Store(true)
					w.Header().Set("X-More-Data", "false")
					_, _ = io.WriteString(w, "done\n")
				default:
					http.NotFound(w, r)
				}
			}))
			f := &cmdutil.Factory{
				Config: func() (*config.Config, error) { return cfg, nil },
				JenkinsClient: func(context.Context, string, ...jenkins.ClientOption) (*jenkins.Client, error) {
					return client, nil
				},
			}
			var out bytes.Buffer
			cmd := NewCmdLog(f)
			cmd.SetOut(&out)
			cmd.SetErr(io.Discard)
			args := []string{"app", "7", "--follow", "--interval", "1ms"}
			if tc.plain {
				args = append(args, "--plain")
			}
			cmd.SetArgs(args)

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			require.NoError(t, cmd.ExecuteContext(ctx), "log --follow must not map build results to exit codes")
			if tc.completed {
				require.EqualValues(t, 1, statusRequests.Load(), "an already finished build needs no extra status polls")
			} else {
				require.EqualValues(t, 3, statusRequests.Load(), "log --follow must poll after the stream ends until the build finishes")
			}
			if tc.plain {
				require.Equal(t, "done\n", out.String())
			} else {
				require.Contains(t, out.String(), "done\n\nRun status: "+tc.wantStatus+"\n")
				require.NotContains(t, out.String(), "SUCCESS")
				require.NotContains(t, out.String(), "UNSTABLE")
			}
		})
	}
}

func TestLogFollowToleratesServerErrors(t *testing.T) {
	var statusRequests, logRequests atomic.Int32
	client, cfg := logTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/job/app/7/api/json":
			w.Header().Set("Content-Type", "application/json")
			switch statusRequests.Add(1) {
			case 1:
				_, _ = io.WriteString(w, `{"building":true,"result":null}`)
			case 2:
				w.WriteHeader(http.StatusBadGateway)
			default:
				_, _ = io.WriteString(w, `{"building":false,"result":"FAILURE"}`)
			}
		case "/job/app/7/logText/progressiveText":
			switch logRequests.Add(1) {
			case 1:
				w.Header().Set("X-Text-Size", "6")
				w.Header().Set("X-More-Data", "true")
				_, _ = io.WriteString(w, "first\n")
			case 2:
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, "proxy error page")
			default:
				_, _ = io.WriteString(w, "last, from "+r.URL.Query().Get("start")+"\n")
			}
		default:
			http.NotFound(w, r)
		}
	}))
	f := &cmdutil.Factory{
		Config: func() (*config.Config, error) { return cfg, nil },
		JenkinsClient: func(context.Context, string, ...jenkins.ClientOption) (*jenkins.Client, error) {
			return client, nil
		},
	}
	var out bytes.Buffer
	cmd := NewCmdLog(f)
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"app", "7", "--follow", "--interval", "1ms"})
	require.NoError(t, cmd.Execute(), "one 5xx reply must not end the follow")
	require.Contains(t, out.String(), "first\nlast, from 6\n\nRun status: FAILURE\n")
}

func TestLogSnapshotReportsEmptyResultAsUnknown(t *testing.T) {
	client, cfg := logTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/job/app/7/api/json" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"building":false,"result":null}`)
			return
		}
		_, _ = io.WriteString(w, "done\n")
	}))
	f := &cmdutil.Factory{
		Config: func() (*config.Config, error) { return cfg, nil },
		JenkinsClient: func(context.Context, string, ...jenkins.ClientOption) (*jenkins.Client, error) {
			return client, nil
		},
	}
	var out bytes.Buffer
	cmd := NewCmdLog(f)
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"app", "7"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "result: UNKNOWN")
}

func TestLogFollowStatusPollingRespectsContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var statusRequests atomic.Int32
	client, cfg := logTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/job/app/7/api/json":
			if statusRequests.Add(1) == 2 {
				cancel()
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"building":true,"result":null}`)
		case "/job/app/7/logText/progressiveText":
			w.Header().Set("X-More-Data", "false")
			_, _ = io.WriteString(w, "done\n")
		default:
			http.NotFound(w, r)
		}
	}))
	f := &cmdutil.Factory{
		Config: func() (*config.Config, error) { return cfg, nil },
		JenkinsClient: func(context.Context, string, ...jenkins.ClientOption) (*jenkins.Client, error) {
			return client, nil
		},
	}
	var out bytes.Buffer
	cmd := NewCmdLog(f)
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"app", "7", "--follow", "--interval", "1h"})

	require.ErrorIs(t, cmd.ExecuteContext(ctx), context.Canceled)
	require.EqualValues(t, 2, statusRequests.Load(), "cancel during the first post-stream status poll")
	require.Contains(t, out.String(), "done\n")
	require.NotContains(t, out.String(), "Run status:")
}

func TestLogFollowStreamsLargeCompletedResponse(t *testing.T) {
	const size = 8 * 1024 * 1024
	firstWrite := make(chan struct{})
	serverErr := make(chan error, 1)
	client, cfg := logTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/job/main/7/api/json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"building":false,"result":"SUCCESS"}`)
		case "/job/main/7/logText/progressiveText":
			if r.URL.Query().Get("start") != "0" {
				serverErr <- fmt.Errorf("unexpected offset %q", r.URL.Query().Get("start"))
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Length", strconv.Itoa(size))
			w.Header().Set("X-Text-Size", strconv.Itoa(size))
			w.Header().Set("X-More-Data", "false")
			// Flush only a prefix. The rest cannot arrive until the command
			// writes output, so buffering the response deadlocks until timeout.
			prefix := bytes.Repeat([]byte("x"), 64*1024)
			if _, err := w.Write(prefix); err != nil {
				serverErr <- err
				return
			}
			w.(http.Flusher).Flush()
			timer := time.NewTimer(5 * time.Second)
			defer timer.Stop()
			select {
			case <-firstWrite:
			case <-timer.C:
				serverErr <- fmt.Errorf("no output before completed response finished")
				return
			case <-r.Context().Done():
				serverErr <- r.Context().Err()
				return
			}
			// Generate the large remainder with constant memory.
			n, err := io.CopyN(w, zeroReader{}, size-int64(len(prefix)))
			if err == nil && n != size-int64(len(prefix)) {
				err = io.ErrShortWrite
			}
			serverErr <- err
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	f := &cmdutil.Factory{
		Config: func() (*config.Config, error) { return cfg, nil },
		JenkinsClient: func(context.Context, string, ...jenkins.ClientOption) (*jenkins.Client, error) {
			return client, nil
		},
	}
	out := &streamCountingWriter{firstWrite: firstWrite}
	cmd := NewCmdLog(f)
	cmd.SetOut(out)
	cmd.SetErr(io.Discard)
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"main", "7", "--follow", "--plain"})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd.SetContext(ctx)
	err := cmd.Execute()
	select {
	case serveErr := <-serverErr:
		require.NoError(t, serveErr, "completed response must reach output before EOF")
	case <-ctx.Done():
		t.Fatalf("stream handler did not finish: %v (command error: %v)", ctx.Err(), err)
	}
	require.NoError(t, err)
	require.EqualValues(t, size, out.total)
	require.LessOrEqual(t, out.maxWrite, 32*1024, "output writes must stay bounded")
}

type streamCountingWriter struct {
	firstWrite chan struct{}
	total      int64
	maxWrite   int
}

func (w *streamCountingWriter) Write(p []byte) (int, error) {
	if w.total == 0 {
		close(w.firstWrite)
	}
	w.total += int64(len(p))
	w.maxWrite = max(w.maxWrite, len(p))
	return len(p), nil
}

func TestLogFollowPreservesProgressiveOffsets(t *testing.T) {
	var startsMu sync.Mutex
	var starts []string
	client, cfg := logTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/job/main/7/api/json" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"building":false,"result":"SUCCESS"}`)
			return
		}
		startsMu.Lock()
		starts = append(starts, r.URL.Query().Get("start"))
		requestCount := len(starts)
		startsMu.Unlock()
		switch requestCount {
		case 1:
			// Jenkins' byte offset need not equal the decoded output length.
			w.Header().Set("X-Text-Size", "123")
			w.Header().Set("X-More-Data", "True")
			_, _ = io.WriteString(w, "first\n")
		case 2:
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		case 3:
			w.Header().Set("X-More-Data", "false")
			_, _ = io.WriteString(w, "last\n")
		default:
			t.Errorf("unexpected extra progressive request")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	f := &cmdutil.Factory{
		Config: func() (*config.Config, error) { return cfg, nil },
		JenkinsClient: func(context.Context, string, ...jenkins.ClientOption) (*jenkins.Client, error) {
			return client, nil
		},
	}
	var out bytes.Buffer
	cmd := NewCmdLog(f)
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"main", "7", "--follow", "--plain", "--interval", "1ms"})
	require.NoError(t, cmd.Execute())
	startsMu.Lock()
	observedStarts := append([]string(nil), starts...)
	startsMu.Unlock()
	require.Equal(t, []string{"0", "123", "0"}, observedStarts)
	require.Equal(t, "first\nlast\n", out.String())
}
