package autoscaler_unmanaged_pool_uses_budget_test

import (
	"encoding/json"
	"fmt"
	"strings"
)

// status is the answer of ceph osd pool autoscale-status. Targets has the PG counts of the
// pools that it lists. Error is the text of a command that failed.
type status struct {
	Exit    int
	Targets map[string]int
	Error   string
}

// observation has the last status, and the errors of the autoscaler module in the health of
// the cluster.
type observation struct {
	Status status
	Health []string
}

// divided reports whether text names a division by zero in Python.
func divided(text string) bool { return strings.Contains(text, "division by zero") }

// parseStatus reads the answer of a command with this exit status.
func parseStatus(exit int, output string) (status, error) {
	if exit != 0 {
		return status{Exit: exit, Error: output}, nil
	}
	var pools []struct {
		Name   string `json:"pool_name"`
		Target int    `json:"pg_num_target"`
	}
	if err := json.Unmarshal([]byte(output), &pools); err != nil {
		return status{}, fmt.Errorf("%w: %s", err, output)
	}
	s := status{Targets: map[string]int{}}
	for _, p := range pools {
		s.Targets[p.Name] = p.Target
	}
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

// judge returns the symptoms that the autoscaler divides by zero in its own run and in the
// command. Without them the command must know the new PG count, and the module must run.
func judge(o observation) ([]string, error) {
	failed := o.Status.Exit != 0
	switch {
	case failed && divided(o.Status.Error) && len(o.Health) == 1 && divided(o.Health[0]):
		return []string{
			"ceph osd pool autoscale-status fails with a division by zero",
			"the autoscaler has stopped with a division by zero",
		}, nil
	case !failed && o.Status.Targets[unmanaged] == wholeBudget && len(o.Health) == 0:
		return nil, nil
	}
	return nil, fmt.Errorf("neither the division by zero nor a working autoscaler: %+v", o)
}
