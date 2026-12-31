package user_modify_drops_user_policy

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestUserModify changes the display name of a user that has an inline policy.
func TestUserModify(t *testing.T) {
	// Given a user that can create buckets until it gets an inline policy that denies it.
	lab := harness.Start(t)
	allowPolicyRequests(lab)
	client := createUser(lab, "tc-user")
	requireCreated(t, createBucket(lab, client, "tc-before-policy"))
	putUserPolicy(lab, "tc-user", "no-buckets", `{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Action":"s3:CreateBucket","Resource":"*"}]}`)
	requireListed(t, listUserPolicies(lab, "tc-user"), "no-buckets")
	requireDenied(t, createBucket(lab, client, "tc-with-policy"))

	// When an administrator changes the display name of the user.
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "user", "modify", "--uid", "tc-user", "--display-name", "another name")

	// Then the policy is still in force. The defect is reproduced if it is gone, so that the
	// user can create a bucket.
	policies := listUserPolicies(lab, "tc-user")
	bucket := createBucket(lab, client, "tc-after-modify")
	switch {
	case policies.none() && bucket == created:
		lab.Reproduced("the inline policy of the user is gone, and the user created a bucket that the policy denied")
	case policies.only("no-buckets") && bucket == denied:
		lab.NotReproduced()
	default:
		t.Fatalf("the policy is neither in force nor gone: the list %+v, a new bucket %+v", policies, bucket)
	}
}
