package sls_query

import (
	"crypto/hmac"
	"crypto/sha1" // #nosec G505 -- Alibaba Cloud SLS API v1 requires HMAC-SHA1 signatures.
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// signRequest computes the SLS API v1 HMAC-SHA1 signature and sets
// the Authorization header on req.
//
// Signature spec: https://help.aliyun.com/document_detail/29012.html
func signRequest(req *http.Request, accessKeyID, accessKeySecret string) {
	contentMD5 := req.Header.Get("Content-MD5")
	contentType := req.Header.Get("Content-Type")
	date := req.Header.Get("Date")

	canonHeaders := buildCanonicalHeaders(req.Header)
	canonResource := buildCanonicalResource(req.URL)

	stringToSign := fmt.Sprintf("%s\n%s\n%s\n%s\n%s%s",
		req.Method, contentMD5, contentType, date, canonHeaders, canonResource)

	mac := hmac.New(sha1.New, []byte(accessKeySecret)) // #nosec G401 -- Alibaba Cloud SLS API v1 requires HMAC-SHA1 signatures.
	mac.Write([]byte(stringToSign))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	req.Header.Set("Authorization", fmt.Sprintf("LOG %s:%s", accessKeyID, signature))
}

// buildCanonicalHeaders collects all x-log-* and x-acs-* headers,
// lowercases keys, sorts alphabetically, and joins as "key:value\n".
func buildCanonicalHeaders(headers http.Header) string {
	var pairs []string
	for k, vs := range headers {
		lower := strings.ToLower(k)
		if strings.HasPrefix(lower, "x-log-") || strings.HasPrefix(lower, "x-acs-") {
			pairs = append(pairs, lower+":"+strings.TrimSpace(vs[0]))
		}
	}
	slices.Sort(pairs)
	if len(pairs) == 0 {
		return ""
	}
	return strings.Join(pairs, "\n") + "\n"
}

// buildCanonicalResource returns the URL path followed by query parameters
// sorted alphabetically by key.
func buildCanonicalResource(u *url.URL) string {
	path := u.Path
	if u.RawQuery == "" {
		return path
	}

	params := u.Query()
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, k+"="+params.Get(k))
	}
	return path + "?" + strings.Join(pairs, "&")
}
