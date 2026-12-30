package synced_access_keys_become_inactive_test

import (
	"fmt"
	"net/http"
)

// account is what radosgw-admin prints about a user.
type account struct {
	Keys []accessKey `json:"keys"`
}

// accessKey is a key of a user. Active is nil on releases without this flag.
type accessKey struct {
	ID     string `json:"access_key"`
	Secret string `json:"secret_key"`
	Active *bool  `json:"active"`
}

// observation has the flag of the replicated key and the status of a request with it.
type observation struct {
	Active *bool
	Status int
}

func (o observation) String() string {
	flag := "missing"
	if o.Active != nil {
		flag = fmt.Sprint(*o.Active)
	}
	return fmt.Sprintf("active: %s, status %d", flag, o.Status)
}

// judge returns the symptom that the zone has disabled the key.
func judge(o observation) ([]string, error) {
	inactive := o.Active != nil && !*o.Active
	switch {
	case !inactive && o.Status == http.StatusOK:
		return nil, nil
	case inactive && o.Status == http.StatusForbidden:
		return []string{"the zone has disabled the key of a replicated user"}, nil
	}
	return nil, fmt.Errorf("the replicated key: %v", o)
}
