package jenkins

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-resty/resty/v2"

	"github.com/avivsinai/jenkins-cli/internal/build"
	"github.com/avivsinai/jenkins-cli/internal/config"
	"github.com/avivsinai/jenkins-cli/internal/log"
	"github.com/avivsinai/jenkins-cli/internal/secret"
)

const (
	crumbEndpoint      = "/crumbIssuer/api/json"
	eventsProbePath    = "/sse-gateway/stats"
	prometheusProbe    = "/prometheus"
	defaultUserAgent   = "jk"
	headerJKClient     = "X-JK-Client"
	headerJKFeatures   = "X-JK-Features"
	defaultFeatures    = "core"
	capabilityCacheTTL = time.Minute
)

// Client provides authenticated communication with Jenkins.
type Client struct {
	resty            *resty.Client
	restyStream      *resty.Client
	contextName      string
	ctxConfig        *config.Context
	capabilities     Capabilities
	capMu            sync.RWMutex
	lastCapProbe     time.Time
	crumb            *crumbValue
	crumbMu          sync.Mutex
	crumbUnsupported bool
	skipCapProbe     bool
}

// Capabilities captures Jenkins feature detection results.
type Capabilities struct {
	RunsFacade       bool
	CredentialFacade bool
	Events           bool
	Prometheus       bool
	SSEGateway       bool
}

type crumbValue struct {
	Field string
	Value string
}

type crumbResponse struct {
	Crumb             string `json:"crumb"`
	CrumbRequestField string `json:"crumbRequestField"`
}

type statusResponse struct {
	Version           string   `json:"version"`
	Features          []string `json:"features"`
	MinClient         string   `json:"minClient"`
	RecommendedClient string   `json:"recommendedClient"`
}

// ClientOption configures a Client during construction.
type ClientOption func(*Client)

// WithDisableWarn returns an option that suppresses HTTP client warnings
// (e.g. resty's "Using Basic Auth in HTTP mode is not secure").
func WithDisableWarn(disable bool) ClientOption {
	return func(c *Client) {
		if disable {
			c.resty.SetDisableWarn(true)
			if c.restyStream != nil {
				c.restyStream.SetDisableWarn(true)
			}
		}
	}
}

// WithSkipCapabilityProbe skips capability detection during construction.
// Useful when the client is only needed for a single check (such as login
// verification), where probe failures would add noise before the real result.
func WithSkipCapabilityProbe() ClientOption {
	return func(c *Client) {
		c.skipCapProbe = true
	}
}

// Resty combines request and client retry conditions with OR. Keep mutations
// single-shot and retry only transport failures, never a completed HTTP response.
func retryRead(resp *resty.Response, err error) bool {
	if err == nil || resp == nil || needsCrumb(resp.Request.Method) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return false
	}
	var networkErr net.Error
	if errors.As(err, &networkErr) {
		return !networkErr.Timeout()
	}
	return errors.Is(err, io.ErrUnexpectedEOF)
}

