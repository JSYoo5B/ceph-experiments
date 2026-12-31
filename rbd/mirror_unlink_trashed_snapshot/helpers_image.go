package mirror_unlink_trashed_snapshot

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/testcontainers/testcontainers-go"
)

const (
	pool      = "tc-rbd-unlink"
	imageName = "primary"
	image     = pool + "/" + imageName
	imageSize = 4 << 20
)

// payload returns the data of a whole image. It differs in every byte between the seeds.
func payload(seed int) []byte {
	data := make([]byte, imageSize)
	for i := range data {
		data[i] = byte((i*37+seed)%251 + 1)
	}
	return data
}

// createMirroredImage creates the image on the source, mirrors it by snapshots and waits
// until the destination has its data.
func createMirroredImage(lab *harness.Lab, data []byte) {
	lab.T.Helper()
	lab.ExecIn(lab.RBDMirror.Source.Client, "rbd", "create", image, "--size", "4M", "--image-feature", "layering,exclusive-lock")
	writeImage(lab, data)
	onSource(lab, "mirror", "image", "enable", image, "snapshot")
	waitForData(lab, data)
}

// writeAndSnapshot replaces all data on the source, takes a mirror snapshot and returns it.
func writeAndSnapshot(lab *harness.Lab, data []byte) snapshot {
	lab.T.Helper()
	writeImage(lab, data)
	before := listSnapshots(lab)
	onSource(lab, "mirror", "image", "snapshot", image)
	return newMirrorSnapshot(lab, before)
}

// onSource runs rbd on the source with the identity of the mirror and returns its output.
func onSource(lab *harness.Lab, args ...string) string {
	lab.T.Helper()
	out, err := lab.RBDMirror.Forward.SourceRBD(lab.Ctx, args...)
	if err != nil {
		lab.T.Fatal(err)
	}
	return string(out)
}

// writeImage imports a diff with all data, because the rbd command has no other way to write
// a file into an existing image.
func writeImage(lab *harness.Lab, data []byte) {
	lab.T.Helper()
	client := lab.RBDMirror.Source.Client
	diff := append([]byte("rbd diff v1\n"), 's')
	diff = binary.LittleEndian.AppendUint64(diff, imageSize)
	diff = append(diff, 'w')
	diff = binary.LittleEndian.AppendUint64(diff, 0)
	diff = binary.LittleEndian.AppendUint64(diff, uint64(len(data)))
	diff = append(append(diff, data...), 'e')
	const path = "/tmp/write.diff"
	if err := client.CopyToContainer(lab.Ctx, diff, path, 0o600); err != nil {
		lab.T.Fatal(err)
	}
	lab.ExecIn(client, "rbd", "import-diff", path, image, "--no-progress")
}

// waitForData waits until the destination has exactly this data.
func waitForData(lab *harness.Lab, want []byte) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, 4*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (string, bool, error) {
		data, err := exportImage(ctx, lab.RBDMirror.Destination.Client)
		return fmt.Sprintf("%d bytes, %v", len(data), err), err == nil && bytes.Equal(data, want), nil
	})
	if err != nil {
		lab.T.Fatalf("the image was not copied to the destination: %v, last %s", err, last.Value)
	}
}

func exportImage(ctx context.Context, client testcontainers.Container) ([]byte, error) {
	const path = "/tmp/export"
	code, out, err := harness.ExecCombined(ctx, client, "sh", "-c", `rm -f "$1" && exec rbd export "$0" "$1" --no-progress`, image, path)
	if err != nil || code != 0 {
		return nil, fmt.Errorf("export: exit code %d, %v: %s", code, err, out)
	}
	reader, err := client.CopyFileFromContainer(ctx, path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()
	return io.ReadAll(reader)
}
