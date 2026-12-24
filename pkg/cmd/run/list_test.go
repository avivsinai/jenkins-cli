package run

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/avivsinai/jenkins-cli/internal/config"
	"github.com/avivsinai/jenkins-cli/internal/filter"
	"github.com/avivsinai/jenkins-cli/internal/jenkins"
)

func TestExecuteRunListPagesThroughHistory(t *testing.T) {
	for _, tt := range []struct {
		name  string
		limit int
		gaps  bool
	}{
		{name: "limit above 100", limit: 300},
		{name: "limit spans API ranges", limit: 650},
		{name: "small pages past 100", limit: 20},
		{name: "deleted builds", limit: 100, gaps: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var history []runSummary
			for n := int64(873); n > 0; n-- {
				if tt.gaps && n%7 == 0 {
					continue
				}
				history = append(history, runSummary{Number: n, Result: "SUCCESS"})
			}

			// Jenkins caps builds before applying the tree range; allBuilds
			// exposes the full retained history under its own JSON key.
			treePattern := regexp.MustCompile(`^(builds|allBuilds)\[.*\]\{(\d*),(\d+)\}$`)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "/job/app/api/json", r.URL.Path)
				match := treePattern.FindStringSubmatch(r.URL.Query().Get("tree"))
				if len(match) != 4 {
					t.Errorf("unexpected tree query: %s", r.URL.RawQuery)
					http.Error(w, "invalid tree", http.StatusBadRequest)
					return
				}
				start := 0
				if match[2] != "" {
					var err error
					start, err = strconv.Atoi(match[2])
					require.NoError(t, err)
				}
				end, err := strconv.Atoi(match[3])
				require.NoError(t, err)
				builds := history
				if match[1] == "builds" {
					builds = builds[:min(100, len(builds))]
				}
				start = min(start, len(builds))
				end = min(end, len(builds))
				w.Header().Set("Content-Type", "application/json")
				require.NoError(t, json.NewEncoder(w).Encode(map[string]any{match[1]: builds[start:end]}))
			}))
			t.Cleanup(server.Close)

			t.Setenv("JK_TOKEN", "test-token")
			cfg := &config.Config{}
			cfg.SetContext("test", &config.Context{URL: server.URL, Username: "test"})
			client, err := jenkins.NewClient(context.Background(), cfg, "test", jenkins.WithSkipCapabilityProbe(), jenkins.WithDisableWarn(true))
			require.NoError(t, err)

			cursor := ""
			for offset := 0; offset < len(history); offset += tt.limit {
				out, err := executeRunList(context.Background(), client, "app", runListOptions{Limit: tt.limit, Cursor: cursor})
				require.NoError(t, err)
				want := history[offset:min(offset+tt.limit, len(history))]
				require.Equal(t, len(want), len(out.Items))
				for i, item := range out.Items {
					require.Equal(t, want[i].Number, item.Number)
				}
				if offset+tt.limit < len(history) {
					require.NotEmpty(t, out.NextCursor)
				} else {
					require.Empty(t, out.NextCursor)
				}
				cursor = out.NextCursor
			}
		})
	}
}

func TestExecuteRunListChecksRangeBoundary(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func([]runSummary) []runSummary
		stuck  bool
		want   string
	}{
		{name: "new build shifts range", change: func(history []runSummary) []runSummary {
			return append([]runSummary{{Number: 301, Result: "SUCCESS"}}, history...)
		}},
		{name: "deleted build shifts range", change: func(history []runSummary) []runSummary {
			return history[1:]
		}, want: "build history changed"},
		{name: "server repeats first range", stuck: true, want: "did not advance"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			history := make([]runSummary, 300)
			for i := range history {
				history[i] = runSummary{Number: int64(300 - i), Result: "SUCCESS"}
			}
			rangePattern := regexp.MustCompile(`\{(\d+),(\d+)\}$`)
			client, _ := watchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				query := rangePattern.FindStringSubmatch(r.URL.Query().Get("tree"))
				if len(query) != 3 {
					t.Errorf("missing tree range: %s", r.URL.RawQuery)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				start, _ := strconv.Atoi(query[1])
				end, _ := strconv.Atoi(query[2])
				rows := history
				if start > 0 && tt.change != nil {
					rows = tt.change(rows)
				}
				if tt.stuck {
					start, end = 0, end-start
				}
				if err := json.NewEncoder(w).Encode(runListResponse{Builds: rows[min(start, len(rows)):min(end, len(rows))]}); err != nil {
					t.Error(err)
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			out, err := executeRunList(ctx, client, "app", runListOptions{Limit: 100, Cursor: encodeRunCursor("app", 240)})
			if tt.want != "" {
				require.ErrorContains(t, err, tt.want)
				return
			}
			require.NoError(t, err)
			require.Len(t, out.Items, 100)
			for i, item := range out.Items {
				require.Equal(t, int64(239-i), item.Number)
			}
			require.NotEmpty(t, out.NextCursor)
		})
	}
}

