package group_image_namespace_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// membership creates two pairs of same-named groups and images, one pair with
// positional arguments as the control, and prints the members of the groups
// after each operation that named the pool and the namespace by options.
//
//go:embed membership.py
var membership string

// TestRBDGroupImageNamespace reports whether "rbd group image add" and
// "remove" ignore --group-namespace and --image-namespace and change the
// same-named group of the default namespace.
func TestRBDGroupImageNamespace(t *testing.T) {
	// Given a pool with a group and an image of the same names in the default
	// namespace and in the namespace "selected". Positional arguments change
	// only the group in "selected".
	lab := harness.Start(t)

	// When the image is added to an empty group, and removed while both groups
	// have it, with options that name the namespace "selected".
	out := lab.Python(membership, "group-ns", "selected")
	t.Log(out)
	groups := harness.Decode[struct{ Add, Remove [][][]string }](t, out)

	// Then an affected client changes the group in the default namespace
	// instead, and a fixed one only the group in "selected".
	lab.Defect("add").Report(judgeMembership(groups.Add, "add"))
	lab.Defect("remove").Report(judgeMembership(groups.Remove, "remove"))
}
