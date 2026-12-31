package replication_writes_unowned_bucket

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// user has a client for each zone with the keys of one user.
type user struct{ first, second harness.S3Client }

// createUser creates the user in the first zone, which is the metadata master.
func createUser(lab *harness.Lab, uid string) user {
	lab.T.Helper()
	out, err := lab.Realm.ZoneAdmin(lab.Ctx, "first", "user", "create", "--uid", uid, "--display-name", uid)
	if err != nil {
		lab.T.Fatal(err)
	}
	var created struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	if json.Unmarshal(out, &created) != nil || len(created.Keys) != 1 {
		lab.T.Fatalf("condition not established: got %d bytes without a user that has one key", len(out))
	}
	client := func(zone string) harness.S3Client {
		c := lab.S3Client(lab.Zone(zone).Gateway)
		c.AccessKey, c.SecretKey = created.Keys[0].AccessKey, created.Keys[0].SecretKey
		return c
	}
	return user{first: client("first"), second: client("second")}
}

// answer is the status of a request and, unless it is 200, the error code.
type answer struct {
	Status int
	Error  string
}

func put(lab *harness.Lab, client harness.S3Client, path, body string) answer {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodPut, path, []byte(body), nil)
	if r.Code == http.StatusOK {
		return answer{Status: r.Code}
	}
	return answer{r.Code, harness.S3ErrorCode(r.Body)}
}

func createBucket(lab *harness.Lab, client harness.S3Client, bucket string) {
	lab.T.Helper()
	requireOK(lab.T, put(lab, client, "/"+bucket, ""))
}

func requireOK(t *testing.T, a answer) {
	t.Helper()
	if a.Status != http.StatusOK {
		t.Fatalf("condition not established: a PUT has the answer %+v", a)
	}
}

func requireDenied(t *testing.T, a answer) {
	t.Helper()
	if a != (answer{http.StatusForbidden, "AccessDenied"}) {
		t.Fatalf("control not established: a direct upload has the answer %+v", a)
	}
}

// waitForBucket waits up to five minutes until the client can list the bucket.
func waitForBucket(lab *harness.Lab, client harness.S3Client, bucket string) {
	lab.T.Helper()
	for deadline := time.Now().Add(5 * time.Minute); !list(lab, client, bucket).Listed; time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			lab.T.Fatalf("condition not established: the second zone does not get %s", bucket)
		}
	}
}

// listing has the keys in a bucket. Listed is false if the bucket could not be read.
type listing struct {
	Listed bool
	Keys   []string
}

func (l listing) empty() bool          { return l.Listed && len(l.Keys) == 0 }
func (l listing) has(only string) bool { return l.Listed && slices.Equal(l.Keys, []string{only}) }

func list(lab *harness.Lab, client harness.S3Client, bucket string) listing {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodGet, "/"+bucket, nil, nil)
	if r.Code != http.StatusOK {
		return listing{}
	}
	var result struct {
		Keys []string `xml:"Contents>Key"`
	}
	if err := xml.Unmarshal(r.Body, &result); err != nil {
		lab.T.Fatal(err)
	}
	return listing{Listed: true, Keys: result.Keys}
}

func requireOnly(t *testing.T, l listing, key string) {
	t.Helper()
	if !l.has(key) {
		t.Fatalf("control not established: the bucket of the same user: %+v, want only %s", l, key)
	}
}

// storeUntilArrived stores the object in all sources every ten seconds until the destination,
// which the reader lists, has an object or the time is over.
func storeUntilArrived(lab *harness.Lab, writer harness.S3Client, sources []string, key string, bound time.Duration, reader harness.S3Client, destination string) {
	lab.T.Helper()
	arrived := func() bool {
		lab.T.Helper()
		return len(list(lab, reader, destination).Keys) > 0
	}
	for start, next := time.Now(), time.Now(); !arrived() && time.Since(start) < bound; time.Sleep(time.Second) {
		if time.Now().Before(next) {
			continue
		}
		for _, source := range sources {
			requireOK(lab.T, put(lab, writer, "/"+source+"/"+key, "data"))
		}
		next = time.Now().Add(10 * time.Second)
	}
	lab.T.Logf("%s: %+v", destination, list(lab, reader, destination))
}
