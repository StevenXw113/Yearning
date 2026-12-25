package permission

import "testing"

func TestFixedRoleCatalog(t *testing.T) {
	for _, r := range []string{"tester", "developer", "approver", "auditor", "system_admin"} {
		if !ValidRole(r) {
			t.Errorf("missing %s", r)
		}
	}
	for _, r := range []string{"", "operations", "reader", "architect", "export", "admin", "SYSTEM_ADMIN", "custom"} {
		if ValidRole(r) {
			t.Errorf("accepted %s", r)
		}
	}
	if roles := DefaultRoles(); len(roles) != 1 || roles[0] != Tester {
		t.Fatal("only tester is implicit")
	}
}
