package assistant

import "testing"

func TestPlatformHelpCitations(t *testing.T) {
	for _, tc := range []struct{ question, path string }{
		{"如何查看会话历史？", ""},
		{"助手报错 6007", ""},
		{"如何申请查询权限？", "/apply/list"},
		{"如何提交项目工单？", "/apply/batch"},
		{"工单执行失败后怎么处理？", "/server/order/common/list"},
	} {
		t.Run(tc.question, func(t *testing.T) {
			result, err := platformHelp("demo", tc.question)
			if err != nil || result.Answer == "" {
				t.Fatalf("missing answer: %v", err)
			}
			if tc.path == "" {
				if len(result.Citations) != 0 {
					t.Fatalf("unexpected self-link: %+v", result.Citations)
				}
				return
			}
			if len(result.Citations) != 1 || result.Citations[0].Path != tc.path {
				t.Fatalf("expected %s, got %+v", tc.path, result.Citations)
			}
		})
	}
}
