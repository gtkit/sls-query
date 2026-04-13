package sls_query

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// --- Constructor Tests ---

func TestNewSimpleSLSAnalyzer_Success(t *testing.T) {
	a, err := NewSimpleSLSAnalyzer("cn-hangzhou.log.aliyuncs.com", "ak", "sk", "project", "logstore")
	require.NoError(t, err)
	assert.NotNil(t, a)
	assert.Equal(t, "cn-hangzhou.log.aliyuncs.com", a.endpoint)
	assert.Equal(t, "project", a.projectName)
	assert.Equal(t, "logstore", a.logstoreName)
}

func TestNewSimpleSLSAnalyzer_EmptyFields(t *testing.T) {
	tests := []struct {
		name     string
		endpoint string
		akID     string
		akSecret string
		project  string
		logstore string
		wantMsg  string
	}{
		{"empty endpoint", "", "ak", "sk", "p", "l", "endpoint"},
		{"empty accessKeyID", "ep", "", "sk", "p", "l", "accessKeyID"},
		{"empty accessKeySecret", "ep", "ak", "", "p", "l", "accessKeySecret"},
		{"empty project", "ep", "ak", "sk", "", "l", "project"},
		{"empty logstore", "ep", "ak", "sk", "p", "", "logstore"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, err := NewSimpleSLSAnalyzer(tt.endpoint, tt.akID, tt.akSecret, tt.project, tt.logstore)
			assert.Nil(t, a)
			assert.ErrorIs(t, err, ErrInvalidConfig)
			assert.Contains(t, err.Error(), tt.wantMsg)
		})
	}
}

func TestNewAnalyzer_WithOptions(t *testing.T) {
	a, err := NewAnalyzer("ep", "ak", "sk", "p", "l",
		WithTimeout(5*time.Second),
		WithMaxRetries(10),
		WithRetryDelay(500*time.Millisecond),
		WithMaxResponseSize(1<<20),
		WithLogger(slog.Default()),
	)
	require.NoError(t, err)
	assert.Equal(t, 5*time.Second, a.cfg.timeout)
	assert.Equal(t, 10, a.cfg.maxRetries)
	assert.Equal(t, 500*time.Millisecond, a.cfg.retryDelay)
	assert.Equal(t, int64(1<<20), a.cfg.maxResponseSize)
}

// --- Option Guard Rails ---

func TestOptions_NilLogger_Ignored(t *testing.T) {
	a, err := NewAnalyzer("ep", "ak", "sk", "p", "l", WithLogger(nil))
	require.NoError(t, err)
	assert.NotNil(t, a.cfg.logger, "nil logger should be ignored, default kept")
}

func TestOptions_NegativeMaxRetries_Clamped(t *testing.T) {
	a, err := NewAnalyzer("ep", "ak", "sk", "p", "l", WithMaxRetries(-5))
	require.NoError(t, err)
	assert.Equal(t, 0, a.cfg.maxRetries, "negative maxRetries should clamp to 0")
}

func TestOptions_ZeroTimeout_Ignored(t *testing.T) {
	a, err := NewAnalyzer("ep", "ak", "sk", "p", "l", WithTimeout(0))
	require.NoError(t, err)
	assert.Equal(t, 30*time.Second, a.cfg.timeout, "zero timeout should be ignored, default kept")
}

func TestOptions_NegativeRetryDelay_Ignored(t *testing.T) {
	a, err := NewAnalyzer("ep", "ak", "sk", "p", "l", WithRetryDelay(-1*time.Second))
	require.NoError(t, err)
	assert.Equal(t, 200*time.Millisecond, a.cfg.retryDelay, "negative retryDelay should be ignored")
}

func TestOptions_ZeroMaxResponseSize_Ignored(t *testing.T) {
	a, err := NewAnalyzer("ep", "ak", "sk", "p", "l", WithMaxResponseSize(0))
	require.NoError(t, err)
	assert.Equal(t, int64(64<<20), a.cfg.maxResponseSize, "zero maxResponseSize should be ignored")
}

func TestOptions_WithHTTPClient(t *testing.T) {
	custom := &http.Client{Timeout: 99 * time.Second}
	a, err := NewAnalyzer("ep", "ak", "sk", "p", "l", WithHTTPClient(custom))
	require.NoError(t, err)
	assert.NotNil(t, a.client)
}

// --- QuerySQL Parameter Validation ---

