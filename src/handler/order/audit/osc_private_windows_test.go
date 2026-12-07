package audit

import (
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestOSCWindowsCredentialsDACL(t *testing.T) {
	path, err := privateOSCDir()
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(path)
	for _, target := range []string{path} {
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
		if target == path {
			control, _, err := sd.Control()
			if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
				t.Fatal("credential directory inherits parent ACL")
			}
		}
	}
}
