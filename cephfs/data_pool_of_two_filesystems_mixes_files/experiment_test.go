package data_pool_of_two_filesystems_mixes_files

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type poolCase struct {
	// shared adds the data pool of fs-b to fs-a. Otherwise fs-a gets a new pool.
	shared bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestAddDataPool adds a pool to a filesystem and writes a file to it.
func TestAddDataPool(t *testing.T) {
	for name, c := range map[string]poolCase{
		"a new pool": {
			shared:               false,
			reproducesOnAffected: false,
		},
		"the data pool of another filesystem": {
			shared:               true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testAddDataPool(t, c) })
	}
}

func testAddDataPool(t *testing.T, c poolCase) {
	// Given two filesystems. Each one numbers its files on its own, from the same number.
	lab := harness.Start(t)
	pool := startFilesystem(lab, "fs-b")
	if !c.shared {
		pool = "new-pool"
		lab.Exec("ceph", "osd", "pool", "create", pool, "8")
	}

	// When the pool is added to fs-a, and a file of fs-a in this pool and one of fs-b with
	// the same number get different contents.
	added := addDataPool(lab, "fs-a", pool)
	if !added {
		// Then the monitors refuse a pool that belongs to another filesystem.
		if !c.shared {
			t.Fatal("control not established: a new pool is refused")
		}
		lab.NotReproduced()
		return
	}
	setPool(lab, "fs-a", "/directory", pool)
	fileA, fileB := createFilesWithEqualNumbers(lab, "fs-a", "/directory", "fs-b")
	writeFile(lab, "fs-a", fileA, "content of A")
	writeFile(lab, "fs-b", fileB, "content of B")

	// Then both files have their contents. The defect is reproduced if the file of fs-a has
	// that of fs-b, because both have the same object.
	gotA, gotB := readFile(lab, "fs-a", fileA), readFile(lab, "fs-b", fileB)
	switch {
	case c.shared && gotA == "content of B" && gotB == "content of B":
		lab.Reproduced("a file of one filesystem has the content of a file of another one")
	case !c.shared && gotA == "content of A" && gotB == "content of B":
	default:
		t.Fatalf("the files have the contents %q and %q", gotA, gotB)
	}
}
