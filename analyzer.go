package sls_query

import (
	"context"
	"fmt"

	"github.com/gtkit/httpc"
)

// Analyzer defines the interface for SLS query operations.
// SimpleSLSAnalyzer implements this interface.
type Analyzer interface {
	// QuerySQL executes a SQL/SPL analysis query against the configured logstore
	// and returns the results as a slice of key-value maps.
	QuerySQL(sql string, fromTime, toTime int64) ([]map[string]string, error)

	// QuerySQLWithContext is like QuerySQL but accepts a context for
	// cancellation and timeout control.
	QuerySQLWithContext(ctx context.Context, sql string, fromTime, toTime int64) ([]map[string]string, error)
}

// Compile-time check: SimpleSLSAnalyzer must implement Analyzer.
var _ Analyzer = (*SimpleSLSAnalyzer)(nil)

// SimpleSLSAnalyzer is a lightweight SLS client specialized for SQL analysis queries.
// It calls the SLS REST API directly without depending on the official SDK.
//
// SimpleSLSAnalyzer is safe for concurrent use by multiple goroutines.
type SimpleSLSAnalyzer struct {
	endpoint        string
	accessKeyID     string
	accessKeySecret string
	projectName     string
	logstoreName    string
	client          *httpc.Client
	cfg             *config
}

// NewSimpleSLSAnalyzer creates a SimpleSLSAnalyzer.
// It is an alias for NewAnalyzer and accepts the same functional options.
//
// Parameters:
//   - endpoint: SLS region endpoint, e.g. "cn-hangzhou.log.aliyuncs.com"
//   - accessKeyID: Alibaba Cloud AccessKey ID
//   - accessKeySecret: Alibaba Cloud AccessKey Secret
//   - project: SLS project name
//   - logstore: SLS logstore name
func NewSimpleSLSAnalyzer(endpoint, accessKeyID, accessKeySecret, project, logstore string, opts ...Option) (*SimpleSLSAnalyzer, error) {
	return NewAnalyzer(endpoint, accessKeyID, accessKeySecret, project, logstore, opts...)
}

// NewAnalyzer creates a SimpleSLSAnalyzer with custom options.
// See WithTimeout, WithMaxRetries, WithRetryDelay, WithLogger, WithHTTPClient for available options.
func NewAnalyzer(endpoint, accessKeyID, accessKeySecret, project, logstore string, opts ...Option) (*SimpleSLSAnalyzer, error) {
	if endpoint == "" {
		return nil, fmt.Errorf("%w: endpoint must be non-empty", ErrInvalidConfig)
	}
	if accessKeyID == "" {
		return nil, fmt.Errorf("%w: accessKeyID must be non-empty", ErrInvalidConfig)
	}
	if accessKeySecret == "" {
		return nil, fmt.Errorf("%w: accessKeySecret must be non-empty", ErrInvalidConfig)
	}
	if project == "" {
		return nil, fmt.Errorf("%w: project must be non-empty", ErrInvalidConfig)
	}
	if logstore == "" {
		return nil, fmt.Errorf("%w: logstore must be non-empty", ErrInvalidConfig)
	}

	cfg := defaultConfig()
	for _, opt := range opts {
		opt(cfg)
	}

	var clientOpts []httpc.Option
	if cfg.httpClient != nil {
		clientOpts = append(clientOpts, httpc.WithHTTPClient(cfg.httpClient))
	} else {
		clientOpts = append(clientOpts, httpc.WithTimeout(cfg.timeout))
	}

	return &SimpleSLSAnalyzer{
		endpoint:        endpoint,
		accessKeyID:     accessKeyID,
		accessKeySecret: accessKeySecret,
		projectName:     project,
		logstoreName:    logstore,
		client:          httpc.New(clientOpts...),
		cfg:             cfg,
	}, nil
}
