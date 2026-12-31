package same_named_subvolumes_share_namespace

import (
	"fmt"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestSameNamedSubvolumes reads the data of an isolated subvolume with the client of another
// one, which has the same name in another group.
func TestSameNamedSubvolumes(t *testing.T) {
	// Given two groups. Each has an isolated subvolume called "shared-name" with a file,
	// and a client that may read this subvolume.
	lab := harness.Start(t)
	a := createIsolatedSubvolume(lab, "group-a", "shared-name")
	b := createIsolatedSubvolume(lab, "group-b", "shared-name")
	requireSamePool(t, a, b)
	clientA, clientB := startReader(lab, a), startReader(lab, b)
	requireReadsOwnFile(lab, clientA, a)
	requireReadsOwnFile(lab, clientB, b)

	// When each client reads the RADOS object with the file of the other subvolume.
	gotA := readObject(lab, clientA, b)
	gotB := readObject(lab, clientB, a)

	// Then the OSD refuses that, because each subvolume has a RADOS namespace of its own.
	// The defect is reproduced if they share one, and the clients get the data.
	switch {
	case a.namespace == b.namespace && gotA == b.content && gotB == a.content:
		lab.Reproduced(fmt.Sprintf("both subvolumes use the RADOS namespace %q, and each client reads the file of the other", a.namespace))
	case a.namespace != b.namespace && gotA == refused && gotB == refused:
		lab.NotReproduced()
	default:
		t.Fatalf("the namespaces %q and %q do not fit what the clients got: %q and %q", a.namespace, b.namespace, gotA, gotB)
	}
}
