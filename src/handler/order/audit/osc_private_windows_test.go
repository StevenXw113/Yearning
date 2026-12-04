package audit

import (
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestOSCWindowsCredentialsDACL(t *testing.T) {
	path, cleanup, err := createGhostConfig("tester", "canary")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	for _, target := range []string{filepath.Dir(path), path} {
		sd, err := windows.GetNamedSecurityInfo(target, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		text := sd.String()
		if strings.Contains(text, ";;;WD)") || strings.Contains(text, ";;;BU)") || strings.Contains(text, ";;;AU)") || strings.Contains(text, ";;;BA)") {
			t.Fatal("credential DACL grants a broad user group")
		}
		if strings.Count(text, "(A;") != 2 {
			t.Fatal("credential DACL must contain only current user and SYSTEM")
		}
		if target == filepath.Dir(path) {
			control, _, err := sd.Control()
			if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
				t.Fatal("credential directory inherits parent ACL")
			}
		}
	}
}
