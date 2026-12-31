package bypass_gc_removes_shared_copy_tail

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type removalCase struct {
	// name is the name of the source, and part of that of the bucket with its copy.
	name     string
	bypassGC bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestBypassGC removes a bucket with the copy of an object in another bucket.
func TestBypassGC(t *testing.T) {
	// The cases share the cluster: each has a source and a bucket with its copy, and none
	// changes the cluster.
	lab := harness.Start(t)
	lab.OwnBuckets(sources)
	for name, c := range map[string]removalCase{
		"through the garbage collection": {
			name: "collected", bypassGC: false,
			reproducesOnAffected: false,
		},
		"without the garbage collection": {
			name: "bypassed", bypassGC: true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testRemoval(lab.In(t), c) })
	}
}

func testRemoval(lab *harness.Lab, c removalCase) {
	// Given an object of 10 MiB that shares RADOS objects with its copy in another bucket,
	// and one without a copy.
	source, alone, copies := c.name, c.name+"-alone", "tc-"+c.name
	upload(lab, source)
	upload(lab, alone)
	createBucket(lab, copies)
	copyInto(lab, copies, source)
	requireComplete(lab.T, read(lab, source))
	shared := sharedObjects(lab, sources, copies)

	// When the bucket with the copy is removed.
	remove := []string{"bucket", "rm", "--bucket", copies, "--purge-objects"}
	if c.bypassGC {
		harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, append(remove, "--bypass-gc")...)
	} else {
		harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, remove...)
		harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "gc", "process", "--include-all")
	}

	// Then the source still has its data. The defect is reproduced if the shared RADOS
	// objects are gone, so that a read of the source stops. The gateway still returns the
	// object without a copy.
	got := read(lab, source)
	requireComplete(lab.T, read(lab, alone))
	left := existing(lab, shared)
	lab.T.Logf("the source: %+v; %d of %d shared RADOS objects are left", got, len(left), len(shared))
	if !c.reproducesOnAffected {
		requireComplete(lab.T, got)
		return
	}
	switch {
	case got == complete && len(left) == len(shared):
		lab.NotReproduced()
	case got.Head == http.StatusOK && got.Get == http.StatusOK && got.Right && got.Length < size && len(left) == 0:
		lab.Reproduced("the removal of a copy with --bypass-gc destroys the data of its source")
	default:
		lab.T.Fatalf("the source is neither complete nor lacks its shared data: %+v, %d of %d shared RADOS objects are left", got, len(left), len(shared))
	}
}
