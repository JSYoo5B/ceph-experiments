package optimized_ec_deferred_create_short_pg_temp

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// limitGroups sets how many placement groups osd.0 may have and waits until it knows.
func limitGroups(lab *harness.Lab, groups int) {
	lab.T.Helper()
	limit := strconv.Itoa(groups)
	lab.Exec("ceph", "config", "set", "osd.0", "osd_max_pg_per_osd_hard_ratio", "1")
	lab.Exec("ceph", "config", "set", "osd.0", "mon_max_pg_per_osd", limit)
	var last error
	_, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		var config map[string]string
		if last = query(ctx, lab, &config, "tell", "osd.0", "config", "get", "mon_max_pg_per_osd"); last != nil {
			return "", false, nil
		}
		return config["mon_max_pg_per_osd"], config["mon_max_pg_per_osd"] == limit, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the limit of osd.0: %v (last request: %v)", err, last)
	}
}

func requireOptimizations(lab *harness.Lab, pool string, want bool) {
	lab.T.Helper()
	flag := harness.Decode[struct {
		Enabled bool `json:"allow_ec_optimizations"`
	}](lab.T, lab.Exec("ceph", "osd", "pool", "get", pool, "allow_ec_optimizations", "--format", "json"))
	if flag.Enabled != want {
		lab.T.Fatalf("condition not established: the optimizations of %s are %t", pool, flag.Enabled)
	}
}

// waitWithheld waits until osd.0 reports groups of the pool that it does not create, and
// then ten seconds more, so that it has reported all of them.
func waitWithheld(lab *harness.Lab, pool string) {
	lab.T.Helper()
	id := harness.Decode[[]struct {
		ID int `json:"pool_id"`
	}](lab.T, lab.Exec("ceph", "osd", "pool", "stats", pool, "--format", "json"))[0].ID
	for deadline := time.Now().Add(time.Minute); countWithheld(readOSDLog(lab, 0), id) == 0; time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			lab.T.Fatalf("condition not established: osd.0 withholds no group of %s", pool)
		}
	}
	time.Sleep(10 * time.Second)
	lab.T.Logf("osd.0 withholds %d groups of %s", countWithheld(readOSDLog(lab, 0), id), pool)
}

var creation = regexp.MustCompile(`withhold creation of pg (\d+)\.([0-9a-f]+)`)

// countWithheld counts the groups of the pool whose creation an OSD withheld.
func countWithheld(log string, pool int) int {
	ids := map[string]bool{}
	for _, m := range creation.FindAllStringSubmatch(log, -1) {
		if m[1] == strconv.Itoa(pool) {
			ids[m[2]] = true
		}
	}
	return len(ids)
}

func waitActive(lab *harness.Lab, pool string, want int) {
	lab.T.Helper()
	var last error
	_, err := harness.Poll(lab.Ctx, 3*time.Minute, time.Minute, time.Second, func(ctx context.Context) (n int, ok bool, _ error) {
		n, last = countActive(ctx, lab, pool)
		return n, last == nil && n == want, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the groups of %s: %v (last request: %v)", pool, err, last)
	}
}

// waitActiveOrEnd waits up to three minutes until this number of groups is active or a
// daemon has ended. It returns the number that is active and the daemons.
func waitActiveOrEnd(lab *harness.Lab, pool string, want int) (int, map[string]daemon) {
	lab.T.Helper()
	active := 0
	var daemons map[string]daemon
	for deadline := time.Now().Add(3 * time.Minute); active != want && time.Now().Before(deadline); time.Sleep(time.Second) {
		if daemons = readDaemons(lab); !allRun(daemons) {
			// Others can follow, and an aborting daemon writes its report last.
			time.Sleep(30 * time.Second)
			daemons = readDaemons(lab)
			break
		}
		var err error
		if active, err = countActive(lab.Ctx, lab, pool); err != nil {
			lab.T.Logf("no list of groups: %v", err)
		}
	}
	lab.T.Logf("%s: %d groups active, daemons %+v", pool, active, daemons)
	return active, daemons
}

func requireActive(t *testing.T, active, want int, daemons map[string]daemon) {
	t.Helper()
	if active != want || !allRun(daemons) {
		t.Fatalf("control not established: without the optimizations %d of %d groups are active, and the daemons are: %+v", active, want, daemons)
	}
}

// countActive counts the groups of the pool that are active and clean. An answer that does
// not come within 30 seconds is an error.
func countActive(ctx context.Context, lab *harness.Lab, pool string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var list struct {
		Stats []struct {
			State string `json:"state"`
		} `json:"pg_stats"`
	}
	if err := query(ctx, lab, &list, "pg", "ls-by-pool", pool); err != nil {
		return 0, err
	}
	n := 0
	for _, group := range list.Stats {
		if group.State == "active+clean" {
			n++
		}
	}
	return n, nil
}

// query decodes the answer to a ceph command. The command ends itself after 25 seconds,
// so that none stays behind a request that was given up.
func query(ctx context.Context, lab *harness.Lab, into any, args ...string) error {
	code, out, err := harness.ExecCombined(ctx, lab.Client, append([]string{"sh", "-c", `exec timeout 25 ceph "$@" --format json 2>/dev/null`, "sh"}, args...)...)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("ceph %q: exit code %d", args, code)
	}
	return json.Unmarshal(out, into)
}
