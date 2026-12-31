package subuser_without_access_changes_bucket_config

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// createUsers creates a user, a subuser that may read and one without any access. It
// returns their clients. The first subuser must be able to read an object, so that its
// access and its key work.
func createUsers(lab *harness.Lab) (user, reader, nobody harness.S3Client) {
	lab.T.Helper()
	const uid = "tc-parent"
	admin := func(args ...string) []byte { return harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, args...) }
	admin("user", "create", "--uid", uid, "--display-name", uid)
	admin("subuser", "create", "--uid", uid, "--subuser", uid+":reader", "--key-type", "s3", "--gen-access-key", "--gen-secret", "--access", "read")
	admin("subuser", "create", "--uid", uid, "--subuser", uid+":nobody", "--key-type", "s3", "--gen-access-key", "--gen-secret")
	var info struct {
		Keys []struct {
			User      string `json:"user"`
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	// The document has credentials, so it is not printed.
	if err := json.Unmarshal(admin("user", "info", "--uid", uid), &info); err != nil {
		lab.T.Fatal("the information of the user is not JSON")
	}
	clients := map[string]harness.S3Client{}
	for _, key := range info.Keys {
		client := lab.S3
		client.AccessKey, client.SecretKey = key.AccessKey, key.SecretKey
		clients[key.User] = client
	}
	if len(clients) != 3 || len(info.Keys) != 3 {
		lab.T.Fatalf("%d users have %d keys, want 3", len(clients), len(info.Keys))
	}
	user, reader, nobody = clients[uid], clients[uid+":reader"], clients[uid+":nobody"]
	requireReply(lab.T, send(lab, user, http.MethodPut, "/tc-readable", "", nil), accepted)
	requireReply(lab.T, send(lab, user, http.MethodPut, "/tc-readable/object", "data", nil), accepted)
	requireReply(lab.T, send(lab, reader, http.MethodGet, "/tc-readable/object", "", nil), accepted)
	return user, reader, nobody
}

// buckets are the paths of the two buckets of a case. Object lock needs one of its own,
// because it forbids to suspend the versioning.
type buckets struct{ plain, locked string }

// createBuckets creates both buckets as the user. They go away with the cluster.
func createBuckets(lab *harness.Lab, user harness.S3Client, name string) buckets {
	lab.T.Helper()
	b := buckets{plain: "/" + name, locked: "/" + name + "-locked"}
	requireReply(lab.T, send(lab, user, http.MethodPut, b.plain, "", nil), accepted)
	requireReply(lab.T, send(lab, user, http.MethodPut, b.locked, "", http.Header{"X-Amz-Bucket-Object-Lock-Enabled": {"true"}}), accepted)
	return b
}

func storeObject(lab *harness.Lab, client harness.S3Client, b buckets) reply {
	lab.T.Helper()
	return send(lab, client, http.MethodPut, b.plain+"/object", "data", nil)
}

// settings are what the client tries to change.
type settings struct {
	Versioning string
	// Origin is the origin that the CORS rule allows.
	Origin string
	// LockDays is the default retention of the bucket with object lock.
	LockDays int
}

// changeSettings sends the three settings with client.
func changeSettings(lab *harness.Lab, client harness.S3Client, b buckets, s settings) [3]reply {
	lab.T.Helper()
	return [3]reply{
		send(lab, client, http.MethodPut, b.plain+"?versioning", "<VersioningConfiguration><Status>"+s.Versioning+"</Status></VersioningConfiguration>", nil),
		send(lab, client, http.MethodPut, b.plain+"?cors", "<CORSConfiguration><CORSRule><AllowedMethod>GET</AllowedMethod><AllowedOrigin>"+s.Origin+"</AllowedOrigin></CORSRule></CORSConfiguration>", nil),
		send(lab, client, http.MethodPut, b.locked+"?object-lock", fmt.Sprintf("<ObjectLockConfiguration><ObjectLockEnabled>Enabled</ObjectLockEnabled><Rule><DefaultRetention><Mode>GOVERNANCE</Mode><Days>%d</Days></DefaultRetention></Rule></ObjectLockConfiguration>", s.LockDays), nil),
	}
}

// readSettings reads the three settings with client.
func readSettings(lab *harness.Lab, client harness.S3Client, b buckets) settings {
	lab.T.Helper()
	var s settings
	for path, into := range map[string]any{
		b.plain + "?versioning": &struct {
			Status *string `xml:"Status"`
		}{&s.Versioning},
		b.plain + "?cors": &struct {
			Origin *string `xml:"CORSRule>AllowedOrigin"`
		}{&s.Origin},
		b.locked + "?object-lock": &struct {
			Days *int `xml:"Rule>DefaultRetention>Days"`
		}{&s.LockDays},
	} {
		r := harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodGet, path, nil, nil)
		harness.S3Require(lab.T, r, http.StatusOK)
		if err := xml.Unmarshal(r.Body, into); err != nil {
			lab.T.Fatal(err)
		}
	}
	return s
}

func requireSettings(t *testing.T, got, want settings) {
	t.Helper()
	if got != want {
		t.Fatalf("condition not established: the settings are %+v, want %+v", got, want)
	}
}

// reply is the status of an answer and the S3 code of an error.
type reply struct {
	Status int
	Code   string
}

var (
	accepted    = reply{Status: http.StatusOK}
	denied      = reply{Status: http.StatusForbidden, Code: "AccessDenied"}
	allAccepted = [3]reply{accepted, accepted, accepted}
	allDenied   = [3]reply{denied, denied, denied}
)

func requireReply(t *testing.T, got, want reply) {
	t.Helper()
	if got != want {
		t.Fatalf("condition not established: got the answer %+v, want %+v", got, want)
	}
}

func requireReplies(t *testing.T, got, want [3]reply) {
	t.Helper()
	if got != want {
		t.Fatalf("condition not established: got the answers %+v, want %+v", got, want)
	}
}

func send(lab *harness.Lab, client harness.S3Client, method, path, body string, headers http.Header) reply {
	lab.T.Helper()
	response := harness.S3Do(lab.T, lab.Ctx, client, "s3", method, path, []byte(body), headers)
	r := reply{Status: response.Code}
	if r.Status >= http.StatusBadRequest {
		r.Code = harness.S3ErrorCode(response.Body)
	}
	lab.T.Logf("%s %s: %+v", method, path, r)
	return r
}