func TestQuerySQL_EmptySQL(t *testing.T) {
	a := mustAnalyzer(t)
	_, err := a.QuerySQL("", 100, 200)
	assert.ErrorIs(t, err, ErrInvalidConfig)
	assert.Contains(t, err.Error(), "sql")
}

func TestQuerySQL_InvalidTimeRange(t *testing.T) {
	a := mustAnalyzer(t)

	tests := []struct {
		name string
		from int64
		to   int64
	}{
		{"from equals to", 100, 100},
		{"from greater than to", 200, 100},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := a.QuerySQL("* | SELECT 1", tt.from, tt.to)
			assert.ErrorIs(t, err, ErrInvalidConfig)
			assert.Contains(t, err.Error(), "fromTime")
		})
	}
}

// --- QuerySQL Integration Tests (httptest) ---

func TestQuerySQL_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Contains(t, r.URL.Path, "/logstores/mystore")
		assert.Equal(t, "log", r.URL.Query().Get("type"))
		assert.NotEmpty(t, r.Header.Get("Authorization"))
		assert.Equal(t, "0.6.0", r.Header.Get("x-log-apiversion"))

		w.Header().Set("x-log-progress", "Complete")
		w.Header().Set("x-log-count", "2")
		w.WriteHeader(http.StatusOK)
		mustWriteResponse(t, w, `[{"status":"200","cnt":"100"},{"status":"404","cnt":"5"}]`)
	}))
	defer srv.Close()

	a := mustAnalyzerWithBaseURL(t, srv.URL)
	results, err := a.QuerySQL("* | SELECT status, COUNT(*) AS cnt GROUP BY status", 1000, 2000)
	require.NoError(t, err)
	assert.Len(t, results, 2)
	assert.Equal(t, "200", results[0]["status"])
	assert.Equal(t, "100", results[0]["cnt"])
	assert.Equal(t, "404", results[1]["status"])
	assert.Equal(t, "5", results[1]["cnt"])
}

func TestQuerySQL_EmptyResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("x-log-progress", "Complete")
		w.WriteHeader(http.StatusOK)
		mustWriteResponse(t, w, `[]`)
	}))
	defer srv.Close()

	a := mustAnalyzerWithBaseURL(t, srv.URL)
	results, err := a.QuerySQL("* | SELECT 1 WHERE false", 1000, 2000)
	require.NoError(t, err)
	assert.NotNil(t, results)
	assert.Empty(t, results)
}

func TestQuerySQL_NullResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("x-log-progress", "Complete")
		w.WriteHeader(http.StatusOK)
		mustWriteResponse(t, w, `null`)
	}))
	defer srv.Close()

	a := mustAnalyzerWithBaseURL(t, srv.URL)
	results, err := a.QuerySQL("* | SELECT 1", 1000, 2000)
	require.NoError(t, err)
	assert.NotNil(t, results, "null JSON should return empty slice, not nil")
	assert.Empty(t, results)
}

// TestQuerySQL_RetrySemantics verifies that WithMaxRetries(N) means
// 1 initial request + N retries, and the last retry doesn't incur a trailing delay.
func TestQuerySQL_RetrySemantics(t *testing.T) {
	var callCount atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := callCount.Add(1)
		if n < 3 {
			w.Header().Set("x-log-progress", "Incomplete")
			w.WriteHeader(http.StatusOK)
			mustWriteResponse(t, w, `[]`)
			return
		}
		w.Header().Set("x-log-progress", "Complete")
		w.WriteHeader(http.StatusOK)
		mustWriteResponse(t, w, `[{"result":"ok"}]`)
	}))
	defer srv.Close()

	// WithMaxRetries(2) = 1 initial + 2 retries = 3 total requests max.
	// The server returns Complete on the 3rd call, so it should succeed.
	a := mustAnalyzerWithBaseURL(t, srv.URL, WithMaxRetries(2))
	results, err := a.QuerySQL("* | SELECT 1", 1000, 2000)
	require.NoError(t, err)
	assert.Len(t, results, 1)
	assert.Equal(t, "ok", results[0]["result"])
	assert.Equal(t, int32(3), callCount.Load(), "1 initial + 2 retries = 3 total calls")
}

