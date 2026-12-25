package auth

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/avivsinai/jenkins-cli/internal/config"
	"github.com/avivsinai/jenkins-cli/internal/jenkins"
	"github.com/avivsinai/jenkins-cli/internal/secret"
	"github.com/avivsinai/jenkins-cli/internal/terminal"
	"github.com/avivsinai/jenkins-cli/pkg/cmd/shared"
	"github.com/avivsinai/jenkins-cli/pkg/cmdutil"
)

func NewCmdAuth(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Authenticate with Jenkins instances",
	}

	cmd.AddCommand(
		newAuthLoginCmd(f),
		newAuthLogoutCmd(f),
		newAuthStatusCmd(f),
	)

	return cmd
}

type authLoginOptions struct {
	name               string
	username           string
	token              string
	insecure           bool
	proxy              string
	caFile             string
	setActive          bool
	allowInsecureStore bool
	noVerify           bool
	withToken          bool
}

const (
	usernameFlagHelp = "Jenkins user ID (SSO users: use browser /whoAmI/api/json if unsure)"
	usernamePrompt   = "Username (Jenkins user ID; use browser /whoAmI name if unsure)"
	tokenPrompt      = "Jenkins API token"
)

func newAuthLoginCmd(f *cmdutil.Factory) *cobra.Command {
	opts := &authLoginOptions{setActive: true}

	cmd := &cobra.Command{
		Use:   "login <url>",
		Short: "Authenticate to Jenkins and persist a context",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := f.ResolveConfig()
			if err != nil {
				return err
			}
			return runAuthLogin(cmd, cfg, opts, args[0])
		},
	}

	cmd.Flags().StringVar(&opts.name, "name", "", "Context name (defaults to Jenkins hostname)")
	cmd.Flags().StringVar(&opts.username, "username", "", usernameFlagHelp)
	cmd.Flags().StringVar(&opts.token, "token", "", "Jenkins API token (visible in the process list; prefer --with-token)")
	cmd.Flags().BoolVar(&opts.withToken, "with-token", false, "Read the API token from standard input")
	cmd.Flags().BoolVar(&opts.insecure, "insecure", false, "Skip TLS certificate verification")
	cmd.Flags().StringVar(&opts.proxy, "proxy", "", "Proxy URL for this context")
	cmd.Flags().StringVar(&opts.caFile, "ca-file", "", "Custom CA bundle for TLS verification")
	cmd.Flags().BoolVar(&opts.setActive, "set-active", true, "Set the context as active after login")
	cmd.Flags().BoolVar(&opts.allowInsecureStore, "allow-insecure-store", false, "Allow encrypted file-based secret storage")
	cmd.Flags().BoolVar(&opts.noVerify, "no-verify", false, "Skip credential verification against the controller")

	return cmd
}

