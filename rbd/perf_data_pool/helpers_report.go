package perf_data_pool

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// row has the writes of one image in a report of the manager.
type row struct {
	Pool      string
	Image     string
	Namespace *string `json:"pool_namespace"`
	Writes    float64 `json:"write_ops"`
}

// writesTo tells whether the row is of this image in the default namespace, with writes.
func (r row) writesTo(i image) bool {
	return r.Pool == i.Pool && r.Image == i.Name && r.Namespace != nil && *r.Namespace == "" && r.Writes > 0
}

func hasWrites(rows []row, i image) bool {
	return slices.ContainsFunc(rows, func(r row) bool { return r.writesTo(i) })
}

func onlyWrites(rows []row, i image) bool { return len(rows) == 1 && rows[0].writesTo(i) }

func requireOnlyWrites(t *testing.T, rows []row, i image) {
	t.Helper()
	if !onlyWrites(rows, i) {
		t.Fatalf("the report does not have only writes to %s: %+v", i, rows)
	}
}

// reports are the statistics of all pools, of the control pool and of the data pool at about
// the same time.
type reports struct{ Global, Control, Data []row }

// controlsHold tells whether the reports that do not depend on the data pool have the writes.
func (r reports) controlsHold() bool {
	return hasWrites(r.Global, striped) && hasWrites(r.Global, replicated) && onlyWrites(r.Control, replicated)
}

// waitThreeEqualReports reads the reports every six seconds until the controls hold and the
// report for the data pool is empty, or has the writes, three times in a row. It returns the
// last report for the data pool. It waits up to 130 seconds.
func waitThreeEqualReports(lab *harness.Lab, w writers) []row {
	lab.T.Helper()
	var last reports
	equal := 0
	for deadline := time.Now().Add(130 * time.Second); time.Now().Before(deadline); time.Sleep(6 * time.Second) {
		before := last
		last = readReports(lab)
		w.requireRunning(lab)
		switch {
		case !last.controlsHold():
			equal = 0
		case len(last.Data) > 0 && !onlyWrites(last.Data, striped):
			// The image can be there without writes at first, but no other image.
			requireSameImage(lab.T, last.Data, striped)
			equal = 0
		case equal > 0 && len(before.Data) == len(last.Data):
			equal++
		default:
			equal = 1
		}
		if equal == 3 {
			return last.Data
		}
	}
	lab.T.Fatalf("condition not established: the reports do not have the writes three times in a row: %+v", last)
	return nil
}

func requireSameImage(t *testing.T, rows []row, i image) {
	t.Helper()
	for _, r := range rows {
		if r.Pool != i.Pool || r.Image != i.Name {
			t.Fatalf("the report for the data pool has another image: %+v", r)
		}
	}
}

// readReports reads the three reports at the same time.
func readReports(lab *harness.Lab) reports {
	lab.T.Helper()
	var r reports
	var errs [3]error
	var group sync.WaitGroup
	group.Go(func() { r.Global, errs[0] = iostat(lab, "") })
	group.Go(func() { r.Control, errs[1] = iostat(lab, controlPool) })
	group.Go(func() { r.Data, errs[2] = imageStats(lab, dataPool) })
	group.Wait()
	if err := errors.Join(errs[:]...); err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("%s", encode(r))
	return r
}

func encode(value any) string {
	document, _ := json.Marshal(value)
	return string(document)
}

func readIostat(lab *harness.Lab, pool string) []row {
	lab.T.Helper()
	rows, err := iostat(lab, pool)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("rbd perf image iostat --pool %s: %s", pool, encode(rows))
	return rows
}

// iostat reads one report of "rbd perf image iostat" for a pool, or for all without one.
func iostat(lab *harness.Lab, pool string) ([]row, error) {
	args := []string{"rbd", "perf", "image", "iostat", "--format", "json", "--iterations", "1"}
	if pool != "" {
		args = append(args, "--pool", pool)
	}
	out, err := output(lab, args...)
	if err != nil {
		return nil, err
	}
	var rows []row
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, fmt.Errorf("%w: %s", err, out)
	}
	return rows, nil
}

// imageStats reads the reply of the manager that iostat uses. iostat asks again without an
// end if the first reply is empty, so it cannot show an empty report.
func imageStats(lab *harness.Lab, pool string) ([]row, error) {
	out, err := output(lab, "ceph", "rbd", "perf", "image", "stats", pool, "write_ops", "--format", "json")
	if err != nil {
		return nil, err
	}
	return parseImageStats(out)
}

// parseImageStats returns the rows of a reply. It names an image by the ID of its pool and
// its name.
func parseImageStats(document []byte) ([]row, error) {
	var reply struct {
		Values []string               `json:"stat_descriptors"`
		Pools  map[string]string      `json:"pool_descriptors"`
		Stats  []map[string][]float64 `json:"stats"`
	}
	if err := json.Unmarshal(document, &reply); err != nil {
		return nil, fmt.Errorf("%w: %s", err, document)
	}
	writes := slices.Index(reply.Values, "write_ops")
	if reply.Stats == nil || writes < 0 {
		return nil, fmt.Errorf("the reply has no list of writes: %s", document)
	}
	rows := []row{}
	for _, images := range reply.Stats {
		if len(images) == 0 {
			return nil, fmt.Errorf("the reply has an empty entry: %s", document)
		}
		for key, values := range images {
			id, name, found := strings.Cut(key, "/")
			pool, known := reply.Pools[id]
			if !found || !known || len(values) <= writes {
				return nil, fmt.Errorf("the entry %s is not valid: %s", key, document)
			}
			rows = append(rows, row{Pool: pool, Image: name, Namespace: new(string), Writes: values[writes]})
		}
	}
	return rows, nil
}

// output returns the standard output of a command that must end within a minute.
func output(lab *harness.Lab, args ...string) ([]byte, error) {
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv: args, Timeout: time.Minute, MaxStdout: 1 << 20, MaxStderr: 16 << 10, Label: "report",
	})
	if err != nil || result.ExitCode != 0 {
		return nil, fmt.Errorf("%q: exit code %d, %v: %s", args, result.ExitCode, err, result.Stderr)
	}
	return result.Stdout, nil
}
