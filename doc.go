// Package sls_query 提供阿里云日志服务（SLS）SQL 分析查询的轻量级客户端。
//
// 本包直接通过 HTTP REST API 调用 SLS 服务，不依赖官方 aliyun-log-go-sdk，
// 保持最小的依赖占用和精简的 API 表面。仅专注 SQL/SPL 分析查询场景，
// 不涉及日志投递、Shard 管理、消费组等高级功能。
//
// # 快速上手
//
//	analyzer, err := sls_query.NewSimpleSLSAnalyzer(
//	    "cn-hangzhou.log.aliyuncs.com", // 区域端点（不带 project 前缀）
//	    "your-access-key-id",            // 阿里云 AccessKey ID
//	    "your-access-key-secret",        // 阿里云 AccessKey Secret
//	    "your-project",                  // SLS Project 名称
//	    "your-logstore",                 // SLS Logstore 名称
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
// # 高级用法
//
// 通过 NewAnalyzer + 函数式选项进行精细化配置：
//
//	analyzer, err := sls_query.NewAnalyzer(
//	    endpoint, akID, akSecret, project, logstore,
//	    sls_query.WithTimeout(15*time.Second),
//	    sls_query.WithMaxRetries(5),
//	    sls_query.WithRetryDelay(500*time.Millisecond),
//	)
//
// # 并发安全
//
// SimpleSLSAnalyzer 构造后所有字段只读，可以在多 goroutine 间安全共享，
// 无需额外的锁机制。推荐在应用启动时创建单例，全进程复用。
//
// # 错误处理
//
// 本包定义了 3 个 sentinel error（ErrInvalidConfig、ErrIncompleteQuery、
// ErrResponseTooLarge），以及 1 个结构化错误类型 SLSError。
// 使用 errors.Is 判断 sentinel error，使用 errors.As 提取 SLSError 详情。
package sls_query
