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
// user of the first. Crash is about a gateway that has stopped.
type observation struct {
	Running, Synced bool
	Crash           crash
}

// crash has the failed assertion of the C++ library that ended a daemon, and whether the
// abort was in the function that goes through the periods.
type crash struct {
	Assertion  string
	InMetaSync bool
}

const (
	// outOfRange is the assertion of the C++ library for an index of a vector.
	outOfRange = "__n < this->size()"
	// metaSync is the function in the backtrace that reads the list of the next period.
	metaSync = "RGWMetaSyncCR::operate("
)

// crashReport reads the log of a daemon. The result is empty if no assertion ended it.
func crashReport(log string) crash {
	_, after, _ := strings.Cut(log, "Assertion '")
	_, backtrace, aborted := strings.Cut(after, "*** Caught signal (Aborted) **")
	if !aborted {
		return crash{}
	}
	condition, _, _ := strings.Cut(after, "' failed")
	return crash{Assertion: condition, InMetaSync: strings.Contains(backtrace, metaSync)}
}

// judge returns the symptom that the gateway aborted at an index out of range in the sync of
// the periods.
func judge(o observation) ([]string, error) {
	switch {
	case o.Running && o.Synced:
		return nil, nil
	case !o.Running && o.Crash == (crash{outOfRange, true}):
		return []string{"the gateway of the second zone aborts after the failback"}, nil
	}
	return nil, fmt.Errorf("the second zone after the failback: %+v", o)
}