// NewClient constructs a Jenkins client for the supplied context.
func NewClient(ctx context.Context, cfg *config.Config, contextName string, opts ...ClientOption) (*Client, error) {
	if cfg == nil {
		return nil, errors.New("configuration is required")
	}

	ctxDef, resolvedName, _, err := ResolveAuthContext(cfg, contextName)
	if err != nil {
		return nil, err
	}
	contextName = resolvedName

	// An environment token must not open the keyring, even to probe a legacy
	// file backend. Headless use works without a keyring or a config write.
	token := strings.TrimSpace(os.Getenv("JK_TOKEN"))
	if token == "" {
		token, err = loadStoredToken(ctxDef, contextName)
		if err != nil {
			return nil, err
		}
	}

	parsedURL, err := url.Parse(ctxDef.URL)
	if err != nil {
		return nil, fmt.Errorf("invalid Jenkins URL for context %s: %w", contextName, err)
	}

	timeout := 30 * time.Second
	if value := strings.TrimSpace(os.Getenv("JK_TIMEOUT")); value != "" {
		timeout, err = time.ParseDuration(value)
		if err != nil || timeout <= 0 {
			return nil, errors.New("JK_TIMEOUT must be a positive duration (for example, 45s or 2m)")
		}
	}

	// configureCommon applies the settings both clients share. The timeout is
	// not one of them: it lives on the *http.Client, which must not be shared.
	configureCommon := func(c *resty.Client) {
		c.SetBaseURL(strings.TrimSuffix(parsedURL.String(), "/"))
		c.SetHeader(headerJKClient, build.Version)
		c.SetHeader(headerJKFeatures, defaultFeatures)
		c.SetHeader("User-Agent", fmt.Sprintf("%s/%s", defaultUserAgent, build.Version))
		c.SetRetryCount(2)
		c.AddRetryCondition(retryRead)
		c.SetRetryWaitTime(500 * time.Millisecond)
		c.SetRetryMaxWaitTime(3 * time.Second)
		c.SetBasicAuth(ctxDef.Username, token)
		c.SetHeader("Accept", "application/json")
	}

	restyClient := resty.New()
	configureCommon(restyClient)
	restyClient.SetTimeout(timeout)

	if ctxDef.Proxy != "" {
		restyClient.SetProxy(ctxDef.Proxy)
	}

	if ctxDef.Insecure {
		restyClient.SetTLSClientConfig(&tls.Config{InsecureSkipVerify: true}) //nolint:gosec // intentional per user configuration
	}

	if ctxDef.CAFile != "" {
		if err := applyCustomCA(restyClient, ctxDef.CAFile); err != nil {
			return nil, err
		}
	}

	// resty's Clone shares the *http.Client, so SetTimeout(0) on a clone would
	// also remove the main client's timeout. Give the stream client its own
	// http.Client value; the Transport pointer stays shared so proxy, TLS and
	// CA settings apply to both.
	streamHTTP := *restyClient.GetClient()
	streamHTTP.Timeout = 0
	restyStream := resty.NewWithClient(&streamHTTP)
	configureCommon(restyStream)

	// SetRedirectPolicy replaces http.Client.CheckRedirect, dropping Go's
	// default 10-hop cap — FlexibleRedirectPolicy restores it. Applied to both
	// clients explicitly rather than relying on Clone copying CheckRedirect.
	ssoPolicy := ssoRedirectPolicy{base: parsedURL}
	restyClient.SetRedirectPolicy(ssoPolicy, resty.FlexibleRedirectPolicy(maxRedirects))
	restyStream.SetRedirectPolicy(ssoPolicy, resty.FlexibleRedirectPolicy(maxRedirects))

	// Wrap the transport last: proxy, TLS, and CA setup above need the
	// concrete *http.Transport.
	if fd := ctxDef.FrontDoor; fd != nil {
		if err := fd.Validate(); err != nil {
			return nil, fmt.Errorf("context %s: %w", contextName, err)
		}
		fdTransport := newFrontDoorTransport(restyClient.GetClient().Transport, parsedURL, contextName, fd)
		restyClient.GetClient().Transport = fdTransport
		if hc := restyStream.GetClient(); hc != restyClient.GetClient() {
			hc.Transport = fdTransport
		}
	}

	client := &Client{
		resty:       restyClient,
		restyStream: restyStream,
		contextName: contextName,
		ctxConfig:   ctxDef,
	}

	// Apply options before any network calls.
	for _, opt := range opts {
		opt(client)
	}

	if !client.skipCapProbe {
		if err := client.refreshCapabilities(ctx); err != nil {
			log.L().Warn().Err(err).Msg("capability detection failed")
		}
	}

	return client, nil
}

func applyCustomCA(client *resty.Client, path string) error {
	bytes, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read ca file: %w", err)
	}

	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}

	if ok := pool.AppendCertsFromPEM(bytes); !ok {
		return errors.New("failed to append CA certificate")
	}

	tlsConfig := &tls.Config{RootCAs: pool}
	if transport, err := client.Transport(); err == nil && transport.TLSClientConfig != nil {
		tlsConfig.InsecureSkipVerify = transport.TLSClientConfig.InsecureSkipVerify //nolint:gosec // intentional per user configuration
	}
	client.SetTLSClientConfig(tlsConfig)
	return nil
}

// NewRequest creates a prepared resty request.
func (c *Client) NewRequest() *resty.Request {
	return c.resty.R().SetHeader("Accept", "application/json")
}

// NewStreamingRequest creates a Resty request that uses the streaming client with no timeout.
func (c *Client) NewStreamingRequest() *resty.Request {
	if c.restyStream == nil {
		return c.resty.R()
	}
	return c.restyStream.R()
}

// Context returns the underlying Jenkins context configuration.
func (c *Client) Context() *config.Context {
	return c.ctxConfig
}

// ContextName exposes the context identifier backing the client.
func (c *Client) ContextName() string {
	return c.contextName
}

// SetDisableWarn suppresses HTTP client warnings on both the standard
// and streaming resty clients (e.g. "Using Basic Auth in HTTP mode").
func (c *Client) SetDisableWarn(disable bool) {
	c.resty.SetDisableWarn(disable)
	if c.restyStream != nil {
		c.restyStream.SetDisableWarn(disable)
	}
}

