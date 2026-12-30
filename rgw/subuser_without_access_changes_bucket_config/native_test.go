package subuser_without_access_changes_bucket_config_test

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	user = "tc-parent"
	// Object lock needs a bucket of its own, because it forbids to suspend the
	// versioning.
	bucket, locked = "/tc-settings", "/tc-locked"
)

// TestSubuserSettings reports whether subusers that may not write can change
// settings of the buckets of their user.
func TestSubuserSettings(t *testing.T) {
	// Given a user with two buckets, a subuser that may read and one without any
	// access. Both are refused to store an object.
	lab := harness.Start(t)
	// The buckets go with the cluster.
	parent, reader, nobody := createUsers(t, lab)
	require(t, send(t, lab, parent, http.MethodPut, bucket, "", nil), http.StatusOK)
	require(t, send(t, lab, parent, http.MethodPut, locked, "", http.Header{"X-Amz-Bucket-Object-Lock-Enabled": {"true"}}), http.StatusOK)
	require(t, send(t, lab, parent, http.MethodPut, bucket+"/object", "data", nil), http.StatusOK)
	require(t, send(t, lab, reader, http.MethodGet, bucket+"/object", "", nil), http.StatusOK)
	for _, client := range []harness.S3Client{reader, nobody} {
		if r := send(t, lab, client, http.MethodPut, bucket+"/refused", "data", nil); r != denied {
			t.Fatalf("control not established: a subuser stores an object: %+v", r)
		}
	}

	// When each subuser changes the versioning, the CORS rules and the object lock
	// rule that the user set.
	original := settings{Versioning: "Enabled", Origin: "https://parent.test", LockDays: 1}
	changed := settings{Versioning: "Suspended", Origin: "https://subuser.test", LockDays: 2}
	var attempts []attempt
	for name, client := range map[string]harness.S3Client{"the subuser with read access": reader, "the subuser without access": nobody} {
		for _, r := range change(t, lab, parent, original) {
			require(t, r, http.StatusOK)
		}
		if s := read(t, lab, parent); s != original {
			t.Fatalf("condition not established: the settings of the user: %+v", s)
		}
		t.Log(name)
		a := attempt{Subuser: name, Replies: change(t, lab, client, changed), Before: original, Wanted: changed}
		a.After = read(t, lab, parent)
		t.Logf("%s: %+v", name, a.After)
		attempts = append(attempts, a)
	}

	// Then an affected gateway takes the changes, and a fixed one denies them.
	lab.Report(judge(attempts))
}

// createUsers creates the user and its subusers and returns their clients.
func createUsers(t *testing.T, lab *harness.Lab) (parent, reader, nobody harness.S3Client) {
	t.Helper()
	admin := func(args ...string) []byte { return harness.RGWAdmin(t, lab.Ctx, lab.Gateway, args...) }
	admin("user", "create", "--uid", user, "--display-name", user)
	admin("subuser", "create", "--uid", user, "--subuser", user+":reader", "--key-type", "s3", "--gen-access-key", "--gen-secret", "--access", "read")
	admin("subuser", "create", "--uid", user, "--subuser", user+":nobody", "--key-type", "s3", "--gen-access-key", "--gen-secret")
	var info struct {
		Keys []struct {
			User      string `json:"user"`
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	// The document has credentials, so it is not printed.
	if err := json.Unmarshal(admin("user", "info", "--uid", user), &info); err != nil {
		t.Fatal("the information of the user is not JSON")
	}
	clients := map[string]harness.S3Client{}
	for _, key := range info.Keys {
		client := lab.S3
		client.AccessKey, client.SecretKey = key.AccessKey, key.SecretKey
		clients[key.User] = client
	}
	if len(clients) != 3 || len(info.Keys) != 3 {
		t.Fatalf("%d users have %d keys, want 3", len(clients), len(info.Keys))
	}
	return clients[user], clients[user+":reader"], clients[user+":nobody"]
}

// change sends the three settings with client.
func change(t *testing.T, lab *harness.Lab, client harness.S3Client, s settings) []reply {
	t.Helper()
	return []reply{
		send(t, lab, client, http.MethodPut, bucket+"?versioning", "<VersioningConfiguration><Status>"+s.Versioning+"</Status></VersioningConfiguration>", nil),
		send(t, lab, client, http.MethodPut, bucket+"?cors", "<CORSConfiguration><CORSRule><AllowedMethod>GET</AllowedMethod><AllowedOrigin>"+s.Origin+"</AllowedOrigin></CORSRule></CORSConfiguration>", nil),
		send(t, lab, client, http.MethodPut, locked+"?object-lock", fmt.Sprintf("<ObjectLockConfiguration><ObjectLockEnabled>Enabled</ObjectLockEnabled><Rule><DefaultRetention><Mode>GOVERNANCE</Mode><Days>%d</Days></DefaultRetention></Rule></ObjectLockConfiguration>", s.LockDays), nil),
	}
}

// read reads the three settings with client.
func read(t *testing.T, lab *harness.Lab, client harness.S3Client) settings {
	t.Helper()
	var s settings
	for path, into := range map[string]any{
		bucket + "?versioning": &struct {
			Status *string `xml:"Status"`
		}{&s.Versioning},
		bucket + "?cors": &struct {
			Origin *string `xml:"CORSRule>AllowedOrigin"`
		}{&s.Origin},
		locked + "?object-lock": &struct {
			Days *int `xml:"Rule>DefaultRetention>Days"`
		}{&s.LockDays},
	} {
		r := harness.S3Do(t, lab.Ctx, client, "s3", http.MethodGet, path, nil, nil)
		harness.S3Require(t, r, http.StatusOK)
		if err := xml.Unmarshal(r.Body, into); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func send(t *testing.T, lab *harness.Lab, client harness.S3Client, method, path, body string, headers http.Header) reply {
	t.Helper()
	response := harness.S3Do(t, lab.Ctx, client, "s3", method, path, []byte(body), headers)
	r := reply{Status: response.Code}
	if r.Status >= http.StatusBadRequest {
		r.Code = harness.S3ErrorCode(response.Body)
	}
	t.Logf("%s %s: %+v", method, path, r)
	return r
}

func require(t *testing.T, r reply, want ...int) {
	t.Helper()
	if !slices.Contains(want, r.Status) {
		t.Fatalf("got %+v, want %v", r, want)
	}
}
