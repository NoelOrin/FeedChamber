package pkg

// Truncate 把字符串截到 n 字节以内，超出时补省略号。
//
// 用于把外部服务的原始响应塞进错误信息：既要保留可诊断的片段，又不能让
// 一条错误信息把日志撑爆。
func Truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
