package user_quota_checked_against_writer_stats

import (
	"crypto/rand"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// createUser creates a user and returns a client with its credentials.
func createUser(lab *harness.Lab, uid string) harness.S3Client {
	lab.T.Helper()
	document := harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "user", "create", "--uid", uid, "--display-name", uid)
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	// The document has credentials, so it is not printed.
	if err := json.Unmarshal(document, &user); err != nil || len(user.Keys) != 1 {
		lab.T.Fatalf("%s has %d key pairs (%v)", uid, len(user.Keys), err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey = user.Keys[0].AccessKey, user.Keys[0].SecretKey
	return client
}

// setUserQuota limits the number of objects in all buckets that the user owns.
func setUserQuota(lab *harness.Lab, uid string, objects int) {
	lab.T.Helper()
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "quota", "set", "--quota-scope", "user", "--uid", uid, "--max-objects", fmt.Sprint(objects))
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "quota", "enable", "--quota-scope", "user", "--uid", uid)
}

// createBucket creates a bucket with a policy that lets the writer store objects.
func createBucket(lab *harness.Lab, owner harness.S3Client, bucket, writer string) {
	lab.T.Helper()
	policy := fmt.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["arn:aws:iam:::user/%s"]},"Action":"s3:PutObject","Resource":"arn:aws:s3:::%s/*"}]}`, writer, bucket)
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, owner, "s3", http.MethodPut, "/"+bucket, nil, nil), http.StatusOK)
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, owner, "s3", http.MethodPut, "/"+bucket+"?policy", []byte(policy), nil), http.StatusOK, http.StatusNoContent)
}

// reply is the answer to an upload, with the S3 error code of a refused one.
type reply struct {
	Status int
	Code   string
}

var (
	stored  = reply{Status: http.StatusOK}
	refused = reply{Status: http.StatusForbidden, Code: "QuotaExceeded"}
)

// upload uploads an object with a new name.
func upload(lab *harness.Lab, client harness.S3Client, bucket string) reply {
	lab.T.Helper()
	response := harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodPut, "/"+bucket+"/"+rand.Text(), []byte("data"), nil)
	r := reply{Status: response.Code}
	if r.Status != http.StatusOK {
		r.Code = harness.S3ErrorCode(response.Body)
	}
	lab.T.Logf("upload to %s: %+v", bucket, r)
	return r
}

func countObjects(lab *harness.Lab, owner harness.S3Client, bucket string) int {
	lab.T.Helper()
	response := harness.S3Do(lab.T, lab.Ctx, owner, "s3", http.MethodGet, "/"+bucket, nil, nil)
	harness.S3Require(lab.T, response, http.StatusOK)
	var list struct {
		Keys []string `xml:"Contents>Key"`
	}
	if err := xml.Unmarshal(response.Body, &list); err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("%s has %d objects", bucket, len(list.Keys))
	return len(list.Keys)
}

func requireStored(t *testing.T, r reply) {
	t.Helper()
	if r != stored {
		t.Fatalf("condition not established: an object of the owner within the quota: %+v", r)
	}
}

func requireQuotaInForce(t *testing.T, r reply) {
	t.Helper()
	if r != refused {
		t.Fatalf("control not established: an object of the owner above the quota: %+v", r)
	}
}

func requireRefused(t *testing.T, answers [3]reply, objects int) {
	t.Helper()
	if answers != [3]reply{refused, refused, refused} || objects != quota {
		t.Fatalf("control not established: objects of the owner above the quota: %+v, %d objects", answers, objects)
	}
}
