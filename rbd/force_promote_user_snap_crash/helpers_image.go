package force_promote_user_snap_crash

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/testcontainers/testcontainers-go"
)

const (
	pool = "tc-rbd"
	// dataPool has the data of the images, and pool only their metadata.
	dataPool     = "tc-data"
	size         = 4 << 20
	userSnapshot = "tc-user"
)

// hashProgram opens a snapshot by its ID, because a mirror snapshot has no name that the rbd
// command accepts.
//
//go:embed hash_last_mirror_snapshot.py
var hashProgram string

// createMirroredImage creates the image on the source and mirrors it by snapshots. The first
// snapshot is empty and the second one has the first data. It waits until the destination has
// a complete copy of each.
func createMirroredImage(lab *harness.Lab, image string) {
	lab.T.Helper()
	lab.ExecIn(lab.RBDMirror.Source.Client, "rbd", "create", image, "--size", "4M", "--data-pool", dataPool, "--image-feature", "layering,exclusive-lock")
	onSource(lab, "mirror", "image", "enable", image, "snapshot")
	waitCopy(lab, image, make([]byte, size))
	waitSnapshots(lab, image, copied)
	writeImage(lab, image, payload(1))
	onSource(lab, "mirror", "image", "snapshot", image)
	waitCopy(lab, image, payload(1))
}

func writeNewData(lab *harness.Lab, image string) {
	lab.T.Helper()
	writeImage(lab, image, payload(2))
}

// payload returns the data of a whole image, without a zero. It differs between the seeds.
func payload(seed int) []byte {
	data := make([]byte, size)
	for i := range data {
		data[i] = byte((i*37+seed)%251 + 1)
	}
	return data
}

// writeImage replaces the data of the image on the source. It imports a diff with all data,
// because the rbd command has no other way to write a file into an existing image.
func writeImage(lab *harness.Lab, image string, data []byte) {
	lab.T.Helper()
	client := lab.RBDMirror.Source.Client
	diff := append([]byte("rbd diff v1\n"), 's')
	diff = binary.LittleEndian.AppendUint64(diff, size)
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

func exportImage(ctx context.Context, client testcontainers.Container, image string) ([]byte, error) {
	const path = "/tmp/export"
	code, out, err := harness.ExecCombined(ctx, client, "sh", "-c", `rm -f "$1" && exec rbd export "$0" "$1" --no-progress`, image, path)
	if err != nil || code != 0 {
		return nil, fmt.Errorf("export %s: exit code %d, %v: %s", image, code, err, out)
	}
	reader, err := client.CopyFileFromContainer(ctx, path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()
	return io.ReadAll(reader)
}

// waitCopy waits until the copy of an image has the data.
func waitCopy(lab *harness.Lab, image string, want []byte) {
	lab.T.Helper()
	if _, err := harness.Poll(lab.Ctx, 4*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (struct{}, bool, error) {
		data, err := exportImage(ctx, lab.RBDMirror.Destination.Client, image)
		return struct{}{}, err == nil && bytes.Equal(data, want), nil
	}); err != nil {
		lab.T.Fatalf("condition not established: the copy of %s: %v", image, err)
	}
}

// state is what a copy on the destination shows: whether it is primary, and the hash of its
// data.
type state struct {
	Primary bool
	Hash    string
}

func readImage(lab *harness.Lab, image string) state {
	lab.T.Helper()
	client := lab.RBDMirror.Destination.Client
	info := harness.Decode[struct {
		Mirroring struct{ Primary bool }
	}](lab.T, lab.ExecIn(client, "rbd", "info", "--format", "json", image))
	data, err := exportImage(lab.Ctx, client, image)
	if err != nil {
		lab.T.Fatal(err)
	}
	return state{Primary: info.Mirroring.Primary, Hash: hash(data)}
}

func hash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// hashLastMirrorSnapshot returns the hash of the last complete mirror snapshot of a copy.
func hashLastMirrorSnapshot(lab *harness.Lab, image string) string {
	lab.T.Helper()
	snapshot := lab.ExecIn(lab.RBDMirror.Destination.Client, "python3", "-c", hashProgram, image)
	lab.T.Logf("%s: the complete mirror snapshot has the hash %s; it is zero: %v", image, snapshot, snapshot == hash(make([]byte, size)))
	return snapshot
}

// forcePromote promotes a copy by force and returns the exit code of rbd.
func forcePromote(lab *harness.Lab, image string) int {
	lab.T.Helper()
	ctx, cancel := context.WithTimeout(lab.Ctx, 3*time.Minute)
	defer cancel()
	code, out, err := harness.ExecCombined(ctx, lab.RBDMirror.Destination.Client, "rbd", "mirror", "image", "promote", "--force", image)
	if err != nil {
		lab.T.Fatalf("promote %s: %v: %s", image, err, out)
	}
	lab.T.Logf("promote %s: exit code %d: %.1500s", image, code, strings.TrimSpace(string(out)))
	return code
}

func requirePromoted(t *testing.T, exit int, got state, hash string) {
	t.Helper()
	if exit != 0 || !got.Primary || got.Hash != hash {
		t.Fatalf("control not established: the image without a snapshot of the user: exit code %d, %+v, want the hash %s", exit, got, hash)
	}
}
