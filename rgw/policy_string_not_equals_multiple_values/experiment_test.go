package policy_string_not_equals_multiple_values

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type listCase struct {
	bucket string
	// excluded are the values of the StringNotEquals condition, a JSON list.
	excluded string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestStringNotEquals lists a bucket that a user may only list if the prefix is not one of
// the excluded ones.
func TestStringNotEquals(t *testing.T) {
	// The cases share the cluster: each has a bucket and a user of its own, and none changes
	// the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]listCase{
		"one prefix is excluded": {
			bucket: "tc-one-value", excluded: `["secret"]`,
			reproducesOnAffected: false,
		},
		"two prefixes are excluded": {
			bucket: "tc-two-values", excluded: `["secret","private"]`,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testList(lab.In(t), c) })
	}
}

func testList(lab *harness.Lab, c listCase) {
	// Given a bucket whose policy allows a user to list it unless the prefix is excluded.
	lab.OwnBuckets(c.bucket)
	user := createUser(lab, c.bucket+"-reader")
	putPolicy(lab, c.bucket, `{"Version":"2012-10-17","Statement":[{
		"Effect":"Allow","Principal":{"AWS":"arn:aws:iam:::user/`+c.bucket+`-reader"},
		"Action":"s3:ListBucket","Resource":"arn:aws:s3:::`+c.bucket+`",
		"Condition":{"StringNotEquals":{"s3:prefix":`+c.excluded+`}}}]}`)

	// When the user lists the bucket with an excluded prefix and with another one.
	secret := list(lab, user, c.bucket, "secret")
	public := list(lab, user, c.bucket, "public")

	// Then the gateway denies only the excluded one. The defect is reproduced if it allows
	// both, because the excluded prefix differs from the other value of the condition.
	if !c.reproducesOnAffected {
		requireDenied(lab.T, secret)
		requireAllowed(lab.T, public)
		return
	}
	switch {
	case secret == allowed && public == allowed:
		lab.Reproduced("StringNotEquals with two values matches a listed value")
	case secret == denied && public == allowed:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the answers for the prefixes: secret %+v, public %+v", secret, public)
	}
}
