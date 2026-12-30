package synced_access_keys_become_inactive_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
)

const user = "tc-synced"

// TestReplicatedKey reports whether a zone disables the access keys of the users that it
// gets from a Reef master.
func TestReplicatedKey(t *testing.T) {
	// Given a user of a Reef master that another Reef zone and the zone under test have
	// replicated.
	lab := harness.Start(t)
	zones := startZones(t, lab)
	created := harness.Decode[account](t, string(harness.RGWAdmin(t, lab.Ctx, zones["master"], "user", "create", "--uid", user, "--display-name", user)))
	if len(created.Keys) != 1 {
		t.Fatalf("the user has %d keys, want 1", len(created.Keys))
	}
	key := created.Keys[0]
	waitUser(t, lab, zones["witness"], key)
	replicated := waitUser(t, lab, zones["secondary"], key)
	for _, name := range []string{"master", "witness"} {
		if status := listBuckets(t, lab, zones[name], key); status != http.StatusOK {
			t.Fatalf("control not established: a request in %s: status %d", name, status)
		}
	}

	// When the user sends a request to the zone under test.
	o := observation{Active: replicated.Active, Status: listBuckets(t, lab, zones["secondary"], key)}

	// Then an affected version refuses the key, because it has stored it as inactive.
	t.Logf("%v", o)
	lab.Report(judge(o))
}

// startZones starts a realm of the three clusters and returns the gateways by zone. The
// multisite section of setup.yaml would run all gateways from the image under test.
func startZones(t *testing.T, lab *harness.Lab) map[string]*rgw.Gateway {
	t.Helper()
	reef := lab.Setup.Clusters["master"].Image
	realm, err := multisite.Run(lab.Ctx, reef, multisite.WithTopologyConfig(multisite.TopologyConfig{
		Zones: []multisite.ZoneConfig{
			{Name: "master", Cluster: lab.On("master").Cluster},
			{Name: "witness", Cluster: lab.On("witness").Cluster},
		},
	}))
	if realm != nil {
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			if err := realm.Terminate(ctx); err != nil {
				t.Errorf("terminate the realm: %v", err)
			}
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := realm.AddZone(lab.Ctx, lab.Image, multisite.ZoneConfig{Name: "secondary", Cluster: lab.On("secondary").Cluster}); err != nil {
		t.Fatal(err)
	}
	gateways := map[string]*rgw.Gateway{}
	for _, zone := range realm.Zones() {
		gateways[zone.Name] = zone.Gateway
		t.Logf("zone %s: %s", zone.Name, lab.ExecIn(zone.Gateway, "radosgw", "--version"))
	}
	return gateways
}

// waitUser waits until a zone has the user with its key and returns the key.
func waitUser(t *testing.T, lab *harness.Lab, gateway *rgw.Gateway, key accessKey) accessKey {
	t.Helper()
	var last error
	found, err := harness.Poll(lab.Ctx, 3*time.Minute, 30*time.Second, 2*time.Second, func(ctx context.Context) (accessKey, bool, error) {
		out, err := gateway.Admin(ctx, "user", "info", "--uid", user)
		if err != nil {
			// The user can be missing until the zone has replicated it.
			last = err
			return accessKey{}, false, nil
		}
		var a account
		if err := json.Unmarshal(out, &a); err != nil {
			return accessKey{}, false, fmt.Errorf("the user: %w", err)
		}
		if len(a.Keys) != 1 || a.Keys[0].ID != key.ID {
			last = fmt.Errorf("the user has %d keys, or another one", len(a.Keys))
			return accessKey{}, false, nil
		}
		return a.Keys[0], true, nil
	})
	if err != nil {
		t.Fatalf("condition not established: the replicated user: %v; last answer: %v", err, last)
	}
	return found.Value
}

func listBuckets(t *testing.T, lab *harness.Lab, gateway *rgw.Gateway, key accessKey) int {
	t.Helper()
	client := lab.S3Client(gateway)
	client.AccessKey, client.SecretKey = key.ID, key.Secret
	return harness.S3Do(t, lab.Ctx, client, "s3", http.MethodGet, "/", nil, nil).Code
}
