package ec_async_recovery_below_min_size

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

func findOSD(lab *harness.Lab, id int) *ceph.OSDContainer {
	lab.T.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	for _, osd := range osds {
		if osd.ID == id {
			return osd
		}
	}
	lab.T.Fatalf("no container has osd.%d", id)
	return nil
}

func stopOSD(lab *harness.Lab, osd *ceph.OSDContainer) {
	lab.T.Helper()
	timeout := 30 * time.Second
	if err := osd.Stop(lab.Ctx, &timeout); err != nil {
		lab.T.Fatal(err)
	}
	waitUp(lab, osd.ID, false)
}

func startOSD(lab *harness.Lab, osd *ceph.OSDContainer) {
	lab.T.Helper()
	if err := osd.Start(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
	waitUp(lab, osd.ID, true)
}

// waitUp waits until the monitors report the OSD as up or down and the placement
// group has finished peering.
func waitUp(lab *harness.Lab, id int, up bool) {
	lab.T.Helper()
	_, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(context.Context) (bool, bool, error) {
		osds := harness.Decode[struct {
			OSDs []struct {
				ID int `json:"osd"`
				Up int `json:"up"`
			} `json:"osds"`
		}](lab.T, lab.Exec("ceph", "osd", "dump", "--format", "json")).OSDs
		for _, osd := range osds {
			if osd.ID == id {
				return up, (osd.Up == 1) == up, nil
			}
		}
		return false, false, fmt.Errorf("the map has no osd.%d", id)
	})
	if err != nil {
		lab.T.Fatalf("condition not established: osd.%d up %t: %v", id, up, err)
	}
	// The primary reports its new state to the manager every few seconds.
	time.Sleep(10 * time.Second)
	if state := readGroup(lab).State; strings.Contains(state, "peering") {
		lab.T.Fatalf("condition not established: the placement group is still %s", state)
	}
}
