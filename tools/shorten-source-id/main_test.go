package main

import (
	"testing"
)

func TestIsUUID(t *testing.T) {
	cases := map[string]bool{
		"a3c8542f-e229-4128-8b78-61fe6b349412": true,
		"Rr6e":                                 false,
		"":                                     false,
		"12345678-1234-1234-1234-123456789012": true,
		"rR6e-1234":                            false,
	}
	for in, want := range cases {
		if got := isUUID(in); got != want {
			t.Errorf("isUUID(%q) = %v，期望 %v", in, got, want)
		}
	}
}
