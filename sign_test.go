package sls_query

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildCanonicalHeaders(t *testing.T) {
	tests := []struct {
		name    string
		headers http.Header
		want    string
	}{
		{
			name:    "empty headers",
			headers: http.Header{},
			want:    "",
		},
		{
			name: "single x-log header",
			headers: http.Header{
				"X-Log-Apiversion": {"0.6.0"},
			},
			want: "x-log-apiversion:0.6.0\n",
		},
		{
			name: "multiple x-log headers sorted",
			headers: http.Header{
				"X-Log-Signaturemethod": {"hmac-sha1"},
				"X-Log-Apiversion":      {"0.6.0"},
				"X-Log-Bodyrawsize":     {"0"},
			},
			want: "x-log-apiversion:0.6.0\nx-log-bodyrawsize:0\nx-log-signaturemethod:hmac-sha1\n",
		},
		{
			name: "mixed headers - only x-log and x-acs kept",
			headers: http.Header{
				"X-Log-Apiversion": {"0.6.0"},
				"X-Acs-Token":     {"sts-token"},
				"Content-Type":    {"application/json"},
				"Date":            {"Mon, 03 Jan 2010 08:33:47 GMT"},
			},
			want: "x-acs-token:sts-token\nx-log-apiversion:0.6.0\n",
		},
		{
			name: "header value with leading/trailing spaces",
			headers: http.Header{
				"X-Log-Apiversion": {"  0.6.0  "},
			},
			want: "x-log-apiversion:0.6.0\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildCanonicalHeaders(tt.headers)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestBuildCanonicalResource(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want string
	}{
		{
			name: "path only",
			url:  "https://example.com/logstores/mystore",
			want: "/logstores/mystore",
		},
		{
			name: "path with single param",
			url:  "https://example.com/logstores/mystore?type=log",
			want: "/logstores/mystore?type=log",
		},
		{
			name: "path with multiple params sorted",
			url:  "https://example.com/logstores/mystore?type=log&from=100&to=200&query=*",
			want: "/logstores/mystore?from=100&query=*&to=200&type=log",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, err := url.Parse(tt.url)
			assert.NoError(t, err)
			got := buildCanonicalResource(u)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestSignRequest_GoldenVector verifies the signature against a pre-computed
// HMAC-SHA1 value derived from the SLS API v1 spec.
//
// The golden value was computed independently:
//
//	StringToSign = "GET\n\n\nThu, 01 Jan 2026 00:00:00 GMT\n" +
//	    "x-log-apiversion:0.6.0\nx-log-bodyrawsize:0\nx-log-signaturemethod:hmac-sha1\n" +
//	    "/logstores/test-store?from=1000&query=* | SELECT 1&to=2000&type=log"
//	Secret = "test-secret-key"
//	HMAC-SHA1 -> base64 = "2D13YOWncQe8CfhFjk8wbbSi4l4="
func TestSignRequest_GoldenVector(t *testing.T) {
	params := url.Values{}
	params.Set("type", "log")
	params.Set("from", "1000")
	params.Set("to", "2000")
	params.Set("query", "* | SELECT 1")

	reqURL := "https://project.ep.log.aliyuncs.com/logstores/test-store?" + params.Encode()
	req, err := http.NewRequest(http.MethodGet, reqURL, nil)
	require.NoError(t, err)

	req.Header.Set("Date", "Thu, 01 Jan 2026 00:00:00 GMT")
	req.Header.Set("x-log-apiversion", "0.6.0")
	req.Header.Set("x-log-signaturemethod", "hmac-sha1")
	req.Header.Set("x-log-bodyrawsize", "0")

	signRequest(req, "test-access-key", "test-secret-key")

	want := "LOG test-access-key:2D13YOWncQe8CfhFjk8wbbSi4l4="
	assert.Equal(t, want, req.Header.Get("Authorization"),
		"signature must match the pre-computed golden vector")
}

func TestSignRequest_Deterministic(t *testing.T) {
	makeReq := func() *http.Request {
		r, _ := http.NewRequest(http.MethodGet,
			"https://myproject.cn-hangzhou.log.aliyuncs.com/logstores/mystore?from=1609459200&to=1609545600&type=log&query=*",
			nil)
		r.Header.Set("Date", "Sun, 01 Jan 2021 00:00:00 GMT")
		r.Header.Set("x-log-apiversion", "0.6.0")
		r.Header.Set("x-log-signaturemethod", "hmac-sha1")
		r.Header.Set("x-log-bodyrawsize", "0")
		return r
	}

	req1 := makeReq()
	signRequest(req1, "test-ak-id", "test-ak-secret")

	req2 := makeReq()
	signRequest(req2, "test-ak-id", "test-ak-secret")

	assert.Equal(t, req1.Header.Get("Authorization"), req2.Header.Get("Authorization"),
		"identical inputs must produce identical signatures")
}

func TestSignRequest_DifferentSecrets(t *testing.T) {
	makeReq := func() *http.Request {
		r, _ := http.NewRequest(http.MethodGet,
			"https://p.cn-hangzhou.log.aliyuncs.com/logstores/s?type=log", nil)
		r.Header.Set("Date", "Sun, 01 Jan 2021 00:00:00 GMT")
		r.Header.Set("x-log-apiversion", "0.6.0")
		r.Header.Set("x-log-signaturemethod", "hmac-sha1")
		r.Header.Set("x-log-bodyrawsize", "0")
		return r
	}

	req1 := makeReq()
	signRequest(req1, "ak1", "secret-a")

	req2 := makeReq()
	signRequest(req2, "ak1", "secret-b")

	assert.NotEqual(t, req1.Header.Get("Authorization"), req2.Header.Get("Authorization"),
		"different secrets should produce different signatures")
}