// TestQuerySQL_MaxRetries0_NoRetry verifies that WithMaxRetries(0)
// sends exactly 1 request with no retries.
func TestQuerySQL_MaxRetries0_NoRetry(t *testing.T) {
	var callCount atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		callCount.Add(1)
		w.Header().Set("x-log-progress", "Incomplete")
		w.WriteHeader(http.StatusOK)
		mustWriteResponse(t, w, `[]`)
	}))
	defer srv.Close()

	a := mustAnalyzerWithBaseURL(t, srv.URL, WithMaxRetries(0))
	_, err := a.QuerySQL("* | SELECT 1", 1000, 2000)
	assert.ErrorIs(t, err, ErrIncompleteQuery)
	assert.Equal(t, int32(1), callCount.Load(), "maxRetries=0 means 1 initial request, no retries")
}

// TestQuerySQL_MaxRetries1_Semantics verifies WithMaxRetries(1) = 1 initial + 1 retry = 2 requests.
func TestQuerySQL_MaxRetries1_Semantics(t *testing.T) {
	var callCount atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		callCount.Add(1)
		w.Header().Set("x-log-progress", "Incomplete")
		w.WriteHeader(http.StatusOK)
		mustWriteResponse(t, w, `[]`)
	}))
	defer srv.Close()

	a := mustAnalyzerWithBaseURL(t, srv.URL, WithMaxRetries(1))
	_, err := a.QuerySQL("* | SELECT 1", 1000, 2000)
	assert.ErrorIs(t, err, ErrIncompleteQuery)
	assert.Equal(t, int32(2), callCount.Load(), "maxRetries=1 means 1 initial + 1 retry = 2 total calls")
}

func TestQuerySQL_IncompleteExhausted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("x-log-progress", "Incomplete")
		w.WriteHeader(http.StatusOK)
		mustWriteResponse(t, w, `[]`)
	}))
	defer srv.Close()

	a := mustAnalyzerWithBaseURL(t, srv.URL, WithMaxRetries(2))
	_, err := a.QuerySQLWithContext(context.Background(), "* | SELECT 1", 1000, 2000)
	assert.ErrorIs(t, err, ErrIncompleteQuery)
}

func TestQuerySQL_SLSError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("x-log-requestid", "REQ-123")
		w.WriteHeader(http.StatusNotFound)
		mustWriteResponse(t, w, `{"errorCode":"LogStoreNotExist","errorMessage":"logstore mystore does not exist"}`)
	}))
	defer srv.Close()

	a := mustAnalyzerWithBaseURL(t, srv.URL)
	_, err := a.QuerySQL("* | SELECT 1", 1000, 2000)
	require.Error(t, err)

	var slsErr *SLSError
	require.True(t, errors.As(err, &slsErr))
	assert.Equal(t, http.StatusNotFound, slsErr.HTTPCode)
	assert.Equal(t, "LogStoreNotExist", slsErr.Code)
	assert.Equal(t, "logstore mystore does not exist", slsErr.Message)
	assert.Equal(t, "REQ-123", slsErr.RequestID)
}

func TestQuerySQL_Unauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		mustWriteResponse(t, w, `{"errorCode":"Unauthorized","errorMessage":"invalid access key"}`)
	}))
	defer srv.Close()

	a := mustAnalyzerWithBaseURL(t, srv.URL)
	_, err := a.QuerySQL("* | SELECT 1", 1000, 2000)
	require.Error(t, err)

	var slsErr *SLSError
	require.True(t, errors.As(err, &slsErr))
	assert.Equal(t, http.StatusUnauthorized, slsErr.HTTPCode)
	assert.Equal(t, "Unauthorized", slsErr.Code)
}

func TestQuerySQL_MalformedJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("x-log-progress", "Complete")
		w.WriteHeader(http.StatusOK)
		mustWriteResponse(t, w, `{broken json`)
	}))
	defer srv.Close()

	a := mustAnalyzerWithBaseURL(t, srv.URL)
	_, err := a.QuerySQL("* | SELECT 1", 1000, 2000)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "unmarshal")
}

func TestQuerySQLWithContext_Cancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("x-log-progress", "Incomplete")
		w.WriteHeader(http.StatusOK)
		mustWriteResponse(t, w, `[]`)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	a := mustAnalyzerWithBaseURL(t, srv.URL, WithMaxRetries(5))
	_, err := a.QuerySQLWithContext(ctx, "* | SELECT 1", 1000, 2000)
	assert.Error(t, err)
}

