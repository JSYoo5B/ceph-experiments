package rollback_missing_in_fast_diff

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strconv"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	pool = "tc-pool"
	// objectSize is the default size of the objects of an image.
	objectSize = 4 << 20
	// written is the size of the data in an image, which is four objects.
	written = 4 * objectSize
)

// fillProgram writes through librbd.
//
//go:embed fill_image.py
var fillProgram string

// fill writes the letter to the first size bytes of the image.
func fill(lab *harness.Lab, name, letter string, size int64) {
	lab.T.Helper()
	lab.Python(fillProgram, pool, name, letter, strconv.FormatInt(size, 10))
}

// createImage creates an image with an object map, which a fast diff reads.
func createImage(lab *harness.Lab, image, size string) {
	lab.T.Helper()
	lab.Exec("rbd", "create", image, "--size", size, "--image-feature", "layering,exclusive-lock,object-map,fast-diff")
}

// requireFastDiff requires that the object maps are valid. A diff does not use them otherwise.
func requireFastDiff(lab *harness.Lab, spec string) {
	lab.T.Helper()
	info := harness.Decode[struct {
		Features []string `json:"features"`
		Flags    []string `json:"flags"`
	}](lab.T, lab.Exec("rbd", "info", spec, "--format", "json"))
	if !slices.Contains(info.Features, "fast-diff") || len(info.Flags) != 0 {
		lab.T.Fatalf("condition not established: %s has no valid object map: %+v", spec, info)
	}
}

// extent is a changed range of an image. Exists tells whether it has data after the change.
type extent struct {
	Offset, Length int64
	Exists         bool
}

// parseDiff reads the JSON list of a diff, which has the boolean as text.
func parseDiff(raw string) ([]extent, error) {
	var list []struct {
		Offset int64  `json:"offset"`
		Length int64  `json:"length"`
		Exists string `json:"exists"`
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, err
	}
	var extents []extent
	for _, e := range list {
		extents = append(extents, extent{e.Offset, e.Length, e.Exists == "true"})
	}
	return extents, nil
}

// diff lists the changes of spec since the snapshot from. A diff of whole objects is a fast
// one, which only reads the object maps. The other one asks the OSDs.
func diff(lab *harness.Lab, spec, from string, wholeObjects bool) []extent {
	lab.T.Helper()
	args := []string{"rbd", "diff", spec, "--from-snap", from, "--format", "json"}
	if wholeObjects {
		args = append(args, "--whole-object")
	}
	extents, err := parseDiff(lab.Exec(args...))
	if err != nil {
		lab.T.Fatalf("%q: %v", args, err)
	}
	lab.T.Logf("%q: %+v", args, extents)
	return extents
}

// size returns the number of bytes in the extents that have data.
func size(extents []extent) int64 {
	var n int64
	for _, e := range extents {
		if e.Exists {
			n += e.Length
		}
	}
	return n
}