func TestRunListScansHistoryForMatches(t *testing.T) {
	failures, err := filter.Parse([]string{"result=FAILURE"})
	require.NoError(t, err)
	rangePattern := regexp.MustCompile(`\{(\d+),(\d+)\}$`)
	// The oldest builds failed, so they are outside the first requested range.
	serve := func(t *testing.T, total, failed int) (*jenkins.Client, *config.Config, *int) {
		history := make([]runSummary, total)
		for i := range history {
			history[i] = runSummary{Number: int64(total - i), Result: "SUCCESS"}
			if total-i <= failed {
				history[i].Result = "FAILURE"
			}
		}
		requests := 0
		client, cfg := watchTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			requests++
			match := rangePattern.FindStringSubmatch(r.URL.Query().Get("tree"))
			if len(match) != 3 {
				t.Errorf("missing tree range: %s", r.URL.RawQuery)
				return
			}
			start, _ := strconv.Atoi(match[1])
			end, _ := strconv.Atoi(match[2])
			if err := json.NewEncoder(w).Encode(runListResponse{Builds: history[min(start, total):min(end, total)]}); err != nil {
				t.Error(err)
			}
		})
		return client, cfg, &requests
	}

	t.Run("filter fills the limit and cursors return every match once", func(t *testing.T) {
		client, _, _ := serve(t, 300, 200)
		cursor := ""
		for next := int64(200); next > 0; next -= 20 {
			out, err := executeRunList(context.Background(), client, "app", runListOptions{Limit: 20, Filters: failures, Cursor: cursor})
			require.NoError(t, err)
			require.Len(t, out.Items, 20, "matches older than the first range must be found")
			for i, item := range out.Items {
				require.Equal(t, next-int64(i), item.Number)
			}
			require.Equal(t, next == 20, out.NextCursor == "", "only the last page has no cursor")
			cursor = out.NextCursor
		}
	})

	t.Run("group-by counts the whole history", func(t *testing.T) {
		client, _, _ := serve(t, 300, 200)
		out, err := executeRunList(context.Background(), client, "app", runListOptions{Limit: 20, GroupBy: "result"})
		require.NoError(t, err)
		counts := map[string]int{}
		for _, group := range out.Groups {
			counts[group.Value] = group.Count
		}
		require.Equal(t, map[string]int{"SUCCESS": 100, "FAILURE": 200}, counts)
		require.Empty(t, out.NextCursor, "a cursor would count builds twice")
	})

	t.Run("scan bound is reported and can be continued", func(t *testing.T) {
		client, cfg, requests := serve(t, 5300, 1)
		run := func(args ...string) string {
			cmd, stdout, _ := newWatchTestCommand(client, cfg)
			cmd.SetArgs(append([]string{"run", "ls", "app"}, args...))
			require.NoError(t, cmd.Execute())
			return stdout.String()
		}
		human := run("--filter", "result=FAILURE")
		require.NotContains(t, human, "No runs found", "older builds were not searched")
		require.Contains(t, human, "Searched 5000 builds")
		require.Contains(t, human, "Next cursor: ")
		require.LessOrEqual(t, *requests, 15)

		var page struct {
			Items            []runListItem `json:"items"`
			NextCursor       string        `json:"nextCursor"`
			ScanStoppedAfter int           `json:"scanStoppedAfter"`
		}
		require.NoError(t, json.Unmarshal([]byte(run("--filter", "result=FAILURE", "--json")), &page))
		require.NotNil(t, page.Items, "items must be present on an empty page")
		require.Empty(t, page.Items)
		require.Equal(t, 5000, page.ScanStoppedAfter)

		grouped := run("--group-by", "result")
		require.Contains(t, grouped, "SUCCESS\t5000\t")
		require.Contains(t, grouped, "Searched 5000 builds")

		out, err := executeRunList(context.Background(), client, "app", runListOptions{Limit: 20, Filters: failures, Cursor: page.NextCursor})
		require.NoError(t, err)
		require.Len(t, out.Items, 1)
		require.Equal(t, int64(1), out.Items[0].Number)
		require.Empty(t, out.NextCursor)
	})
}
