package lifecycle_expiration_header

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type headerCase struct {
	bucket string
	// expirationDays is when the lifecycle rule expires current versions, and
	// noncurrentDays when it expires noncurrent ones. Zero is never.
	expirationDays, noncurrentDays int
	// key is in the prefix docs/ of the rule or not.
	key string
	// versionID is the version that the request names.
	versionID requestedVersion
	// announcedDays is the expiration that the header must announce. Zero is no header.
	announcedDays int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestLifecycleExpirationHeader reads objects of versioned buckets and looks at the header
// x-amz-expiration, which announces when lifecycle expires the object.
func TestLifecycleExpirationHeader(t *testing.T) {
	// The cases share the cluster: each has a bucket with a lifecycle rule of its own, and
	// none changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]headerCase{
		"a rule for noncurrent versions and no version ID": {
			bucket: "tc-noncurrent-plain", noncurrentDays: 30,
			key: "docs/key", versionID: none, announcedDays: 0,
			reproducesOnAffected: true,
		},
		"a rule for noncurrent versions and the ID of the current version": {
			bucket: "tc-noncurrent-current-id", noncurrentDays: 30,
			key: "docs/key", versionID: current, announcedDays: 0,
			reproducesOnAffected: true,
		},
		"a rule for noncurrent versions and the ID of the older version": {
			bucket: "tc-noncurrent-older-id", noncurrentDays: 30,
			key: "docs/key", versionID: older, announcedDays: 0,
			reproducesOnAffected: true,
		},
		"a rule for noncurrent versions and a key outside its prefix": {
			bucket: "tc-noncurrent-outside", noncurrentDays: 30,
			key: "other/key", versionID: none, announcedDays: 0,
			reproducesOnAffected: false,
		},
		"a rule for all versions and no version ID": {
			bucket: "tc-both-plain", expirationDays: 7, noncurrentDays: 90,
			key: "docs/key", versionID: none, announcedDays: 7,
			reproducesOnAffected: true,
		},
		"a rule for all versions and the ID of the current version": {
			bucket: "tc-both-current-id", expirationDays: 7, noncurrentDays: 90,
			key: "docs/key", versionID: current, announcedDays: 0,
			reproducesOnAffected: true,
		},
		"a rule for all versions and the ID of the older version": {
			bucket: "tc-both-older-id", expirationDays: 7, noncurrentDays: 90,
			key: "docs/key", versionID: older, announcedDays: 0,
			reproducesOnAffected: true,
		},
		"a rule for all versions and a key outside its prefix": {
			bucket: "tc-both-outside", expirationDays: 7, noncurrentDays: 90,
			key: "other/key", versionID: none, announcedDays: 0,
			reproducesOnAffected: false,
		},
	} {
		t.Run(name, func(t *testing.T) { testHeader(lab.In(t), c) })
	}
}

func testHeader(lab *harness.Lab, c headerCase) {
	// Given a versioned bucket with two versions of the key and a lifecycle rule for docs/.
	lab.OwnBuckets(c.bucket)
	harness.RGWSetVersioning(lab.T, lab.Ctx, lab.S3, c.bucket, "Enabled")
	path := "/" + c.bucket + "/" + c.key
	versions := putTwoVersions(lab, path)
	setLifecycle(lab, c.bucket, rule{ID: ruleID, Prefix: "docs/", ExpirationDays: c.expirationDays, NoncurrentDays: c.noncurrentDays})

	// When GET and HEAD read the key, with or without a version ID.
	read := versions[current]
	if c.versionID == older {
		read = versions[older]
	}
	got := readExpiration(lab, path, c.versionID, read)

	// Then the header announces when the rule expires current versions, and there is none if
	// the rule does not, or if the request names a version. The defect is reproduced if it
	// announces the expiration of noncurrent versions.
	if !c.reproducesOnAffected {
		requireExpiration(lab.T, got, expirationAfter(read, c.announcedDays))
		return
	}
	switch got {
	case expirationAfter(read, c.announcedDays):
		lab.NotReproduced()
	case expirationAfter(read, c.noncurrentDays):
		lab.Reproduced("the header announces the expiration of noncurrent versions")
	default:
		lab.T.Fatalf("the header announces neither the right expiration nor that of noncurrent versions: %+v", got)
	}
}
