package role_list_loops_over_100_roles

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestRoleList lists the roles of a zone that need more than one page of 100 roles.
func TestRoleList(t *testing.T) {
	// Given a zone with 50 roles, which "radosgw-admin role list" prints completely.
	lab := harness.Start(t)
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "caps", "add", "--access-key", lab.S3.AccessKey, "--caps", "roles=*")
	createRoles(lab, 0, 50)
	requireEachRoleOnce(t, listRoles(lab, 1000, time.Minute), 50)

	// When the zone has 150 roles. The listing is stopped after 1000 printed roles or a
	// minute.
	createRoles(lab, 50, 150)
	got := listRoles(lab, 1000, time.Minute)

	// Then it prints each role once. The defect is reproduced if it repeats roles until it is
	// stopped.
	switch {
	case !got.Ended && got.Printed >= 1000 && got.Distinct <= 150:
		lab.Reproduced("role list did not end and printed roles again and again")
	case got.eachOnce(150):
		lab.NotReproduced()
	default:
		t.Fatalf("the listing of 150 roles is neither complete nor endless: %+v", got)
	}
}
