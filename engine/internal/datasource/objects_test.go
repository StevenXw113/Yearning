package datasource

import (
	"fmt"
	"testing"
)

func TestObjectRowsBudget(t *testing.T) {
	for _, count := range []int{0, 499, 500, 501} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			rows := make([]map[string]any, count)
			for i := range rows {
				rows[i] = map[string]any{"field": i}
			}
			detail, err := objectRows(rows)
			if err != nil {
				t.Fatal(err)
			}
			if len(detail.Rows) != min(count, 500) || detail.More != (count > 500) {
				t.Fatalf("count=%d returned=%d more=%t", count, len(detail.Rows), detail.More)
			}
		})
	}
}
