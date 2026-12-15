package logcmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/avivsinai/jenkins-cli/internal/jenkins"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/shared"
	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
)

type logOptions struct {
	jobPath     string
	buildString string
	follow      bool
	interval    time.Duration
	plain       bool
	maxBytes    int
	tailLines   int
	grepPattern string
	grep        *regexp.Regexp
	stepID      string
}

type logOutput struct {
	JobPath    string  `json:"jobPath" yaml:"jobPath"`
	Build      int64   `json:"build" yaml:"build"`
	Status     string  `json:"status" yaml:"status"`
	Result     string  `json:"result,omitempty" yaml:"result,omitempty"`
	StartTime  string  `json:"startTime,omitempty" yaml:"startTime,omitempty"`
	Duration   string  `json:"duration,omitempty" yaml:"duration,omitempty"`
	Log        string  `json:"log" yaml:"log"`
	Truncated  bool    `json:"truncated,omitempty" yaml:"truncated,omitempty"`
	TotalLines *uint64 `json:"totalLines,omitempty" yaml:"totalLines,omitempty"`
	Complete   bool    `json:"complete" yaml:"complete"`
	StepID     string  `json:"stepId,omitempty" yaml:"stepId,omitempty"`
}

type runDetail struct {
	Building          bool   `json:"building" yaml:"building"`
	Result            string `json:"result" yaml:"result"`
	Timestamp         int64  `json:"timestamp" yaml:"timestamp"`
	Duration          int64  `json:"duration" yaml:"duration"`
	EstimatedDuration int64  `json:"estimatedDuration" yaml:"estimatedDuration"`
}

func NewCmdLog(f *cmdutil.Factory) *cobra.Command {
	opts := &logOptions{
		interval: time.Second,
		maxBytes: 2 * 1024 * 1024, // 2 MiB snapshot when not following
	}

	cmd := &cobra.Command{
		Use:   "log <jobPath> [buildNumber]",
		Short: "Show Jenkins run logs",
		Long:  "Display the console log for a Jenkins run. When buildNumber is omitted, the job's lastBuild is used. Add --follow to stream live output similar to `gh run view --log`.",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.jobPath = args[0]
			if len(args) > 1 {
				opts.buildString = args[1]
			}
			return runLog(cmd, f, opts)
		},
	}

	cmd.Flags().StringVar(&opts.stepID, "step", "", "Show an isolated Pipeline stage or step log (requires Pipeline Graph View)")
	cmd.Flags().BoolVar(&opts.follow, "follow", false, "Stream log output until the run finishes")
	cmd.Flags().DurationVar(&opts.interval, "interval", time.Second, "Polling interval while following live logs")
	cmd.Flags().BoolVar(&opts.plain, "plain", false, "Disable headings and additional formatting")
	cmd.Flags().IntVar(&opts.tailLines, "tail", 0, "Show the last N matching lines of a completed log")
	cmd.Flags().StringVar(&opts.grepPattern, "grep", "", "Select completed-log lines matching a Go regular expression (before --tail)")
	return cmd
}

func runLog(cmd *cobra.Command, f *cmdutil.Factory, opts *logOptions) error {
	if err := validateLogFilters(cmd, opts); err != nil {

		return err
	}
	if err := validateStepLogOptions(cmd, opts); err != nil {
		return err
	}
	client, err := shared.JenkinsClient(cmd, f)
	if err != nil {
		return err
	}

	num64, err := shared.ResolveBuildNumber(cmd.Context(), client, opts.jobPath, opts.buildString)
	if err != nil {
		return err
	}
	// Bound before narrowing: build numbers fit int32 on every platform.
	if num64 > math.MaxInt32 {
		return errors.New("build number is too large")
	}
	num := int(num64)

	encoded := jenkins.EncodeJobPath(opts.jobPath)
	if encoded == "" {
		return errors.New("job path is required")
	}

	path := fmt.Sprintf("/%s/%d/api/json", encoded, num)
	detail := &runDetail{}
	resp, err := client.DoRaw(client.NewRequest().SetContext(cmd.Context()), http.MethodGet, path, detail)
	if err != nil {
		return err
	}
	if resp.StatusCode() == http.StatusNotFound {
		return shared.NewExitError(3, fmt.Sprintf("run %s #%d not found", opts.jobPath, num))
	}
	if resp.StatusCode() >= 400 {
		return fmt.Errorf("view run %s #%d: %s", opts.jobPath, num, resp.Status())
	}

	if hasLogFilters(opts) && detail.Building {
		return errors.New("--tail/--grep require a completed build; use --follow for running builds")
	}

	status := statusFromFlags(detail.Building)
	result := strings.ToUpper(strings.TrimSpace(detail.Result))
	if status == "completed" && result == "" {
		result = "SUCCESS"
	}

	if opts.stepID != "" {
		return renderStepLog(cmd, client, opts, int64(num), detail, status, result)
	}

	if opts.follow {
		if shared.WantsJSON(cmd) || shared.WantsYAML(cmd) {
			return errors.New("--json/--yaml not supported with --follow")
		}
		return streamLogFollow(cmd, client, opts, num, detail, status, result)
	}

	return renderLogSnapshot(cmd, client, opts, num, detail, status, result)
}

