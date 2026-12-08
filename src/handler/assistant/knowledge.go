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
		{"平台用户管理", "/manager/user", "1. 使用管理员账号打开「管理 → 用户」。\n2. 在注册表单中填写用户名、密码、确认密码、姓名、部门和邮箱，按页面校验要求提交注册。请勿在助手对话中发送密码。\n3. 注册成功后，在右侧用户列表中找到该用户，为其配置所需权限组。\n4. 核对权限组允许访问的数据源、查询及变更流程，按实际职责分配权限。", []string{"创建用户", "新建用户", "添加用户", "新增用户", "注册用户", "平台用户", "用户管理", "用户账号"}, true},
		{"审批流程管理", "/manager/flow", "1. 使用管理员账号打开「管理 → 流程」，新建流程或点击已有流程的详情。\n2. 填写流程名称，按需添加审批步骤，选择步骤类型和处理人；已有步骤可编辑处理人、删除或调整顺序。\n3. 最后一步必须是执行步骤，执行步骤只能有一个；确认审批及执行人员后保存。\n4. 到数据源配置中核对绑定的流程。后续工单仍需经过现有审批与人工执行门禁。", []string{"修改流程", "配置流程", "创建流程", "新建流程", "添加流程", "编辑流程", "流程管理", "审批流程", "审核流程", "审批人", "审核人", "执行人"}, true},
		{"数据源配置", "/manager/db", "1. 使用管理员账号打开「管理 → 数据源」，新建数据源。\n2. 选择环境、数据库引擎及用途，填写名称、连接地址和端口；按引擎要求填写数据库、TLS、认证库或 Redis 连接模式。\n3. 在数据源表单中填写数据库用户名和密码，选择审批流程与负责人。请勿在助手对话中发送密码或含凭据的连接串。\n4. 点击测试连接，通过后保存；若失败，检查地址、端口、网络连通性及数据库认证配置。\n5. 保存后检查权限组中的数据源和流程授权范围，避免授予无关用户访问权限。", []string{"添加数据源", "新增数据源", "新建数据源", "创建数据源", "配置数据源", "数据源配置", "数据源管理", "数据源", "数据库连接", "连接数据库"}, true},
		{"查询和导出权限", "/apply/query", "1. 在查询申请中选择数据源及申请期限，填写用途。\n2. 按页面选项申请导出能力；查询权限不等于导出权限。\n3. 提交后由现有查询审批流程授权；审批完成后在查询工作台使用。", []string{"查询权限", "只读", "导出", "查询申请", "query"}, false},
		{"提交和处理变更工单", "/apply/order", "1. 选择有权限的数据源及数据库，填写 SQL 和变更说明。\n2. 示例 SQL 应勾选需要 DBA 补充，真实 SQL 经修订后重新审批。\n3. 助手提交的工单固定人工执行，生成结果不代表审批通过。\n4. 当前版本不能仅凭 2001 或 2008 推断原因，请补充页面错误说明；勿粘贴密码或连接串。", []string{"2001", "2008", "工单", "报错", "审批", "修订", "提交", "失败"}, false},
		{"AI Provider 双轨配置", "/admin/review-engine/providers", "1. 创建 OpenAI 兼容 Provider，填写端点、模型和优先级。\n2. 公网选择 default 且必须 HTTPS；可信内网 vLLM/Ollama 显式选择 san。\n3. 模型名称不会授予明文发送权限；san 端点必须通过实际连接地址校验。\n4. 为每个 Provider 配置计价；备用 Provider 每次独立构建隐私载荷。", []string{"provider", "vllm", "ollama", "san", "模型", "配置ai"}, true},
		{"AI 预算管理", "/admin/review-engine/ai-budget", "1. 选择预算币种、日上限和时区。\n2. 设置告警阈值，查看已结算、预留和待核算金额。\n3. 开启强制阻断前确认影响范围。额度不足会停止新的模型调用，已有工单继续人工审批和执行。", []string{"预算", "计价", "2010", "token"}, true},
		{"数据库 AI 助手使用", "/assistant", "1. 选择平台咨询、SQL 生成或 SQL 优化。\n2. SQL 任务选择授权数据源、数据库和表；描述需求并补充必填值或筛选条件。\n3. 核对 SQL 草稿；变更 SQL 可确认提交现有工单。\n4. 助手不执行业务 SQL，不自动运行 EXPLAIN。/clear 清空后续上下文，删除会话才清除历史。", []string{"助手", "yearning", "生成sql", "优化sql", "怎么用", "使用", "clear"}, false},
	}
	lower := strings.ToLower(message)
	best, bestLength := -1, 0
	for i, a := range articles {
		for _, w := range a.words {
			if strings.Contains(lower, w) && len([]rune(w)) > bestLength {
				best, bestLength = i, len([]rune(w))
			}
		}
	}
	if best < 0 {
		return turnResult{}, fail(6001)
	}
	a := articles[best]
	if a.admin && !permission.IsSuperUser(user) {
		return turnResult{Answer: "该操作需要平台管理员处理。请联系管理员，并说明需要完成的平台配置；当前账号不会显示后台配置指南和入口。"}, nil
	}
	return turnResult{Answer: a.body, Citations: []citation{{Title: a.title, Path: a.path, Version: vars.Version}}}, nil
}
