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

// QuerySQL 执行 SLS SQL/SPL 分析查询，返回解析后的结果行。
//
// SQL 参数必须是完整的 SLS 查询语句，格式为 "{过滤部分} | {SQL 部分}"。
// 过滤部分用 `*` 表示全部日志，SQL 部分是标准 ANSI SQL 的子集。示例：
//
//	"* | SELECT status, COUNT(*) AS cnt GROUP BY status"
//	"status>=500 | SELECT host, method, COUNT(*) AS pv GROUP BY host, method ORDER BY pv DESC LIMIT 20"
//
// fromTime 和 toTime 是 Unix 时间戳（秒），构成左闭右开区间 [from, to)。
// 必须保证 fromTime < toTime，否则返回 ErrInvalidConfig。
//
// 重试行为：当 SLS 返回 x-log-progress: Incomplete（通常因为数据量大
// 需要渐进计算）时，本方法会自动等待 retryDelay 后重试，最多重试
// maxRetries 次（不含首次请求）。超出仍未 Complete 则返回 ErrIncompleteQuery。
//
// 超时保证：本方法内部通过 context.WithTimeout(Background, cfg.timeout)
// 强制施加 context deadline，即使调用方通过 WithHTTPClient 注入了没有
// Timeout 的自定义 http.Client，请求也不会无限挂起。
//
// 返回值：
//   - 每行结果是 map[string]string，key 为 SQL 字段别名，value 为字符串
//     （SLS 会把所有类型统一以字符串返回，包括数字、布尔、时间）
//   - 空结果返回非 nil 的空切片（不会返回 nil，方便调用方直接 range）
func (a *SimpleSLSAnalyzer) QuerySQL(sql string, fromTime, toTime int64) ([]map[string]string, error) {
	// 使用配置的 timeout 作为 context deadline，避免请求无限挂起。
	// 即使 WithHTTPClient 绕过了 httpc 层的 Timeout，这里也能兜底。
	ctx, cancel := context.WithTimeout(context.Background(), a.cfg.timeout)
	defer cancel()
	return a.QuerySQLWithContext(ctx, sql, fromTime, toTime)
}

