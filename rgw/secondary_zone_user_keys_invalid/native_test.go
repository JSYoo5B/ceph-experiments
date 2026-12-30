package secondary_zone_user_keys_invalid_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// user has the keys that the gateway and radosgw-admin report. They stay out of
// the log.
type user struct {
	Keys []struct {
		AccessKey string `json:"access_key"`
		SecretKey string `json:"secret_key"`
	} `json:"keys"`
}

// TestUserKeys reports whether the secondary zone returns the keys that a new user
// really has.
func TestUserKeys(t *testing.T) {
	// Given two zones and an administrator that both of them know. A user that the
	// first zone, the metadata master, creates can use the returned keys.
	lab := harness.Start(t)
	first, second := lab.S3Client(lab.Zone("first").Gateway), lab.S3Client(lab.Zone("second").Gateway)
	admin := decode(t, zoneAdmin(t, lab, "user", "create", "--uid", "tc-admin", "--display-name", "tc-admin", "--system", "--caps", "users=write"))
	waitLogin(t, lab, second, admin)
	control := observe(t, lab, first, second, create(t, lab, as(first, admin), "tc-from-first"), "tc-from-first")

	// When the administrator creates a user in the second zone.
	returned := create(t, lab, as(second, admin), "tc-from-second")

	// Then an affected version returns keys that the user does not have, and a fixed
	// one the keys that the first zone made.
	lab.Report(judge(control, observe(t, lab, first, second, returned, "tc-from-second")))
}

// create creates a user with the admin API and returns the answer.
func create(t *testing.T, lab *harness.Lab, zone harness.S3Client, uid string) user {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, zone, "s3", http.MethodPut, "/admin/user?display-name="+uid+"&format=json&uid="+uid, nil, nil)
	if r.Code != http.StatusOK {
		t.Fatalf("condition not established: the creation of %s has the status %d", uid, r.Code)
	}
	return decode(t, r.Body)
}

// observe waits until the second zone has the metadata of the first one, compares
// the returned keys with the stored ones and uses them in both zones.
func observe(t *testing.T, lab *harness.Lab, first, second harness.S3Client, returned user, uid string) result {
	t.Helper()
	stored := decode(t, zoneAdmin(t, lab, "user", "info", "--uid", uid))
	waitLogin(t, lab, second, stored)
	r := result{
		Stored: returned.Keys[0] == stored.Keys[0],
		First:  login(t, lab, as(first, returned)),
		Second: login(t, lab, as(second, returned)),
	}
	t.Logf("%s: %+v", uid, r)
	return r
}

// waitLogin waits until the zone accepts the keys of u.
func waitLogin(t *testing.T, lab *harness.Lab, zone harness.S3Client, u user) {
	t.Helper()
	status := 0
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		if status = login(t, lab, as(zone, u)); status == http.StatusOK {
			return
		}
	}
	t.Fatalf("condition not established: the second zone answers a user of the first one with %d", status)
}

// login lists the buckets of the client and returns the status.
func login(t *testing.T, lab *harness.Lab, client harness.S3Client) int {
	t.Helper()
	return harness.S3Do(t, lab.Ctx, client, "s3", http.MethodGet, "/", nil, nil).Code
}

// as returns a client of the zone with the keys of u.
func as(zone harness.S3Client, u user) harness.S3Client {
	zone.AccessKey, zone.SecretKey = u.Keys[0].AccessKey, u.Keys[0].SecretKey
	return zone
}

func zoneAdmin(t *testing.T, lab *harness.Lab, args ...string) []byte {
	t.Helper()
	out, err := lab.Realm.ZoneAdmin(lab.Ctx, "first", args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// decode reads a user with one key and keeps the text out of its errors.
func decode(t *testing.T, text []byte) user {
	t.Helper()
	var u user
	if json.Unmarshal(text, &u) != nil || len(u.Keys) != 1 {
		t.Fatalf("condition not established: got %d bytes without a user that has one key", len(text))
	}
	return u
}
