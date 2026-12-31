package copy_from_leaves_stale_omap_on_recovered_replica

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const pool = "tc-pool"

// writeObject creates an empty object with this number of omap keys, which contain its name.
func writeObject(lab *harness.Lab, name string, keys int) {
	lab.T.Helper()
	lab.Exec("rados", "--pool", pool, "create", name)
	lab.Exec("sh", "-ec", `for i in $(seq "$2"); do rados --pool "$0" setomapval "$1" "$1-$i" value; done`, pool, name, strconv.Itoa(keys))
}

func copyObject(lab *harness.Lab, source, destination string) {
	lab.T.Helper()
	lab.Exec("rados", "--pool", pool, "cp", source, destination)
}

func requireOmapKeys(lab *harness.Lab, name string, want int) {
	lab.T.Helper()
	if keys := strings.Fields(lab.Exec("rados", "--pool", pool, "listomapkeys", name)); len(keys) != want {
		lab.T.Fatalf("condition not established: %s has %d omap keys, want %d: %q", name, len(keys), want, keys)
	}
}

// inconsistency is an object that a deep scrub found inconsistent.
type inconsistency struct {
	Object struct {
		Name string `json:"name"`
	} `json:"object"`
	Errors []string `json:"errors"`
}

// onlyOmapDiffers tells whether the object is the only inconsistent one, and only because of
// its omap.
func onlyOmapDiffers(found []inconsistency, name string) bool {
	return len(found) == 1 && found[0].Object.Name == name && slices.Equal(found[0].Errors, []string{"omap_digest_mismatch"})
}

// deepScrub waits for a deep scrub of the placement group and returns what it found. It asks
// only once, because another deep scrub would clear the result when it starts.
func deepScrub(lab *harness.Lab) []inconsistency {
	lab.T.Helper()
	before := readGroup(lab)
	lab.Exec("ceph", "pg", "deep-scrub", before.ID)
	for asked := time.Now(); readGroup(lab).DeepScrub == before.DeepScrub; time.Sleep(time.Second) {
		if time.Since(asked) > 3*time.Minute {
			lab.T.Fatalf("condition not established: no deep scrub in three minutes: %+v", readGroup(lab))
		}
	}
	out := lab.Exec("rados", "list-inconsistent-obj", before.ID, "--format", "json")
	lab.T.Logf("inconsistent objects: %s", out)
	return harness.Decode[struct {
		Inconsistent []inconsistency `json:"inconsistents"`
	}](lab.T, out).Inconsistent
}
