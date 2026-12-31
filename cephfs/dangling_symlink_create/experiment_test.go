package dangling_symlink_create

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type nameCase struct {
	// atName is what already has the new name: "nothing", "file" or "symlink". A symlink
	// has the target, in which "%s" stands for its directory. The directory has the file
	// "kept" and the empty directory "there".
	atName, target string
	// want is what every operation has to do.
	want outcome
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestCreateAtName creates a directory, a symlink, a hard link and a file at a name that may
// already exist.
func TestCreateAtName(t *testing.T) {
	// The cases share the cluster: each has directories and clients of its own, and none
	// changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]nameCase{
		"nothing": {
			atName: "nothing", want: created,
			reproducesOnAffected: false,
		},
		"a file": {
			atName: "file", want: refused,
			reproducesOnAffected: false,
		},
		"a relative symlink to a file": {
			atName: "symlink", target: "kept", want: refused,
			reproducesOnAffected: false,
		},
		"an absolute symlink to a file": {
			atName: "symlink", target: "%s/kept", want: refused,
			reproducesOnAffected: false,
		},
		"a relative symlink to nothing": {
			atName: "symlink", target: "there/absent", want: refused,
			reproducesOnAffected: true,
		},
		"an absolute symlink to nothing": {
			atName: "symlink", target: "%s/there/absent", want: refused,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testCreateAtName(lab.In(t), c) })
	}
}

func testCreateAtName(lab *harness.Lab, c nameCase) {
	// Given a directory for each operation, with the file, the symlink or nothing at the
	// new name.
	operations := []string{"link", "mkdir", "mknod", "symlink"}
	makeDirectories(lab, c.atName, c.target, operations)

	// When a new client runs each operation at the name in its directory. The same client
	// has looked at the name and at the missing target right before.
	attempts := createAtName(lab, operations)
	requireAtName(lab, attempts, c.atName, c.target)
	outcomes := classify(lab, attempts, readDirectories(lab, operations))

	// Then the operation creates its entry at a free name and fails with EEXIST at any
	// other one. The defect is reproduced if it follows a dangling symlink and creates the
	// entry at the target of the symlink. One such operation is enough.
	if !c.reproducesOnAffected {
		requireOutcome(lab.T, outcomes, c.want, len(operations))
		return
	}
	switch {
	case len(outcomes[followed]) > 0 && len(outcomes[followed])+len(outcomes[refused]) == len(operations):
		lab.T.Logf("operations that follow the dangling symlink: %q", outcomes[followed])
		lab.Reproduced("at a dangling symlink, an operation creates its entry at the target instead of failing with EEXIST")
	case len(outcomes[refused]) == len(operations):
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the operations at a dangling symlink neither fail with EEXIST nor follow it: %q", outcomes)
	}
}
