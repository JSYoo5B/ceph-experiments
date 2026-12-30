package user_modify_drops_user_policy_test

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

const (
	user       = "tc-denied"
	policyName = "no-buckets"
	policy     = `{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Action":"s3:CreateBucket","Resource":"*"}]}`
)

// TestUserModifyPolicy reports whether radosgw-admin user modify removes the
// inline policy of the user.
func TestUserModifyPolicy(t *testing.T) {
	// Given a user that can create buckets until an inline policy denies it.
	lab := harness.Start(t)
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "caps", "add", "--access-key", lab.S3.AccessKey, "--caps", "user-policy=*")
	target := createUser(t, lab)
	if r := createBucket(t, lab, target, "tc-before-policy"); r.Status != http.StatusOK {
		t.Fatalf("control not established: a bucket without a policy: %+v", r)
	}
	harness.S3Require(t, iam(t, lab, url.Values{
		"Action": {"PutUserPolicy"}, "UserName": {user}, "PolicyName": {policyName}, "PolicyDocument": {policy},
	}), http.StatusOK)
	if got := observe(t, lab, target, "tc-with-policy"); !got.enforced() {
		t.Fatalf("control not established: the policy before the change of the user: %+v", got)
	}

	// When an administrator changes the display name of the user.
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "user", "modify", "--uid", user, "--display-name", "another name")

	// Then an affected version has dropped the policy and the user creates a
	// bucket, and a fixed one still denies it.
	lab.Report(judge(observe(t, lab, target, "tc-after-modify")))
}

// createUser creates the target user and returns a client for it.
func createUser(t *testing.T, lab *harness.Lab) harness.S3Client {
	t.Helper()
	created, err := lab.Gateway.CreateUser(lab.Ctx, rgw.UserConfig{ID: user, DisplayName: "user with a policy"})
	if err != nil {
		t.Fatal(err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey, err = created.CreationKey().Credentials()
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// observe lists the policies of the user, and lets the user create a bucket.
func observe(t *testing.T, lab *harness.Lab, target harness.S3Client, bucket string) outcome {
	t.Helper()
	r := iam(t, lab, url.Values{"Action": {"ListUserPolicies"}, "UserName": {user}})
	o := outcome{List: answer{r.Code, harness.S3ErrorCode(r.Body)}}
	if r.Code == http.StatusOK {
		var list struct {
			Names []string `xml:"ListUserPoliciesResult>PolicyNames>member"`
		}
		if err := xml.Unmarshal(r.Body, &list); err != nil {
			t.Fatal(err)
		}
		o.Policies = list.Names
	}
	o.Create = createBucket(t, lab, target, bucket)
	t.Logf("%s: %+v", bucket, o)
	return o
}

// createBucket sends CreateBucket. The buckets go with the cluster.
func createBucket(t *testing.T, lab *harness.Lab, client harness.S3Client, name string) answer {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, client, "s3", http.MethodPut, "/"+name, nil, nil)
	return answer{r.Code, harness.S3ErrorCode(r.Body)}
}

// iam sends an IAM request of the user of the lab, who may manage user policies.
func iam(t *testing.T, lab *harness.Lab, parameters url.Values) harness.S3Response {
	t.Helper()
	return harness.S3Do(t, lab.Ctx, lab.S3, "iam", http.MethodPost, "/", []byte(parameters.Encode()),
		http.Header{"Content-Type": {"application/x-www-form-urlencoded"}})
}
