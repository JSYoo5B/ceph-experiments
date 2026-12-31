package synced_access_keys_become_inactive

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestReplicatedKey uses the access key of a user that a zone has replicated from a Reef
// master.
func TestReplicatedKey(t *testing.T) {
	// Given a user of a Reef master that another Reef zone, the witness, and the zone under
	// test have replicated. The user can use both Reef zones.
	lab := harness.Start(t)
	zones := startZones(lab)
	key := createUser(lab, zones["master"], "tc-synced")
	waitUser(lab, zones["witness"], "tc-synced", key)
	replicated := waitUser(lab, zones["secondary"], "tc-synced", key)
	requireStatus(t, listBuckets(lab, zones["master"], key), http.StatusOK)
	requireStatus(t, listBuckets(lab, zones["witness"], key), http.StatusOK)

	// When the user sends a request to the zone under test.
	status := listBuckets(lab, zones["secondary"], key)

	// Then the zone accepts it. The defect is reproduced if the zone has stored the key as
	// inactive and refuses it.
	switch {
	case replicated.inactive() && status == http.StatusForbidden:
		lab.Reproduced("the zone has disabled the key of a replicated user")
	case !replicated.inactive() && status == http.StatusOK:
		lab.NotReproduced()
	default:
		t.Fatalf("the key is inactive in the zone: %t, but a request has the status %d", replicated.inactive(), status)
	}
}
