package run

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	testFolderClass      = "com.cloudbees.hudson.plugins.folder.Folder"
	testMultibranchClass = "org.jenkinsci.plugins.workflow.multibranch.WorkflowMultiBranchProject"
	testJobClass         = "org.jenkinsci.plugins.workflow.job.WorkflowJob"
)

type testItem struct {
	name, class string
	children    []testItem
}

// testController serves job listings to the depth that the tree query asks for,
// and the build history that builds returns for each job.
type testController struct {
	root         []testItem
	builds       func(jobPath string) []runSummary
	refuseNested bool

	mu           sync.Mutex
	listRequests int
	ranges       []string
}

var testRangePattern = regexp.MustCompile(`\{(\d+),(\d+)\}$`)

func (c *testController) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	jobPath := strings.ReplaceAll(strings.TrimPrefix(strings.TrimSuffix("/"+strings.Trim(r.URL.Path, "/"), "/api/json"), "/job/"), "/job/", "/")
	siblings, class := c.root, testFolderClass
	for name := range strings.SplitSeq(jobPath, "/") {
		if name == "" {
			continue
		}
		class = ""
		for _, item := range siblings {
			if item.name == name {
				siblings, class = item.children, item.class
				break
			}
		}
		if class == "" {
			http.NotFound(w, r)
			return
		}
	}

	tree := r.URL.Query().Get("tree")
	payload := map[string]any{"_class": class}
	switch levels := strings.Count(tree, "jobs["); {
	case strings.HasPrefix(tree, "allBuilds["):
		match := testRangePattern.FindStringSubmatch(tree)
		start, _ := strconv.Atoi(match[1])
		end, _ := strconv.Atoi(match[2])
		c.ranges = append(c.ranges, match[0])
		builds := c.builds(jobPath)
		payload["allBuilds"] = builds[min(start, len(builds)):min(end, len(builds))]
	case levels > 0:
		c.listRequests++
		if levels > 1 && c.refuseNested {
			http.Error(w, "tree is too deep", http.StatusBadRequest)
			return
		}
		if class != testJobClass {
			payload["jobs"] = listTestItems(siblings, levels)
		}
	}
	_ = json.NewEncoder(w).Encode(payload)
}

func listTestItems(items []testItem, levels int) []map[string]any {
	listed := []map[string]any{}
	for _, item := range items {
		entry := map[string]any{"name": item.name, "_class": item.class}
		if levels > 1 && item.class != testJobClass {
			entry["jobs"] = listTestItems(item.children, levels-1)
		}
		listed = append(listed, entry)
	}
	return listed
}

func TestRunSearchFindsJobsWithOneListRequest(t *testing.T) {
	job := func(name string) testItem { return testItem{name: name, class: testJobClass} }
	folder := func(name string, children ...testItem) testItem {
		return testItem{name: name, class: testFolderClass, children: children}
	}
	multibranch := func(name string, children ...testItem) testItem {
		return testItem{name: name, class: testMultibranchClass, children: children}
	}
	root := []testItem{
		job("zeta"),
		folder("team",
			job("api"),
			folder("empty"),
			multibranch("svc", job("main"), job("PR-7")),
			folder("tools", job("api"), job("lint")),
		),
		// The jobs of "5" are on the last level that search lists.
		folder("1", folder("2", folder("3", folder("4", folder("5",
			job("api"),
			folder("6", job("api")),
			multibranch("svc", job("main")),
		))))),
	}

	for _, tt := range []struct {
		name string
		args []string
		want []string
	}{
		{name: "all jobs", want: []string{
			"1/2/3/4/5/api", "team/api", "team/tools/api",
			"1/2/3/4/5/svc/main", "team/svc/PR-7", "team/svc/main", "team/tools/lint", "zeta",
		}},
		{name: "job name", args: []string{"--job-glob", "api"}, want: []string{"1/2/3/4/5/api", "team/api", "team/tools/api"}},
		{name: "multibranch project", args: []string{"--job-glob", "svc"}, want: []string{"1/2/3/4/5/svc/main", "team/svc/PR-7", "team/svc/main"}},
		{name: "branch", args: []string{"--job-glob", "PR-*"}, want: []string{"team/svc/PR-7"}},
		{name: "folder", args: []string{"--folder", "team", "--job-glob", "tools/*"}, want: []string{"team/tools/api", "team/tools/lint"}},
		{name: "filter", args: []string{"--filter", "result=SUCCESS", "--folder", "team"}, want: []string{"team/svc/PR-7", "team/svc/main", "team/tools/lint"}},
		{name: "limit", args: []string{"--limit", "4"}, want: []string{"1/2/3/4/5/api", "team/api", "team/tools/api", "1/2/3/4/5/svc/main"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// The builds of the api jobs are the newest, and they failed.
			controller := &testController{root: root, builds: func(jobPath string) []runSummary {
				if strings.HasSuffix(jobPath, "/api") {
					return []runSummary{{Number: 1, Result: "FAILURE", Timestamp: 2000}}
				}
				return []runSummary{{Number: 1, Result: "SUCCESS", Timestamp: 1000}}
			}}
			client, cfg := watchTestClient(t, controller.ServeHTTP)
			search := func() []string {
				cmd, stdout, _ := newWatchTestCommand(client, cfg)
				cmd.SetArgs(append([]string{"run", "search", "--json"}, tt.args...))
				require.NoError(t, cmd.Execute())
				var out runSearchOutput
				require.NoError(t, json.Unmarshal(stdout.Bytes(), &out))
				var paths []string
				for _, item := range out.Items {
					paths = append(paths, item.JobPath)
				}
				return paths
			}

			require.Equal(t, tt.want, search())
			require.Equal(t, 1, controller.listRequests, "list requests must not grow with the folders")

			controller.refuseNested = true
			require.Equal(t, tt.want, search(), "the folder walk must find the same runs")
		})
	}
}

