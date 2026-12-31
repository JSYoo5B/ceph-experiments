package python_encryption_load2_rejects_text

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	pool = "tc-pool"
	// data is at the start of the first image, and so of its clones.
	data = "written to the first image"
)

// writeProgram uses librbd, because the rbd command cannot write with the encryption of an
// image.
//
//go:embed write_encrypted_image.py
var writeProgram string

//go:embed open_encrypted_image.py
var openProgram string

func createEncryptedImage(lab *harness.Lab, image, passphrase string) {
	lab.T.Helper()
	lab.Exec("rbd", "create", pool+"/"+image, "--size", "64M", "--image-feature", "layering")
	formatLUKS2(lab, image, passphrase)
	lab.Python(writeProgram, pool, image, passphrase, data)
}

func createEncryptedClone(lab *harness.Lab, parent, clone, passphrase string) {
	lab.T.Helper()
	snapshot := pool + "/" + parent + "@snap"
	lab.Exec("rbd", "snap", "create", "--no-progress", snapshot)
	lab.Exec("rbd", "snap", "protect", snapshot)
	lab.Exec("rbd", "clone", snapshot, pool+"/"+clone, "--image-feature", "layering")
	formatLUKS2(lab, clone, passphrase)
}

func formatLUKS2(lab *harness.Lab, image, passphrase string) {
	lab.T.Helper()
	lab.Exec("sh", "-ec", `printf %s "$1" >/tmp/key && exec rbd encryption format --cipher-alg aes-256 "$0" luks2 /tmp/key`, pool+"/"+image, passphrase)
}

// openImage opens the image with this function of the binding, and the passphrases as "text"
// or as "bytes". It returns "opened" if the image then has the data, "refused" if the
// passphrases are wrong for librbd, or "wrong data".
func openImage(lab *harness.Lab, function, passedAs, image string, passphrases ...string) string {
	lab.T.Helper()
	got := lab.Python(openProgram, append([]string{pool, image, data, function, passedAs}, passphrases...)...)
	lab.T.Logf("%s of %s with %d passphrases as %s: %s", function, image, len(passphrases), passedAs, got)
	return got
}

func requireOpened(t *testing.T, got string) {
	t.Helper()
	if got != "opened" {
		t.Fatalf("control not established: right passphrases: %q", got)
	}
}

func requireRefused(t *testing.T, got string) {
	t.Helper()
	if got != "refused" {
		t.Fatalf("control not established: a wrong passphrase: %q", got)
	}
}