func runAuthLogin(cmd *cobra.Command, cfg *config.Config, opts *authLoginOptions, rawURL string) error {
	if jenkins.HasEnvironmentAuth() {
		return errors.New("unset JK_URL, JK_USER and JK_TOKEN before auth login; environment credentials are never persisted")
	}

	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return fmt.Errorf("invalid Jenkins URL %q", rawURL)
	}
	parsed.Path = strings.TrimSuffix(parsed.Path, "/")

	contextName := opts.name
	if contextName == "" {
		contextName = deriveContextName(parsed)
	}

	if opts.withToken {
		if opts.token != "" {
			return errors.New("--with-token cannot be used with --token")
		}
		if opts.username == "" {
			return errors.New("--with-token needs --username: standard input carries the token")
		}
	}

	username := opts.username
	if username == "" {
		if username, err = terminal.Prompt(usernamePrompt, ""); err != nil {
			return fmt.Errorf("read username: %w", err)
		}
	}

	token := opts.token
	if opts.withToken {
		if token, err = readTokenFromStdin(cmd.InOrStdin()); err != nil {
			return err
		}
	}
	if token == "" {
		if token, err = terminal.PromptSecret(tokenPrompt); err != nil {
			return fmt.Errorf("read token: %w", err)
		}
	}

	storeOpts := []secret.Option{}
	if opts.allowInsecureStore {
		storeOpts = append(storeOpts, secret.WithAllowFileFallback(true))
	}

	store, err := secret.Open(storeOpts...)
	if err != nil {
		return fmt.Errorf("open secret store: %w", err)
	}

	key := secret.TokenKey(contextName)

	// Snapshot the pre-login state so a failed token write or verification can
	// restore a working context, token, and active-context selection.
	var prevCtx *config.Context
	if existing, ctxErr := cfg.Context(contextName); ctxErr == nil && existing != nil {
		snapshot := *existing
		prevCtx = &snapshot
	}
	prevActive := cfg.Active
	prevToken, prevTokenErr := store.Get(key)
	if errors.Is(prevTokenErr, secret.ErrTimeout) {
		// The previous token can exist; without it a failed login could not be undone.
		return fmt.Errorf("read the previous token: %w", prevTokenErr)
	}
	hadToken := prevTokenErr == nil

	newCtx := &config.Context{
		URL:                parsed.String(),
		Username:           username,
		Insecure:           opts.insecure,
		Proxy:              opts.proxy,
		CAFile:             opts.caFile,
		AllowInsecureStore: opts.allowInsecureStore,
	}
	// front_door is configured in YAML only; keep it so that re-login (and
	// its verification request) still passes the front door.
	if prevCtx != nil {
		newCtx.FrontDoor = prevCtx.FrontDoor
	}
	cfg.SetContext(contextName, newCtx)

	if opts.setActive {
		if err := cfg.SetActive(contextName); err != nil {
			restoreLoginConfig(cfg, contextName, prevCtx, prevActive)
			return fmt.Errorf("set active context: %w", err)
		}
	}

	// On darwin, an existing Keychain item's ACL is preserved by the update
	// path in 99designs/keyring (kcItem.SetAccess(nil) in updateItem). Delete
	// and recreate the item so a Homebrew upgrade with a different Designated
	// Requirement does not keep prompting forever. On Linux and Windows,
	// Set updates the item in place and avoids a credential-loss window.
	refreshKeychain := runtime.GOOS == "darwin"
	if refreshKeychain {
		if err := store.Delete(key); err != nil {
			restoreLoginConfig(cfg, contextName, prevCtx, prevActive)
			return fmt.Errorf("refresh token entry: %w", err)
		}
	}
	if err := store.Set(key, token); err != nil {
		restoreLoginConfig(cfg, contextName, prevCtx, prevActive)
		restoreLoginToken(store, key, prevToken, hadToken, refreshKeychain)
		return fmt.Errorf("store token: %w", err)
	}

	// Commit the configuration only after the token is stored. A failed
	// re-login must leave both the previous credentials and context usable.
	if err := cfg.Save(); err != nil {
		rollbackLogin(cfg, store, contextName, key, prevCtx, prevActive, prevToken, hadToken)
		return fmt.Errorf("save config: %w", err)
	}

	if opts.noVerify {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Logged in to %s (%s)\n", parsed.String(), contextName)
		return nil
	}

	who, verifyErr := verifyLogin(cmd, cfg, contextName)
	switch {
	case verifyErr == nil:
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Logged in to %s as %s (%s)\n", parsed.String(), who.Name, contextName)
		return nil
	case errors.Is(verifyErr, errVerifyInconclusive):
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %v; credentials saved unverified\n", verifyErr)
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Logged in to %s (%s)\n", parsed.String(), contextName)
		return nil
	default:
		rollbackLogin(cfg, store, contextName, key, prevCtx, prevActive, prevToken, hadToken)
		return loginVerificationError(verifyErr, parsed, contextName, prevCtx != nil)
	}
}

// errVerifyInconclusive marks verification outcomes where Jenkins could not
// be reached or answered unexpectedly — distinct from a definite credential
// rejection, which rolls the login back.
var errVerifyInconclusive = errors.New("could not verify credentials")

