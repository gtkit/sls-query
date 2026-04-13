# sls-query

> 阿里云日志服务（SLS）SQL 分析查询轻量客户端

一个专注于 SLS **SQL/SPL 分析查询** 的极简 Go 客户端。直接调用 SLS REST API，**不依赖官方 SDK** `aliyun-log-go-sdk`，只暴露 `QuerySQL` 一个核心方法，隐藏底层签名、重试、错误解析等复杂性。

[![Go Version](https://img.shields.io/badge/go-1.26.2-blue.svg)](https://go.dev/)
[![License](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)
[![Coverage](https://img.shields.io/badge/coverage-95.3%25-brightgreen.svg)]()

---

## 目录

- [为什么造这个轮子](#为什么造这个轮子)
- [特性](#特性)
- [安装](#安装)
- [快速上手](#快速上手)
- [完整示例](#完整示例)
- [API 概览](#api-概览)
- [配置选项](#配置选项)
- [错误处理](#错误处理)
- [重试语义](#重试语义)
- [并发安全](#并发安全)
- [常见问题](#常见问题)
- [测试](#测试)
- [版本](#版本)
- [许可](#许可)

---

## 为什么造这个轮子

阿里云官方 `aliyun-log-go-sdk` 功能完整，但存在以下问题：

| 痛点 | 官方 SDK | 本库 |
|------|---------|------|
| 依赖 | 引入几十个间接依赖（protobuf、lz4、zstd 等） | 仅依赖 `gtkit/httpc`、`gtkit/json`、`stretchr/testify` |
| API 复杂度 | 需要理解 `*sls.Log`、`*sls.LogContent`、`GetLogs/GetLogsV2/GetLogsToCompletedV2` 等多个方法 | 一个 `QuerySQL` 方法 |
| 返回类型 | `[]*sls.Log` 需要遍历 `Contents` 切片手动取字段值 | 直接返回 `[]map[string]string`，即取即用 |
| 重试控制 | 需要调用方自己写循环处理 `x-log-progress: Incomplete` | 内置重试，可配置次数与延迟 |
| 响应大小保护 | 无 | 默认 64 MiB 上限，防止 OOM |

**适用场景**：只需要执行 SQL 分析查询、不需要写入日志、不需要消费组等高级功能的业务项目。

**不适用场景**：日志投递、Shard 管理、消费组、索引管理 —— 请使用官方 SDK。

---

## 特性

- ✅ **极简 API**：`NewSimpleSLSAnalyzer` + `QuerySQL` 两步完成查询
- ✅ **生产级**：95.3% 测试覆盖率，签名算法有 golden vector 协议级验证
- ✅ **SLS API v1 签名**：HMAC-SHA1 自动计算，无需手动处理
- ✅ **自动重试**：`x-log-progress: Incomplete` 时自动重试，支持 context 取消
- ✅ **超时兜底**：`QuerySQL` 始终使用 `context.WithTimeout` 包裹，杜绝请求无限挂起
- ✅ **响应大小保护**：超过限额返回明确的 `ErrResponseTooLarge`，不会被伪装成 JSON 解析错误
- ✅ **Option 防御编程**：`WithLogger(nil)` 等无效入参自动忽略，不会 panic
- ✅ **并发安全**：构造后完全不可变，可在多 goroutine 间共享
- ✅ **结构化日志**：默认用 `slog.Default()`，可注入自定义 logger
- ✅ **Go 1.26.2 现代写法**：`range int`、`slices.Sort`、`errors.As`

---

## 安装

```bash
go get github.com/gtkit/sls-query
```

> **依赖版本要求**：Go 1.26.2+

---

## 快速上手

```go
package main

import (
    "fmt"
    "log"
    "time"

    slsquery "github.com/gtkit/sls-query"
)

func main() {
    // 1. 创建分析器
    analyzer, err := slsquery.NewSimpleSLSAnalyzer(
        "cn-hangzhou.log.aliyuncs.com", // Endpoint（区域域名）
        "your-access-key-id",            // AccessKey ID
        "your-access-key-secret",        // AccessKey Secret
        "your-project",                  // SLS Project 名称
        "your-logstore",                 // SLS Logstore 名称
    )
    if err != nil {
        log.Fatal(err)
    }

    // 2. 定义时间范围（Unix 秒）
    from := time.Now().Add(-1 * time.Hour).Unix()
    to := time.Now().Unix()

    // 3. 执行 SQL 分析查询
    rows, err := analyzer.QuerySQL(
        "* | SELECT status, COUNT(*) AS cnt GROUP BY status ORDER BY cnt DESC LIMIT 10",
        from,
        to,
    )
    if err != nil {
        log.Fatal(err)
    }

    // 4. 遍历结果
    for _, row := range rows {
        fmt.Printf("状态码=%s 次数=%s\n", row["status"], row["cnt"])
    }
}
```

**输出示例：**

```
状态码=200 次数=15234
状态码=404 次数=87
状态码=500 次数=3
```

---

## 完整示例

### 示例 1：带所有配置选项

```go
import (
    "log/slog"
    "net/http"
    "time"

    slsquery "github.com/gtkit/sls-query"
)

analyzer, err := slsquery.NewAnalyzer(
    "cn-hangzhou.log.aliyuncs.com",
    accessKeyID, accessKeySecret,
    "my-project", "my-logstore",
    slsquery.WithTimeout(15*time.Second),        // 请求超时 15 秒（默认 30 秒）
    slsquery.WithMaxRetries(5),                   // 最多额外重试 5 次（默认 3 次）
    slsquery.WithRetryDelay(500*time.Millisecond),// 重试间隔 500ms（默认 200ms）
    slsquery.WithMaxResponseSize(10<<20),         // 响应体上限 10 MiB（默认 64 MiB）
    slsquery.WithLogger(slog.Default()),          // 自定义 slog logger
    slsquery.WithHTTPClient(&http.Client{         // 自定义 http.Client
        Timeout: 20 * time.Second,
    }),
)
```

### 示例 2：使用 context 控制超时与取消

```go
import "context"

// 单个请求 5 秒超时，并支持外部取消
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()

rows, err := analyzer.QuerySQLWithContext(
    ctx,
    "* | SELECT COUNT(*) AS total",
    from, to,
)
```

### 示例 3：错误处理

```go
import (
    "errors"
    slsquery "github.com/gtkit/sls-query"
)

rows, err := analyzer.QuerySQL(sql, from, to)
if err != nil {
    switch {
    case errors.Is(err, slsquery.ErrInvalidConfig):
        // 参数校验失败（SQL 为空、时间范围非法等）
        log.Printf("参数错误：%v", err)

    case errors.Is(err, slsquery.ErrIncompleteQuery):
        // 重试次数用尽，查询仍未完成（数据量过大，SLS 侧未算完）
        log.Printf("查询未完成，建议缩小时间范围或增加 maxRetries")

    case errors.Is(err, slsquery.ErrResponseTooLarge):
        // 响应体超过 maxResponseSize
        log.Printf("响应体过大，请加 LIMIT 子句或增大 maxResponseSize")

    default:
        // SLS 服务端错误（401/403/404/500 等）
        var slsErr *slsquery.SLSError
        if errors.As(err, &slsErr) {
            log.Printf("SLS 错误：HTTP=%d Code=%s Message=%s RequestID=%s",
                slsErr.HTTPCode, slsErr.Code, slsErr.Message, slsErr.RequestID)
        } else {
            // 网络错误、JSON 解析错误等
            log.Printf("未知错误：%v", err)
        }
    }
    return
}
```

### 示例 4：多 goroutine 并发查询

```go
import "sync"

// SimpleSLSAnalyzer 构造后不可变，可以在多 goroutine 间安全共享
analyzer, _ := slsquery.NewSimpleSLSAnalyzer(...)

var wg sync.WaitGroup
statuses := []string{"200", "404", "500"}

for _, status := range statuses {
    wg.Add(1)
    go func(s string) {
        defer wg.Done()
        sql := fmt.Sprintf("status:%s | SELECT COUNT(*) AS cnt", s)
        rows, err := analyzer.QuerySQL(sql, from, to)
        if err != nil {
            log.Printf("查询 status=%s 失败：%v", s, err)
            return
        }
        log.Printf("status=%s cnt=%s", s, rows[0]["cnt"])
    }(status)
}

wg.Wait()
```

### 示例 5：在 Gin Handler 中使用

```go
import (
    "net/http"

    "github.com/gin-gonic/gin"
    slsquery "github.com/gtkit/sls-query"
)

type QueryHandler struct {
    analyzer *slsquery.SimpleSLSAnalyzer
}

func (h *QueryHandler) GetErrorStats(c *gin.Context) {
    // 使用 gin 的 context 作为 SLS 请求的 context
    // 客户端断开时，SLS 请求也会自动取消
    rows, err := h.analyzer.QuerySQLWithContext(
        c.Request.Context(),
        "status>=500 | SELECT status, COUNT(*) AS cnt GROUP BY status",
        time.Now().Add(-1*time.Hour).Unix(),
        time.Now().Unix(),
    )
    if err != nil {
        c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
        return
    }
    c.JSON(http.StatusOK, gin.H{"data": rows})
}
```

---

## API 概览

### 类型

#### `SimpleSLSAnalyzer`

SLS 分析查询客户端，构造后所有字段不可变，goroutine 安全。

```go
type SimpleSLSAnalyzer struct {
    // 内部字段全部为小写，仅通过 NewSimpleSLSAnalyzer / NewAnalyzer 构造
}
```

#### `Analyzer`（接口）

抽象接口，便于测试时 mock。

```go
type Analyzer interface {
    QuerySQL(sql string, fromTime, toTime int64) ([]map[string]string, error)
    QuerySQLWithContext(ctx context.Context, sql string, fromTime, toTime int64) ([]map[string]string, error)
}
```

#### `SLSError`

SLS 服务端返回的错误详情。

```go
type SLSError struct {
    HTTPCode  int    // HTTP 状态码
    Code      string // SLS 错误码，例如 "LogStoreNotExist"
    Message   string // 错误消息（超过 512 字节会被截断）
    RequestID string // SLS 请求 ID，排障必备
}
```

### 构造函数

```go
// 简单构造（推荐，与最初需求保持一致）
func NewSimpleSLSAnalyzer(
    endpoint, accessKeyID, accessKeySecret, project, logstore string,
    opts ...Option,
) (*SimpleSLSAnalyzer, error)

// 等价别名（两者完全一样）
func NewAnalyzer(
    endpoint, accessKeyID, accessKeySecret, project, logstore string,
    opts ...Option,
) (*SimpleSLSAnalyzer, error)
```

**参数说明：**

| 参数 | 说明 | 示例 |
|------|------|------|
| `endpoint` | SLS 区域端点，**不含 project 前缀** | `"cn-hangzhou.log.aliyuncs.com"` |
| `accessKeyID` | 阿里云 AccessKey ID | `"LTAI5tXXXXXXXXXXXX"` |
| `accessKeySecret` | 阿里云 AccessKey Secret | `"XXXXXXXXXXXX"` |
| `project` | SLS Project 名称 | `"my-project"` |
| `logstore` | SLS Logstore 名称 | `"my-logstore"` |
| `opts` | 可选配置（见下文） | `WithTimeout(15 * time.Second)` |

**返回错误**：任一必填字段为空时返回 `ErrInvalidConfig`。

### 核心方法

```go
// 执行 SQL 分析查询（内部使用 context.Background() 加 WithTimeout 兜底）
func (a *SimpleSLSAnalyzer) QuerySQL(
    sql string,
    fromTime, toTime int64,
) ([]map[string]string, error)

// 同上，但使用调用方传入的 context（推荐在 HTTP Handler 等有上下文的场景使用）
func (a *SimpleSLSAnalyzer) QuerySQLWithContext(
    ctx context.Context,
    sql string,
    fromTime, toTime int64,
) ([]map[string]string, error)
```

**参数说明：**

| 参数 | 说明 |
|------|------|
| `sql` | 完整的 SLS 查询语句，格式：`{filter} \| {SQL}`，例如 `* \| SELECT COUNT(*) AS cnt` |
| `fromTime` | Unix 时间戳（秒），查询开始时间（包含） |
| `toTime` | Unix 时间戳（秒），查询结束时间（不包含） |

**返回值**：每行结果是 `map[string]string`，键为 SQL 字段别名，值为字符串（所有类型 SLS 都返回字符串）。

---

## 配置选项

所有 Option 都**防御性校验**入参，无效值自动忽略并保留默认值，不会 panic。

| Option | 默认值 | 说明 | 无效值处理 |
|--------|--------|------|-----------|
| `WithTimeout(d)` | `30s` | HTTP 请求超时 + `QuerySQL` 的 context deadline | `<=0` 忽略 |
| `WithMaxRetries(n)` | `3` | `Incomplete` 时**额外**重试次数（总请求数 = 1 + n） | `<0` 自动 clamp 为 `0` |
| `WithRetryDelay(d)` | `200ms` | 两次重试之间的固定延迟 | `<=0` 忽略 |
| `WithMaxResponseSize(n)` | `64 MiB` | 响应体字节数上限，防 OOM | `<=0` 忽略 |
| `WithLogger(l)` | `slog.Default()` | 结构化日志器 | `nil` 忽略 |
| `WithHTTPClient(c)` | 内部默认 | 自定义 `*http.Client`（会绕过 httpc 超时配置，但 context deadline 仍然生效） | — |
| `WithBaseURL(u)` | 自动构造 | 覆盖 URL 构造，**主要用于单元测试** | — |

---

## 错误处理

本库定义了 **3 个哨兵错误（sentinel errors）** 和 **1 个结构化错误类型**：

### 哨兵错误（使用 `errors.Is` 判断）

| 错误 | 触发场景 |
|------|---------|
| `ErrInvalidConfig` | 构造时字段为空，或 `QuerySQL` 的 `sql` 为空 / `fromTime >= toTime` |
| `ErrIncompleteQuery` | 重试次数用尽后 SLS 仍返回 `Incomplete` |
| `ErrResponseTooLarge` | 响应体字节数超过 `maxResponseSize` |

### 结构化错误（使用 `errors.As` 提取）

```go
var slsErr *slsquery.SLSError
if errors.As(err, &slsErr) {
    fmt.Printf("HTTP=%d Code=%s Message=%s RequestID=%s\n",
        slsErr.HTTPCode, slsErr.Code, slsErr.Message, slsErr.RequestID)
}
```

**SLS 常见错误码**：`LogStoreNotExist`、`ProjectNotExist`、`Unauthorized`、`InvalidSignature`、`RequestTimeExpired` 等。

> **安全提示**：`SLSError.Error()` 返回的消息会自动截断到 512 字节，防止 SLS 回显的敏感内容泄漏到日志。

---

## 重试语义

`WithMaxRetries(N)` 的精确语义：**1 次初始请求 + 最多 N 次额外重试 = 最多 (1 + N) 次总请求**。

| `maxRetries` | 总请求数 | 说明 |
|-------------|---------|------|
| `0` | 1 | 只发一次，不重试（失败直接返回 `ErrIncompleteQuery`） |
| `1` | 最多 2 | 首次失败后重试 1 次 |
| `3`（默认） | 最多 4 | 首次失败后重试 3 次 |

**时间线示例（`maxRetries=2`，`retryDelay=200ms`，所有请求都返回 `Incomplete`）：**

```
t=0ms      → 初始请求
t=?ms      → 返回 Incomplete
t=200ms    → 等待 retryDelay
t=200ms    → 第 1 次重试
t=?ms      → 返回 Incomplete
t=400ms    → 等待 retryDelay
t=400ms    → 第 2 次重试
t=?ms      → 返回 Incomplete
→ 返回 ErrIncompleteQuery（最后一次失败后立即返回，不再白等 retryDelay）
```

**与常见错误设计的对比：**

| 设计 | 说明 | 本库是否采用 |
|------|------|-------------|
| maxRetries 语义=总尝试次数 | `WithMaxRetries(1)` 只发 1 次不重试，容易误用 | ❌ 已拒绝 |
| 最后一次失败后还 sleep 一轮 retryDelay | 浪费时间，降低用户体验 | ❌ 已拒绝 |
| 首次请求也算一次重试 | 与"重试"字面含义矛盾 | ❌ 已拒绝 |
| **1 次初始 + N 次额外重试** | 语义清晰，符合直觉 | ✅ **本库采用** |

**为什么不默认启用指数退避？** SLS 侧 `Incomplete` 通常是查询数据量大需要算几秒，固定 200ms 延迟足够。如需指数退避可传入自定义 `retryDelay`，或在外层包一层重试逻辑。

---

## 并发安全

- `SimpleSLSAnalyzer` 构造后**所有字段只读**，多 goroutine 共享无需加锁
- 底层 `httpc.Client` 本身是 goroutine 安全的（连接池）
- `go test -race` 全绿，无 data race

**推荐模式**：在应用启动时创建一个 analyzer 实例，在整个进程生命周期内复用。

```go
// main.go
var globalAnalyzer *slsquery.SimpleSLSAnalyzer

func init() {
    var err error
    globalAnalyzer, err = slsquery.NewSimpleSLSAnalyzer(...)
    if err != nil {
        log.Fatal(err)
    }
}

// 任意 handler / service 中直接使用 globalAnalyzer
```

---

## 常见问题

### Q1：Endpoint 该怎么填？

填**区域端点**，**不要带 project 前缀**。本库会自动把 project 拼到前面：

- ✅ 正确：`"cn-hangzhou.log.aliyuncs.com"`
- ❌ 错误：`"my-project.cn-hangzhou.log.aliyuncs.com"`（project 前缀会被重复拼接）

常见区域：

| 区域 | Endpoint |
|------|----------|
| 华东1（杭州） | `cn-hangzhou.log.aliyuncs.com` |
| 华东2（上海） | `cn-shanghai.log.aliyuncs.com` |
| 华北2（北京） | `cn-beijing.log.aliyuncs.com` |
| 华南1（深圳） | `cn-shenzhen.log.aliyuncs.com` |
| 香港 | `cn-hongkong.log.aliyuncs.com` |
| 内网访问 | `cn-hangzhou-intranet.log.aliyuncs.com` |

### Q2：SQL 语法是什么？

SLS 查询语句格式：`{搜索过滤} | {SQL 子句}`

- 过滤全部：`*`
- 过滤特定字段：`status:200 and method:POST`
- 接 SQL：`* | SELECT COUNT(*) AS cnt`

完整 SQL 语法参考[阿里云 SLS SQL 文档](https://help.aliyun.com/zh/sls/user-guide/sql-analysis)。

### Q3：返回值为什么全是 string？

这是 SLS REST API 的行为：无论 SQL 中字段是数字、布尔还是时间，**都以字符串形式返回**。调用方需要自己转换：

```go
cnt, _ := strconv.ParseInt(row["cnt"], 10, 64)
```

### Q4：为什么会报 `ErrIncompleteQuery`？

SLS 对大数据量查询采用**渐进式返回**，首次请求可能返回部分结果 + `x-log-progress: Incomplete`。本库默认重试 3 次，间隔 200ms。如果数据量特别大：

- 缩小时间范围
- 增加 SQL 里的 `LIMIT`
- 调大 `WithMaxRetries` 和 `WithRetryDelay`

### Q5：为什么我的自定义 `http.Client` 没有生效 Timeout？

`WithHTTPClient` 会绕过 httpc 内置的超时，但本库通过 `context.WithTimeout` 在 `QuerySQL` 层额外加了一道兜底（使用 `WithTimeout` 配置的值）。所以**即使你的 `http.Client` 没设 Timeout，请求也不会无限挂起**。

如果需要更精细的控制，使用 `QuerySQLWithContext` 传入自己的 context。

### Q6：支持 STS 临时凭证吗？

当前版本**不支持**。SLS STS 需要额外设置 `x-acs-security-token` 头，签名流程也略有不同。如有需要请提 issue 或 PR。

### Q7：支持写入日志 / 消费组吗？

**不支持**。本库专注 SQL 分析查询，如需其他功能请使用官方 `aliyun-log-go-sdk`。

---

## 测试

```bash
# 单元测试 + race detector
go test -race -count=1 -v ./...

# 覆盖率报告
go test -cover -coverprofile=coverage.out ./...
go tool cover -html=coverage.out

# 静态分析
go vet ./...
golangci-lint run ./...  # 需先安装 golangci-lint
```

**当前状态：**

- 37 个测试 + 1 个 Example 全绿
- 覆盖率 **95.3%**（19 个函数中 14 个 100%）
- 签名算法使用 **golden vector** 精确验证：独立计算 HMAC-SHA1 → base64 → 与代码输出对比
- 所有 Option 的防御性分支都有测试
- `go test -race` 无 data race

---

## 版本

当前版本：`v1.0.0`

版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)：

- **主版本**：不兼容的 API 变更（例如 `QuerySQL` 签名变动）
- **次版本**：向后兼容的新功能（例如新增 Option）
- **修订版本**：向后兼容的 bug 修复

发布新版本：

```bash
make tag  # 自动 bump patch 版本、commit、push、打 tag
```

---

## 许可

[MIT License](LICENSE) © 2026 GTKit contributors
