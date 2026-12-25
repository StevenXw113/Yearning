package personal

import (
	"errors"
	"strings"
	"testing"
)

func TestQueryAuditUnavailable(t *testing.T) {
	err := errors.New("engine down")

	note, blocked := queryAuditUnavailable(false, "规则集加载失败", err)
	if blocked != nil || !strings.Contains(note, "未做查询侧规则审核") {
		t.Fatalf("非生产环境应留痕放行: note=%q blocked=%v", note, blocked)
	}

	_, blocked = queryAuditUnavailable(true, "规则集加载失败", err)
	if blocked == nil || !strings.Contains(blocked.Error(), "已阻断查询") {
		t.Fatalf("生产环境应 fail-closed: %v", blocked)
	}

	if note, blocked = queryAuditUnavailable(true, "规则集加载失败", nil); blocked != nil || note != "" {
		t.Fatalf("无错误不应返回阻断: note=%q blocked=%v", note, blocked)
	}
}
