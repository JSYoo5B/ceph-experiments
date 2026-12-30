package failback_aborts_secondary_gateway_test

import (
	"fmt"
	"strings"
)

// period is the part of radosgw-admin period get that the test reads.
type period struct {
	RealmEpoch int      `json:"realm_epoch"`
	SyncStatus []string `json:"sync_status"`
}

// syncStatus is how far the metadata sync of a zone has come.
type syncStatus struct {
	Status struct {
		Info struct {
			RealmEpoch int `json:"realm_epoch"`
		} `json:"info"`
	} `json:"sync_status"`
}

// observation has the state of the gateway of the second zone, and whether the zone has a
// user of the first. Crash is the failed assertion in the log of a gateway that has stopped.
type observation struct {
	Running, Synced bool
	Crash           string
}

// outOfRange is the assertion of the C++ library for an index of a vector.
const outOfRange = "__n < this->size()"

// crashReport returns the failed assertion of the C++ library that ended a daemon. It is
// empty if the log has none.
func crashReport(log string) string {
	_, after, found := strings.Cut(log, "Assertion '")
	if !found || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	condition, _, _ := strings.Cut(after, "' failed")
	return condition
}

// judge returns the symptom that the gateway aborted at an index out of range.
func judge(o observation) ([]string, error) {
	switch {
	case o.Running && o.Synced:
		return nil, nil
	case !o.Running && o.Crash == outOfRange:
		return []string{"the gateway of the second zone aborts after the failback"}, nil
	}
	return nil, fmt.Errorf("the second zone after the failback: %+v", o)
}
