package role_list_loops_over_100_roles_test

import "fmt"

// listing is what "radosgw-admin role list" printed until it ended or was
// stopped.
type listing struct {
	Ended    bool `json:"ended"`
	Code     int  `json:"code"`
	Printed  int  `json:"printed"`
	Distinct int  `json:"distinct"`
}

// complete reports whether the command succeeded and printed each of n roles
// once.
func (l listing) complete(n int) bool {
	return l.Ended && l.Code == 0 && l.Printed == n && l.Distinct == n
}

// judge returns the symptom that the listing of all roles repeated some of them
// until it was stopped. Without it the listing must be complete.
func judge(l listing) ([]string, error) {
	switch {
	case !l.Ended && l.Printed >= maxPrinted && l.Distinct <= allRoles:
		return []string{"role list did not end and printed roles again and again"}, nil
	case !l.complete(allRoles):
		return nil, fmt.Errorf("the listing of %d roles is neither complete nor endless: %+v", allRoles, l)
	}
	return nil, nil
}