// errFrontDoorRejected marks a verification response that did not come from
// Jenkins: an auth failure without the X-Jenkins header means a WAF, SSO proxy,
// or IAP answered before the request reached the controller.
var errFrontDoorRejected = errors.New("rejected before reaching Jenkins")

// verifyLogin asks Jenkins how the just-stored credentials authenticate.
// A nil error means the credentials are valid. Errors wrapping
// errVerifyInconclusive mean Jenkins could not be consulted; any other error
// is a definite rejection.
func verifyLogin(cmd *cobra.Command, cfg *config.Config, contextName string) (*jenkins.WhoAmI, error) {
	ctx := cmd.Context()

	client, err := jenkins.NewClient(ctx, cfg, contextName, jenkins.WithDisableWarn(true))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errVerifyInconclusive, err)
	}

	who, resp, err := client.WhoAmI(ctx)
	switch {
	case err != nil && errors.Is(err, jenkins.ErrSSORedirect):
		return nil, err
	case err != nil:
		return nil, fmt.Errorf("%w: %v", errVerifyInconclusive, err)
	case isAuthFailure(resp.StatusCode()) && resp.Header().Get("X-Jenkins") == "" && !hasFrontDoor(cfg, contextName):
		return nil, fmt.Errorf("%w (%s)", errFrontDoorRejected, resp.Status())
	case resp.StatusCode() == http.StatusUnauthorized || resp.StatusCode() == http.StatusForbidden:
		return nil, fmt.Errorf("jenkins rejected the credentials (%s)", resp.Status())
	case resp.IsSuccess() && who.Authenticated:
		return who, nil
	case resp.IsSuccess():
		return nil, errors.New("jenkins treated the request as anonymous")
	default:
		return nil, fmt.Errorf("%w: unexpected response %s", errVerifyInconclusive, resp.Status())
	}
}

func isAuthFailure(code int) bool {
	return code == http.StatusUnauthorized || code == http.StatusForbidden || code == http.StatusProxyAuthRequired
}

func hasFrontDoor(cfg *config.Config, contextName string) bool {
	c, err := cfg.Context(contextName)
	return err == nil && c.FrontDoor != nil
}

// rollbackLogin restores the pre-login context, token, and active-context
// selection after a definite verification failure. Best effort: rollback
// errors are not surfaced over the primary verification error.
func rollbackLogin(cfg *config.Config, store *secret.Store, contextName, key string, prevCtx *config.Context, prevActive string, prevToken string, hadToken bool) {
	restoreLoginConfig(cfg, contextName, prevCtx, prevActive)
	restoreLoginToken(store, key, prevToken, hadToken, true)
}

func restoreLoginConfig(cfg *config.Config, contextName string, prevCtx *config.Context, prevActive string) {
	if prevCtx != nil {
		cfg.SetContext(contextName, prevCtx)
	} else {
		cfg.RemoveContext(contextName)
	}
	_ = cfg.SetActive(prevActive)
	_ = cfg.Save()
}

func restoreLoginToken(store *secret.Store, key, prevToken string, hadToken, refreshKeychain bool) {
	if hadToken {
		if refreshKeychain {
			_ = store.Delete(key)
		}
		_ = store.Set(key, prevToken)
	} else {
		_ = store.Delete(key)
	}
}

func loginVerificationError(verifyErr error, parsed *url.URL, contextName string, restored bool) error {
	outcome := fmt.Sprintf("context %q was not saved", contextName)
	if restored {
		outcome = fmt.Sprintf("the previous configuration for context %q was restored", contextName)
	}

	// The SSO redirect error already carries full token guidance.
	if errors.Is(verifyErr, jenkins.ErrSSORedirect) {
		return fmt.Errorf("login verification failed: %w; %s", verifyErr, outcome)
	}

	base := strings.TrimSuffix(parsed.String(), "/")
	return fmt.Errorf("login verification failed: %v; %s. "+
		"Use a Jenkins API token (create one at %s/me/configure), not a password or SSO token; "+
		"for SSO realms, sign in with your browser and open %s/whoAmI/api/json; use the returned name value as --username "+
		"(if it says anonymous, sign in first). "+
		"Use --no-verify to store credentials without checking them%s",
		verifyErr, outcome, base, base, frontDoorHint(verifyErr))
}

