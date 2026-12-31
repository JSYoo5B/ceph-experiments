package multipart_object_tags_unreadable

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// answer is the status of a request and, unless it is 200, the error code.
type answer struct {
	Status int
	Code   string
}

var (
	allowed = answer{Status: http.StatusOK}
	denied  = answer{http.StatusForbidden, "AccessDenied"}
)

func putPolicy(lab *harness.Lab, bucket, policy string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"?policy", []byte(policy), nil), http.StatusOK, http.StatusNoContent)
}

// objectPath returns the path of the only object in the bucket.
func objectPath(bucket string) string { return "/" + bucket + "/object" }

// tagHeader returns the header with the tag as key=value, or none without a tag.
func tagHeader(tag string) http.Header {
	if tag == "" {
		return nil
	}
	return http.Header{"X-Amz-Tagging": {tag}}
}

func uploadSingle(lab *harness.Lab, bucket, tag string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, objectPath(bucket), []byte("data"), tagHeader(tag)), http.StatusOK)
}

// uploadMultipart gives the tag in the request that starts the upload.
func uploadMultipart(lab *harness.Lab, bucket, tag string) {
	lab.T.Helper()
	harness.S3Multipart(lab.T, lab.Ctx, lab.S3, objectPath(bucket), tagHeader(tag), []byte("data"))
}

// readTags returns the tags that the owner gets, as key=value and separated by "&". An
// affected gateway begins the answer and ends it when it cannot decode the tags, so the
// document can be incomplete.
func readTags(lab *harness.Lab, bucket string) string {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, objectPath(bucket)+"?tagging", nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	var result struct {
		Tags []struct {
			Key, Value string
		} `xml:"TagSet>Tag"`
	}
	if err := xml.Unmarshal(r.Body, &result); err != nil {
		lab.T.Logf("the tags in %s are no complete document: %q", bucket, r.Body)
		return ""
	}
	var tags []string
	for _, tag := range result.Tags {
		tags = append(tags, tag.Key+"="+tag.Value)
	}
	lab.T.Logf("the tags in %s: %q", bucket, tags)
	return strings.Join(tags, "&")
}

func readObject(lab *harness.Lab, user harness.S3Client, bucket string) answer {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, user, "s3", http.MethodGet, objectPath(bucket), nil, nil)
	a := answer{Status: r.Code}
	if r.Code != http.StatusOK {
		a.Code = harness.S3ErrorCode(r.Body)
	}
	lab.T.Logf("the user reads the object in %s: %+v", bucket, a)
	return a
}

func requireTags(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: the owner gets the tags %q, want %q", got, want)
	}
}

func requireAllowed(t *testing.T, a answer) {
	t.Helper()
	if a != allowed {
		t.Fatalf("control not established: the user reads an object without tags: %+v", a)
	}
}

func requireDenied(t *testing.T, a answer) {
	t.Helper()
	if a != denied {
		t.Fatalf("control not established: the user reads an object with the tag: %+v", a)
	}
}

// createUser creates the user and returns a client with its key.
func createUser(lab *harness.Lab, uid string) harness.S3Client {
	lab.T.Helper()
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	out := harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "user", "create", "--uid", uid, "--display-name", uid)
	if json.Unmarshal(out, &user) != nil || len(user.Keys) != 1 {
		lab.T.Fatalf("condition not established: got %d bytes without a user that has one key", len(out))
	}
	client := lab.S3
	client.AccessKey, client.SecretKey = user.Keys[0].AccessKey, user.Keys[0].SecretKey
	return client
}
