package sync_user_mode_ignores_read_permission

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func TestUserModePipeOnBridgeNetwork(t *testing.T) { testUserModePipe(t, "bridge") }
func TestUserModePipeOnHostNetwork(t *testing.T)   { testUserModePipe(t, "host") }

// testUserModePipe replicates an object that the user of the pipe may not read.
func testUserModePipe(t *testing.T, network string) {
	// Given a realm that permits replication, a bucket of user A at the source, a bucket of
	// user B at the destination, and a pipe between them that acts as B. A has two objects,
	// and B may read only one.
	lab := harness.Start(t, harness.OnNetwork(network))
	allowSync(lab)
	a, b := createUser(lab, "user-a"), createUser(lab, "user-b")
	createBucket(lab, a, input)
	createBucket(lab, b, output)
	pipe := createPipeActingAs(lab, b)
	writeObject(lab, a, "readable", readableBy(a, b))
	writeObject(lab, a, "denied", notReadableBy(a, b))
	requireRead(lab, b, "readable", http.StatusOK)
	requireRead(lab, b, "denied", http.StatusForbidden)

	// When the pipe has processed both objects. Only then A lets B read the other one, too.
	waitForReplica(lab, b, "readable")
	replicatedBefore := replicaAppears(lab, b, "denied", pipe, 35*time.Second)
	changePermission(lab, a, "denied", readableBy(a, b))
	requireRead(lab, b, "denied", http.StatusOK)
	waitForReplica(lab, b, "denied")

	// Then the object that B could not read is replicated after the change. The defect is
	// reproduced if it was replicated before.
	if replicatedBefore {
		lab.Reproduced("an object that the source denies the pipe's user replicated")
	} else {
		lab.NotReproduced()
	}
}
