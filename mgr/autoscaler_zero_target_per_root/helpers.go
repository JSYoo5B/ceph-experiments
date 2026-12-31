package autoscaler_zero_target_per_root

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// status is the answer of ceph osd pool autoscale-status. Pools has the names of the pools
// that it lists. Error is the text of a command that failed.
type status struct {
	Exit  int
	Pools []string
	Error string
}

// autoscaler has the last status, and the errors of the module in the health of the cluster.
type autoscaler struct {
	status
	ModuleErrors []string
}

func (a autoscaler) working() bool { return a.Exit == 0 && len(a.ModuleErrors) == 0 }

func (a autoscaler) moduleDividedByZero() bool {
	return len(a.ModuleErrors) == 1 && dividedByZero(a.ModuleErrors[0])
}

// The manager answers a command for a module that has stopped with this exit status and
// text, followed by the error that stopped the module.
const (
	refusedExit = 5
	refusal     = "Module 'pg_autoscaler' has experienced an error and cannot handle commands: "
)

// commandRefusedAfterDivisionByZero reports whether the manager refused the command because a
// division by zero has stopped the module. A division in the command itself does not count.
func (s status) commandRefusedAfterDivisionByZero() bool {
	_, cause, found := strings.Cut(s.Error, refusal)
	return s.Exit == refusedExit && found && dividedByZero(cause)
}

// dividedByZero reports whether text has the error of Python for it.
func dividedByZero(text string) bool { return strings.Contains(text, "division by zero") }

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

// runAutoscalerEvery5Seconds sets the interval of the autoscaler. The module uses it only
// after the wait that it is in, of a minute by default.
func runAutoscalerEvery5Seconds(lab *harness.Lab) {
	lab.T.Helper()
	lab.Exec("ceph", "config", "set", "mgr", "mgr/pg_autoscaler/sleep_interval", "5")
	time.Sleep(65 * time.Second)
}

// deviceClass returns the one device class that all OSDs have.
func deviceClass(lab *harness.Lab) string {
	lab.T.Helper()
	classes := harness.Decode[[]string](lab.T, lab.Exec("ceph", "osd", "crush", "class", "ls", "--format", "json"))
	if len(classes) != 1 {
		lab.T.Fatalf("condition not established: the device classes are %q", classes)
	}
	return classes[0]
}

// createPool creates a pool with autoscaling and one PG, on the rule if there is one.
func createPool(lab *harness.Lab, name string, rule ...string) {
	lab.T.Helper()
	args := append([]string{"ceph", "osd", "pool", "create", name, "1", "1", "replicated"}, rule...)
	lab.Exec(append(args, "--autoscale-mode=on")...)
	lab.Exec("ceph", "osd", "pool", "application", "enable", name, "rados")
}

// observeAutoscaler gives the module half a minute for several runs of its own, or until it
// stops, and then asks for the status.
func observeAutoscaler(lab *harness.Lab) autoscaler {
	lab.T.Helper()
	var a autoscaler
	var err error
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(2 * time.Second) {
		if a.ModuleErrors, err = moduleErrors(lab.Exec("ceph", "health", "detail", "--format", "json")); err != nil {
			lab.T.Fatal(err)
		}
		if len(a.ModuleErrors) > 0 || time.Now().After(deadline) {
			break
		}
	}
	ctx, cancel := context.WithTimeout(lab.Ctx, time.Minute)
	defer cancel()
	code, out, err := harness.ExecCombined(ctx, lab.Client, "sh", "-c",
		`out=$("$@" 2>/tmp/err) && echo "$out" || { code=$?; cat /tmp/err; exit $code; }`, "sh",
		"ceph", "osd", "pool", "autoscale-status", "--format", "json")
	if err != nil {
		lab.T.Fatal(err)
	}
	if a.status, err = parseStatus(code, string(out)); err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("%+v", a)
	return a
}

func requireWorking(t *testing.T, what string, a autoscaler) {
	t.Helper()
	if !a.working() {
		t.Fatalf("control not established: %s: %+v", what, a)
	}
}