// HTTPStatusError reports a Jenkins HTTP response outside the successful 2xx
// range.
type HTTPStatusError struct {
	Method      string
	Path        string
	StatusCode  int
	Status      string
	BodySnippet string
}

func (e *HTTPStatusError) Error() string {
	status := e.Status
	if status == "" && e.StatusCode != 0 {
		status = http.StatusText(e.StatusCode)
	}
	if status == "" {
		status = "unexpected HTTP status"
	}

	var msg string
	if e.Method != "" && e.Path != "" {
		msg = fmt.Sprintf("%s %s: %s", strings.ToUpper(e.Method), e.Path, status)
	} else {
		msg = status
	}
	if e.BodySnippet != "" {
		msg += ": " + e.BodySnippet
	}
	return msg
}

// Do executes the request with crumb handling and returns an error for HTTP
// responses outside the successful 2xx range.
func (c *Client) Do(req *resty.Request, method, path string, result interface{}) (*resty.Response, error) {
	resp, err := c.DoRaw(req, method, path, result)
	if err != nil {
		return nil, err
	}
	if resp == nil || resp.IsSuccess() {
		return resp, nil
	}
	return resp, newHTTPStatusError(method, path, resp)
}

// DoRaw executes the request with crumb handling and returns the response
// regardless of HTTP status. Use this only when the caller intentionally
// branches on Jenkins status codes or response bodies.
func (c *Client) DoRaw(req *resty.Request, method, path string, result interface{}) (*resty.Response, error) {
	if result != nil {
		req.SetResult(result)
	}

	resp, err := c.execute(req, method, path, true)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func newHTTPStatusError(method, path string, resp *resty.Response) error {
	return &HTTPStatusError{
		Method:      method,
		Path:        path,
		StatusCode:  resp.StatusCode(),
		Status:      resp.Status(),
		BodySnippet: responseBodySnippet(resp),
	}
}

func responseBodySnippet(resp *resty.Response) string {
	if resp == nil {
		return ""
	}
	body := strings.TrimSpace(resp.String())
	if body == "" {
		return ""
	}
	body = strings.Join(strings.Fields(body), " ")
	const maxSnippet = 240
	if len(body) > maxSnippet {
		return body[:maxSnippet] + "..."
	}
	return body
}

func (c *Client) execute(req *resty.Request, method, path string, allowRetry bool) (*resty.Response, error) {
	if needsCrumb(method) {
		// A lost reply may follow an accepted mutation. Only the explicit
		// authentication/crumb refresh below may repeat this request.
		crumb, err := c.ensureCrumb(req.Context())
		if err != nil {
			return nil, err
		}
		if crumb != nil {
			req.SetHeader(crumb.Field, crumb.Value)
		}
	}

	resp, err := req.Execute(method, path)
	if err != nil {
		return nil, sanitizeRedirectError(err)
	}

	if allowRetry && needsCrumb(method) &&
		(resp.StatusCode() == http.StatusForbidden || resp.StatusCode() == http.StatusUnauthorized) {
		c.clearCrumb()
		return c.execute(req, method, path, false)
	}

	return resp, nil
}

func needsCrumb(method string) bool {
	switch strings.ToUpper(method) {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func (c *Client) ensureCrumb(ctx context.Context) (*crumbValue, error) {
	c.crumbMu.Lock()
	defer c.crumbMu.Unlock()

	if c.crumb != nil {
		return c.crumb, nil
	}
	if c.crumbUnsupported {
		return nil, nil
	}

	if ctx == nil {
		ctx = context.Background()
	}

	var result crumbResponse
	resp, err := c.resty.R().SetContext(ctx).SetResult(&result).Get(crumbEndpoint)
	if err != nil {
		return nil, fmt.Errorf("fetch crumb: %w", sanitizeRedirectError(err))
	}

	switch resp.StatusCode() {
	case http.StatusOK:
		if result.Crumb == "" || result.CrumbRequestField == "" {
			return nil, errors.New("crumb issuer returned empty data")
		}
		c.crumb = &crumbValue{Field: result.CrumbRequestField, Value: result.Crumb}
		return c.crumb, nil
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		c.crumbUnsupported = true
		return nil, nil
	default:
		return nil, fmt.Errorf("crumb issuer error: %s", resp.Status())
	}
}

func (c *Client) clearCrumb() {
	c.crumbMu.Lock()
	defer c.crumbMu.Unlock()
	c.crumb = nil
}

// WhoAmI describes how Jenkins authenticated the client's credentials.
type WhoAmI struct {
	Name          string   `json:"name"`
	Authenticated bool     `json:"authenticated"`
	Authorities   []string `json:"authorities"`
}

// WhoAmI asks Jenkins how the current credentials authenticate. The response
// is returned alongside the parsed result so callers can classify non-2xx
// statuses (401/403 versus transient server errors).
func (c *Client) WhoAmI(ctx context.Context) (*WhoAmI, *resty.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	var out WhoAmI
	resp, err := c.NewRequest().SetContext(ctx).SetResult(&out).Get("/whoAmI/api/json")
	if err != nil {
		return nil, nil, sanitizeRedirectError(err)
	}
	return &out, resp, nil
}

// Capabilities returns the cached capabilities, refreshing if stale.
func (c *Client) Capabilities(ctx context.Context) Capabilities {
	c.capMu.RLock()
	delta := time.Since(c.lastCapProbe)
	caps := c.capabilities
	c.capMu.RUnlock()

	if delta < capabilityCacheTTL {
		return caps
	}

	if err := c.refreshCapabilities(ctx); err != nil {
		log.L().Debug().Err(err).Msg("capability refresh failed")
	}

	c.capMu.RLock()
	defer c.capMu.RUnlock()
	return c.capabilities
}

func (c *Client) refreshCapabilities(ctx context.Context) error {
	c.capMu.Lock()
	defer c.capMu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}

	var status statusResponse
	resp, err := c.resty.R().SetContext(ctx).SetResult(&status).Get("/jk/api/status")
	if err != nil {
		return fmt.Errorf("probe jk/api/status: %w", sanitizeRedirectError(err))
	}

	caps := Capabilities{}
	if resp.StatusCode() == http.StatusOK {
		for _, feature := range enumerateFeatures(status.Features) {
			switch feature {
			case "runs":
				caps.RunsFacade = true
			case "credentials":
				caps.CredentialFacade = true
			case "events":
				caps.Events = true
			}
		}
	}

	if ok := c.probeEndpoint(ctx, eventsProbePath); ok {
		caps.SSEGateway = true
	}
	if ok := c.probeEndpoint(ctx, prometheusProbe); ok {
		caps.Prometheus = true
	}

	c.capabilities = caps
	c.lastCapProbe = time.Now()
	c.applyFeaturesHeader(caps)
	return nil
}

func enumerateFeatures(features []string) []string {
	out := make([]string, 0, len(features))
	for _, f := range features {
		trim := strings.TrimSpace(strings.ToLower(f))
		if trim != "" {
			out = append(out, trim)
		}
	}
	return out
}

func (c *Client) probeEndpoint(ctx context.Context, path string) bool {
	resp, err := c.resty.R().SetContext(ctx).SetDoNotParseResponse(true).Head(path)
	if err != nil {
		return false
	}

	status := resp.StatusCode()
	return status >= 200 && status < 400
}

func (c *Client) applyFeaturesHeader(caps Capabilities) {
	header := composeFeaturesHeader(caps)
	c.resty.SetHeader(headerJKFeatures, header)
	if c.restyStream != nil {
		c.restyStream.SetHeader(headerJKFeatures, header)
	}
}

func composeFeaturesHeader(caps Capabilities) string {
	features := []string{defaultFeatures}
	if caps.RunsFacade {
		features = append(features, "runs")
	}
	if caps.CredentialFacade {
		features = append(features, "credentials")
	}
	if caps.Events {
		features = append(features, "events")
	}
	if caps.SSEGateway {
		features = append(features, "sse")
	}
	if caps.Prometheus {
		features = append(features, "prometheus")
	}
	return strings.Join(features, ",")
}

func loadStoredToken(ctxDef *config.Context, contextName string) (string, error) {
	storeOpts := []secret.Option{}
	if ctxDef.AllowInsecureStore {
		storeOpts = append(storeOpts, secret.WithAllowFileFallback(true))
	}

	store, err := secret.Open(storeOpts...)
	var token string
	switch {
	case err == nil:
		token, err = store.Get(secret.TokenKey(contextName))
		if err != nil {
			return "", fmt.Errorf("load token for context %s: %w", contextName, err)
		}
	case !ctxDef.AllowInsecureStore && secret.IsNoKeyringError(err):
		legacyOpts := append([]secret.Option{}, storeOpts...)
		legacyOpts = append(legacyOpts, secret.WithAllowFileFallback(true))
		legacyStore, legacyErr := secret.Open(legacyOpts...)
		if legacyErr != nil {
			return "", errors.Join(err, legacyErr)
		}
		token, legacyErr = legacyStore.Get(secret.TokenKey(contextName))
		switch {
		case errors.Is(legacyErr, os.ErrNotExist):
			return "", err
		case legacyErr != nil:
			return "", fmt.Errorf("load token for context %s: %w", contextName, legacyErr)
		}
	default:
		return "", err
	}

	return token, nil
}
