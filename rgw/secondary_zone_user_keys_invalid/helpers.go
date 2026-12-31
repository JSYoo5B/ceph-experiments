package secondary_zone_user_keys_invalid

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// result tells what the returned keys of a user are worth.
type result struct {
	Stored        bool // the first zone has the same keys
	First, Second int  // the status of a request with them in each zone
}

var (
	valid   = result{Stored: true, First: http.StatusOK, Second: http.StatusOK}
	refused = result{Stored: false, First: http.StatusForbidden, Second: http.StatusForbidden}
)

func requireValid(t *testing.T, r result) {
	t.Helper()
	if r != valid {
		t.Fatalf("control not established: the returned keys: %+v", r)
	}
}

// keys are the keys of a user. They stay out of the log.
type keys struct {
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"`
}

func createAdministrator(lab *harness.Lab, uid string) keys {
	lab.T.Helper()
	return zoneAdmin(lab, "user", "create", "--uid", uid, "--display-name", uid, "--system", "--caps", "users=write")
}

func readStoredKeys(lab *harness.Lab, uid string) keys {
	lab.T.Helper()
	return zoneAdmin(lab, "user", "info", "--uid", uid)
}

// zoneAdmin runs a command in the first zone that prints a user.
func zoneAdmin(lab *harness.Lab, args ...string) keys {
	lab.T.Helper()
	out, err := lab.Realm.ZoneAdmin(lab.Ctx, "first", args...)
	if err != nil {
		lab.T.Fatal(err)
	}
	return decodeKeys(lab.T, out)
}

// createUserWithAdminAPI sends the request to the zone and returns the keys in the answer.
func createUserWithAdminAPI(lab *harness.Lab, zone string, admin keys, uid string) keys {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, client(lab, zone, admin), "s3", http.MethodPut, "/admin/user?display-name="+uid+"&format=json&uid="+uid, nil, nil)
	if r.Code != http.StatusOK {
		lab.T.Fatalf("condition not established: the creation of %s has the status %d", uid, r.Code)
	}
	return decodeKeys(lab.T, r.Body)
}

// waitLogin waits up to three minutes until the zone accepts the keys.
func waitLogin(lab *harness.Lab, zone string, k keys) {
	lab.T.Helper()
	status := 0
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		if status = login(lab, zone, k); status == http.StatusOK {
			return
		}
	}
	lab.T.Fatalf("condition not established: the %s zone answers a user of the first one with %d", zone, status)
}

// login lists the buckets of the user and returns the status.
func login(lab *harness.Lab, zone string, k keys) int {
	lab.T.Helper()
	status := harness.S3Do(lab.T, lab.Ctx, client(lab, zone, k), "s3", http.MethodGet, "/", nil, nil).Code
	lab.T.Logf("the %s zone answers with %d", zone, status)
	return status
}

func client(lab *harness.Lab, zone string, k keys) harness.S3Client {
	lab.T.Helper()
	c := lab.S3Client(lab.Zone(zone).Gateway)
	c.AccessKey, c.SecretKey = k.AccessKey, k.SecretKey
	return c
}

// decodeKeys reads a user with one key and keeps the text out of its errors.
func decodeKeys(t *testing.T, text []byte) keys {
	t.Helper()
	var user struct {
		Keys []keys `json:"keys"`
	}
	if json.Unmarshal(text, &user) != nil || len(user.Keys) != 1 {
		t.Fatalf("condition not established: got %d bytes without a user that has one key", len(text))
	}
	return user.Keys[0]
}
