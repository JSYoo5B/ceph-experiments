package mirror_blockdiff_empty_versions

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestMirrorOfFileEmptyInTwoSnapshots mirrors a snapshot in which the first object of a file
// is empty, as it was in the snapshot before.
func TestMirrorOfFileEmptyInTwoSnapshots(t *testing.T) {
	// Given a mirror of /probe, whose files f and g have 1 MiB each in the snapshot s1.
	lab := harness.Start(t)
	source, destination := siteOf(lab, "source"), siteOf(lab, "destination")
	source.askForBlocksOfSmallFiles()
	source.writeFile("/probe/f", "f", 1<<20)
	source.writeFile("/probe/g", "g", 1<<20)
	s1 := source.takeSnapshot("s1")
	mirror := startMirror(lab, source, destination)
	mirror.requireArrived(s1)

	// The MDS survives the requests for the blocks that have changed in s2. The first
	// object of f is empty then, but has data in s1, and that of g has data in both.
	process, requests := source.requireLiveMDS(), source.countBlockdiffRequests()
	source.truncateAndExtend("/probe/f", 4096)
	source.writeFile("/probe/g", "2", 64<<10)
	s2 := source.takeSnapshot("s2")
	mirror.requireArrived(s2)
	source.requireFirstObject(s2.Files["f"], s1, hasData, isEmpty)
	source.requireFirstObject(s2.Files["g"], s1, hasData, hasData)
	source.requireMoreRequests(requests)
	source.requireSameMDS(process)

	// When only f changes for s3, and its first object is empty again. The byte in between
	// makes the OSD keep the empty object of s2 as a version of its own. Then the mirror,
	// which was stopped meanwhile, asks for the blocks that have changed since s2.
	mirror.stop()
	source.writeFile("/probe/f", "x", 1)
	source.truncateAndExtend("/probe/f", 4096)
	s3 := source.takeSnapshot("s3")
	requireOnlyChangeOfF(t, s2, s3)
	source.waitFirstObjectEmpty(s3.Files["f"], s2)
	requests = source.countBlockdiffRequests()
	source.requireSameMDS(process)
	mirror.start()
	reported := mirror.waitSyncedOrMDSStopped(s3)

	// Then the MDS answers and s3 arrives. The defect is reproduced if the MDS aborts,
	// because it adds an interval without a length for the two empty versions.
	after := source.readMDS()
	switch {
	case after.failedAfter(process) && source.logHasAbort():
		lab.Reproduced("the source MDS aborts on the request for the changed blocks of an object that is empty in both snapshots")
	case after == process && source.countBlockdiffRequests() > requests && reported && destination.has(s3):
		lab.NotReproduced()
	default:
		t.Fatalf("the MDS neither aborted in the aggregation of the versions nor answered a request and let s3 arrive: %s, then %s; the mirror reported s3: %t", process, after, reported)
	}
}