// QuerySQLWithContext 与 QuerySQL 相同，但使用调用方传入的 context。
// 推荐在 HTTP Handler、gRPC Handler 等已有 context 的场景使用，
// 这样客户端断开连接时 SLS 请求也会自动取消，避免资源浪费。
//
// 整个查询的生命周期（包括所有重试）都受 ctx 控制。
// ctx 取消时，如果正在等待 retryDelay 则立即退出并返回 ctx.Err()，
// 如果正在进行 HTTP 请求则通过 http.Request 的 context 机制中断。
func (a *SimpleSLSAnalyzer) QuerySQLWithContext(ctx context.Context, sql string, fromTime, toTime int64) ([]map[string]string, error) {
	// 入参校验，尽早失败
	if sql == "" {
		return nil, fmt.Errorf("%w: sql must be non-empty", ErrInvalidConfig)
	}
	if fromTime >= toTime {
		return nil, fmt.Errorf("%w: fromTime must be less than toTime", ErrInvalidConfig)
	}

	// === 首次请求：始终执行 ===
	// 把首次请求放在循环外，确保"重试次数"的语义是"额外重试"，
	// 与 WithMaxRetries 的文档一致。
	results, complete, err := a.doQuery(ctx, sql, fromTime, toTime)
	if err != nil {
		return nil, err
	}
	if complete {
		return results, nil
	}

	// === 重试循环：最多 maxRetries 次 ===
	// 循环结构：先等待（给 SLS 侧时间算完），再发请求，再判断是否完成。
	// 最后一次请求失败后直接返回 ErrIncompleteQuery，不会多等一轮 retryDelay。
	for attempt := range a.cfg.maxRetries {
		// 重试前记录日志，方便运维观察查询耗时分布
		a.cfg.logger.Info("sls query incomplete, retrying",
			"retry", attempt+1,
			"maxRetries", a.cfg.maxRetries,
		)

		// 使用 time.NewTimer（配合 Stop）而非 time.After，
		// 避免 ctx 先取消时 timer 泄漏
		retryTimer := time.NewTimer(a.cfg.retryDelay)
		select {
		case <-ctx.Done():
			retryTimer.Stop()
			return nil, fmt.Errorf("sls-query: context cancelled during retry: %w", ctx.Err())
		case <-retryTimer.C:
		}

		// 重试一次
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

// doQuery 执行单次 SLS HTTP 请求。不处理重试逻辑，重试由上层 QuerySQLWithContext 负责。
//
// 返回值：
//   - results：解析后的结果行（失败时为 nil）
//   - complete：SLS 响应头 x-log-progress 是否为 "Complete"
//   - err：网络错误 / 签名失败 / 响应超限 / JSON 解析失败 / SLS 业务错误
func (a *SimpleSLSAnalyzer) doQuery(ctx context.Context, sql string, fromTime, toTime int64) ([]map[string]string, bool, error) {
	reqURL := a.buildURL(sql, fromTime, toTime)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, false, fmt.Errorf("sls-query: build request: %w", err)
	}

	// 设置 SLS API v1 要求的必选请求头。
	// Date 使用 HTTP 标准时间格式（RFC1123 GMT），SLS 对时钟偏移敏感（默认 15 分钟）
	now := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("Date", now)
	req.Header.Set("x-log-apiversion", "0.6.0")
	req.Header.Set("x-log-signaturemethod", "hmac-sha1")
	req.Header.Set("x-log-bodyrawsize", "0") // GET 请求无 body

	// 计算 HMAC-SHA1 签名并设置 Authorization 头
	signRequest(req, a.accessKeyID, a.accessKeySecret)

	// 发送 HTTP 请求。httpc.Client.Do 不会自动关闭 Body，需要调用方负责。
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("sls-query: http request: %w", err)
	}
	// 关闭 Body 失败只记录日志不影响主流程（通常是网络已断开）
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			a.cfg.logger.Warn("sls-query: close response body", "error", closeErr)
		}
	}()

	// 读取 Body 时多读 1 字节用于判断是否超限。
	// 如果读到的字节数 > maxResponseSize，说明响应体实际超过限额，
	// 返回明确的 ErrResponseTooLarge 而不是让 JSON 解析报语法错误。
	body, err := io.ReadAll(io.LimitReader(resp.Body, a.cfg.maxResponseSize+1))
	if err != nil {
		return nil, false, fmt.Errorf("sls-query: read response: %w", err)
	}
	if int64(len(body)) > a.cfg.maxResponseSize {
		return nil, false, fmt.Errorf("%w: got >%d bytes", ErrResponseTooLarge, a.cfg.maxResponseSize)
	}

	// 非 200 响应按 SLS 错误协议解析
	if resp.StatusCode != http.StatusOK {
		return nil, false, parseSLSError(resp, body)
	}

	// 通过 x-log-progress 判断查询是否完成。
	// 对于分析查询（含 |），可能需要多次请求才能拿到完整结果。
	progress := resp.Header.Get("x-log-progress")
	complete := progress == "Complete"

	// SLS 分析查询响应是 JSON 数组，每个元素是一行结果
	var results []map[string]string
	if err := json.Unmarshal(body, &results); err != nil {
		return nil, false, fmt.Errorf("sls-query: unmarshal response: %w", err)
	}

	// 处理 SLS 返回 null 的情况（例如 WHERE 过滤后无数据）。
	// 转成空切片，避免调用方 range nil 虽然合法但要多写 nil 判断
	if results == nil {
		results = []map[string]string{}
	}

	return results, complete, nil
}

// buildURL 构造 SLS GetLogs API 的完整 URL。
//
// URL 格式：https://{project}.{endpoint}/logstores/{logstore}?type=log&from=...&to=...&query=...
//
// 注意：
//   - endpoint 不应包含 project 前缀，本函数会自动拼接
//   - query 参数是 "过滤 | SQL" 完整字符串，url.Values.Encode 会自动做 URL 编码
//   - type=log 是 SLS 协议要求的固定值
func (a *SimpleSLSAnalyzer) buildURL(sql string, fromTime, toTime int64) string {
	// baseURL 通常为空，只有单元测试用 WithBaseURL 覆盖时才非空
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

// parseSLSError 从 SLS 的错误响应中构造 SLSError。
// SLS 标准错误响应体格式：{"errorCode":"XXX","errorMessage":"YYY"}
// 如果响应体不是合法 JSON（例如网关返回的 HTML），则把原始文本作为 Message。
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
		// 响应体不是标准 SLS 错误格式（例如网关层错误、HTML 页面），
		// 退化为把原始字节作为 Message，便于人工排查
		slsErr.Message = string(body)
	}

	return slsErr
}
