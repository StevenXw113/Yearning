package assistant

import (
	"strings"

	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/vars"
)

type citation struct {
	Title   string `json:"title"`
	Path    string `json:"path"`
	Version string `json:"version"`
}
type turnResult struct {
	Answer     string     `json:"answer"`
	NeedsInput []string   `json:"needs_input,omitempty"`
	Citations  []citation `json:"citations,omitempty"`
	Warnings   []string   `json:"warnings,omitempty"`
	DraftID    string     `json:"draft_id,omitempty"`
	Operation  string     `json:"operation,omitempty"`
}

func platformHelp(user, message string) (turnResult, error) {
	type article struct {
		title, path, body string
		words             []string
		admin             bool
	}
	articles := []article{
		{"查询和导出权限", "/apply/query", "1. 在查询申请中选择数据源及申请期限，填写用途。\n2. 按页面选项申请导出能力；查询权限不等于导出权限。\n3. 提交后由现有查询审批流程授权；审批完成后在查询工作台使用。", []string{"查询权限", "只读", "导出", "查询申请", "query"}, false},
		{"提交和处理变更工单", "/apply/order", "1. 选择有权限的数据源及数据库，填写 SQL 和变更说明。\n2. 示例 SQL 应勾选需要 DBA 补充，真实 SQL 经修订后重新审批。\n3. 助手提交的工单固定人工执行，生成结果不代表审批通过。\n4. 当前版本不能仅凭 2001 或 2008 推断原因，请补充页面错误说明；勿粘贴密码或连接串。", []string{"2001", "2008", "工单", "报错", "审批", "修订", "提交", "失败"}, false},
		{"AI Provider 双轨配置", "/admin/review-engine/providers", "1. 创建 OpenAI 兼容 Provider，填写端点、模型和优先级。\n2. 公网选择 default 且必须 HTTPS；可信内网 vLLM/Ollama 显式选择 san。\n3. 模型名称不会授予明文发送权限；san 端点必须通过实际连接地址校验。\n4. 为每个 Provider 配置计价；备用 Provider 每次独立构建隐私载荷。", []string{"provider", "vllm", "ollama", "san", "模型", "配置ai"}, true},
		{"AI 预算管理", "/admin/review-engine/ai-budget", "1. 选择预算币种、日上限和时区。\n2. 设置告警阈值，查看已结算、预留和待核算金额。\n3. 开启强制阻断前确认影响范围。额度不足会停止新的模型调用，已有工单继续人工审批和执行。", []string{"预算", "计价", "2010", "token"}, true},
		{"数据库 AI 助手使用", "/assistant", "1. 选择平台咨询、SQL 生成或 SQL 优化。\n2. SQL 任务选择授权数据源、数据库和表；描述需求并补充必填值或筛选条件。\n3. 核对 SQL 草稿；变更 SQL 可确认提交现有工单。\n4. 助手不执行业务 SQL，不自动运行 EXPLAIN。/clear 清空后续上下文，删除会话才清除历史。", []string{"助手", "yearning", "生成sql", "优化sql", "怎么用", "使用", "clear"}, false},
	}
	lower := strings.ToLower(message)
	for _, a := range articles {
		match := false
		for _, w := range a.words {
			if strings.Contains(lower, w) {
				match = true
				break
			}
		}
		if !match {
			continue
		}
		if a.admin && !permission.IsSuperUser(user) {
			continue
		}
		return turnResult{Answer: a.body, Citations: []citation{{Title: a.title, Path: a.path, Version: vars.Version}}}, nil
	}
	return turnResult{}, fail(6001)
}
