package run

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/spf13/cobra"

	"github.com/avivsinai/jenkins-cli/internal/filter"
	"github.com/avivsinai/jenkins-cli/internal/jenkins"
	jklog "github.com/avivsinai/jenkins-cli/internal/log"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/shared"
	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
)

const (
	defaultSearchLimit   = 10
	defaultSearchMaxScan = 500
	maxJobDiscoveryDepth = 5
	searchParallelism    = 8
)

type runSearchOptions struct {
	Filters      []filter.Filter
	RawFilters   []string
	Since        *time.Time
	Limit        int
	MaxScan      int
	SelectFields []string
	AllowRegex   bool
	Folder       string
	JobGlob      string
}

type jobListEntry struct {
	Name  string         `json:"name"`
	Class string         `json:"_class"`
	Jobs  []jobListEntry `json:"jobs"` // nil if the reply did not list them
}

type jobListPayload struct {
	Jobs []jobListEntry `json:"jobs"`
}

func NewCmdRunSearch(f *cmdutil.Factory) *cobra.Command {
	var (
		folder      string
		jobGlob     string
		filterArgs  []string
		sinceArg    string
		limit       int
		maxScan     int
		selectArg   string
		withMeta    bool
		enableRegex bool
	)

	cmd := &cobra.Command{
		Use:   "search",
		Short: "Search Jenkins runs across jobs and folders",
		Long: `Search Jenkins runs without knowing exact folder paths. Combine job globs and run filters to home in on the builds you need.

The result is a list of runs, newest first, not a list of jobs. A job without runs does not appear, and one busy job can fill --limit. Use --max-scan 1 to get only the newest run of each job, or 'jk job ls' to list the jobs in one folder.`,
		Example: `  # Find job paths that contain "ada", from the newest run of each job
  jk run search --job-glob "*ada*" --max-scan 1 --limit 100

  # Find recent failed builds across a folder
  jk run search --folder ci-jobs --filter result=FAILURE --limit 10

  # Search for builds with specific parameter value
  jk run search --job-glob "*/deploy-*" --filter param.ENVIRONMENT=production --since 7d

  # Find builds by user across all jobs
  jk run search --filter cause.user~john --select parameters --limit 5`,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := shared.JenkinsClient(cmd, f)
			if err != nil {
				return err
			}

			parsedFilters, err := filter.Parse(filterArgs)
			if err != nil {
				return err
			}

			var since *time.Time
			if strings.TrimSpace(sinceArg) != "" {
				sinceValue, err := parseSince(sinceArg)
				if err != nil {
					return err
				}
				since = &sinceValue
			}

			selectFields, err := parseSelectFields(selectArg)
			if err != nil {
				return err
			}

			if trimmed := strings.TrimSpace(jobGlob); trimmed != "" {
				if _, err := doublestar.Match(trimmed, "test/job"); err != nil {
					return fmt.Errorf("invalid job glob %q: %w", jobGlob, err)
				}
			}

			if limit <= 0 {
				limit = defaultSearchLimit
			}
			if maxScan <= 0 {
				maxScan = defaultSearchMaxScan
			}

			normalizedFolder := normalizeJobPath(folder)
			jobPaths, err := discoverJobs(cmd.Context(), client, normalizedFolder, jobGlob, true)
			if err != nil {
				return err
			}

			if len(jobPaths) == 0 {
				empty := runSearchOutput{SchemaVersion: "1.0", Items: []runSearchItem{}, Metadata: &runSearchMetadata{Folder: normalizedFolder, JobGlob: jobGlob, Filters: append([]string{}, filterArgs...), Since: sinceString(since), JobsScanned: 0, MaxScan: maxScan, Selection: append([]string{}, selectFields...)}}
				return shared.PrintOutput(cmd, empty, func() error {
					_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No matching runs found")
					return nil
				})
			}

			opts := runSearchOptions{
				Filters:      parsedFilters,
				RawFilters:   append([]string{}, filterArgs...),
				Since:        since,
				Limit:        limit,
				MaxScan:      maxScan,
				SelectFields: selectFields,
				AllowRegex:   enableRegex,
				Folder:       normalizedFolder,
				JobGlob:      jobGlob,
			}

			output, err := executeRunSearch(cmd.Context(), client, jobPaths, opts)
			if err != nil {
				return err
			}

			return shared.PrintOutput(cmd, output, func() error {
				return renderRunSearchHuman(cmd, output)
			})
		},
	}

	cmd.Flags().StringVar(&folder, "folder", "", "Folder path to search in")
	cmd.Flags().StringVar(&jobGlob, "job-glob", "", "Job glob pattern (e.g., \"*/deploy-*\")")
	cmd.Flags().StringSliceVar(&filterArgs, "filter", nil, "Filter runs (repeatable): key[op]value")
	cmd.Flags().StringVar(&sinceArg, "since", "", "Only search runs since timestamp or duration (RFC3339, 72h, 7d)")
	cmd.Flags().IntVar(&limit, "limit", defaultSearchLimit, "Max results to return")
	cmd.Flags().IntVar(&maxScan, "max-scan", defaultSearchMaxScan, "Max builds to scan per job")
	cmd.Flags().StringVar(&selectArg, "select", "", "Select additional fields (comma-separated)")
	cmd.Flags().BoolVar(&withMeta, "with-meta", false, "Compatibility alias; structured search output already includes metadata")
	cmd.Flags().BoolVar(&enableRegex, "regex", false, "Enable regular expression matching for filters")

	return cmd
}

