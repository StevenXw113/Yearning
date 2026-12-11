package api

import "testing"

func TestOSCOrderDigestBindsIdentityAndRevision(t *testing.T) {
	original := OSCOrderDigest("job", "source", "schema", "ALTER TABLE t ADD c int", 3)
	for _, changed := range []string{
		OSCOrderDigest("other", "source", "schema", "ALTER TABLE t ADD c int", 3),
		OSCOrderDigest("job", "other", "schema", "ALTER TABLE t ADD c int", 3),
		OSCOrderDigest("job", "source", "other", "ALTER TABLE t ADD c int", 3),
		OSCOrderDigest("job", "source", "schema", "ALTER TABLE t DROP c", 3),
		OSCOrderDigest("job", "source", "schema", "ALTER TABLE t ADD c int", 4),
	} {
		if changed == original {
			t.Fatal("different approved order shares result identity")
		}
	}
}
