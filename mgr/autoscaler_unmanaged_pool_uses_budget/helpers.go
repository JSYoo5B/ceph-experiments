package autoscaler_unmanaged_pool_uses_budget

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// status is the answer of ceph osd pool autoscale-status. Targets has the PG counts of the
// pools that it lists. Error is the text of a command that failed.
type status struct {
	Exit    int
	Targets map[string]int
	Error   string
}

// autoscaler has the last status, and the errors of the module in the health of the cluster.
type autoscaler struct {
	status
	ModuleErrors []string
}

func (a autoscaler) working() bool { return a.Exit == 0 && len(a.ModuleErrors) == 0 }

func (a autoscaler) commandDividedByZero() bool { return a.Exit != 0 && dividedByZero(a.Error) }

func (a autoscaler) moduleDividedByZero() bool {
	return len(a.ModuleErrors) == 1 && dividedByZero(a.ModuleErrors[0])
}

// dividedByZero reports whether text has the error of Python for it.
func dividedByZero(text string) bool { return strings.Contains(text, "division by zero") }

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

// createPool creates a pool with three copies of each PG.
func createPool(lab *harness.Lab, name, pgs string, options ...string) {
	lab.T.Helper()
	args := []string{"ceph", "osd", "pool", "create", name, pgs, pgs, "replicated", "--size=3"}
	lab.Exec(append(args, options...)...)
	lab.Exec("ceph", "osd", "pool", "application", "enable", name, "rados")
}

// waitPool waits for a pool that the manager creates.
func waitPool(lab *harness.Lab, name string) {
	lab.T.Helper()
	_, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "ceph", "osd", "pool", "get", name, "size")
		return string(out), code == 0, err
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the pool %s: %v", name, err)
	}
}

// requireUnmanagedCopies requires that the pools without autoscaling have this number of PG
// copies.
func requireUnmanagedCopies(lab *harness.Lab, want int) {
	lab.T.Helper()
	pools := harness.Decode[struct {
		Pools []struct {
			Name   string `json:"pool_name"`
			Size   int    `json:"size"`
			Target int    `json:"pg_num_target"`
			Mode   string `json:"pg_autoscale_mode"`
		} `json:"pools"`
	}](lab.T, lab.Exec("ceph", "osd", "dump", "--format", "json")).Pools
	copies := 0
	for _, p := range pools {
		if p.Mode == "off" {
			copies += p.Size * p.Target
		}
	}
	if copies != want {
		lab.T.Fatalf("condition not established: %d PG copies without autoscaling, want %d: %+v", copies, want, pools)
	}
}

// observeAutoscaler asks for the status until it fails or has this PG count of the pool. The
// module then gets half a minute for several runs of its own, or stops.
func observeAutoscaler(lab *harness.Lab, pool string, pgs int) autoscaler {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (status, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "sh", "-c",
			`out=$("$@" 2>/tmp/err) && echo "$out" || { code=$?; cat /tmp/err; exit $code; }`, "sh",
			"ceph", "osd", "pool", "autoscale-status", "--format", "json")
		if err != nil {
			return status{}, false, err
		}
		s, err := parseStatus(code, string(out))
		return s, s.Exit != 0 || s.Targets[pool] == pgs, err
	})
	if err != nil {
		lab.T.Fatalf("the status of the autoscaler with %d PGs: %+v: %v", pgs, last.Value, err)
	}
	a := autoscaler{status: last.Value}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(2 * time.Second) {
		if a.ModuleErrors, err = moduleErrors(lab.Exec("ceph", "health", "detail", "--format", "json")); err != nil {
			lab.T.Fatal(err)
		}
		if len(a.ModuleErrors) > 0 || time.Now().After(deadline) {
			break
		}
	}
	lab.T.Logf("%d PGs: %+v", pgs, a)
	return a
}

func requireWorking(t *testing.T, a autoscaler) {
	t.Helper()
	if !a.working() {
		t.Fatalf("control not established: the autoscaler with half of the budget: %+v", a)
	}
}