func executeRunSearch(ctx context.Context, client *jenkins.Client, jobPaths []string, opts runSearchOptions) (runSearchOutput, error) {
	// Only the newest --limit matches of a job can be in the result.
	listOpts := runListOptions{
		Limit:        opts.Limit,
		MaxScan:      opts.MaxScan,
		Filters:      opts.Filters,
		Since:        opts.Since,
		SelectFields: opts.SelectFields,
		AllowRegex:   opts.AllowRegex,
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	outputs := make([]runListOutput, len(jobPaths))
	var next atomic.Int64
	var workers sync.WaitGroup
	for range min(searchParallelism, len(jobPaths)) {
		workers.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(jobPaths) {
					return
				}
				out, err := executeRunList(ctx, client, jobPaths[i], listOpts)
				if err != nil {
					cancel(err)
					return
				}
				outputs[i] = out
			}
		})
	}
	workers.Wait()
	if ctx.Err() != nil {
		return runSearchOutput{}, context.Cause(ctx)
	}

	items := make([]runSearchItem, 0, opts.Limit)
	scanStoppedAfter := 0
	for i, out := range outputs {
		// Older builds matter only while this job alone cannot fill the result.
		if out.NextCursor != "" && len(out.Items) < opts.Limit {
			scanStoppedAfter = opts.MaxScan
		}

		for _, item := range out.Items {
			items = append(items, buildRunSearchItem(jobPaths[i], item))
		}
	}

	sortSearchItems(items)
	if opts.Limit > 0 && len(items) > opts.Limit {
		items = items[:opts.Limit]
	}

	metadata := &runSearchMetadata{
		Folder:      opts.Folder,
		JobGlob:     opts.JobGlob,
		Filters:     append([]string{}, opts.RawFilters...),
		Since:       sinceString(opts.Since),
		JobsScanned: len(jobPaths),
		MaxScan:     opts.MaxScan,
		Selection:   append([]string{}, opts.SelectFields...),
	}

	return runSearchOutput{SchemaVersion: "1.0", Items: items, ScanStoppedAfter: scanStoppedAfter, Metadata: metadata}, nil
}

// discoverJobs returns the sorted paths of the jobs below folderPath that match
// jobGlob. One nested request lists all folders. With mayWalk, folders that the
// server did not list in that reply are requested one by one.
func discoverJobs(ctx context.Context, client *jenkins.Client, folderPath, jobGlob string, mayWalk bool) ([]string, error) {
	const flatTree = "jobs[name,_class]"
	nestedTree := flatTree
	// The extra level holds the branches of a project in the deepest folder.
	for range maxJobDiscoveryDepth + 1 {
		nestedTree = "jobs[name,_class," + nestedTree + "]"
	}

	jobs, found, err := listJobs(ctx, client, folderPath, nestedTree)
	if err != nil && mayWalk && ctx.Err() == nil {
		jklog.L().Debug().Err(err).Msg("nested job list failed; listing folders one by one")
		jobs, found, err = listJobs(ctx, client, folderPath, flatTree)
	}
	if err != nil {
		return nil, err
	}
	if !found {
		if matchJobGlob(jobGlob, folderPath, folderPath) {
			return []string{folderPath}, nil
		}
		return nil, nil
	}

	var results []string
	var walk func(parent string, jobs []jobListEntry, depth int) error
	walk = func(parent string, jobs []jobListEntry, depth int) error {
		for _, job := range jobs {
			jobPath := joinJobPath(parent, job.Name)
			matches := matchJobGlob(jobGlob, folderPath, jobPath)
			if !isContainerClass(job.Class) {
				if matches {
					results = append(results, jobPath)
				}
				continue
			}

			// A matched multibranch project gives all its branches.
			allBranches := matches && isMultibranchClass(job.Class)
			if !allBranches && depth == maxJobDiscoveryDepth {
				continue
			}
			children := job.Jobs
			if children == nil && mayWalk {
				var err error
				if children, _, err = listJobs(ctx, client, jobPath, flatTree); err != nil {
					return err
				}
			}
			if !allBranches {
				if err := walk(jobPath, children, depth+1); err != nil {
					return err
				}
				continue
			}
			for _, branch := range children {
				if !isContainerClass(branch.Class) {
					results = append(results, joinJobPath(jobPath, branch.Name))
				}
			}
		}
		return nil
	}
	if err := walk(folderPath, jobs, 0); err != nil {
		return nil, err
	}

	sort.Strings(results)
	return results, nil
}

