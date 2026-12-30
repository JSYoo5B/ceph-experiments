package role_list_loops_over_100_roles_test

import (
	_ "embed"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	// fewRoles fit into one page of 100 roles, and allRoles need two.
	fewRoles = 50
	allRoles = 150
	// maxPrinted stops a listing that repeats itself.
	maxPrinted = 1000

	trustPolicy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["arn:aws:iam:::user/nobody"]},"Action":["sts:AssumeRole"]}]}`
)

// listRoles runs "radosgw-admin role list" within bounds and counts the roles.
//
//go:embed list_roles.py
var listRoles string

// TestRoleList reports whether "radosgw-admin role list" repeats roles without
// an end when they need more than one page.
func TestRoleList(t *testing.T) {
	// Given a zone with 50 roles, which the command lists completely.
	lab := harness.Start(t)
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "caps", "add", "--access-key", lab.S3.AccessKey, "--caps", "roles=*")
	createRoles(t, lab, 0, fewRoles)
	if got := list(t, lab); !got.complete(fewRoles) {
		t.Fatalf("control not established: %d roles are listed as %+v", fewRoles, got)
	}

	// When the zone has 150 roles.
	createRoles(t, lab, fewRoles, allRoles)
	got := list(t, lab)

	// Then an affected version repeats roles until it is stopped, and one
	// without the defect prints each role once and exits.
	lab.Report(judge(got))
}

// createRoles creates the roles from number first up to and without number end.
func createRoles(t *testing.T, lab *harness.Lab, first, end int) {
	t.Helper()
	for i := first; i < end; i++ {
		query := url.Values{
			"Action":                   {"CreateRole"},
			"RoleName":                 {fmt.Sprintf("tc-role-%03d", i)},
			"AssumeRolePolicyDocument": {trustPolicy},
		}
		harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "iam", http.MethodPost, "/?"+query.Encode(), nil, nil), http.StatusOK)
	}
}

// list lists the roles of the zone for at most one minute.
func list(t *testing.T, lab *harness.Lab) listing {
	t.Helper()
	got := harness.Decode[listing](t, lab.Python(listRoles, strconv.Itoa(maxPrinted), "60"))
	t.Logf("role list: %+v", got)
	return got
}
