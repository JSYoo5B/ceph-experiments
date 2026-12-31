package role_list_loops_over_100_roles

import (
	_ "embed"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const trustPolicy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["arn:aws:iam:::user/nobody"]},"Action":["sts:AssumeRole"]}]}`

// listRolesProgram runs "radosgw-admin role list" within bounds and counts the roles.
//
//go:embed list_roles.py
var listRolesProgram string

// listing is what "radosgw-admin role list" printed until it ended or was stopped: all
// roles and how many of them differ.
type listing struct {
	Ended    bool `json:"ended"`
	Code     int  `json:"code"`
	Printed  int  `json:"printed"`
	Distinct int  `json:"distinct"`
}

// eachOnce reports whether the command succeeded and printed each of n roles once.
func (l listing) eachOnce(n int) bool {
	return l.Ended && l.Code == 0 && l.Printed == n && l.Distinct == n
}

func requireEachRoleOnce(t *testing.T, l listing, n int) {
	t.Helper()
	if !l.eachOnce(n) {
		t.Fatalf("control not established: %d roles are listed as %+v", n, l)
	}
}

// createRoles creates the roles from number first up to and without number end.
func createRoles(lab *harness.Lab, first, end int) {
	lab.T.Helper()
	for i := first; i < end; i++ {
		query := url.Values{
			"Action":                   {"CreateRole"},
			"RoleName":                 {fmt.Sprintf("tc-role-%03d", i)},
			"AssumeRolePolicyDocument": {trustPolicy},
		}
		harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "iam", http.MethodPost, "/?"+query.Encode(), nil, nil), http.StatusOK)
	}
}

// listRoles lists the roles of the zone. It stops the command after limit printed roles or
// the timeout.
func listRoles(lab *harness.Lab, limit int, timeout time.Duration) listing {
	lab.T.Helper()
	got := harness.Decode[listing](lab.T, lab.Python(listRolesProgram, strconv.Itoa(limit), fmt.Sprint(timeout.Seconds())))
	lab.T.Logf("role list: %+v", got)
	return got
}
