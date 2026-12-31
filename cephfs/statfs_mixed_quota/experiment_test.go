package statfs_mixed_quota

import (
	"fmt"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type quotaCase struct {
	quotas quotas
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestStatfsWithQuotas asks for the capacity of a directory with a byte quota on itself or
// on its parent.
func TestStatfsWithQuotas(t *testing.T) {
	// The cases share the cluster: each has its own directories and clients, and none
	// changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]quotaCase{
		"byte quota on the directory": {
			quotas:               quotas{Bytes: byteQuota},
			reproducesOnAffected: false,
		},
		"byte and file quota on the directory": {
			quotas:               quotas{Bytes: byteQuota, Files: fileQuota},
			reproducesOnAffected: false,
		},
		"byte quota on the parent": {
			quotas:               quotas{ParentBytes: byteQuota},
			reproducesOnAffected: false,
		},
		"byte quota on the parent and file quota on the directory": {
			quotas:               quotas{ParentBytes: byteQuota, Files: fileQuota},
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testStatfs(lab.In(t), c) })
	}
}

func testStatfs(lab *harness.Lab, c quotaCase) {
	// Given a directory and its parent with the quotas and a file of 4 MiB in each.
	preparer := makeDirectories(lab, c.quotas)

	// When another client calls statfs at the directory.
	got := observe(lab, c.quotas)
	requireConditions(lab.T, got, c.quotas, preparer)

	// Then it reports what is left of the byte quota. The defect is reproduced if it
	// reports the whole data pool instead, as a directory without any quota does.
	want := c.quotas.capacity()
	if !c.reproducesOnAffected {
		requireCapacity(lab.T, got.Directory.Capacity, want)
		return
	}
	switch reported := got.Directory.Capacity; {
	case reported.Blocks == got.Unlimited.Capacity.Blocks:
		lab.Reproduced(fmt.Sprintf("statfs reports the %d blocks of the data pool instead of the %d of the byte quota", reported.Blocks, want.Blocks))
	case reported == want:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("statfs reports neither the data pool nor the byte quota: %+v, want %+v", reported, want)
	}
}