func streamLogFollow(cmd *cobra.Command, client *jenkins.Client, opts *logOptions, buildNumber int, detail *runDetail, status, result string) error {
	if !opts.plain && !shared.WantsJSON(cmd) && !shared.WantsYAML(cmd) {
		printLogHeading(cmd.OutOrStdout(), opts.jobPath, int64(buildNumber), detail, status, result)
		_, _ = fmt.Fprintln(cmd.OutOrStdout())
	}

	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}

	if err := shared.StreamProgressiveLog(ctx, client, opts.jobPath, buildNumber, opts.interval, cmd.OutOrStdout()); err != nil {
		return err
	}

	// Jenkins can exhaust the progressive log before the build has finished.
	// Keep watching the run itself so follow always ends at a final result.
	statusPath := fmt.Sprintf("/%s/%d/api/json", jenkins.EncodeJobPath(opts.jobPath), buildNumber)
	for detail.Building {
		if err := ctx.Err(); err != nil {
			return err
		}
		resp, err := client.Do(client.NewRequest().SetContext(ctx), http.MethodGet, statusPath, detail)
		if err != nil {
			return err
		}
		if resp.StatusCode() >= 400 {
			return fmt.Errorf("view run %s #%d: %s", opts.jobPath, buildNumber, resp.Status())
		}
		if detail.Building {
			timer := time.NewTimer(opts.interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
	result = strings.ToUpper(strings.TrimSpace(detail.Result))
	if result == "" {
		result = "SUCCESS"
	}

	if !opts.plain {
		_, _ = fmt.Fprintln(cmd.OutOrStdout())
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Run status: %s", result)
		_, _ = fmt.Fprintln(cmd.OutOrStdout())
	}
	if code := logExitCode(result); code != 0 {
		return shared.NewExitError(code, "")
	}
	return nil
}

func logExitCode(result string) int {
	switch result {
	case "SUCCESS":
		return 0
	case "UNSTABLE":
		return 10
	case "FAILURE":
		return 11
	case "ABORTED":
		return 12
	case "NOT_BUILT":
		return 13
	case "RUNNING":
		return 14
	default:
		return 0
	}
}

func renderLogSnapshot(cmd *cobra.Command, client *jenkins.Client, opts *logOptions, buildNumber int, detail *runDetail, status, result string) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}

	var buf bytes.Buffer
	var truncated bool
	var matched uint64
	var totalLines *uint64
	var err error
	if hasLogFilters(opts) {
		var selected []byte
		selected, truncated, matched, err = collectFilteredLog(ctx, client, opts, buildNumber)
		totalLines = &matched
		_, _ = buf.Write(selected)
	} else {
		truncated, err = shared.CollectLogSnapshot(ctx, client, opts.jobPath, buildNumber, opts.maxBytes, &buf)
	}
	if err != nil {
		return err
	}

	output := logOutput{
		JobPath:    opts.jobPath,
		Build:      int64(buildNumber),
		Status:     status,
		Result:     result,
		Log:        buf.String(),
		Truncated:  truncated,
		TotalLines: totalLines,
		Complete:   !truncated && !detail.Building,
	}
	if detail.Timestamp > 0 {
		output.StartTime = time.UnixMilli(detail.Timestamp).UTC().Format(time.RFC3339)
	}
	if detail.Duration > 0 {
		output.Duration = shared.DurationString(detail.Duration)
	}

	return shared.PrintOutput(cmd, output, func() error {
		writer := cmd.OutOrStdout()
		if !opts.plain {
			printLogHeading(writer, opts.jobPath, int64(buildNumber), detail, status, result)
			_, _ = fmt.Fprintln(writer)
		}

		if buf.Len() == 0 {
			if !opts.plain {
				_, _ = fmt.Fprintln(writer, "(log is empty)")
			}
		} else {
			if _, err := io.Copy(writer, bytes.NewReader(buf.Bytes())); err != nil {
				return err
			}
			if !strings.HasSuffix(buf.String(), "\n") {
				_, _ = fmt.Fprintln(writer)
			}
		}

		if truncated && !opts.plain {
			_, _ = fmt.Fprintln(writer)
			_, _ = fmt.Fprintln(writer, "(log truncated; the requested log output is incomplete)")
		}
		if !opts.plain && opts.tailLines > 0 && matched > uint64(bufLines(buf.Bytes())) {
			kind := "lines"
			if opts.grep != nil {
				kind = "matching lines"
			}
			_, _ = fmt.Fprintln(writer)
			_, _ = fmt.Fprintf(writer, "[showing last %d of %d %s; increase --tail or omit it for the full log]\n", bufLines(buf.Bytes()), matched, kind)
		}
		return nil
	})
}

// bufLines counts console lines, including a final line without a newline.
func bufLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	n := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

func statusFromFlags(building bool) string {
	if building {
		return "running"
	}
	return "completed"
}

func printLogHeading(w io.Writer, jobPath string, buildNumber int64, detail *runDetail, status, result string) {
	_, _ = fmt.Fprintf(w, "==> %s #%d\n", jobPath, buildNumber)
	var pieces []string
	if status != "" {
		pieces = append(pieces, fmt.Sprintf("status: %s", strings.ToUpper(status)))
	}
	if result != "" {
		pieces = append(pieces, fmt.Sprintf("result: %s", strings.ToUpper(result)))
	}
	if detail != nil {
		if detail.Timestamp > 0 {
			pieces = append(pieces, fmt.Sprintf("started: %s", time.UnixMilli(detail.Timestamp).UTC().Format(time.RFC3339)))
		}
		if detail.Duration > 0 {
			pieces = append(pieces, fmt.Sprintf("duration: %s", shared.DurationString(detail.Duration)))
		}
	}
	if len(pieces) > 0 {
		_, _ = fmt.Fprintf(w, "   %s\n", strings.Join(pieces, "   "))
	}
}
