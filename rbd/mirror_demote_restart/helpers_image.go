package mirror_demote_restart

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
func firstContent(image string) []byte { return harness.RBDPayload(imageSize, seeds[image]) }
func newContent(image string) []byte   { return harness.RBDPayload(imageSize, seeds[image]+20) }

// createMirroredImage creates the image on the source, mirrors it by snapshots and waits
// until the destination has its content.
func createMirroredImage(lab *harness.Lab, image string) {
	lab.T.Helper()
	source := lab.RBDMirror.Source.Client
	lab.ExecIn(source, "rbd", "create", image, "--size", "16M", "--object-size", "256K", "--image-feature", "layering,exclusive-lock")
	harness.RBDWriteRange(lab.T, lab.Ctx, source, image, imageSize, 0, firstContent(image))
	onSource(lab, "mirror", "image", "enable", image, "snapshot")
	last, err := harness.Poll(lab.Ctx, 4*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (string, bool, error) {
		data, err := harness.RBDExport(ctx, lab.RBDMirror.Destination.Client, image)
		return fmt.Sprintf("%d bytes, %v", len(data), err), err == nil && bytes.Equal(data, firstContent(image)), nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the destination does not have the content of %s: %v, last %s", image, err, last.Value)
	}
}

// writeNewContent replaces every object of the image without a mirror snapshot.
func writeNewContent(lab *harness.Lab, image string) {
	lab.T.Helper()
	harness.RBDWriteRange(lab.T, lab.Ctx, lab.RBDMirror.Source.Client, image, imageSize, 0, newContent(image))
}

// demote demotes the image on the source, which takes a snapshot of the new content.
func demote(lab *harness.Lab, image string) {
	lab.T.Helper()
	onSource(lab, "mirror", "image", "demote", image)
	data, err := harness.RBDExport(lab.Ctx, lab.RBDMirror.Source.Client, image)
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
