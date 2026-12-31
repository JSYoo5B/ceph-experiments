package archive_zone_object_sync_wipes_bucket_attrs

import (
	"encoding/json"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// makeArchiveZone turns the zone "archive" into an archive zone and returns a client for it.
func makeArchiveZone(lab *harness.Lab) harness.S3Client {
	lab.T.Helper()
	admin(lab, "archive", "zone", "modify", "--tier-type", "archive")
	admin(lab, "archive", "period", "update", "--commit")
	// A gateway chooses the kind of its synchronization when it starts.
	gateway := lab.Zone("archive").Gateway
	timeout := 30 * time.Second
	if err := gateway.Stop(lab.Ctx, &timeout); err != nil {
		lab.T.Fatal(err)
	}
	if err := gateway.Start(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
	group := harness.Decode[struct {
		Zones []struct {
			Name string `json:"name"`
			Tier string `json:"tier_type"`
		} `json:"zones"`
	}](lab.T, string(admin(lab, "first", "zonegroup", "get")))
	for _, zone := range group.Zones {
		if (zone.Name == "archive") != (zone.Tier == "archive") {
			lab.T.Fatalf("condition not established: the zones are %+v", group.Zones)
		}
	}
	return lab.S3Client(gateway)
}

// user has the credentials of a user, which are the same in both zones.
type user struct{ accessKey, secretKey string }

// as returns the client of the zone with the credentials of the user.
func as(u user, zone harness.S3Client) harness.S3Client {
	zone.AccessKey, zone.SecretKey = u.accessKey, u.secretKey
	return zone
}

func createUser(lab *harness.Lab, uid string) user {
	lab.T.Helper()
	out := admin(lab, "first", "user", "create", "--uid", uid, "--display-name", uid)
	var created struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	if json.Unmarshal(out, &created) != nil || len(created.Keys) != 1 {
		lab.T.Fatalf("condition not established: got %d bytes without a user that has one key", len(out))
	}
	return user{created.Keys[0].AccessKey, created.Keys[0].SecretKey}
}

func admin(lab *harness.Lab, zone string, args ...string) []byte {
	lab.T.Helper()
	out, err := lab.Realm.ZoneAdmin(lab.Ctx, zone, args...)
	if err != nil {
		lab.T.Fatalf("radosgw-admin %s %s: %v", args[0], args[1], err)
	}
	return out
}
