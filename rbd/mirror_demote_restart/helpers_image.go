package mirror_demote_restart

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/testcontainers/testcontainers-go"
)

const (
	pool      = "tc-rbd-demote"
	imageSize = 16 << 20
)

// seeds give each image a content of its own.
var seeds = map[string]int{resumed: 51, removed: 52}

// firstContent and newContent differ in every object.
func firstContent(image string) []byte { return payload(seeds[image]) }
func newContent(image string) []byte   { return payload(seeds[image] + 20) }

// payload returns the content of a whole image without a zero.
func payload(seed int) []byte {
	data := make([]byte, imageSize)
	for i := range data {
		data[i] = byte((i*37+seed)%251 + 1)
	}
	return data
}

// createMirroredImage creates the image on the source, mirrors it by snapshots and waits
// until the destination has its content.
func createMirroredImage(lab *harness.Lab, image string) {
	lab.T.Helper()
	source := lab.RBDMirror.Source.Client
	lab.ExecIn(source, "rbd", "create", image, "--size", "16M", "--object-size", "256K", "--image-feature", "layering,exclusive-lock")
	writeImage(lab, source, image, firstContent(image))
	onSource(lab, "mirror", "image", "enable", image, "snapshot")
	last, err := harness.Poll(lab.Ctx, 4*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (string, bool, error) {
		data, err := exportImage(ctx, lab.RBDMirror.Destination.Client, image)
		return fmt.Sprintf("%d bytes, %v", len(data), err), err == nil && bytes.Equal(data, firstContent(image)), nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the destination does not have the content of %s: %v, last %s", image, err, last.Value)
	}
}

// writeNewContent replaces every object of the image without a mirror snapshot.
func writeNewContent(lab *harness.Lab, image string) {
	lab.T.Helper()
	writeImage(lab, lab.RBDMirror.Source.Client, image, newContent(image))
}

// demote demotes the image on the source, which takes a snapshot of the new content.
func demote(lab *harness.Lab, image string) {
	lab.T.Helper()
	onSource(lab, "mirror", "image", "demote", image)
	data, err := exportImage(lab.Ctx, lab.RBDMirror.Source.Client, image)
	if err != nil || !bytes.Equal(data, newContent(image)) {
		lab.T.Fatalf("condition not established: the demoted %s has other content: %d bytes, %v", image, len(data), err)
	}
}

// removeFromSource removes a demoted image. Its mirroring can only be disabled with force,
// because it is not primary any more.
func removeFromSource(lab *harness.Lab, image string) {
	lab.T.Helper()
	onSource(lab, "mirror", "image", "disable", "--force", image)
	lab.ExecIn(lab.RBDMirror.Source.Client, "rbd", "rm", "--no-progress", image)
}

// onSource runs rbd on the source with the identity of the mirror.
func onSource(lab *harness.Lab, args ...string) {
	lab.T.Helper()
	if _, err := lab.RBDMirror.Forward.SourceRBD(lab.Ctx, args...); err != nil {
		lab.T.Fatal(err)
	}
}

// writeImage replaces the content of the image. It imports a diff, because the rbd command
// has no other way to write a file into an existing image.
func writeImage(lab *harness.Lab, client testcontainers.Container, image string, data []byte) {
	lab.T.Helper()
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

func exportImage(ctx context.Context, client testcontainers.Container, image string) ([]byte, error) {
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

// imageListed tells whether the pool has the image.
func imageListed(ctx context.Context, client testcontainers.Container, image string) (bool, error) {
	code, out, err := harness.ExecCombined(ctx, client, "rbd", "ls", "--format", "json", pool)
	if err != nil || code != 0 {
		return false, fmt.Errorf("list the images: exit code %d, %v: %s", code, err, out)
	}
	names, err := decodeImages(out)
	return slices.Contains(names, image[len(pool)+1:]), err
}

func decodeImages(data []byte) ([]string, error) {
	var names []string
	if err := json.Unmarshal(data, &names); err != nil {
		return nil, fmt.Errorf("decode the image list: %w", err)
	}
	if names == nil || slices.Contains(names, "") {
		return nil, errors.New("the image list is null or has an empty name")
	}
	return names, nil
}
