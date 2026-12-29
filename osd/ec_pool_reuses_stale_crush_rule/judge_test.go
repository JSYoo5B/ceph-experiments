package ec_pool_reuses_stale_crush_rule_test

import (
	"encoding/json"
	"fmt"
	"strings"
)

// pool is what a new pool showed.
type pool struct {
	// Domain is the failure domain of its CRUSH rule.
	Domain string
	// Active reports whether all placement groups became active, and Written
	// whether a write got an answer.
	Active, Written bool
}

func (p pool) works() bool { return p == pool{"osd", true, true} }

// failureDomain returns the type that a CRUSH rule chooses, as the dump of the
// rule shows it.
func failureDomain(document string) string {
	var rule struct {
		Steps []struct {
			Op   string `json:"op"`
			Type string `json:"type"`
		} `json:"steps"`
	}
	if json.Unmarshal([]byte(document), &rule) != nil {
		return ""
	}
	for _, step := range rule.Steps {
		if strings.HasPrefix(step.Op, "choose") {
			return step.Type
		}
	}
	return ""
}

// allActive reports whether document, the list of the placement groups of a pool,
// has only active ones.
func allActive(document string) bool {
	var list struct {
		Stats []struct {
			State string `json:"state"`
		} `json:"pg_stats"`
	}
	if json.Unmarshal([]byte(document), &list) != nil || len(list.Stats) == 0 {
		return false
	}
	for _, pg := range list.Stats {
		if !strings.HasPrefix(pg.State, "active") {
			return false
		}
	}
	return true
}

// judge returns the symptoms that the pool with the profile for OSDs has the rule
// for hosts and cannot serve a write. Without them it must work.
func judge(p pool) ([]string, error) {
	switch {
	case p == pool{"host", false, false}:
		return []string{
			"the new pool has the CRUSH rule of the deleted one",
			"its placement groups are not active and a write got no answer",
		}, nil
	case !p.works():
		return nil, fmt.Errorf("the pool neither has the old rule nor works: %+v", p)
	}
	return nil, nil
}
