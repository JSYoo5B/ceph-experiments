package multi_delete_leaves_version_readable

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type deleteCase struct {
	key string
	// versions are the entries for the key in the request, in their order: the newer version
	// of the key and one that does not exist.
	versions []string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

const (
	newer   = "the newer version"
	unknown = "a version that does not exist"
)

// TestDeleteVersions deletes the newer one of two versions of a key with DeleteObjects.
func TestDeleteVersions(t *testing.T) {
	// The cases share the cluster: each has a key of its own, and none changes the cluster.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, bucket, "Enabled")
	for name, c := range map[string]deleteCase{
		"only the version": {
			key: "alone", versions: []string{newer},
			reproducesOnAffected: false,
		},
		"the version after one that does not exist": {
			key: "last", versions: []string{unknown, newer},
			reproducesOnAffected: false,
		},
		"the version before one that does not exist": {
			key: "first", versions: []string{newer, unknown},
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testDelete(lab.In(t), c) })
	}
}

func testDelete(lab *harness.Lab, c deleteCase) {
	// Given a key with two versions.
	const oldData, newData = "old data", "new data"
	oldID := putVersion(lab, c.key, oldData)
	newID := putVersion(lab, c.key, newData)
	requireListed(lab, c.key, newID, oldID)
	requireAnswer(lab.T, getVersion(lab, c.key, newID), answer{http.StatusOK, newData})

	// When one request deletes the newer version, and also names a version that does not
	// exist. The gateway reports both as deleted, and the listing no longer has the version.
	ids := map[string]string{newer: newID, unknown: "doesnotexist"}
	deleteVersions(lab, c.key, ids, c.versions)
	requireListed(lab, c.key, oldID)

	// Then the version cannot be read any more. The defect is reproduced if it still has its
	// data.
	got := getVersion(lab, c.key, newID)
	requireAnswer(lab.T, getVersion(lab, c.key, oldID), answer{http.StatusOK, oldData})
	deleted, readable := answer{Status: http.StatusNotFound}, answer{http.StatusOK, newData}
	if !c.reproducesOnAffected {
		requireAnswer(lab.T, got, deleted)
		return
	}
	switch got {
	case readable:
		lab.Reproduced("a version that DeleteObjects has deleted can still be read by its ID")
	case deleted:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the deleted version is neither gone nor intact: %+v", got)
	}
}
