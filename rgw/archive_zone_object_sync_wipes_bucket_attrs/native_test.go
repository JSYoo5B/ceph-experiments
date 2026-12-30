package archive_zone_object_sync_wipes_bucket_attrs_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-bucket"
	object = bucket + "/object"
	policy = `{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Principal":{"AWS":["arn:aws:iam:::user/tc-denied"]},"Action":["s3:GetObject"],"Resource":["arn:aws:s3:::tc-bucket/*"]}]}`
	tags   = `<Tagging><TagSet><Tag><Key>tc-key</Key><Value>tc-value</Value></Tag></TagSet></Tagging>`
)

// TestArchiveZoneAttributes reports whether a bucket loses its policy and tags in
// an archive zone when its first object arrives there.
func TestArchiveZoneAttributes(t *testing.T) {
	// Given a zone and an archive zone, which both have a bucket with tags and a
	// policy that denies one user to read objects.
	lab := harness.Start(t)
	first, archive := lab.S3Client(lab.Zone("first").Gateway), makeArchive(t, lab)
	denied := createUser(t, lab, "tc-denied")
	put(t, lab, first, bucket, "", nil)
	wait(t, "the bucket", func() bool { return get(t, lab, archive, bucket) == http.StatusOK })
	put(t, lab, first, bucket+"?policy", policy, nil)
	put(t, lab, first, bucket+"?tagging", tags, nil)
	wait(t, "the policy and tags", func() bool {
		return get(t, lab, archive, bucket+"?policy") == http.StatusOK && get(t, lab, archive, bucket+"?tagging") == http.StatusOK
	})

	// The gateway also answers 403 to a user that the zone does not have.
	user := archive
	user.AccessKey, user.SecretKey = denied.AccessKey, denied.SecretKey
	wait(t, "the user", func() bool { return get(t, lab, user, "/") == http.StatusOK })

	// When the first object of the bucket is stored and reaches the archive zone.
	// Everybody could read it without the policy.
	put(t, lab, first, object, "data", http.Header{"X-Amz-Acl": {"public-read"}})
	wait(t, "the object", func() bool { return get(t, lab, archive, object) == http.StatusOK })

	// Then the bucket has no policy and tags in the archive zone of an affected
	// version, so the user can read the object there. A fixed one keeps them.
	lab.Report(judge(observe(t, lab, first, denied), observe(t, lab, archive, denied)))
}

// makeArchive turns the zone "archive" into an archive zone.
func makeArchive(t *testing.T, lab *harness.Lab) harness.S3Client {
	t.Helper()
	zoneAdmin(t, lab, "archive", "zone", "modify", "--tier-type", "archive")
	zoneAdmin(t, lab, "archive", "period", "update", "--commit")
	// A gateway chooses the kind of its synchronization when it starts.
	gateway := lab.Zone("archive").Gateway
	timeout := 30 * time.Second
	if err := gateway.Stop(lab.Ctx, &timeout); err != nil {
		t.Fatal(err)
	}
	if err := gateway.Start(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	group := harness.Decode[struct {
		Zones []struct {
			Name string `json:"name"`
			Tier string `json:"tier_type"`
		} `json:"zones"`
	}](t, string(zoneAdmin(t, lab, "first", "zonegroup", "get")))
	for _, zone := range group.Zones {
		if (zone.Name == "archive") != (zone.Tier == "archive") {
			t.Fatalf("condition not established: the zones are %+v", group.Zones)
		}
	}
	return lab.S3Client(gateway)
}

// observe reads the policy and tags of the bucket and, as the denied user, the
// object.
func observe(t *testing.T, lab *harness.Lab, zone, denied harness.S3Client) state {
	t.Helper()
	as := zone
	as.AccessKey, as.SecretKey = denied.AccessKey, denied.SecretKey
	s := state{get(t, lab, zone, bucket+"?policy"), get(t, lab, zone, bucket+"?tagging"), get(t, lab, as, object)}
	t.Logf("%+v", s)
	return s
}

func createUser(t *testing.T, lab *harness.Lab, uid string) harness.S3Client {
	t.Helper()
	out := zoneAdmin(t, lab, "first", "user", "create", "--uid", uid, "--display-name", uid)
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	if json.Unmarshal(out, &user) != nil || len(user.Keys) != 1 {
		t.Fatalf("condition not established: got %d bytes without a user that has one key", len(out))
	}
	return harness.S3Client{AccessKey: user.Keys[0].AccessKey, SecretKey: user.Keys[0].SecretKey}
}

func zoneAdmin(t *testing.T, lab *harness.Lab, zone string, args ...string) []byte {
	t.Helper()
	out, err := lab.Realm.ZoneAdmin(lab.Ctx, zone, args...)
	if err != nil {
		t.Fatalf("radosgw-admin %s %s: %v", args[0], args[1], err)
	}
	return out
}

func put(t *testing.T, lab *harness.Lab, zone harness.S3Client, path, body string, headers http.Header) {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, zone, "s3", http.MethodPut, path, []byte(body), headers)
	if r.Code != http.StatusOK && r.Code != http.StatusNoContent {
		t.Fatalf("condition not established: PUT %s has the status %d", path, r.Code)
	}
}

func get(t *testing.T, lab *harness.Lab, zone harness.S3Client, path string) int {
	t.Helper()
	return harness.S3Do(t, lab.Ctx, zone, "s3", http.MethodGet, path, nil, nil).Code
}

// wait waits until the archive zone has what.
func wait(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Minute); !done(); time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			t.Fatalf("condition not established: the archive zone does not get %s", what)
		}
	}
}
