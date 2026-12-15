package shared

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/avivsinai/jenkins-cli/internal/jenkins"
)

// ResolveBuildNumber returns the explicit build number, or the job's lastBuild
// when number is empty. A job without builds is a clear error, not a 404.
func ResolveBuildNumber(ctx context.Context, client *jenkins.Client, jobPath, number string) (int64, error) {
	if number != "" {
		n, err := strconv.ParseInt(number, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid build number: %w", err)
		}
		if n <= 0 {
			return 0, fmt.Errorf("build number must be positive")
		}
		return n, nil
	}
	var job struct {
		LastBuild *struct {
			Number int64 `json:"number"`
		} `json:"lastBuild"`
	}
	req := client.NewRequest().SetContext(ctx).SetQueryParam("tree", "lastBuild[number]")
	path := fmt.Sprintf("/%s/api/json", jenkins.EncodeJobPath(jobPath))
	resp, err := client.DoRaw(req, http.MethodGet, path, &job)
	if err != nil {
		return 0, err
	}
	if resp.StatusCode() >= 400 {
		return 0, fmt.Errorf("view job %s: %s", jobPath, resp.Status())
	}
	if job.LastBuild == nil || job.LastBuild.Number <= 0 {
		return 0, fmt.Errorf("job %s has no builds", jobPath)
	}
	return job.LastBuild.Number, nil
}
