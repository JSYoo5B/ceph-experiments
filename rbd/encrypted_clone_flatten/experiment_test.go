package encrypted_clone_flatten

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	parent    = pool + "/parent"
	inherited = pool + "/inherited"
	clone     = pool + "/clone"
	restored  = pool + "/restored"

	parentKey = "temporary-fixture-parent-key"
	cloneKey  = "temporary-fixture-child-key"
)

// TestEncryptedCloneFlatten observes which passphrase opens a LUKS2 clone with a passphrase
// of its own once it is flattened, and once it is restored from a backup.
func TestEncryptedCloneFlatten(t *testing.T) {
	// Given a LUKS2 image with 2 MiB of data and a protected snapshot. As the control, a clone
	// without a format of its own opens with the passphrase of its parent.
	lab := harness.Start(t)
	lab.Exec("rbd", "pool", "init", pool)
	original, patch := payload(2<<20), slices.Repeat([]byte("changed-child-data"), 4096)
	patched := append(slices.Clone(patch), original[len(patch):]...)
	lab.Exec("rbd", "create", parent, "--size", "64M", "--object-size", "1M", "--image-feature", "layering,exclusive-lock")
	format(lab, parent, parentKey)
	write(lab, parent, original, parentKey)
	lab.Exec("rbd", "snap", "create", "--no-progress", parent+"@baseline")
	lab.Exec("rbd", "snap", "protect", parent+"@baseline")
	lab.Exec("rbd", "clone", parent+"@baseline", inherited, "--object-size", "1M", "--image-feature", "layering,exclusive-lock")
	requireOpens(lab, inherited, original, parentKey)
	write(lab, inherited, patch, parentKey)
	requireOpens(lab, inherited, patched, parentKey)
	lab.Exec("rbd", "rm", "--no-progress", inherited)
	// The clone of the experiment has a passphrase of its own. It also needs the one of its
	// parent, because it reads data from there.
	lab.Exec("rbd", "clone", parent+"@baseline", clone, "--object-size", "1M", "--image-feature", "layering,exclusive-lock")
	format(lab, clone, cloneKey)
	requireRefused(lab, clone, cloneKey)
	requireOpens(lab, clone, original, cloneKey, parentKey)
	write(lab, clone, patch, cloneKey, parentKey)

	// When the clone is flattened with both passphrases, its parent is removed, and the clone
	// is restored from a backup under a new name.
	flatten(lab, clone, cloneKey, parentKey)
	requireOpens(lab, parent, original, parentKey)
	lab.Exec("rbd", "snap", "unprotect", parent+"@baseline")
	lab.Exec("rbd", "snap", "rm", "--no-progress", parent+"@baseline")
	lab.Exec("rbd", "rm", "--no-progress", parent)
	restoreFromBackup(lab, clone, restored)

	// Then both images have no parent, and only the passphrase of the clone opens them.
	for _, image := range []string{clone, restored} {
		requireNoParent(lab, image)
		requireOpens(lab, image, patched, cloneKey)
		requireRefused(lab, image, parentKey)
		requireEncrypted(lab, image, patched, cloneKey)
	}
	lab.Observe("key that opens a flattened clone", "its own only")
	lab.Observe("key that opens a restored clone", "its own only")
}
