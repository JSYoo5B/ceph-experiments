package failback_aborts_secondary_gateway_test

import (
	"fmt"
	"regexp"
	"strconv"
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

// crash has the failed assertion of the C++ library that ended a daemon. Epoch is the realm
// epoch of the period that the metadata sync had just started. It is 0 if the abort was not
// in the metadata sync, or if the sync had gone on after the start of the period.
type crash struct {
	Assertion string
	Epoch     int
}

const (
	// outOfRange is the assertion of the C++ library for an index of a vector.
	outOfRange = "__n < this->size()"
	// metaSync is the function in the backtrace that runs the metadata sync. The binaries
	// have no symbol for RGWMetaSyncCR::operate, which it runs.
	metaSync = "RGWRemoteMetaLog::run_sync("
)

var (
	syncMessage = regexp.MustCompile(`RGW-SYNC:meta[^\n]*`)
	// periodStart is the message of RGWMetaSyncCR::operate before it reads the list.
	periodStart = regexp.MustCompile(`^RGW-SYNC:meta: realm epoch=(\d+) period id=`)
)

// crashReport reads the log of a daemon. The result is empty if no assertion ended it.
func crashReport(log string) crash {
	_, after, _ := strings.Cut(log, "Assertion '")
	_, backtrace, aborted := strings.Cut(after, "*** Caught signal (Aborted) **")
	if !aborted {
		return crash{}
	}
	condition, _, _ := strings.Cut(after, "' failed")
	c := crash{Assertion: condition}
	// The daemon prints its recent messages again after the backtrace.
	log, _, _ = strings.Cut(log, "--- begin dump of recent events ---")
	messages := syncMessage.FindAllString(log, -1)
	if len(messages) == 0 || !strings.Contains(backtrace, metaSync) {
		return c
	}
	if m := periodStart.FindStringSubmatch(messages[len(messages)-1]); m != nil {
		c.Epoch, _ = strconv.Atoi(m[1])
	}
	return c
}

// judge returns the symptom that the gateway aborted at an index out of range when it started
// to sync the period of the realm epoch, the last one before the failover.
func judge(o observation, epoch int) ([]string, error) {
	switch {
	case o.Running && o.Synced:
		return nil, nil
	case !o.Running && o.Crash == (crash{outOfRange, epoch}):
		return []string{"the gateway of the second zone aborts after the failback"}, nil
	}
	return nil, fmt.Errorf("the second zone after the failback: %+v", o)
}
