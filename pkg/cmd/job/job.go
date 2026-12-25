package job

import (
	"fmt"
	"sort"

	"github.com/spf13/cobra"

	"github.com/avivsinai/jenkins-cli/internal/jenkins"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/shared"
	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
)

type jobListResponse struct {
	Jobs []jobSummary `json:"jobs"`
}

type jobSummary struct {
	Name  string `json:"name"`
	URL   string `json:"url"`
	Color string `json:"color,omitempty"`
}

func NewCmdJob(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "job",
		Short: "Manage Jenkins jobs and pipelines",
	}

	cmd.AddCommand(
		newJobListCmd(f),
		newJobViewCmd(f),
		newJobCreateCmd(f),
		newJobConfigCmd(f),
		newJobConfigureCmd(f),
		newJobScanCmd(f),
	)

	return cmd
}

func newJobListCmd(f *cmdutil.Factory) *cobra.Command {
	var folder string
	var withStatus bool

	cmd := &cobra.Command{
		Use:   "ls [folder]",
		Short: "List job names in a folder",
		Long: `List job names and URLs. Use this to discover what jobs exist, not to search build history.

Use --with-status to include color in JSON output. Loading status can be slow on large controllers.

Related commands:
  jk search --job-glob '<pattern>'      Search runs of jobs that match a pattern`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := shared.JenkinsClient(cmd, f)
			if err != nil {
				return err
			}

			// Support both positional arg and --folder flag
			targetFolder := folder
			if len(args) > 0 {
				if folder != "" {
					return fmt.Errorf("cannot specify folder both as argument and flag")
				}
				targetFolder = args[0]
			}

			path := "/api/json"
			if targetFolder != "" {
				path = fmt.Sprintf("/%s/api/json", jenkins.EncodeJobPath(targetFolder))
			}

			tree := "jobs[name,url]"
			if withStatus {
				tree = "jobs[name,url,color]"
			}
			var resp jobListResponse
			_, err = client.Do(
				client.NewRequest().
					SetQueryParam("tree", tree),
				"GET",
				path,
				&resp,
			)
			if err != nil {
				return err
			}

			sort.Slice(resp.Jobs, func(i, j int) bool {
				return resp.Jobs[i].Name < resp.Jobs[j].Name
			})

			return shared.PrintOutput(cmd, resp.Jobs, func() error {
				if len(resp.Jobs) == 0 {
					if targetFolder != "" {
						_, _ = fmt.Fprintf(cmd.OutOrStdout(), "No jobs found in %s\n", targetFolder)
					} else {
						_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No jobs found")
					}
					_, _ = fmt.Fprintln(cmd.OutOrStdout(), "Hint: use `jk search --job-glob '*<pattern>*'` to find runs of jobs by name in all folders")
					return nil
				}
				for _, job := range resp.Jobs {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\n", job.Name, job.URL)
				}
				return nil
			})
		},
	}

	cmd.Flags().BoolVar(&withStatus, "with-status", false, "Include job status (color) in structured output")
	cmd.Flags().StringVar(&folder, "folder", "", "Folder path to list jobs from")
	return cmd
}

func newJobViewCmd(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "view <jobPath>",
		Short: "View job details",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := shared.JenkinsClient(cmd, f)
			if err != nil {
				return err
			}

			jobPath := fmt.Sprintf("/%s/api/json", jenkins.EncodeJobPath(args[0]))

			var data map[string]any
			_, err = client.Do(client.NewRequest(), "GET", jobPath, &data)
			if err != nil {
				return err
			}

			return shared.PrintOutput(cmd, data, func() error {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Name: %v\n", data["name"])
				if desc, ok := data["description"].(string); ok && desc != "" {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Description: %s\n", desc)
				}
				if url, ok := data["url"].(string); ok {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "URL: %s\n", url)
				}
				return nil
			})
		},
	}

	return cmd
}
