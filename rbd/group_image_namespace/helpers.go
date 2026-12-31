package group_image_namespace

import (
	"path"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	pool      = "group-ns"
	namespace = "selected"
)

// groups tells which group has the image of its own namespace: the one in the named namespace
// and the one in the default namespace.
type groups struct{ Named, Default bool }

// createGroups creates an empty group and an image in both namespaces. Both are named after
// the case.
func createGroups(lab *harness.Lab) (group, image string) {
	lab.T.Helper()
	group = path.Base(lab.T.Name())
	image = group + "-img"
	for _, place := range []string{pool, pool + "/" + namespace} {
		lab.Exec("rbd", "group", "create", place+"/"+group)
		lab.Exec("rbd", "create", place+"/"+image, "--size", "1M")
	}
	return group, image
}

func readGroups(lab *harness.Lab, group, image string) groups {
	lab.T.Helper()
	g := groups{
		Named:   hasImage(lab, pool+"/"+namespace+"/"+group, member{pool, namespace, image}),
		Default: hasImage(lab, pool+"/"+group, member{pool, "", image}),
	}
	lab.T.Logf("%s: %+v", group, g)
	return g
}

type member struct{ Pool, Namespace, Image string }

// hasImage tells whether the image is in the group. A group with any other image fails the
// test.
func hasImage(lab *harness.Lab, group string, want member) bool {
	lab.T.Helper()
	members := harness.Decode[[]member](lab.T, lab.Exec("rbd", "group", "image", "list", group, "--format", "json"))
	if len(members) > 1 || len(members) == 1 && members[0] != want {
		lab.T.Fatalf("%s has other images than %+v: %+v", group, want, members)
	}
	return len(members) == 1
}

func requireGroups(t *testing.T, got, want groups) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: the groups have their image: %+v, want %+v", got, want)
	}
}
