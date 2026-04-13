// Package sls_query provides a lightweight client for executing SQL analysis
// queries against Alibaba Cloud Simple Log Service (SLS).
//
// It calls the SLS REST API directly via HTTP, without depending on the
// official aliyun-log-go-sdk. This keeps the dependency footprint minimal
// and the API surface intentionally small.
//
// # Quick Start
//
//	analyzer, err := sls_query.NewSimpleSLSAnalyzer(
//	    "cn-hangzhou.log.aliyuncs.com",
//	    "your-access-key-id",
//	    "your-access-key-secret",
//	    "your-project",
//	    "your-logstore",
//	)
//	if err != nil {
//	    log.Fatal(err)
//	}
//
//	from := time.Now().Add(-1 * time.Hour).Unix()
//	to := time.Now().Unix()
//	rows, err := analyzer.QuerySQL("* | SELECT status, COUNT(*) AS cnt GROUP BY status", from, to)
//	if err != nil {
//	    log.Fatal(err)
//	}
//	for _, row := range rows {
//	    fmt.Println(row["status"], row["cnt"])
//	}
//
// # Advanced Usage
//
// Use NewAnalyzer with functional options for finer control:
//
//	analyzer, err := sls_query.NewAnalyzer(
//	    endpoint, akID, akSecret, project, logstore,
//	    sls_query.WithTimeout(15*time.Second),
//	    sls_query.WithMaxRetries(5),
//	)
//
// # Thread Safety
//
// SimpleSLSAnalyzer is safe for concurrent use by multiple goroutines.
package sls_query