func TestRunSearchAsksForTheBuildsItNeeds(t *testing.T) {
	// The newest build is 1000. Every tenth build failed; only build 520 was aborted.
	history := make([]runSummary, 1000)
	for i := range history {
		n := int64(1000 - i)
		history[i] = runSummary{Number: n, Result: "SUCCESS", Timestamp: n * 1000}
		if n%10 == 0 {
			history[i].Result = "FAILURE"
		}
		if n == 520 {
			history[i].Result = "ABORTED"
		}
	}
	for _, tt := range []struct {
		name   string
		args   []string
		want   []int64
		ranges []string
	}{
		{name: "no filter", args: []string{"--limit", "3"}, want: []int64{1000, 999, 998}, ranges: []string{"{0,3}"}},
		{name: "frequent match", args: []string{"--limit", "2", "--filter", "result=FAILURE"}, want: []int64{1000, 990}, ranges: []string{"{0,52}"}},
		{name: "rare match", args: []string{"--limit", "10", "--filter", "result=ABORTED"}, want: []int64{520}, ranges: []string{"{0,60}", "{59,549}"}},
		{name: "newest run of each job", args: []string{"--limit", "100", "--max-scan", "1"}, want: []int64{1000}, ranges: []string{"{0,2}"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			controller := &testController{
				root:   []testItem{{name: "app", class: testJobClass}},
				builds: func(string) []runSummary { return history },
			}
			client, cfg := watchTestClient(t, controller.ServeHTTP)
			cmd, stdout, _ := newWatchTestCommand(client, cfg)
			cmd.SetArgs(append([]string{"run", "search", "--json"}, tt.args...))
			require.NoError(t, cmd.Execute())
			var out runSearchOutput
			require.NoError(t, json.Unmarshal(stdout.Bytes(), &out))
			var numbers []int64
			for _, item := range out.Items {
				numbers = append(numbers, item.Number)
			}
			require.Equal(t, tt.want, numbers)
			require.Equal(t, tt.ranges, controller.ranges, "builds asked from the job")
		})
	}
}

func TestRunSearchReadsWholeHistoryOfMaxScanBuilds(t *testing.T) {
	history := make([]runSummary, 60)
	for i := range history {
		history[i] = runSummary{Number: int64(60 - i), Result: "SUCCESS"}
	}
	controller := &testController{
		root:   []testItem{{name: "app", class: testJobClass}},
		builds: func(string) []runSummary { return history },
	}
	client, cfg := watchTestClient(t, controller.ServeHTTP)
	cmd, stdout, _ := newWatchTestCommand(client, cfg)
	cmd.SetArgs([]string{"run", "search", "--limit", "10", "--max-scan", "60", "--filter", "result=FAILURE"})
	require.NoError(t, cmd.Execute())
	require.Equal(t, "No matching runs found\n", stdout.String(), "the job has no builds older than --max-scan")
}

func TestRunStartUnknownJobDoesNotWalkFolders(t *testing.T) {
	controller := &testController{refuseNested: true}
	for i := range 30 {
		controller.root = append(controller.root, testItem{
			name: fmt.Sprintf("team%d", i), class: testFolderClass,
			children: []testItem{{name: "deploy", class: testJobClass}},
		})
	}
	client, cfg := watchTestClient(t, controller.ServeHTTP)
	start := func(job string) error {
		cmd, _, _ := newWatchTestCommand(client, cfg)
		cmd.SetArgs([]string{"run", "start", job, "--non-interactive"})
		return cmd.Execute()
	}

	require.ErrorContains(t, start("team3/deploi"), "not found")
	require.Equal(t, 1, controller.listRequests, "a mistyped name must not list every folder")

	controller.refuseNested, controller.listRequests = false, 0
	require.ErrorContains(t, start("team3/deploi"), "team3/deploy")
	require.Equal(t, 1, controller.listRequests, "suggestions need one list request")
}

func TestRunStartUnknownJobDoesNotPromptWithoutTerminal(t *testing.T) {
	controller := &testController{root: []testItem{{
		name: "team", class: testFolderClass,
		children: []testItem{{name: "deploy", class: testJobClass}},
	}}}
	client, cfg := watchTestClient(t, controller.ServeHTTP)
	cmd, stdout, _ := newWatchTestCommand(client, cfg)
	cmd.SetIn(strings.NewReader("0\n"))
	cmd.SetArgs([]string{"run", "start", "team/deploi"})

	require.ErrorContains(t, cmd.Execute(), "Suggestions:\n  • team/deploy")
	require.NotContains(t, stdout.String(), "Enter selection")
}
