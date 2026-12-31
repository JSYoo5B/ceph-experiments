package mirror_resume_checkpoint

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/testcontainers/testcontainers-go"
)

const (
	pool  = "tc-rbd-checkpoint"
	image = pool + "/resumed"

	imageSize  = 16 << 20
	objectSize = 256 << 10
)

// payload returns the data of a whole image. It differs in every object between the seeds.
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
	source := lab.RBDMirror.Source.Client
	lab.ExecIn(source, "rbd", "create", image, "--size", "16M", "--object-size", "256K", "--image-feature", "layering,exclusive-lock")
	writeImage(lab, source, 0, data)
	onSource(lab, "mirror", "image", "enable", image, "snapshot")
	waitForData(lab, lab.RBDMirror.Destination.Client, data)
}

// writeAndSnapshot replaces all data on the source, takes a mirror snapshot and returns its
// ID.
func writeAndSnapshot(lab *harness.Lab, data []byte) uint64 {
	lab.T.Helper()
	source := lab.RBDMirror.Source.Client
	writeImage(lab, source, 0, data)
	if got, err := exportImage(lab.Ctx, source); err != nil || !bytes.Equal(got, data) {
		lab.T.Fatalf("condition not established: the source has other data than written: %d bytes, %v", len(got), err)
	}
	onSource(lab, "mirror", "image", "snapshot", image)
	return newestPrimarySnapshot(lab)
}

// onSource runs rbd on the source with the identity of the mirror.
func onSource(lab *harness.Lab, args ...string) {
	lab.T.Helper()
	if _, err := lab.RBDMirror.Forward.SourceRBD(lab.Ctx, args...); err != nil {
		lab.T.Fatal(err)
	}
}

// writeImage writes data at the offset of the image. It imports a diff, because the rbd
// command has no other way to write a file into an existing image.
func writeImage(lab *harness.Lab, client testcontainers.Container, offset uint64, data []byte) {
	lab.T.Helper()
	diff := append([]byte("rbd diff v1\n"), 's')
	diff = binary.LittleEndian.AppendUint64(diff, imageSize)
	diff = append(diff, 'w')
	diff = binary.LittleEndian.AppendUint64(diff, offset)
	diff = binary.LittleEndian.AppendUint64(diff, uint64(len(data)))
	diff = append(append(diff, data...), 'e')
	const path = "/tmp/write.diff"
	if err := client.CopyToContainer(lab.Ctx, diff, path, 0o600); err != nil {
		lab.T.Fatal(err)
	}
	lab.ExecIn(client, "rbd", "import-diff", path, image, "--no-progress")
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

// waitForData waits until the image has exactly this data.
func waitForData(lab *harness.Lab, client testcontainers.Container, want []byte) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, 4*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (string, bool, error) {
		data, err := exportImage(ctx, client)
		return fmt.Sprintf("%d bytes, %v", len(data), err), err == nil && bytes.Equal(data, want), nil
	})
	if err != nil {
		lab.T.Fatalf("the image was not copied to the other cluster: %v, last %s", err, last.Value)
	}
}

// objects tells for each object of the image on the destination whether it has the "old" or
// the "new" data, or "other" data.
type objects []string

// readObjects reads the image on the destination. An export can fail while the receiver
// works on the image, so it tries for two minutes.
func readObjects(lab *harness.Lab, old, latest []byte) objects {
	lab.T.Helper()
	read, err := harness.Poll(lab.Ctx, 2*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) ([]byte, bool, error) {
		data, err := exportImage(ctx, lab.RBDMirror.Destination.Client)
		if err != nil {
			lab.T.Log(err)
		}
		return data, err == nil, nil
	})
	if err != nil {
		lab.T.Fatalf("read the image on the destination: %v", err)
	}
	found, err := compareObjects(read.Value, old, latest)
	if err != nil {
		lab.T.Fatal(err)
	}
	return found
}

func compareObjects(data, old, latest []byte) (objects, error) {
	if len(data) != len(latest) || len(old) != len(latest) || len(latest)%objectSize != 0 {
		return nil, fmt.Errorf("the image has %d bytes, want %d", len(data), len(latest))
	}
	var found objects
	for start := 0; start < len(data); start += objectSize {
		end := start + objectSize
		switch {
		case bytes.Equal(data[start:end], latest[start:end]):
			found = append(found, "new")
		case bytes.Equal(data[start:end], old[start:end]):
			found = append(found, "old")
		default:
			found = append(found, "other")
		}
	}
	return found, nil
}

// indexes returns the indexes of the objects that are in this state.
func (o objects) indexes(state string) []int {
	var found []int
	for i, s := range o {
		if s == state {
			found = append(found, i)
		}
	}
	return found
}

func (o objects) String() string {
	return fmt.Sprintf("%d new, old %v, other %v", len(o.indexes("new")), o.indexes("old"), o.indexes("other"))
}

func (o objects) allNew() bool { return len(o) > 0 && len(o.indexes("new")) == len(o) }

// onlyOld tells whether the object with this index is old and all others are new.
func (o objects) onlyOld(index uint64) bool {
	return index < uint64(len(o)) && o[index] == "old" && len(o.indexes("new")) == len(o)-1
}

func requireAllNew(t *testing.T, o objects) {
	t.Helper()
	if !o.allNew() {
		t.Fatalf("the kill came too late for the object at the checkpoint, but the copy is not exact: %s", o)
	}
}
