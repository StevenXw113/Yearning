package audit

import (
	"Yearning-go/src/model"
	"testing"
)

func TestTestExemptionRecheckedBeforeExecution(t *testing.T) {
	order := &model.CoreSqlOrder{SQL: "UPDATE t SET x=1 WHERE id=2", Delay: "manual", ChangeReview: model.ChangeReview{TestExempt: true}}
	src := &model.CoreDataSource{EnvironmentTag: "test"}
	if err := validateExecutionSource(order, src); err != nil {
		t.Fatal(err)
	}
	order.Delay = "none"
	if err := validateExecutionSource(order, src); err != nil {
		t.Fatal(err)
	}
	src.EnvironmentTag = "production"
	if err := validateExecutionSource(order, src); err == nil {
		t.Fatal("stale test exemption allowed")
	}
}
