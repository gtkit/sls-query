package sls_query

import (
	"errors"
	"fmt"
)

// Sentinel errors for the sls-query package.
var (
	// ErrInvalidConfig indicates a missing or invalid configuration field.
	ErrInvalidConfig = errors.New("sls-query: invalid configuration")

	// ErrIncompleteQuery indicates the SLS server returned "Incomplete" progress
	// after exhausting all retry attempts.
	ErrIncompleteQuery = errors.New("sls-query: query result incomplete after max retries")

	// ErrResponseTooLarge indicates the SLS response body exceeded the configured
	// maxResponseSize limit.
	ErrResponseTooLarge = errors.New("sls-query: response body exceeds size limit")
)

// SLSError represents an error returned by the SLS REST API.
// Callers can use errors.As to extract detailed error information.
type SLSError struct {
	HTTPCode  int    // HTTP status code
	Code      string // SLS error code (e.g., "LogStoreNotExist")
	Message   string // SLS error message
	RequestID string // SLS request ID for troubleshooting
}

// maxErrMsgLen caps the error message length to prevent sensitive data leaking into logs.
const maxErrMsgLen = 512

func (e *SLSError) Error() string {
	msg := e.Message
	if len(msg) > maxErrMsgLen {
		msg = msg[:maxErrMsgLen] + "...(truncated)"
	}
	return fmt.Sprintf("sls-query: HTTP %d, code=%s, message=%s, requestID=%s",
		e.HTTPCode, e.Code, msg, e.RequestID)
}
