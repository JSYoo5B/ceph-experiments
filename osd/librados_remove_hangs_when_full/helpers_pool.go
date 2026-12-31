package librados_remove_hangs_when_full

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// listPools prints the detailed list of pools.
var listPools = []string{"ceph", "osd", "pool", "ls", "detail", "--format", "json"}

// waitFull waits until the monitors report the pool as full.
func waitFull(lab *harness.Lab) {
	lab.T.Helper()
	_, err := harness.Poll(lab.Ctx, 2*time.Minute, 20*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		// A warning on the standard error must not mix with the document.
		code, out, err := harness.ExecCombined(ctx, lab.Client, append([]string{"sh", "-c", `exec "$0" "$@" 2>/dev/null`}, listPools...)...)
		if err != nil || code != 0 {
			return string(out), false, err
		}
		full, err := isFull(string(out))
		return string(out), full, err
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the pool is not full: %v", err)
	}
}

func requireFull(lab *harness.Lab) {
	lab.T.Helper()
	full, err := isFull(lab.Exec(listPools...))
	if err != nil {
		lab.T.Fatal(err)
	}
	if !full {
		lab.T.Fatal("condition not kept: the pool is no longer full")
	}
}

// isFull tells whether document, the detailed list of pools, has the flag for
// an exceeded quota on the pool.
func isFull(document string) (bool, error) {
	var pools []struct {
		Name  string `json:"pool_name"`
		Flags string `json:"flags_names"`
	}
	if err := json.Unmarshal([]byte(document), &pools); err != nil {
		return false, fmt.Errorf("%w: %s", err, document)
	}
	for _, p := range pools {
		if p.Name == pool {
			return slices.Contains(strings.Split(p.Flags, ","), "full_quota"), nil
		}
	}
	return false, fmt.Errorf("no pool %s: %s", pool, document)
}
