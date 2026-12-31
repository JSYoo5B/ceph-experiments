package post_policy_bucket_field_override

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type formCase struct {
	// signedFor is the bucket that the policy of the form requires, and sentTo is the bucket
	// in the URL. Both belong to the user who signs the form.
	signedFor, sentTo string
	// fields are additional fields of the form.
	fields map[string]string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestPostPolicyBucketField uploads an object with a browser form whose policy allows only
// one bucket.
func TestPostPolicyBucketField(t *testing.T) {
	// The cases share the cluster: each has buckets of its own, and none changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]formCase{
		"sent to the bucket of the policy": {
			signedFor: "tc-post-own", sentTo: "tc-post-own",
			reproducesOnAffected: false,
		},
		"sent to another bucket": {
			signedFor: "tc-post-signed", sentTo: "tc-post-other",
			reproducesOnAffected: false,
		},
		"sent to another bucket with a field that names the one of the policy": {
			signedFor: "tc-post-field-signed", sentTo: "tc-post-field-other",
			fields:               map[string]string{"bucket": "tc-post-field-signed"},
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testForm(lab.In(t), c) })
	}
}

func testForm(lab *harness.Lab, c formCase) {
	// Given the buckets and a signed policy that allows every key in one of them.
	lab.OwnBuckets(c.signedFor)
	if c.sentTo != c.signedFor {
		lab.OwnBuckets(c.sentTo)
	}
	policy := signPolicy(lab, `[{"bucket":"`+c.signedFor+`"},["starts-with","$key",""]]`)

	// When a form with this policy uploads an object.
	got := postForm(lab, c.sentTo, policy, c.fields)

	// Then the gateway refuses the form for another bucket. The defect is reproduced if it
	// stores the object there.
	if !c.reproducesOnAffected {
		if c.sentTo == c.signedFor {
			requireStored(lab.T, got)
		} else {
			requireRefused(lab.T, got)
		}
		return
	}
	switch got {
	case stored:
		lab.Reproduced("a form that was signed for another bucket stored its object")
	case refused:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the form was neither stored nor refused for its policy: %+v", got)
	}
}
