package dedup_estimate_refcount_overflow_abort_test

import (
	"fmt"
	"strings"
)

// statistics is the part of radosgw-admin dedup stats that the test reads.
type statistics struct {
	Completed bool `json:"completed"`
	MD5       struct {
		Main struct {
			Loaded     int `json:"Loaded objects"`
			Duplicates int `json:"Duplicate Obj"`
		} `json:"main"`
	} `json:"md5_stats"`
}

// observation has the state of the gateway and of the estimate. Crash is the failed
// assertion in the log of a gateway that has stopped.
type observation struct {
	Running, Ended     bool
	Loaded, Duplicates int
	Crash              string
}

// crashReport returns the failed assertion that ended a daemon. It is empty if log does
// not end in an abort.
func crashReport(log string) string {
	_, after, found := strings.Cut(log, "FAILED ceph_assert(")
	if !found || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	condition, _, _ := strings.Cut(after, "\n")
	return strings.TrimSuffix(strings.TrimSpace(condition), ")")
}

// judge returns the symptom that the gateway aborted because the number of copies became
// zero.
func judge(o observation) ([]string, error) {
	switch {
	case o.Running && o.Ended:
		return nil, nil
	case !o.Running && o.Crash == "val.count > 1":
		return []string{"the gateway aborts when it counts more than 65535 copies"}, nil
	}
	return nil, fmt.Errorf("the estimate of all objects: %+v", o)
}
