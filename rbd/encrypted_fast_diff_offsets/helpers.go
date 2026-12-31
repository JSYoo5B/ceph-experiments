package encrypted_fast_diff_offsets

import (
	_ "embed"
	"path"
	"slices"
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	pool       = "tc-diff"
	passphrase = "temporary-fixture-key"
)

// diffProgram uses librbd, because the rbd command cannot load the encryption of an image
// for a diff.
//
//go:embed write_and_diff_image.py
var diffProgram string

// extent is an offset and a length.
type extent [2]int64

// diff has the size that a client sees, and the extents with data that a diff
// reports without and with whole_object. FastDiff tells whether the image has the feature
// and its object map was valid after the diff. Without that a diff takes another path, which
// reports the right whole objects on every version.
type diff struct {
	Size           int64
	Parts, Objects []extent
	FastDiff       bool `json:"fast_diff"`
}

func imageOfCase(lab *harness.Lab) string { return pool + "/" + path.Base(lab.T.Name()) }

func formatLUKS1(lab *harness.Lab, image string) {
	lab.T.Helper()
	lab.Exec("sh", "-ec", `printf %s "$1" >/tmp/key && exec rbd encryption format --cipher-alg aes-256 "$0" luks1 /tmp/key`, image, passphrase)
}

func writeAndDiff(lab *harness.Lab, image string, encrypted bool, offsets ...int) diff {
	lab.T.Helper()
	key := ""
	if encrypted {
		key = passphrase
	}
	args := []string{image, key}
	for _, offset := range offsets {
		args = append(args, strconv.Itoa(offset))
	}
	got := harness.Decode[diff](lab.T, lab.Python(diffProgram, args...))
	lab.T.Logf("%s: %+v", image, got)
	return got
}

func requireFastDiff(t *testing.T, d diff) {
	t.Helper()
	if !d.FastDiff {
		t.Fatalf("condition not established: the image has no valid fast diff: %+v", d)
	}
}

func requireExtents(t *testing.T, got []extent, want ...extent) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("control not established: the diff has %v, want %v", got, want)
	}
}

// requireWholeObjects requires a header that shifts the data by at least one object.
func requireWholeObjects(t *testing.T, header int64) {
	t.Helper()
	if header < 4*mib {
		t.Fatalf("condition not established: the header of the encrypted image has %d bytes", header)
	}
}
