package autoscaler_zero_target_per_root_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// status is the answer of ceph osd pool autoscale-status. Pools has the names of the pools
// that it lists. Error is the text of a command that failed.
type status struct {
	Exit  int
	Pools []string
	Error string
}

// observation has the last status, and the errors of the autoscaler module in the health of
// the cluster.
type observation struct {
	Status status
	Health []string
}

// The manager answers a command for a module that has stopped with this exit status and
// text, followed by the error that stopped the module.
const (
	refusedExit = 5
	refusal     = "Module 'pg_autoscaler' has experienced an error and cannot handle commands: "
)

// divided reports whether text names a division by zero in Python.
func divided(text string) bool { return strings.Contains(text, "division by zero") }

// refused reports whether the manager refused the command because a division by zero has
// stopped the module.
func refused(s status) bool {
	_, cause, found := strings.Cut(s.Error, refusal)
	return s.Exit == refusedExit && found && divided(cause)
}

// parseStatus reads the answer of a command with this exit status.
func parseStatus(exit int, output string) (status, error) {
	if exit != 0 {
		return status{Exit: exit, Error: output}, nil
	}
	var pools []struct {
		Name string `json:"pool_name"`
	}
	if err := json.Unmarshal([]byte(output), &pools); err != nil {
		return status{}, fmt.Errorf("%w: %s", err, output)
	}
	var s status
	for _, p := range pools {
		s.Pools = append(s.Pools, p.Name)
	}
	slices.Sort(s.Pools)
	return s, nil
}

// moduleErrors returns the messages in document, the health of the cluster, about a failed
// autoscaler.
func moduleErrors(document string) ([]string, error) {
	var health struct {
		Status string `json:"status"`
		Checks map[string]struct {
			Detail []struct {
				Message string `json:"message"`
			} `json:"detail"`
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(document), &health); err != nil {
		return nil, fmt.Errorf("%w: %s", err, document)
	}
	if health.Status == "" {
		return nil, fmt.Errorf("no status: %s", document)
	}
	var found []string
	for _, d := range health.Checks["MGR_MODULE_ERROR"].Detail {
		if strings.Contains(d.Message, "pg_autoscaler") {
			found = append(found, d.Message)
		}
	}
	return found, nil
}

// judge returns the symptom that a division by zero has stopped the autoscaler. The manager
// must then refuse its command. Otherwise the command must succeed, and the module must run.
func judge(o observation) ([]string, error) {
	switch {
	case refused(o.Status) && len(o.Health) == 1 && divided(o.Health[0]):
		return []string{"a division by zero stops the autoscaler, and the manager refuses its command"}, nil
	case o.Status.Exit == 0 && len(o.Health) == 0:
		return nil, nil
	}
	return nil, fmt.Errorf("neither stopped by a division by zero nor a working autoscaler: %+v", o)
}
