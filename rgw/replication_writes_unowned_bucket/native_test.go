package replication_writes_unowned_bucket_test

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
)

const (
	// The user "tc-a" has the sources and one of the destinations.
	toForeign, toOwned = "tc-source-foreign", "tc-source-owned"
	foreign, owned     = "tc-foreign", "tc-owned"
	key                = "object"
)

// TestReplicationIntoForeignBucket reports whether the replication of a bucket
// writes into a bucket that its owner has no permission for.
func TestReplicationIntoForeignBucket(t *testing.T) {
	// Given two zones that only replicate what a bucket asks for, and a private
	// bucket of the user "tc-b", into which "tc-a" cannot write.
	lab := harness.Start(t)
	allowReplication(t, lab)
	first, second := lab.S3Client(lab.Zone("first").Gateway), lab.S3Client(lab.Zone("second").Gateway)
	a, b := createUser(t, lab, "tc-a"), createUser(t, lab, "tc-b")
	for _, name := range []string{toForeign, toOwned, owned} {
		require(t, put(t, lab, as(first, a), "/"+name, nil))
	}
	require(t, put(t, lab, as(first, b), "/"+foreign, nil))
	wait(t, "the buckets", func() bool {
		return list(t, lab, as(second, b), foreign) != nil && list(t, lab, as(second, a), owned) != nil
	})
	direct := put(t, lab, as(second, a), "/"+foreign+"/direct", []byte("data"))

	// When "tc-a" replicates one bucket into this bucket and another one into a
	// bucket of its own, and stores an object in both.
	replicate(t, lab, as(first, a), toForeign, foreign)
	replicate(t, lab, as(first, a), toOwned, owned)
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "second", "first"); err != nil {
		t.Fatalf("condition not established: the second zone does not sync: %v", err)
	}
	// Nothing tells when the second zone applies the replication, so the objects are
	// stored again every ten seconds.
	ownedKeys := func() []string { return list(t, lab, as(second, a), owned) }
	foreignKeys := func() []string { return list(t, lab, as(second, b), foreign) }
	store := func(bound time.Duration, done func() bool) {
		for start, next := time.Now(), time.Now(); !done() && time.Since(start) < bound; time.Sleep(time.Second) {
			if time.Now().Before(next) {
				continue
			}
			for _, source := range []string{toForeign, toOwned} {
				require(t, put(t, lab, as(first, a), "/"+source+"/"+key, []byte("data")))
			}
			next = time.Now().Add(10 * time.Second)
		}
	}
	store(5*time.Minute, func() bool { return len(ownedKeys()) > 0 })

	// Then the bucket of "tc-b" gets the object in the second zone of an affected
	// version, and stays empty for another two minutes with a fixed one.
	store(2*time.Minute, func() bool { return len(foreignKeys()) > 0 })
	o := observation{Direct: direct, Owned: ownedKeys(), Foreign: foreignKeys()}
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

// allowReplication lets buckets ask for a replication into the second zone, which
// then does not replicate the other buckets.
func allowReplication(t *testing.T, lab *harness.Lab) {
	t.Helper()
	group, err := lab.Realm.CreateSyncGroup(lab.Ctx, multisite.SyncPolicyScope{}, multisite.SyncGroupConfig{ID: "tc-allowed", Status: multisite.SyncAllowed})
	if err != nil {
		t.Fatal(err)
	}
	if err := group.CreateFlow(lab.Ctx, multisite.SyncFlowConfig{SourceZone: "first", DestinationZone: "second"}); err != nil {
		t.Fatal(err)
	}
	if err := group.CreatePipe(lab.Ctx, multisite.SyncPipeConfig{ID: "all", SourceZones: []string{"first"}, DestinationZones: []string{"second"}}); err != nil {
		t.Fatal(err)
	}
	// This also restarts the gateways, which then know the group.
	if err := group.Apply(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "second", "first"); err != nil {
		t.Fatalf("condition not established: the second zone does not sync: %v", err)
	}
}

// replicate asks for the replication of a bucket into another one. Releases up to
// Squid take the name of the destination and later ones only its ARN.
func replicate(t *testing.T, lab *harness.Lab, client harness.S3Client, source, destination string) {
	t.Helper()
	var r harness.S3Response
	for _, name := range []string{destination, "arn:aws:s3:::" + destination} {
		body := []byte("<ReplicationConfiguration><Role>arn:aws:iam:::role/replica</Role><Rule><ID>copy</ID><Priority>1</Priority><Filter><Prefix></Prefix></Filter><Status>Enabled</Status><Destination><Bucket>" + name + "</Bucket></Destination><DeleteMarkerReplication><Status>Disabled</Status></DeleteMarkerReplication></Rule></ReplicationConfiguration>")
		sum := md5.Sum(body)
		headers := http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(sum[:])}}
		r = harness.S3Do(t, lab.Ctx, client, "s3", http.MethodPut, "/"+source+"?replication", body, headers)
		if r.Code == http.StatusOK {
			t.Logf("%s is replicated into %s", source, name)
			return
		}
	}
	harness.S3Require(t, r, http.StatusOK)
}

// list returns the keys in the bucket, and nil if there is no answer yet.
func list(t *testing.T, lab *harness.Lab, client harness.S3Client, bucket string) []string {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, client, "s3", http.MethodGet, "/"+bucket, nil, nil)
	if r.Code != http.StatusOK {
		return nil
	}
	result := struct {
		Keys []string `xml:"Contents>Key"`
	}{Keys: []string{}}
	if err := xml.Unmarshal(r.Body, &result); err != nil {
		t.Fatal(err)
	}
	return result.Keys
}

func put(t *testing.T, lab *harness.Lab, client harness.S3Client, path string, body []byte) answer {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, client, "s3", http.MethodPut, path, body, nil)
	if r.Code == http.StatusOK {
		return answer{Status: r.Code}
	}
	return answer{r.Code, harness.S3ErrorCode(r.Body)}
}

func require(t *testing.T, a answer) {
	t.Helper()
	if a.Status != http.StatusOK {
		t.Fatalf("condition not established: an upload has the answer %+v", a)
	}
}

// wait waits until the second zone has what.
func wait(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Minute); !done(); time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			t.Fatalf("condition not established: the second zone does not get %s", what)
		}
	}
}

// as returns a client of the zone with the keys of user.
func as(zone, user harness.S3Client) harness.S3Client {
	zone.AccessKey, zone.SecretKey = user.AccessKey, user.SecretKey
	return zone
}

func createUser(t *testing.T, lab *harness.Lab, uid string) harness.S3Client {
	t.Helper()
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	out := admin(t, lab, "user", "create", "--uid", uid, "--display-name", uid)
	if json.Unmarshal(out, &user) != nil || len(user.Keys) != 1 {
		t.Fatalf("condition not established: got %d bytes without a user that has one key", len(out))
	}
	return harness.S3Client{AccessKey: user.Keys[0].AccessKey, SecretKey: user.Keys[0].SecretKey}
}

func admin(t *testing.T, lab *harness.Lab, args ...string) []byte {
	t.Helper()
	out, err := lab.Realm.ZoneAdmin(lab.Ctx, "first", args...)
	if err != nil {
		t.Fatal(fmt.Errorf("radosgw-admin %q: %w", args, err))
	}
	return out
}
