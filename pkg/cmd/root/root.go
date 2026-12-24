package root

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/avivsinai/jenkins-cli/internal/build"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/artifact"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/auth"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/context"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/cred"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/job"
	logcmd "github.com/avivsinai/jenkins-cli/pkg/cmd/log"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/node"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/plugin"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/queue"
	runcmd "github.com/avivsinai/jenkins-cli/pkg/cmd/run"
	searchcmd "github.com/avivsinai/jenkins-cli/pkg/cmd/search"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/shared"
	testcmd "github.com/avivsinai/jenkins-cli/pkg/cmd/test"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/version"
	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
)

func NewCmdRoot(f *cmdutil.Factory) (*cobra.Command, error) {
	ios, err := f.Streams()
	if err != nil {
		return nil, err
	}

	root := &cobra.Command{
		Use:   f.ExecutableName,
		Short: "Work seamlessly with Jenkins from the command line.",
		Long: `Work seamlessly with Jenkins from the command line.

Quick start:
  jk search --job-glob "*ada*" --limit 5    # find recent runs across folders
  jk run start <jobPath> --follow           # trigger and watch a build`,
		SilenceUsage: true,
		// The entry point prints the error; cobra must not print it too.
		SilenceErrors: true,
		Run: func(cmd *cobra.Command, args []string) {
			_ = cmd.Help()
		},
	}

	root.SetContext(context.Background())

	root.PersistentFlags().StringP("context", "c", "", "Active Jenkins context name (or set JK_CONTEXT env var)")
	root.PersistentFlags().Bool("json", false, "Output in JSON format when supported")
	root.PersistentFlags().Bool("yaml", false, "Output in YAML format when supported")
	root.PersistentFlags().String("jq", "", "Filter JSON output using jq expression (requires --json or --format=json)")
	root.PersistentFlags().BoolP("quiet", "q", false, "Suppress non-essential output")
	// Note: Using --format instead of --output to avoid conflict with artifact --output/-o flag
	root.PersistentFlags().String("format", "", "Output format: json, yaml")
	root.PersistentFlags().StringP("template", "t", "", "Format output using Go template (requires --json or --format=json)")

	oldPersistentPreRun := root.PersistentPreRunE
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		if oldPersistentPreRun != nil {
			if err := oldPersistentPreRun(cmd, args); err != nil {
				return err
			}
		}
		return shared.ValidateOutputFlags(cmd)
	}

	root.AddCommand(
		auth.NewCmdAuth(f),
		contextcmd.NewCmdContext(f),
		job.NewCmdJob(f),
		cred.NewCmdCred(f),
		searchcmd.NewCmdSearch(f),
		runcmd.NewCmdRun(f),
		logcmd.NewCmdLog(f),
		artifact.NewCmdArtifact(f),
		node.NewCmdNode(f),
		plugin.NewCmdPlugin(f),
		queue.NewCmdQueue(f),
		testcmd.NewCmdTest(f),
		version.NewCmdVersion(),
	)

	root.Version = build.Version
	root.SetOut(ios.Out)
	root.SetErr(ios.ErrOut)

	attachJSONHelp(root)

	return root, nil
}
