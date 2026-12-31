package role_delete_not_replicated

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestRoleDelete deletes a role in one zone and assumes it in the other one.
func TestRoleDelete(t *testing.T) {
	// Given a role that was created in the first zone. The second zone returns it too, and a
	// user can assume it there.
	lab := harness.Start(t)
	first, second := lab.S3Client(lab.Zone("first").Gateway), lab.S3Client(lab.Zone("second").Gateway)
	manager := createUser(lab, "tc-manager", "--caps", "roles=*")
	caller := createUser(lab, "tc-caller")
	createRole(lab, as(first, manager), "tc-role")
	waitForRole(lab, as(second, manager), "tc-role")
	waitUntilAssumed(lab, as(second, caller), "tc-role")

	// When the role is deleted in the first zone. The second zone has seen this change once it
	// has a role that was created later and has caught up.
	deleteRole(lab, as(first, manager), "tc-role")
	createRole(lab, as(first, manager), "tc-later")
	waitForRole(lab, as(second, manager), "tc-later")
	waitSynced(lab)

	// Then neither zone knows the role. The defect is reproduced if the second one still returns
	// it after another minute and gives out credentials for it.
	requireNoRole(t, getRole(lab, as(first, manager), "tc-role"))
	get := poll(func() answer { return getRole(lab, as(second, manager), "tc-role") }, http.StatusNotFound, time.Minute)
	assume := assumeRole(lab, as(second, caller), "tc-role")
	switch {
	case get.Status == http.StatusOK && assume.Status == http.StatusOK:
		lab.Reproduced("the second zone returns the deleted role and gives out credentials for it")
	case get.Status == http.StatusNotFound && assume.Status >= 400 && assume.Status < 500:
		lab.NotReproduced()
	default:
		t.Fatalf("the second zone neither has the role nor refuses it: GetRole %+v, AssumeRole %+v", get, assume)
	}
}
