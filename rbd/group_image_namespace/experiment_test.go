package group_image_namespace

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type membershipCase struct {
	// operation is also the name of the defect.
	operation string
	// options names the pool, the namespace, the group and the image each with an option of
	// its own, such as --group-namespace.
	options bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestGroupImageNamespace adds an image to a group in a namespace, or removes it. The default
// namespace has a group and an image of the same names.
func TestGroupImageNamespace(t *testing.T) {
	// The cases share the cluster: each has groups and images of its own.
	lab := harness.Start(t)
	lab.Exec("rbd", "pool", "init", pool)
	lab.Exec("rbd", "namespace", "create", pool+"/"+namespace)
	for name, c := range map[string]membershipCase{
		"add with one argument for each": {
			operation: "add", options: false,
			reproducesOnAffected: false,
		},
		"remove with one argument for each": {
			operation: "remove", options: false,
			reproducesOnAffected: false,
		},
		"add with options": {
			operation: "add", options: true,
			reproducesOnAffected: true,
		},
		"remove with options": {
			operation: "remove", options: true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testMembership(lab.In(t), c) })
	}
}

func testMembership(lab *harness.Lab, c membershipCase) {
	// Given a group and an image in the namespace and in the default one. Before a removal
	// both groups have their image, and before an addition none has.
	group, image := createGroups(lab)
	before, changed := groups{}, groups{Named: true, Default: false}
	if c.operation == "remove" {
		lab.Exec("rbd", "group", "image", "add", pool+"/"+namespace+"/"+group, pool+"/"+namespace+"/"+image)
		lab.Exec("rbd", "group", "image", "add", pool+"/"+group, pool+"/"+image)
		before, changed = groups{Named: true, Default: true}, groups{Named: false, Default: true}
	}
	requireGroups(lab.T, readGroups(lab, group, image), before)

	// When the image in the namespace is added to the group there, or removed.
	if c.options {
		lab.Exec("rbd", "group", "image", c.operation,
			"--group-pool", pool, "--group-namespace", namespace, "--group", group,
			"--image-pool", pool, "--image-namespace", namespace, "--image", image)
	} else {
		lab.Exec("rbd", "group", "image", c.operation, pool+"/"+namespace+"/"+group, pool+"/"+namespace+"/"+image)
	}

	// Then only the group in the namespace has changed. The defect is reproduced if only the
	// one in the default namespace has.
	got := readGroups(lab, group, image)
	if !c.reproducesOnAffected {
		requireGroups(lab.T, got, changed)
		return
	}
	switch got {
	case groups{Named: changed.Default, Default: changed.Named}:
		lab.Defect(c.operation).Reproduced(c.operation + " changed only the default group")
	case changed:
		lab.Defect(c.operation).NotReproduced()
	default:
		lab.T.Fatalf("unexpected members after %s: %+v", c.operation, got)
	}
}
