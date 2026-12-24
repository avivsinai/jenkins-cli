package shared

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/avivsinai/jenkins-cli/internal/jenkins"
)

const maxServerErrorRetries = 5

// WaitForBuild polls until the build finishes and returns its final result.
func WaitForBuild(ctx context.Context, client *jenkins.Client, jobPath string, buildNumber int64, interval time.Duration) (string, error) {
	path := fmt.Sprintf("/%s/%d/api/json", jenkins.EncodeJobPath(jobPath), buildNumber)
	for {
		// Decode each response from scratch: an absent or null result must not
		// keep a stale result from an earlier poll.
		var status struct {
			Building bool   `json:"building"`
			Result   string `json:"result"`
		}
		if err := RetryServerErrors(ctx, interval, func() error {
			_, err := client.Do(client.NewRequest().SetContext(ctx), http.MethodGet, path, &status)
			return err
		}); err != nil {
			return "", fmt.Errorf("fetching build status: %w", err)
		}
		if !status.Building {
			return FinalResult(status.Result), nil
		}
		if err := sleepContext(ctx, interval); err != nil {
			return "", err
		}
	}
}

// FinalResult normalizes the result of a finished build. Jenkins can finish a
// build without one, and that must not read as a success.
func FinalResult(result string) string {
	result = strings.ToUpper(strings.TrimSpace(result))
	if result == "" {
		return "UNKNOWN"
	}
	return result
}

// RetryServerErrors keeps a wait loop alive through a few consecutive 5xx
// replies. get may run more than once, so it must only read.
func RetryServerErrors(ctx context.Context, interval time.Duration, get func() error) error {
	for retries := 0; ; retries++ {
		err := get()
		var status *jenkins.HTTPStatusError
		if !errors.As(err, &status) || status.StatusCode < 500 || retries == maxServerErrorRetries {
			return err
		}
		if err := sleepContext(ctx, interval); err != nil {
			return err
		}
	}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}
