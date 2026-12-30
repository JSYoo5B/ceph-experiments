package encrypted_migration_source_returns_ciphertext_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

//go:embed migrate.py
var migrateProgram string

// TestEncryptedMigration reports whether a read of an encrypted image returns
// encrypted bytes while the image is migrated.
func TestEncryptedMigration(t *testing.T) {
	// Given a pool for an encrypted image and the image that it is migrated to.
	lab := harness.Start(t)

	// When a program loads the encryption and reads before, during and after the
	// migration.
	o := harness.Decode[observation](t, lab.Python(migrateProgram, "tc-migration"))
	t.Logf("%+v", o)

	// Then an affected version returns the encrypted bytes during the migration, and
	// a fixed one the data.
	lab.Report(judge(o))
}
