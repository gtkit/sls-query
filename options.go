package sls_query

import (
	"log/slog"
	"net/http"
	"time"
)

// Option 是 SimpleSLSAnalyzer 的配置函数类型，采用 Functional Options 模式。
// 所有 With* 函数都对入参做防御性校验，无效值（nil、负数、零值）一律忽略
// 并保留默认值，不会触发 panic。
type Option func(*config)

// config 保存 SimpleSLSAnalyzer 的所有配置项。
// 字段均为非导出，仅通过 Option 函数修改，保证外部无法直接篡改。
type config struct {
	timeout         time.Duration // HTTP 请求超时 + QuerySQL 的 context deadline
	maxRetries      int           // Incomplete 时额外重试的次数（不含首次请求）
	retryDelay      time.Duration // 两次重试之间的固定延迟
	maxResponseSize int64         // 响应体字节数上限，防止超大响应 OOM
	logger          *slog.Logger  // 结构化日志器
	httpClient      *http.Client  // 自定义 HTTP 客户端（通常用于注入测试用的 RoundTripper）
	baseURL         string        // URL 构造覆盖（仅用于单元测试 mock 服务器）
}

// defaultConfig 返回包含所有默认值的配置对象。
// 默认值的选取原则：适用于大多数生产环境，调用方无需额外配置也能工作。
func defaultConfig() *config {
	return &config{
		timeout:         30 * time.Second,       // 30 秒适合绝大多数 SQL 分析查询
		maxRetries:      3,                      // 3 次重试覆盖绝大多数 Incomplete 场景
		retryDelay:      200 * time.Millisecond, // 200ms 间隔足够 SLS 侧计算
		maxResponseSize: 64 << 20,               // 64 MiB 上限，远大于绝大多数分析结果
		logger:          slog.Default(),         // 使用 slog 默认 logger，调用方可统一替换
	}
}

// WithTimeout 设置 HTTP 请求超时以及 QuerySQL 的 context deadline。
// 默认 30 秒。传入 <=0 的值会被忽略，保留默认值（避免无限挂起）。
//
// 注意：该超时是**单次** QuerySQL 调用的总预算，包括所有重试和重试间隔。
// 如果重试次数多、延迟大，建议同步调大 timeout。
func WithTimeout(d time.Duration) Option {
	return func(c *config) {
		if d > 0 {
			c.timeout = d
		}
	}
}

// WithMaxRetries 设置 SLS 返回 Incomplete 时的额外重试次数。
// 总请求次数 = 1 次初始请求 + N 次额外重试。
// 例如：WithMaxRetries(3) 代表最多发起 4 次 HTTP 请求。
//
// 默认 3 次。负数会被自动 clamp 为 0（等价于禁用重试）。
//
// 重试仅针对 x-log-progress: Incomplete，HTTP 错误（4xx/5xx）不会触发重试。
func WithMaxRetries(n int) Option {
	return func(c *config) {
		if n < 0 {
			n = 0
		}
		c.maxRetries = n
	}
}

// WithRetryDelay 设置两次重试之间的固定延迟。
// 默认 200ms。传入 <=0 的值会被忽略。
//
// 当前版本使用固定延迟；如需指数退避，可在外层包一层重试逻辑。
func WithRetryDelay(d time.Duration) Option {
	return func(c *config) {
		if d > 0 {
			c.retryDelay = d
		}
	}
}

// WithMaxResponseSize 设置响应体字节数上限，防止异常大的 SLS 响应耗尽内存。
// 默认 64 MiB。传入 <=0 的值会被忽略。
//
// 当响应超过该上限时，QuerySQL 返回 ErrResponseTooLarge，
// 调用方可通过 errors.Is 精确判断错误类型，而不是被伪装成 JSON 解析错误。
func WithMaxResponseSize(n int64) Option {
	return func(c *config) {
		if n > 0 {
			c.maxResponseSize = n
		}
	}
}

// WithLogger 设置结构化日志器。默认使用 slog.Default()。
// 传入 nil 会被忽略，保留默认 logger（避免后续日志调用 panic）。
//
// 当前仅在 Incomplete 重试时输出 Info 级别日志，以及关闭响应体失败时输出 Warn。
// 不会打印 AccessKey、SQL 内容等敏感信息。
func WithLogger(l *slog.Logger) Option {
	return func(c *config) {
		if l != nil {
			c.logger = l
		}
	}
}

// WithHTTPClient 覆盖底层 http.Client。通常用于：
//   - 注入带自定义 RoundTripper 的 client（例如 mock、tracing）
//   - 共享全局 client 以统一连接池策略
//
// 注意：即使传入的 client 没有设置 Timeout，QuerySQL 层通过
// context.WithTimeout 提供超时兜底，请求不会无限挂起。
func WithHTTPClient(hc *http.Client) Option {
	return func(c *config) { c.httpClient = hc }
}

// WithBaseURL 覆盖 URL 构造逻辑，绕过基于 endpoint 的自动拼接。
// 主要用于单元测试中指向 httptest.Server。生产环境通常不需要。
func WithBaseURL(url string) Option {
	return func(c *config) { c.baseURL = url }
}
