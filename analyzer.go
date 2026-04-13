package sls_query

import (
	"context"
	"fmt"

	"github.com/gtkit/httpc"
)

// Analyzer 是 SLS 查询操作的抽象接口。
// SimpleSLSAnalyzer 实现了该接口，便于在单元测试中对依赖方进行 mock。
type Analyzer interface {
	// QuerySQL 执行 SQL/SPL 分析查询，返回结果的 key-value 切片。
	QuerySQL(sql string, fromTime, toTime int64) ([]map[string]string, error)

	// QuerySQLWithContext 与 QuerySQL 相同，但接受调用方传入的 context，
	// 用于实现取消、超时和链路追踪。
	QuerySQLWithContext(ctx context.Context, sql string, fromTime, toTime int64) ([]map[string]string, error)
}

// 编译期断言：SimpleSLSAnalyzer 必须实现 Analyzer 接口。
// 当接口或实现变化导致不兼容时，编译器会立即报错，而不是等到运行时。
var _ Analyzer = (*SimpleSLSAnalyzer)(nil)

// SimpleSLSAnalyzer 是 SLS SQL 分析查询的轻量级客户端。
// 直接调用 SLS REST API，不依赖官方 aliyun-log-go-sdk。
//
// 构造完成后所有字段均为只读，可安全地在多 goroutine 间共享。
// 推荐在应用启动时创建单例并全局复用，避免重复创建 httpc.Client 带来的连接池开销。
type SimpleSLSAnalyzer struct {
	endpoint        string        // SLS 区域端点（不含 project 前缀）
	accessKeyID     string        // 阿里云 AccessKey ID
	accessKeySecret string        // 阿里云 AccessKey Secret（仅用于签名计算，不会输出到日志）
	projectName     string        // SLS Project 名称
	logstoreName    string        // SLS Logstore 名称
	client          *httpc.Client // 底层 HTTP 客户端（线程安全，带连接池）
	cfg             *config       // 配置对象（超时、重试、日志器等）
}

// NewSimpleSLSAnalyzer 使用默认配置创建一个 SLS 分析器。
// 它是 NewAnalyzer 的别名，接受相同的参数和可变的 Option 列表。
//
// 参数：
//   - endpoint：SLS 区域端点，例如 "cn-hangzhou.log.aliyuncs.com"
//     （不要带 project 前缀，本函数会自动拼接）
//   - accessKeyID：阿里云 AccessKey ID
//   - accessKeySecret：阿里云 AccessKey Secret
//   - project：SLS Project 名称
//   - logstore：SLS Logstore 名称
//   - opts：可选的 Functional Options（WithTimeout / WithMaxRetries 等）
//
// 返回：
//   - 成功时返回可用的 *SimpleSLSAnalyzer
//   - 任一必填字段为空时返回 ErrInvalidConfig
func NewSimpleSLSAnalyzer(endpoint, accessKeyID, accessKeySecret, project, logstore string, opts ...Option) (*SimpleSLSAnalyzer, error) {
	return NewAnalyzer(endpoint, accessKeyID, accessKeySecret, project, logstore, opts...)
}

// NewAnalyzer 使用自定义 Option 创建 SLS 分析器。
// 当前可用的 Option：WithTimeout、WithMaxRetries、WithRetryDelay、
// WithMaxResponseSize、WithLogger、WithHTTPClient、WithBaseURL。
//
// 所有 Option 内部对无效入参（nil、负数、零值）进行防御性处理，
// 不会导致 panic 或异常行为，具体规则见各 Option 的 GoDoc。
func NewAnalyzer(endpoint, accessKeyID, accessKeySecret, project, logstore string, opts ...Option) (*SimpleSLSAnalyzer, error) {
	// 必填字段校验：任一为空都直接拒绝，不允许运行时才发现配置错误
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

	// 先加载默认配置，再逐个应用 Option
	cfg := defaultConfig()
	for _, opt := range opts {
		opt(cfg)
	}

	// 底层 httpc.Client 的初始化策略：
	//   - 如果调用方通过 WithHTTPClient 注入了自定义 client，直接用
	//   - 否则用配置的 timeout 构建一个标准 httpc.Client
	// 注意：即使调用方传入无 Timeout 的 http.Client，QuerySQL 层也会通过
	// context.WithTimeout 加一道兜底，确保请求不会无限挂起。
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
