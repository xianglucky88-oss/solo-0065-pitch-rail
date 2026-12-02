package workbench

// Request 与 Result 是 HTTP /api/run 请求/响应在进程内的等价类型，
// 供 cmd/proofcheck 等本地工具与外部 Go 调用方使用。
type Request = request
type Result = result

// Run 在进程内执行与 POST /api/run 完全相同的分析流水线。
func Run(r Request) (Result, error) {
	return run(r)
}
