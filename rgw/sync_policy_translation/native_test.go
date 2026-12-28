package sync_policy_translation_test

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func TestMultiClusterRGWSyncTranslationFiltering(t *testing.T) {
	testSyncPolicy(t, "bridge")
}

func TestHostNetworkMultiClusterRGWSyncTranslationFiltering(t *testing.T) {
	testSyncPolicy(t, "host")
}

// testSyncPolicy evaluates both defects in one realm, each with its own
// buckets and sync group.
func testSyncPolicy(t *testing.T, network string) {
	lab := harness.Start(t, harness.OnNetwork(network))
	f := newSyncFixture(lab)
	t.Run("priority_tags_owner_class", func(t *testing.T) { testPriority(lab.In(t), f) })
	t.Run("ordinary_user_denial_grant", func(t *testing.T) { testUserMode(lab.In(t), f) })
}

// testPriority reports whether two pipes with the same prefix and overlapping
// tags resolve by priority.
func testPriority(lab *harness.Lab, f *syncFixture) {
	// Given a sync policy from a bucket of user A to a bucket of user B with
	// two pipes for the prefix published/. Both match color=blue, and only the
	// one with the higher priority matches color=red.
	c := newPriorityCase(lab, f)
	low := c.createPipe("low-standard", 1, "STANDARD", "blue")
	high := c.createPipe("high-ia", 7, "STANDARD_IA", "red", "blue")
	c.waitPolicy()

	// When A writes objects that the pipes match and others that they do not,
	// and writes another blue one after the high pipe is removed.
	var o priorityObservation
	c.writeObjects()
	c.observeBothPipes(&o, high)
	c.removePipe(high)
	c.writeFallback()
	c.observeLowPipe(&o, low)
	c.removePolicy()

	// Then an affected version lets one pipe decide without regard to the
	// priority: red is missing or blue has the class of the low pipe. A
	// correct one gives both STANDARD_IA and only the last object STANDARD.
	lab.Defect("priority_tags_owner_class").Report(judgePriority(o))
}

// testUserMode reports whether a pipe that acts as ordinary user B replicates
// an object of user A that B may not read at the source.
func testUserMode(lab *harness.Lab, f *syncFixture) {
	// Given a pipe that acts as user B, and two objects of user A, of which B
	// may read only one. B's own requests at the source confirm that.
	c := newUserModeCase(lab, f)
	c.write(deniedObject, c.aclOnly)
	c.write(readableObject, c.aclAndData)
	o := userModeObservation{directRead: c.readAsUser()}

	// When the pipe has processed both objects, and then A lets B read the
	// denied one, too.
	c.observeBeforeGrant(&o)
	c.grantRead(deniedObject)
	c.observeAfterGrant(&o)
	c.removePolicy()

	// Then an affected version has replicated the denied object before the
	// grant, and a correct one replicates it only after the grant.
	lab.Defect("ordinary_user_denial_grant").Report(judgeUserMode(o))
}
