package sync_pipe_priority_ignored

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func TestPipePriorityOnBridgeNetwork(t *testing.T) { testPipePriority(t, "bridge") }
func TestPipePriorityOnHostNetwork(t *testing.T)   { testPipePriority(t, "host") }

// testPipePriority replicates objects that two pipes with the same prefix select.
func testPipePriority(t *testing.T, network string) {
	// Given two pipes for the prefix published/ that give their replicas different storage
	// classes. Both select blue objects, and only the one with the higher priority also
	// selects red ones.
	lab := harness.Start(t, harness.OnNetwork(network))
	s := newBucketSync(lab)
	s.createPipe(lab, pipe{id: "low", priority: 1, class: "STANDARD", colors: []string{"blue"}})
	s.createPipe(lab, pipe{id: "high", priority: 7, class: "STANDARD_IA", colors: []string{"red", "blue"}})
	s.waitForPolicy(lab)

	// When a blue and a red object are written, and also objects that no pipe selects.
	s.write(lab, "published/blue", "blue")
	s.write(lab, "published/red", "red")
	s.write(lab, "published/green", "green")
	s.write(lab, "published/untagged", "")
	s.write(lab, "private/blue", "blue")
	blue := s.waitForReplica(lab, "published/blue")
	red := s.waitForReplica(lab, "published/red")
	s.requireNoReplicas(lab, 35*time.Second, "published/green", "published/untagged", "private/blue")

	// The low pipe works too: it decides once the high one is gone.
	s.removePipe(lab, "high")
	s.waitForPolicy(lab)
	s.write(lab, "published/blue-without-high", "blue")
	requireClass(t, s.waitForReplica(lab, "published/blue-without-high"), "STANDARD")

	// Then the pipe with the higher priority has decided for both objects. The defect is
	// reproduced if the other one has: the blue object has its class, and the red one, which
	// it does not select, has no replica.
	switch {
	case blue == "STANDARD" && red == noReplica:
		lab.Reproduced("the pipe with the lower priority decides: blue has its class STANDARD, and red has no replica")
	case blue == "STANDARD_IA" && red == "STANDARD_IA":
		lab.NotReproduced()
	default:
		t.Fatalf("neither pipe has decided for both objects: blue has %q, and red has %q", blue, red)
	}
}
