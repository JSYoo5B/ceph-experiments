package retained_snapshot_full_pool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/override"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
)

// fullnessChecks are the health checks that low ratios raise.
var fullnessChecks = []string{"OSD_FULL", "OSD_BACKFILLFULL", "OSD_NEARFULL", "POOL_FULL", "POOL_NEARFULL", "POOL_BACKFILLFULL"}

// fillCluster lowers the full ratios and waits until every OSD refuses writes. The returned
// function restores the ratios and waits until no fullness check is left. The ratios are also
// restored at the end of a test that fails before that.
func fillCluster(lab *harness.Lab, ratios ceph.FullRatios) (restore func()) {
	lab.T.Helper()
	observer, err := ceph.Observe(lab.Cluster)
	if err != nil {
		lab.T.Fatal(err)
	}
	original, err := observer.FullRatios(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	handle, err := override.SetFullRatios(lab.Ctx, lab.Cluster, ratios)
	// The handle is never nil, and also a call that failed can have set one of the ratios.
	lab.T.Cleanup(func() {
		ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
		defer stop()
		if err := handle.Restore(ctx); err != nil {
			lab.T.Errorf("restore the full ratios: %v", err)
		}
	})
	if err != nil {
		lab.T.Fatalf("condition not established: lower the full ratios: %v", err)
	}
	waitHealth(lab, observer, func(checks map[string]ceph.HealthCheck) bool { _, ok := checks["OSD_FULL"]; return ok })
	waitFullMap(lab)
	return func() {
		lab.T.Helper()
		if err := handle.Restore(lab.Ctx); err != nil {
			lab.T.Fatalf("condition not established: restore the full ratios: %v", err)
		}
		restored, err := observer.FullRatios(lab.Ctx)
		if err != nil || restored.FSID != original.FSID || restored.Ratios != original.Ratios {
			lab.T.Fatalf("condition not established: the full ratios are %+v (%v), want %+v", restored, err, original)
		}
		waitHealth(lab, observer, func(checks map[string]ceph.HealthCheck) bool {
			return !slices.ContainsFunc(fullnessChecks, func(code string) bool { _, ok := checks[code]; return ok })
		})
	}
}

// waitHealth waits until done accepts the health checks of the cluster.
func waitHealth(lab *harness.Lab, observer *ceph.Observer, done func(map[string]ceph.HealthCheck) bool) {
	lab.T.Helper()
	ctx, stop := context.WithTimeout(lab.Ctx, 3*time.Minute)
	defer stop()
	var codes []string
	for {
		health, err := observer.HealthDetails(ctx)
		if err == nil {
			codes = slices.Sorted(maps.Keys(health.Checks))
			if done(health.Checks) {
				lab.T.Logf("health %s with %v", health.Status, codes)
				return
			}
		}
		select {
		case <-ctx.Done():
			lab.T.Fatalf("condition not established: the health checks are still %v: %v (last error %v)", codes, ctx.Err(), err)
		case <-time.After(time.Second):
		}
	}
}

// waitFullMap waits until every pool has the full flag and every OSD has that map. An OSD
// with an older one can still accept a write.
func waitFullMap(lab *harness.Lab) {
	lab.T.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	ctx, stop := context.WithTimeout(lab.Ctx, 3*time.Minute)
	defer stop()
	for {
		epoch, err := fullMap(ctx, lab.Cluster, osds)
		if err == nil {
			lab.T.Logf("every pool is full in the map %d, and every OSD has it", epoch)
			return
		}
		select {
		case <-ctx.Done():
			lab.T.Fatalf("condition not established: the full map did not reach every OSD: %v: %v", ctx.Err(), err)
		case <-time.After(time.Second):
		}
	}
}

// fullMap returns the epoch of the map in which every pool is full. Its error says what
// still has another map.
func fullMap(ctx context.Context, cluster *ceph.Container, osds []*ceph.OSDContainer) (uint32, error) {
	data, err := cluster.Ceph(ctx, "osd", "dump", "--format", "json")
	if err != nil {
		return 0, err
	}
	var dump struct {
		Epoch uint32 `json:"epoch"`
		Pools []struct {
			Name  string `json:"pool_name"`
			Flags string `json:"flags_names"`
		} `json:"pools"`
		OSDs []struct {
			ID int `json:"osd"`
			Up int `json:"up"`
		} `json:"osds"`
	}
	if err := json.Unmarshal(data, &dump); err != nil {
		return 0, err
	}
	if dump.Epoch == 0 || len(dump.Pools) == 0 || len(dump.OSDs) == 0 {
		return 0, fmt.Errorf("the map has no pools or no OSDs")
	}
	for _, pool := range dump.Pools {
		if !slices.Contains(strings.Split(pool.Flags, ","), "full") {
			return 0, fmt.Errorf("pool %s has the flags %q in the map %d", pool.Name, pool.Flags, dump.Epoch)
		}
	}
	newest := map[int]uint32{}
	for _, osd := range osds {
		if err := readNewestMaps(ctx, osd, newest); err != nil {
			return 0, err
		}
	}
	for _, osd := range dump.OSDs {
		epoch, ok := newest[osd.ID]
		switch {
		case osd.Up != 1:
			return 0, fmt.Errorf("osd.%d is down", osd.ID)
		case !ok:
			return 0, fmt.Errorf("osd.%d has no admin socket in the OSD containers", osd.ID)
		case epoch < dump.Epoch:
			return 0, fmt.Errorf("osd.%d has the map %d, and the full one is %d", osd.ID, epoch, dump.Epoch)
		}
	}
	return dump.Epoch, nil
}

// readNewestMaps adds the epoch of the newest map of every OSD whose admin socket is in the
// container.
func readNewestMaps(ctx context.Context, osd *ceph.OSDContainer, newest map[int]uint32) error {
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	const readStatus = `for s in /var/run/ceph/ceph-osd.*.asok; do timeout 10 ceph --admin-daemon "$s" status || exit 1; done`
	code, reader, err := osd.Exec(ctx, []string{"sh", "-c", readStatus}, tcexec.Multiplexed())
	var out []byte
	if err == nil {
		out, err = io.ReadAll(reader)
	}
	if err != nil || code != 0 {
		return fmt.Errorf("OSD status: exit %d, %v: %.512s", code, err, out)
	}
	for decoder := json.NewDecoder(bytes.NewReader(out)); decoder.More(); {
		var status struct {
			ID        *number `json:"whoami"`
			NewestMap number  `json:"newest_map"`
		}
		if err := decoder.Decode(&status); err != nil {
			return fmt.Errorf("OSD status: %w: %.512s", err, out)
		}
		if status.ID == nil {
			return fmt.Errorf("OSD status without an ID: %.512s", out)
		}
		newest[int(*status.ID)] = uint32(status.NewestMap)
	}
	return nil
}

// number is a number in the status of an OSD, which some releases print as a string.
type number uint32

func (n *number) UnmarshalJSON(data []byte) error {
	value, err := strconv.ParseUint(strings.Trim(string(data), `"`), 10, 32)
	*n = number(value)
	return err
}
