package user_quota_checked_against_writer_stats_test

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-owned"
	quota  = 4
)

const policy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["arn:aws:iam:::user/tc-writer"]},"Action":"s3:PutObject","Resource":"arn:aws:s3:::tc-owned/*"}]}`

// TestUserQuotaOfOwner reports whether another user can store objects in a bucket
// after its owner reached the user quota.
func TestUserQuotaOfOwner(t *testing.T) {
	// Given a user with a quota of four objects who used it up in one bucket, and
	// another user whom the policy of the bucket lets store objects.
	lab := harness.Start(t)
	owner, writer := createUser(t, lab, "tc-owner"), createUser(t, lab, "tc-writer")
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "quota", "set", "--quota-scope", "user", "--uid", "tc-owner", "--max-objects", fmt.Sprint(quota))
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "quota", "enable", "--quota-scope", "user", "--uid", "tc-owner")
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, owner, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, owner, "s3", http.MethodPut, bucket+"?policy", []byte(policy), nil), http.StatusOK, http.StatusNoContent)
	for i := range quota {
		if r := put(t, lab, owner, fmt.Sprintf("owner-%d", i)); r != stored {
			t.Fatalf("condition not established: object %d of the owner: %+v", i, r)
		}
	}
	if r := put(t, lab, owner, "owner-extra"); r != refused {
		t.Fatalf("control not established: an object of the owner above the quota: %+v", r)
	}

	// When the other user stores objects in the bucket.
	var replies []reply
	for i := range 3 {
		replies = append(replies, put(t, lab, writer, fmt.Sprintf("writer-%d", i)))
	}

	// Then an affected gateway compares the quota of the owner with the usage of
	// the writer and accepts them, and a fixed one refuses them.
	lab.Report(judge(replies, countObjects(t, lab, owner)))
}

// createUser creates a user and returns a client with its credentials.
func createUser(t *testing.T, lab *harness.Lab, uid string) harness.S3Client {
	t.Helper()
	document := harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "user", "create", "--uid", uid, "--display-name", uid)
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	// The document has credentials, so it is not printed.
	if err := json.Unmarshal(document, &user); err != nil || len(user.Keys) != 1 {
		t.Fatalf("%s has %d key pairs (%v)", uid, len(user.Keys), err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey = user.Keys[0].AccessKey, user.Keys[0].SecretKey
	return client
}

func put(t *testing.T, lab *harness.Lab, client harness.S3Client, key string) reply {
	t.Helper()
	response := harness.S3Do(t, lab.Ctx, client, "s3", http.MethodPut, bucket+"/"+key, []byte("data"), nil)
	r := reply{Status: response.Code}
	if r.Status != http.StatusOK {
		r.Code = harness.S3ErrorCode(response.Body)
	}
	t.Logf("PUT %s: %+v", key, r)
	return r
}

func countObjects(t *testing.T, lab *harness.Lab, owner harness.S3Client) int {
	t.Helper()
	response := harness.S3Do(t, lab.Ctx, owner, "s3", http.MethodGet, bucket, nil, nil)
	harness.S3Require(t, response, http.StatusOK)
	var list struct {
		Keys []string `xml:"Contents>Key"`
	}
	if err := xml.Unmarshal(response.Body, &list); err != nil {
		t.Fatal(err)
	}
	t.Logf("objects of the bucket: %v", list.Keys)
	return len(list.Keys)
}
