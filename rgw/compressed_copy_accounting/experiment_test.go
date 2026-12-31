package compressed_copy_accounting

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type copyCase struct {
	// from and to are the storage classes of the source and of the copy. STANDARD
	// compresses with zlib, and COLD does not compress (setup.yaml).
	from, to string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestCopyBetweenStorageClasses copies an object within its storage class or to another one.
func TestCopyBetweenStorageClasses(t *testing.T) {
	// The cases share the cluster: each has its own two buckets with one object each, and
	// none changes the storage classes.
	lab := harness.Start(t)
	for name, c := range map[string]copyCase{
		"the copy stays compressed": {
			from: "STANDARD", to: "STANDARD",
			reproducesOnAffected: false,
		},
		"the copy stays uncompressed": {
			from: "COLD", to: "COLD",
			reproducesOnAffected: false,
		},
		"the copy is decompressed": {
			from: "STANDARD", to: "COLD",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testCopy(t, lab.In(t), c) })
	}
}

func testCopy(t *testing.T, lab *harness.Lab, c copyCase) {
	// Given 1 MiB of similar lines in the first storage class, which count with their full
	// size.
	data := compressibleData(1 << 20)
	source, destination := bucketNames(c)
	lab.OwnBuckets(source, destination)
	upload(lab, source, c.from, data)
	original := observe(lab, source)
	requireStored(t, original, c.from, data)
	requireCountedSize(t, original, len(data))

	// When the object is copied to the second storage class.
	copyObject(lab, source, destination, c.to)
	copied := observe(lab, destination)
	requireStored(t, copied, c.to, data)

	// Then the index, the listing and the statistics count the full size of the copy too. The
	// defect is reproduced if they count the compressed size of its source.
	if !c.reproducesOnAffected {
		requireCountedSize(t, copied, len(data))
		return
	}
	switch copied.Counted {
	case sameSizes(original.Raw):
		lab.Reproduced("index, listing and statistics count the compressed bytes of the source instead of the logical bytes")
	case sameSizes(uint64(len(data))):
		lab.NotReproduced()
	default:
		t.Fatalf("the copy counts neither with its logical size nor with the compressed one: %s", copied)
	}
}
