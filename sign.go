package sls_query

import (
	"crypto/hmac"
	"crypto/sha1" // #nosec G505 -- SLS API v1 协议强制要求使用 SHA1，非自由选择
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// signRequest 计算 SLS API v1 的 HMAC-SHA1 签名，并设置到请求的 Authorization 头。
//
// 签名算法（见阿里云官方文档：https://help.aliyun.com/document_detail/29012.html）：
//
//	StringToSign = HTTP-Verb + "\n"
//	             + Content-MD5 + "\n"
//	             + Content-Type + "\n"
//	             + Date + "\n"
//	             + CanonicalizedSLSHeaders
//	             + CanonicalizedResource
//
//	Signature = base64( HMAC-SHA1( AccessKeySecret, StringToSign ) )
//	Authorization: LOG {AccessKeyID}:{Signature}
//
// 其中：
//   - CanonicalizedSLSHeaders：所有 x-log-* 和 x-acs-* 头按字典序排序，
//     格式为 "lower-key:value\n"，多行拼接
//   - CanonicalizedResource：请求路径 + "?" + 查询参数按字典序排序的键值对
//
// 本函数假设调用方已经设置好 Date、x-log-apiversion、x-log-signaturemethod、
// x-log-bodyrawsize 等必选头。签名计算本身不涉及网络 IO，是纯函数。
func signRequest(req *http.Request, accessKeyID, accessKeySecret string) {
	// GET 请求没有 body，Content-MD5 和 Content-Type 一般为空。
	// 即使为空也要作为 StringToSign 的一部分，不能省略换行符。
	contentMD5 := req.Header.Get("Content-MD5")
	contentType := req.Header.Get("Content-Type")
	date := req.Header.Get("Date")

	canonHeaders := buildCanonicalHeaders(req.Header)
	canonResource := buildCanonicalResource(req.URL)

	// 严格按 SLS 规范拼接 StringToSign，顺序不能颠倒
	stringToSign := fmt.Sprintf("%s\n%s\n%s\n%s\n%s%s",
		req.Method, contentMD5, contentType, date, canonHeaders, canonResource)

	// HMAC-SHA1 计算并 base64 编码
	// #nosec G401 -- SLS API v1 协议强制要求使用 HMAC-SHA1，非自由选择
	mac := hmac.New(sha1.New, []byte(accessKeySecret))
	mac.Write([]byte(stringToSign))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	// 设置 Authorization 头：LOG {AccessKeyID}:{Signature}
	req.Header.Set("Authorization", fmt.Sprintf("LOG %s:%s", accessKeyID, signature))
}

// buildCanonicalHeaders 从 HTTP 头集合中提取所有 x-log-* 和 x-acs-* 头，
// 按 SLS 签名规范生成规范化字符串：
//
//	key1:value1\n
//	key2:value2\n
//	...
//
// 规则：
//   - 只保留 x-log- 和 x-acs- 前缀的头（其他头不参与签名）
//   - key 转换为小写
//   - value 去除首尾空白字符
//   - 按 key 字典序排序
//   - 多行之间用 \n 分隔，最后一行末尾也有 \n（空集合时返回空字符串）
//
// 注意：当同一个 header 有多个值时，本实现只取第一个值。SLS SDK 实际使用
// 中所有签名相关的头都是单值的，这个行为与官方实现一致。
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

// buildCanonicalResource 生成 SLS 签名所需的规范化资源字符串：
//
//	{path}?{sorted key=value pairs}
//
// 例如：/logstores/mystore?from=100&query=*&to=200&type=log
//
// 规则：
//   - path 保持原样（大小写敏感）
//   - 查询参数按 key 字典序排序
//   - 查询参数值使用解码后的原始值（url.Values.Get 已自动解码）
//   - 如果没有查询参数，只返回 path
func buildCanonicalResource(u *url.URL) string {
	path := u.Path
	if u.RawQuery == "" {
		return path
	}

	// 先把查询参数解析为 url.Values，再按 key 排序
	params := u.Query()
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	// 拼接 key=value 对，多个参数用 & 连接
	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, k+"="+params.Get(k))
	}
	return path + "?" + strings.Join(pairs, "&")
}