// listJobs requests the jobs of one folder, or of the controller for an empty
// path. found is false if the folder does not exist.
func listJobs(ctx context.Context, client *jenkins.Client, folderPath, tree string) (jobs []jobListEntry, found bool, err error) {
	endpoint := "/api/json"
	if folderPath != "" {
		endpoint = fmt.Sprintf("/%s/api/json", jenkins.EncodeJobPath(folderPath))
	}

	var payload jobListPayload
	resp, err := client.DoRaw(client.NewRequest().SetContext(ctx).SetQueryParam("tree", tree), http.MethodGet, endpoint, &payload)
	if err != nil {
		return nil, false, err
	}
	if resp.StatusCode() == http.StatusNotFound && folderPath != "" {
		return nil, false, nil
	}
	if resp.StatusCode() >= 400 {
		return nil, false, fmt.Errorf("list jobs for %s: %s", folderPath, resp.Status())
	}
	return payload.Jobs, true, nil
}

func joinJobPath(parent, child string) string {
	if parent == "" {
		return child
	}
	return fmt.Sprintf("%s/%s", parent, child)
}

func isMultibranchClass(className string) bool {
	return strings.Contains(strings.ToLower(className), "multibranch")
}

func isFolderClass(className string) bool {
	className = strings.ToLower(className)
	// Check for folder-like classes, but exclude multibranch (handled separately)
	return strings.Contains(className, "folder") && !strings.Contains(className, "multibranch")
}

func isContainerClass(className string) bool {
	return isFolderClass(className) || isMultibranchClass(className)
}

func matchJobGlob(glob, folder, jobPath string) bool {
	if glob == "" {
		return true
	}

	// Strategy 1: Full path match (supports ** globstar)
	if ok, err := doublestar.Match(glob, jobPath); err == nil && ok {
		return true
	}

	// Strategy 2: Base name match
	base := path.Base(jobPath)
	if ok, err := doublestar.Match(glob, base); err == nil && ok {
		return true
	}

	// Strategy 3: Parent path component matching
	// If jobPath is "Tools/ada/master" and glob is "*ada*"
	// Check each path component: ["Tools", "ada", "master"]
	// This allows "*ada*" to match "Tools/ada/master" because "ada" component matches
	parts := strings.Split(jobPath, "/")
	for i := 0; i < len(parts)-1; i++ { // -1 to exclude base (already checked above)
		if ok, err := doublestar.Match(glob, parts[i]); err == nil && ok {
			return true
		}
	}

	// Strategy 4: Relative path match (when folder specified)
	if folder != "" && strings.HasPrefix(jobPath, folder+"/") {
		rel := strings.TrimPrefix(jobPath, folder+"/")
		if ok, err := doublestar.Match(glob, rel); err == nil && ok {
			return true
		}
	}

	return false
}

func sortSearchItems(items []runSearchItem) {
	sort.Slice(items, func(i, j int) bool {
		ti := parseSearchTime(items[i].StartTime)
		tj := parseSearchTime(items[j].StartTime)
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		if items[i].JobPath == items[j].JobPath {
			return items[i].Number > items[j].Number
		}
		return items[i].JobPath < items[j].JobPath
	})
}

func parseSearchTime(value string) time.Time {
	if strings.TrimSpace(value) == "" {
		return time.Time{}
	}
	if ts, err := time.Parse(time.RFC3339, value); err == nil {
		return ts
	}
	return time.Time{}
}

func sinceString(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func renderRunSearchHuman(cmd *cobra.Command, output runSearchOutput) error {
	w := cmd.OutOrStdout()
	if len(output.Items) == 0 && output.ScanStoppedAfter == 0 {
		_, _ = fmt.Fprintln(w, "No matching runs found")
		return nil
	}
	for _, item := range output.Items {
		result := strings.ToUpper(strings.TrimSpace(item.Result))
		if result == "" {
			result = strings.ToUpper(strings.TrimSpace(item.Status))
		}
		_, _ = fmt.Fprintf(w, "%s\t#%d\t%s\t%s\t%s\n", item.JobPath, item.Number, result, item.StartTime, shared.DurationString(item.DurationMs))
	}
	if output.ScanStoppedAfter > 0 {
		_, _ = fmt.Fprintf(w, "Stopped at --max-scan %d per job; any older builds were not searched; use a higher --max-scan to search them\n", output.ScanStoppedAfter)
	}
	return nil
}
