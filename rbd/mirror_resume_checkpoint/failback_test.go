package mirror_resume_checkpoint_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/testcontainers/testcontainers-go"
)

// requireFailback completes the planned failover of image, which is demoted on
// the source and has the content data on both sides. It promotes the
// destination without force, requires the new roles, and requires that the next
// write and snapshot of the new primary replicate back to the source.
func requireFailback(t *testing.T, ctx context.Context, mirror harness.RBDMirrorPair, image string, data []byte) {
	t.Helper()
	const offset, length = 2 << 20, 1 << 20
	source, destination := mirror.Source.Client, mirror.Destination.Client
	promote(t, ctx, destination, image)
	requirePrimary(t, ctx, destination, image, true)
	requirePrimary(t, ctx, source, image, false)
	final := bytes.Clone(data)
	patch := harness.RBDPayload(length, 89)
	copy(final[offset:], patch)
	harness.RBDWriteRange(t, ctx, destination, image, uint64(len(data)), offset, patch)
	if _, err := mirror.Reverse.SourceRBD(ctx, "mirror", "image", "snapshot", image); err != nil {
		t.Fatal(err)
	}
	waitBytes(t, ctx, source, image, final)
	t.Logf("%s was promoted without force and replicated back", image)
}

// promote retries until the demotion has reached the destination.
func promote(t *testing.T, parent context.Context, client testcontainers.Container, image string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var last string
	for {
		attempt, stop := context.WithTimeout(ctx, 15*time.Second)
		code, out, err := harness.ExecCombined(attempt, client, "rbd", "mirror", "image", "promote", image)
		stop()
		if err == nil && code == 0 {
			return
		}
		last = fmt.Sprintf("exit=%d error=%v output=%s", code, err, out)
		select {
		case <-ctx.Done():
			t.Fatalf("wait for propagated demotion and promote %s: %v; %s", image, ctx.Err(), last)
		case <-ticker.C:
		}
	}
}

func requirePrimary(t *testing.T, ctx context.Context, client testcontainers.Container, image string, expected bool) {
	t.Helper()
	var info map[string]json.RawMessage
	if err := json.Unmarshal([]byte(harness.ExecOutput(t, ctx, client, "rbd", "info", image, "--format", "json")), &info); err != nil {
		t.Fatal(err)
	}
	var mirroring map[string]any
	if err := json.Unmarshal(info["mirroring"], &mirroring); err != nil {
		t.Fatal(err)
	}
	globalID, _ := mirroring["global_id"].(string)
	if mirroring["mode"] != "snapshot" || mirroring["state"] != "enabled" || globalID == "" || mirroring["primary"] != expected {
		t.Fatalf("%s has unexpected mirroring info: %+v; want snapshot mirroring primary=%v", image, mirroring, expected)
	}
}
