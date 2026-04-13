package sls_query

import (
	"log/slog"
	"net/http"
	"time"
)

// Option configures a SimpleSLSAnalyzer.
type Option func(*config)

type config struct {
	timeout         time.Duration
	maxRetries      int
	retryDelay      time.Duration
	maxResponseSize int64
	logger          *slog.Logger
	httpClient      *http.Client
	baseURL         string
}

func defaultConfig() *config {
	return &config{
		timeout:         30 * time.Second,
		maxRetries:      3,
		retryDelay:      200 * time.Millisecond,
		maxResponseSize: 64 << 20, // 64 MiB
		logger:          slog.Default(),
	}
}

// WithTimeout sets the HTTP client timeout and the deadline applied by QuerySQL. Default: 30s.
// Values <= 0 are ignored.
func WithTimeout(d time.Duration) Option {
	return func(c *config) {
		if d > 0 {
			c.timeout = d
		}
	}
}

// WithMaxRetries sets the maximum number of additional retries when SLS returns
// an incomplete result. The total number of requests is 1 + maxRetries.
// For example, WithMaxRetries(3) means 1 initial request + up to 3 retries = 4 total.
// Default: 3.
func WithMaxRetries(n int) Option {
	return func(c *config) {
		if n < 0 {
			n = 0
		}
		c.maxRetries = n
	}
}

// WithRetryDelay sets the delay between retries when SLS returns incomplete results. Default: 200ms.
// Values <= 0 are ignored.
func WithRetryDelay(d time.Duration) Option {
	return func(c *config) {
		if d > 0 {
			c.retryDelay = d
		}
	}
}

// WithMaxResponseSize sets the maximum response body size in bytes. Default: 64 MiB.
// Prevents OOM from unexpectedly large SLS responses.
// Values <= 0 are ignored.
func WithMaxResponseSize(n int64) Option {
	return func(c *config) {
		if n > 0 {
			c.maxResponseSize = n
		}
	}
}

// WithLogger sets a structured logger. Default: slog.Default().
// A nil logger is ignored (the default logger is kept).
func WithLogger(l *slog.Logger) Option {
	return func(c *config) {
		if l != nil {
			c.logger = l
		}
	}
}

// WithHTTPClient overrides the underlying http.Client used by the analyzer.
// QuerySQL still applies the configured timeout as a context deadline.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *config) { c.httpClient = hc }
}

// WithBaseURL overrides the endpoint-based URL construction.
// This is primarily useful for testing against a mock HTTP server.
func WithBaseURL(url string) Option {
	return func(c *config) { c.baseURL = url }
}
