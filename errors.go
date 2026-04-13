package sls_query

import (
	"errors"
	"fmt"
)

// 本包的哨兵错误（sentinel errors），调用方使用 errors.Is 判断类型。
var (
	// ErrInvalidConfig 表示配置或入参不合法。
	// 触发场景：
	//   - 构造函数 endpoint/AK/SK/project/logstore 任一为空
	//   - QuerySQL 的 sql 参数为空
	//   - QuerySQL 的 fromTime >= toTime
	ErrInvalidConfig = errors.New("sls-query: invalid configuration")

	// ErrIncompleteQuery 表示 SLS 服务端在耗尽所有重试次数后仍返回
	// x-log-progress: Incomplete，意味着数据量过大或 SLS 侧计算资源紧张。
	//
	// 建议处理方式：
	//   - 缩小查询时间窗口
	//   - 在 SQL 中增加 LIMIT 子句
	//   - 调大 WithMaxRetries 或 WithRetryDelay
	ErrIncompleteQuery = errors.New("sls-query: query result incomplete after max retries")

	// ErrResponseTooLarge 表示 SLS 响应体字节数超过 maxResponseSize 限额。
	// 该错误的存在是为了避免把"响应过大"伪装成"JSON 解析失败"，方便排障。
	//
	// 建议处理方式：
	//   - 在 SQL 中加 LIMIT
	//   - 通过 WithMaxResponseSize 调大限额（需评估内存风险）
	ErrResponseTooLarge = errors.New("sls-query: response body exceeds size limit")
)

// SLSError 表示 SLS REST API 返回的服务端错误详情。
// 调用方使用 errors.As 提取具体字段，例如根据 Code 做精细化处理。
//
// 典型 Code 取值（非穷举）：
//   - "LogStoreNotExist"：Logstore 不存在
//   - "ProjectNotExist"：Project 不存在
//   - "Unauthorized"：AK/SK 无效或签名错误
//   - "InvalidSignature"：签名格式错误
//   - "RequestTimeExpired"：请求时间戳偏移过大（通常是本机时钟不同步）
//   - "QuotaExceed"：超出配额
type SLSError struct {
	HTTPCode  int    // HTTP 状态码（例如 400、401、404、500）
	Code      string // SLS 错误码（从响应体 errorCode 字段解析）
	Message   string // SLS 错误消息（从响应体 errorMessage 字段解析，超过 512 字节会在 Error() 中截断）
	RequestID string // SLS 请求 ID（从响应头 x-log-requestid 解析，排障必备）
}

// maxErrMsgLen 限制 Error() 输出中 Message 字段的最大长度。
// 目的：防止 SLS 在错误响应中回显的内容（可能包含请求信息）过长污染日志，
// 也防止潜在的敏感数据大量泄漏到日志存储。
const maxErrMsgLen = 512

// Error 实现 error 接口，返回可读的错误字符串。
// 当 Message 超过 512 字节时自动截断，末尾追加 "...(truncated)" 提示。
func (e *SLSError) Error() string {
	msg := e.Message
	if len(msg) > maxErrMsgLen {
		msg = msg[:maxErrMsgLen] + "...(truncated)"
	}
	return fmt.Sprintf("sls-query: HTTP %d, code=%s, message=%s, requestID=%s",
		e.HTTPCode, e.Code, msg, e.RequestID)
}
