package ec_pool_reuses_stale_crush_rule

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// writeObjectProgram tells a write without an answer from one that fails.
//
//go:embed write_object.py
var writeObjectProgram string

// poolState is what a new pool showed.
type poolState struct {
	// Domain is the failure domain of its CRUSH rule.
	Domain string
	// Active tells whether all placement groups became active, and Written
	// whether a write got an answer.
	Active, Written bool
}

func createPool(lab *harness.Lab, name, profile string) {
	lab.T.Helper()
	lab.Exec("ceph", "osd", "pool", "create", name, "8", "8", "erasure", profile)
	lab.Exec("ceph", "osd", "pool", "application", "enable", name, "rados")
}

// readPool reads the CRUSH rule of a new pool, waits at most a minute until its placement
// groups are active and writes an object.
func readPool(lab *harness.Lab, name string) poolState {
	lab.T.Helper()
	rule := harness.Decode[struct {
		Name string `json:"crush_rule"`
	}](lab.T, lab.Exec("ceph", "osd", "pool", "get", name, "crush_rule", "--format", "json")).Name
	p := poolState{Domain: failureDomain(lab.Exec("ceph", "osd", "crush", "rule", "dump", rule, "--format", "json"))}
	states := waitActive(lab, name)
	p.Active = allActive(states)
	p.Written = harness.Decode[bool](lab.T, lab.Python(writeObjectProgram, name))
	lab.T.Logf("%s: rule %s, %+v, placement groups %q", name, rule, p, states)
	return p
}

func requireWorks(t *testing.T, p poolState) {
	t.Helper()
	if p != (poolState{Domain: "osd", Active: true, Written: true}) {
		t.Fatalf("control not established: a new name with the profile for OSDs: %+v", p)
	}
}

func requireNeedsHosts(t *testing.T, p poolState) {
	t.Helper()
	if p.Domain != "host" || p.Written {
		t.Fatalf("condition not established: a pool with the profile for hosts: %+v", p)
	}
}

// waitActive waits at most a minute until all placement groups of the pool are
// active and returns the states that it read last. Without active ones the wait
// must take the whole minute and end with a list of them, so that a list that could
// not be read does not look like inactive ones.
func waitActive(lab *harness.Lab, name string) []string {
	lab.T.Helper()
	const bound, fresh = time.Minute, 10 * time.Second
	var states []string
	var read time.Time
	started := time.Now()
	polled, err := harness.Poll(lab.Ctx, bound, 20*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		// A warning on the standard error must not mix with the document.
		code, out, err := harness.ExecCombined(ctx, lab.Client, "sh", "-c", `exec "$0" "$@" 2>/dev/null`, "ceph", "pg", "ls-by-pool", name, "--format", "json")
		if err != nil {
			return "", false, err
		}
		if code != 0 {
			return fmt.Sprintf("exit code %d: %s", code, out), false, nil
		}
		// A new pool can have no placement groups yet.
		found, err := pgStates(string(out))
		if err != nil {
			return err.Error(), false, nil
		}
		states, read = found, time.Now()
		return "", allActive(states), nil
	})
	if lab.Ctx.Err() != nil {
		lab.T.Fatal(lab.Ctx.Err())
	}
	if err != nil && (time.Since(started) < bound || time.Since(read) > fresh) {
		lab.T.Fatalf("the placement groups of %s cannot be read: %v; last answer %q", name, err, polled.Value)
	}
	return states
}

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

// pgStates returns the states in document, the list of the placement groups of a
// pool, which must have some.
func pgStates(document string) ([]string, error) {
	var list struct {
		Stats []struct {
			State string `json:"state"`
		} `json:"pg_stats"`
	}
	if err := json.Unmarshal([]byte(document), &list); err != nil {
		return nil, fmt.Errorf("%w: %s", err, document)
	}
	if len(list.Stats) == 0 {
		return nil, fmt.Errorf("no placement groups: %s", document)
	}
	var states []string
	for _, pg := range list.Stats {
		states = append(states, pg.State)
	}
	return states, nil
}

// allActive tells whether there are states and all are active.
func allActive(states []string) bool {
	return len(states) > 0 && !slices.ContainsFunc(states, func(s string) bool { return !strings.HasPrefix(s, "active") })
}
