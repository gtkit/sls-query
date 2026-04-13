package sls_query_test

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"time"

	sls_query "github.com/gtkit/sls-query"
)

func ExampleNewSimpleSLSAnalyzer() {
	// Mock SLS server for demonstration.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("x-log-progress", "Complete")
		w.WriteHeader(http.StatusOK)
		if _, err := io.WriteString(w, `[{"status":"200","cnt":"1024"},{"status":"404","cnt":"7"}]`); err != nil {
			panic(err)
		}
	}))
	defer srv.Close()

	analyzer, err := sls_query.NewAnalyzer(
		"cn-hangzhou.log.aliyuncs.com",
		"your-access-key-id",
		"your-access-key-secret",
		"your-project",
		"your-logstore",
		sls_query.WithTimeout(10*time.Second),
		sls_query.WithBaseURL(srv.URL), // for testing against mock server
	)
	if err != nil {
		log.Fatal(err)
	}

	from := int64(1609459200)
	to := int64(1609545600)
	rows, err := analyzer.QuerySQL("* | SELECT status, COUNT(*) AS cnt GROUP BY status", from, to)
	if err != nil {
		log.Fatal(err)
	}

	for _, row := range rows {
		fmt.Printf("status=%s count=%s\n", row["status"], row["cnt"])
	}
	// Output:
	// status=200 count=1024
	// status=404 count=7
}
