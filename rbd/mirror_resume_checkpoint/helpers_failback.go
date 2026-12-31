package mirror_resume_checkpoint

import (
	"context"
	"fmt"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/testcontainers/testcontainers-go"
)

// requireFailback does a planned failover to the destination. It demotes the image on the
// source, promotes it on the destination without force, and requires that the next write and
// snapshot there are copied back to the source.
func requireFailback(lab *harness.Lab) {
	lab.T.Helper()
	source, destination := lab.RBDMirror.Source.Client, lab.RBDMirror.Destination.Client
	data, err := exportImage(lab.Ctx, destination)
	if err != nil {
		lab.T.Fatal(err)
	}
	onSource(lab, "mirror", "image", "demote", image)
	promote(lab, destination)
	requirePrimary(lab, destination, true)
	requirePrimary(lab, source, false)
	const offset, length = 2 << 20, 1 << 20
	patch := payload(89)[:length]
	copy(data[offset:], patch)
	writeImage(lab, destination, offset, patch)
	if _, err := lab.RBDMirror.Reverse.SourceRBD(lab.Ctx, "mirror", "image", "snapshot", image); err != nil {
		lab.T.Fatal(err)
	}
	waitForData(lab, source, data)
	lab.T.Log("the image was promoted without force and copied back")
}

// promote retries for two minutes, until the demotion has reached the cluster.
func promote(lab *harness.Lab, client testcontainers.Container) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, 2*time.Minute, 15*time.Second, 2*time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, client, "rbd", "mirror", "image", "promote", image)
		return fmt.Sprintf("exit code %d, %v: %s", code, err, out), err == nil && code == 0, nil
	})
	if err != nil {
		lab.T.Fatalf("promote the image on the destination: %v; last %s", err, last.Value)
	}
}

func requirePrimary(lab *harness.Lab, client testcontainers.Container, want bool) {
	lab.T.Helper()
	mirroring := harness.Decode[struct {
		Mirroring struct {
			Mode     string `json:"mode"`
			State    string `json:"state"`
			GlobalID string `json:"global_id"`
			Primary  *bool  `json:"primary"`
		} `json:"mirroring"`
	}](lab.T, lab.ExecIn(client, "rbd", "info", image, "--format", "json")).Mirroring
	if mirroring.Mode != "snapshot" || mirroring.State != "enabled" || mirroring.GlobalID == "" || mirroring.Primary == nil || *mirroring.Primary != want {
		lab.T.Fatalf("the image is not mirrored by snapshots with primary %t: %+v", want, mirroring)
	}
}
