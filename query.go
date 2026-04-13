package sls_query

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/gtkit/json"
)

// QuerySQL executes a SQL/SPL analysis query against the SLS logstore.
//
// The sql parameter should be a complete SLS query, e.g.:
//
//	"* | SELECT status, COUNT(*) AS cnt GROUP BY status"
//
// fromTime and toTime are Unix timestamps in seconds, forming a [from, to) interval.
//
// The method automatically retries when the SLS server returns an incomplete result
// (x-log-progress: Incomplete), up to the configured maxRetries.
//
// A timeout derived from the configured timeout is enforced as a context deadline,
// ensuring the call cannot hang indefinitely even if the caller's http.Client
// has no timeout set.
//
// Returns the query results as a slice of maps, where each map represents one row
// with field names as keys and field values as string values.
func (a *SimpleSLSAnalyzer) QuerySQL(sql string, fromTime, toTime int64) ([]map[string]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), a.cfg.timeout)
	defer cancel()
	return a.QuerySQLWithContext(ctx, sql, fromTime, toTime)
}

// QuerySQLWithContext is like QuerySQL but accepts a context for cancellation and timeout control.
func (a *SimpleSLSAnalyzer) QuerySQLWithContext(ctx context.Context, sql string, fromTime, toTime int64) ([]map[string]string, error) {
	if sql == "" {
		return nil, fmt.Errorf("%w: sql must be non-empty", ErrInvalidConfig)
	}
	if fromTime >= toTime {
		return nil, fmt.Errorf("%w: fromTime must be less than toTime", ErrInvalidConfig)
	}

	// First attempt (always happens).
	results, complete, err := a.doQuery(ctx, sql, fromTime, toTime)
	if err != nil {
		return nil, err
	}
	if complete {
		return results, nil
	}

	// Retry up to maxRetries additional times.
	for attempt := range a.cfg.maxRetries {
		a.cfg.logger.Info("sls query incomplete, retrying",
			"retry", attempt+1,
			"maxRetries", a.cfg.maxRetries,
		)

		retryTimer := time.NewTimer(a.cfg.retryDelay)
		select {
		case <-ctx.Done():
			retryTimer.Stop()
			return nil, fmt.Errorf("sls-query: context cancelled during retry: %w", ctx.Err())
		case <-retryTimer.C:
		}

		results, complete, err = a.doQuery(ctx, sql, fromTime, toTime)
		if err != nil {
			return nil, err
		}
		if complete {
			return results, nil
		}
	}

	return nil, ErrIncompleteQuery
}

func (a *SimpleSLSAnalyzer) doQuery(ctx context.Context, sql string, fromTime, toTime int64) ([]map[string]string, bool, error) {
	reqURL := a.buildURL(sql, fromTime, toTime)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, false, fmt.Errorf("sls-query: build request: %w", err)
	}

	now := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("Date", now)
	req.Header.Set("x-log-apiversion", "0.6.0")
	req.Header.Set("x-log-signaturemethod", "hmac-sha1")
	req.Header.Set("x-log-bodyrawsize", "0")

	signRequest(req, a.accessKeyID, a.accessKeySecret)

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("sls-query: http request: %w", err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			a.cfg.logger.Warn("sls-query: close response body", "error", closeErr)
		}
	}()

	// Read limit+1 bytes so we can detect whether the response exceeded the cap.
	body, err := io.ReadAll(io.LimitReader(resp.Body, a.cfg.maxResponseSize+1))
	if err != nil {
		return nil, false, fmt.Errorf("sls-query: read response: %w", err)
	}
	if int64(len(body)) > a.cfg.maxResponseSize {
		return nil, false, fmt.Errorf("%w: got >%d bytes", ErrResponseTooLarge, a.cfg.maxResponseSize)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, false, parseSLSError(resp, body)
	}

	progress := resp.Header.Get("x-log-progress")
	complete := progress == "Complete"

	var results []map[string]string
	if err := json.Unmarshal(body, &results); err != nil {
		return nil, false, fmt.Errorf("sls-query: unmarshal response: %w", err)
	}

	if results == nil {
		results = []map[string]string{}
	}

	return results, complete, nil
}

func (a *SimpleSLSAnalyzer) buildURL(sql string, fromTime, toTime int64) string {
	var base string
	if a.cfg.baseURL != "" {
		base = a.cfg.baseURL
	} else {
		base = "https://" + a.projectName + "." + a.endpoint
	}

	path := "/logstores/" + a.logstoreName

	params := url.Values{}
	params.Set("type", "log")
	params.Set("from", strconv.FormatInt(fromTime, 10))
	params.Set("to", strconv.FormatInt(toTime, 10))
	params.Set("query", sql)

	return base + path + "?" + params.Encode()
}

func parseSLSError(resp *http.Response, body []byte) *SLSError {
	slsErr := &SLSError{
		HTTPCode:  resp.StatusCode,
		RequestID: resp.Header.Get("x-log-requestid"),
	}

	var errResp struct {
		ErrorCode    string `json:"errorCode"`
		ErrorMessage string `json:"errorMessage"`
	}
	if err := json.Unmarshal(body, &errResp); err == nil {
		slsErr.Code = errResp.ErrorCode
		slsErr.Message = errResp.ErrorMessage
	} else {
		slsErr.Message = string(body)
	}

	return slsErr
}