// frontDoorHint is appended to the generic guidance when the rejection did not
// carry Jenkins headers. Some Jenkins security realms also answer 401 without
// X-Jenkins, so the hint adds to the API-token guidance instead of replacing it.
func frontDoorHint(verifyErr error) string {
	if !errors.Is(verifyErr, errFrontDoorRejected) {
		return ""
	}
	return ". The response had no X-Jenkins header, so a front door (WAF, SSO proxy, Google IAP) may have answered instead of Jenkins: " +
		"if the controller sits behind one, add a front_door block to this context in config.yaml and log in again " +
		"(see \"Front door\" in the README: https://github.com/avivsinai/jenkins-cli#front-door-waf-sso-proxy-google-iap)"
}

func deriveContextName(u *url.URL) string {
	host := strings.ReplaceAll(u.Hostname(), ".", "-")
	host = strings.ToLower(host)
	if host == "" {
		return "default"
	}
	return host
}

func newAuthLogoutCmd(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "logout [context]",
		Short: "Remove credentials for a context",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if jenkins.HasEnvironmentAuth() {
				return errors.New("unset JK_URL, JK_USER and JK_TOKEN before auth logout; environment credentials cannot be removed by jk")
			}

			cfg, err := f.ResolveConfig()
			if err != nil {
				return err
			}

			contextName, err := resolveAuthContextName(cmd, cfg, args)
			if err != nil {
				return err
			}
			if contextName == "" {
				return errors.New("no context specified and no active context")
			}

			ctxDef, err := cfg.Context(contextName)
			if err != nil {
				if errors.Is(err, config.ErrContextNotFound) {
					return fmt.Errorf("context %q not found", contextName)
				}
				return err
			}

			storeOpts := []secret.Option{}
			if ctxDef != nil && ctxDef.AllowInsecureStore {
				storeOpts = append(storeOpts, secret.WithAllowFileFallback(true))
			}

			store, err := secret.Open(storeOpts...)
			if err != nil {
				return fmt.Errorf("open secret store: %w", err)
			}

			cfg.RemoveContext(contextName)
			if err := cfg.Save(); err != nil {
				return fmt.Errorf("save config: %w", err)
			}

			if err := store.Delete(secret.TokenKey(contextName)); err != nil {
				return fmt.Errorf("delete token: %w", err)
			}

			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Logged out of context %s\n", contextName)
			return nil
		},
	}

	return cmd
}

func newAuthStatusCmd(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "status [context]",
		Short: "Display authentication status",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := f.ResolveConfig()
			if err != nil {
				return err
			}

			name, err := resolveAuthContextName(cmd, cfg, args)
			if err != nil {
				return err
			}
			if name == "" && !jenkins.HasEnvironmentAuth() {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No active context")
				return nil
			}

			ctx, name, source, err := jenkins.ResolveAuthContext(cfg, name)
			if err != nil {
				if errors.Is(err, config.ErrContextNotFound) {
					return fmt.Errorf("context %q not found", name)
				}
				return err
			}

			label := "Context"
			if name == cfg.Active {
				label = "Active context"
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", label, name)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "URL: %s\n", ctx.URL)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Username: %s\n", ctx.Username)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Credential source: %s\n", source)
			return nil
		},
	}
}

func resolveAuthContextName(cmd *cobra.Command, cfg *config.Config, args []string) (string, error) {
	if len(args) == 1 {
		return args[0], nil
	}
	return shared.ResolveContextName(cmd, cfg)
}

// readTokenFromStdin reads the token piped on stdin for --with-token, so a
// script signs in without the token showing in the process list.
func readTokenFromStdin(in io.Reader) (string, error) {
	data, err := io.ReadAll(in)
	if err != nil {
		return "", fmt.Errorf("read token from stdin: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", errors.New("--with-token: no token on stdin")
	}
	return token, nil
}
