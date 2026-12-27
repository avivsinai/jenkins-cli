package e2e

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestNodeCordonIsRepeatable(t *testing.T) {
	h := requireHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	_, stderr, err := h.runCLI(ctx, "auth", "login", h.baseURL,
		"--username", h.adminUser, "--token", h.adminPassword, "--name", "e2e", "--set-active")
	require.NoError(t, err, stderr)

	// The other tests build on this node, so do not leave it cordoned.
	defer func() { _, _, _ = h.runCLI(context.Background(), "node", "uncordon", "built-in") }()

	for _, step := range []struct {
		args     []string
		cordoned bool
		cause    string
	}{
		{[]string{"cordon", "Built-In Node", "--message", "first"}, true, "first"},
		{[]string{"cordon", "built-in"}, true, "first"},
		{[]string{"cordon", "built-in", "--message", "second"}, true, "second"},
		{[]string{"uncordon", "built-in"}, false, ""},
		{[]string{"uncordon", "built-in"}, false, ""},
	} {
		_, stderr, err := h.runCLI(ctx, append([]string{"node"}, step.args...)...)
		require.NoError(t, err, "%v: %s", step.args, stderr)

		stdout, stderr, err := h.runCLI(ctx, "node", "ls", "--json")
		require.NoError(t, err, stderr)
		var nodes []struct {
			Name     string `json:"name"`
			Cordoned bool   `json:"temporarilyOffline"`
			Cause    string `json:"offlineCause"`
		}
		require.NoError(t, json.Unmarshal([]byte(stdout), &nodes), stdout)
		require.Len(t, nodes, 1)
		require.Equal(t, step.cordoned, nodes[0].Cordoned, step.args)
		require.Equal(t, step.cause, nodes[0].Cause, step.args)
	}
}
