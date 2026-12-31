package encrypted_migration_source_returns_ciphertext

import (
	"bytes"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	source = pool + "/source"
	target = pool + "/target"
)

// TestEncryptedMigration reads an encrypted image while it is migrated from a file.
func TestEncryptedMigration(t *testing.T) {
	// Given an image with LUKS1 encryption and a pattern at its start, and a file with the
	// encrypted bytes of the image.
	lab := harness.Start(t)
	lab.Exec("rbd", "create", source, "--size", "16M", "--image-feature", "layering")
	formatLUKS1(lab, source)
	pattern := bytes.Repeat(allBytes(), 4096)
	writeEncrypted(lab, source, pattern)
	requirePattern(t, readEncrypted(lab, source, len(pattern)), pattern)
	raw := exportRaw(lab, source, "/tmp/image.raw")
	requireEncrypted(t, raw, pattern)

	// When a new image is read with the encryption loaded, after its migration from the file
	// is prepared and before it is executed.
	lab.Exec("rbd", "migration", "prepare", "--import-only", "--source-spec", `{"type": "raw", "stream": {"type": "file", "file_path": "/tmp/image.raw"}}`,
		target, "--image-feature", "layering")
	got := readEncrypted(lab, target, len(pattern))

	// Then the read returns the pattern, as it does after the end of the migration. The defect
	// is reproduced if it returns bytes of the encrypted file.
	lab.Exec("rbd", "migration", "execute", "--no-progress", target)
	lab.Exec("rbd", "migration", "commit", "--no-progress", target)
	requirePattern(t, readEncrypted(lab, target, len(pattern)), pattern)
	switch {
	case slices.Max(got) > 0 && bytes.Contains(raw, got):
		lab.Reproduced("a read of an encrypted image during its migration returns encrypted bytes")
	case bytes.Equal(got, pattern):
		lab.NotReproduced()
	default:
		t.Fatalf("the read during the migration returned other data: %.32x", got)
	}
}
