package policy_string_not_equals_multiple_values_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	oneValue, twoValues = "tc-one-value", "tc-two-values"
	// policy allows the user "tc-reader" to list the bucket %s unless the prefix is
	// one of the values %s.
	policy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":"arn:aws:iam:::user/tc-reader"},"Action":"s3:ListBucket","Resource":"arn:aws:s3:::%s","Condition":{"StringNotEquals":{"s3:prefix":%s}}}]}`
)

// TestStringNotEquals reports whether a bucket policy allows a request whose value
// is in the list of a StringNotEquals condition.
func TestStringNotEquals(t *testing.T) {
	// Given two buckets that a user may list unless the prefix is excluded. One
	// excludes a single prefix and the other one two.
	lab := harness.Start(t)
	lab.OwnBuckets(oneValue, twoValues)
	reader := createUser(t, lab, "tc-reader")
	for bucket, values := range map[string]string{oneValue: `["secret"]`, twoValues: `["secret","private"]`} {
		harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"?policy", fmt.Appendf(nil, policy, bucket, values), nil), http.StatusOK, http.StatusNoContent)
	}

	// When the user lists both buckets with an excluded and another prefix.
	list := func(bucket, prefix string) answer {
		return do(t, lab, reader, http.MethodGet, "/"+bucket+"?prefix="+prefix, nil, nil)
	}
	o := observation{
		One: answers{Excluded: list(oneValue, "secret"), Other: list(oneValue, "public")},
		Two: answers{Excluded: list(twoValues, "secret"), Other: list(twoValues, "public")},
	}

	// Then an affected version allows the excluded prefix of the list with two
	// values, because it differs from the second one. A fixed one denies it.
	lab.Report(judge(o))
}

// do sends a request and returns its answer.
func do(t *testing.T, lab *harness.Lab, client harness.S3Client, method, path string, body []byte, headers http.Header) answer {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, client, "s3", method, path, body, headers)
	a := answer{Status: r.Code}
	if r.Code != http.StatusOK {
		a.Error = harness.S3ErrorCode(r.Body)
	}
	t.Logf("%s %s: %+v", method, path, a)
	return a
}

// createUser creates the user and returns a client with its key.
func createUser(t *testing.T, lab *harness.Lab, uid string) harness.S3Client {
	t.Helper()
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	out := harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "user", "create", "--uid", uid, "--display-name", uid)
	if json.Unmarshal(out, &user) != nil || len(user.Keys) != 1 {
		t.Fatalf("condition not established: got %d bytes without a user that has one key", len(out))
	}
	client := lab.S3
	client.AccessKey, client.SecretKey = user.Keys[0].AccessKey, user.Keys[0].SecretKey
	return client
}
