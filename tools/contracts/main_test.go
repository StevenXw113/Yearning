package main

import (
	"os"
	"strings"
	"testing"
)

func TestBrowserContractIsCurrent(t *testing.T) {
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ReplaceAll(string(data), "\r\n", "\n") != generate() {
		t.Fatal("browser contract drift: run go generate ./tools/contracts")
	}
}
