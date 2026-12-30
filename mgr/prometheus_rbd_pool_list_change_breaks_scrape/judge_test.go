package prometheus_rbd_pool_list_change_breaks_scrape_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	kept, removed = "tc-kept", "tc-removed"
	// sizeChanged is the error of Python for a loop over a dictionary that lost an entry.
	sizeChanged = "RuntimeError: dictionary changed size during iteration"
)

var writes = regexp.MustCompile(`(?m)^ceph_rbd_write_ops\{pool="([^"]*)"`)

// exportedPools returns the pools that have the metric for the writes of an image.
func exportedPools(metrics string) []string {
	var pools []string
	for _, match := range writes.FindAllStringSubmatch(metrics, -1) {
		pools = append(pools, match[1])
	}
	slices.Sort(pools)
	return slices.Compact(pools)
}

// failures are the lost collections of metrics in the log of the manager. SizeChanged has
// those with the error of the defect.
type failures struct{ All, SizeChanged int }

// countFailures reads the log of the manager.
func countFailures(log string) failures {
	return failures{strings.Count(log, "failed to collect metrics:"), strings.Count(log, sizeChanged)}
}

// judge returns the symptom that the module lost one collection when a pool left the list.
// Without it no collection may be lost.
func judge(f failures) ([]string, error) {
	switch f {
	case failures{}:
		return nil, nil
	case failures{1, 1}:
		return []string{"a collection of metrics fails because the list of RBD pools changes in a loop over it"}, nil
	}
	return nil, fmt.Errorf("the collections failed in another way: %+v", f)
}