func TestQuerySQL_RequestHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "0.6.0", r.Header.Get("x-log-apiversion"))
		assert.Equal(t, "hmac-sha1", r.Header.Get("x-log-signaturemethod"))
		assert.Equal(t, "0", r.Header.Get("x-log-bodyrawsize"))
		assert.NotEmpty(t, r.Header.Get("Date"))
		assert.Contains(t, r.Header.Get("Authorization"), "LOG ")

		w.Header().Set("x-log-progress", "Complete")
		w.WriteHeader(http.StatusOK)
		mustWriteResponse(t, w, `[]`)
	}))
	defer srv.Close()

	a := mustAnalyzerWithBaseURL(t, srv.URL)
	_, err := a.QuerySQL("* | SELECT 1", 1000, 2000)
	assert.NoError(t, err)
}

func TestQuerySQL_QueryParams(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		assert.Equal(t, "log", q.Get("type"))
		assert.Equal(t, "1000", q.Get("from"))
		assert.Equal(t, "2000", q.Get("to"))
		assert.Equal(t, "* | SELECT COUNT(*) AS cnt", q.Get("query"))

		w.Header().Set("x-log-progress", "Complete")
		w.WriteHeader(http.StatusOK)
		mustWriteResponse(t, w, `[{"cnt":"42"}]`)
	}))
	defer srv.Close()

	a := mustAnalyzerWithBaseURL(t, srv.URL)
	results, err := a.QuerySQL("* | SELECT COUNT(*) AS cnt", 1000, 2000)
	require.NoError(t, err)
	assert.Equal(t, "42", results[0]["cnt"])
}

// --- Response Size Limit ---

func TestQuerySQL_ResponseTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("x-log-progress", "Complete")
		w.WriteHeader(http.StatusOK)
		// Write a body that exceeds the configured maxResponseSize.
		mustWriteResponse(t, w, "["+strings.Repeat(`{"k":"v"},`, 200)+`{"k":"v"}]`)
	}))
	defer srv.Close()

	// Set a tiny maxResponseSize so the test body exceeds it.
	a := mustAnalyzerWithBaseURL(t, srv.URL, WithMaxResponseSize(64))
	_, err := a.QuerySQL("* | SELECT 1", 1000, 2000)
	assert.ErrorIs(t, err, ErrResponseTooLarge)
}

// --- SLSError ---

func TestSLSError_Error(t *testing.T) {
	e := &SLSError{
		HTTPCode:  403,
		Code:      "Forbidden",
		Message:   "access denied",
		RequestID: "REQ-456",
	}
	s := e.Error()
	assert.Contains(t, s, "HTTP 403")
	assert.Contains(t, s, "Forbidden")
	assert.Contains(t, s, "access denied")
	assert.Contains(t, s, "REQ-456")
}

func TestSLSError_Error_Truncation(t *testing.T) {
	longMsg := strings.Repeat("x", 1000)
	e := &SLSError{
		HTTPCode: 500,
		Code:     "InternalError",
		Message:  longMsg,
	}
	s := e.Error()
	assert.Contains(t, s, "...(truncated)")
	// The error string should not contain the full 1000-char message.
	assert.Less(t, len(s), 700, "truncated error should be shorter than the full message")
}

func TestSLSError_ErrorsAs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		mustWriteResponse(t, w, `not json`)
	}))
	defer srv.Close()

	a := mustAnalyzerWithBaseURL(t, srv.URL)
	_, err := a.QuerySQL("* | SELECT 1", 1000, 2000)
	require.Error(t, err)

	var slsErr *SLSError
	require.True(t, errors.As(err, &slsErr))
	assert.Equal(t, http.StatusBadRequest, slsErr.HTTPCode)
	assert.Equal(t, "not json", slsErr.Message, "non-JSON body falls back to raw string")
}

func mustWriteResponse(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	_, err := io.WriteString(w, body)
	require.NoError(t, err)
}

// --- Helpers ---

func mustAnalyzer(t *testing.T) *SimpleSLSAnalyzer {
	t.Helper()
	a, err := NewSimpleSLSAnalyzer("ep.log.aliyuncs.com", "ak", "sk", "project", "mystore")
	require.NoError(t, err)
	return a
}

func mustAnalyzerWithBaseURL(t *testing.T, baseURL string, opts ...Option) *SimpleSLSAnalyzer {
	t.Helper()
	allOpts := append([]Option{WithBaseURL(baseURL)}, opts...)
	a, err := NewAnalyzer("ep.log.aliyuncs.com", "ak", "sk", "project", "mystore", allOpts...)
	require.NoError(t, err)
	return a
}
