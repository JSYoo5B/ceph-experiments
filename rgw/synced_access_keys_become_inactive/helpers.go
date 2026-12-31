package synced_access_keys_become_inactive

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

// account is what radosgw-admin prints about a user.
type account struct {
	Keys []accessKey `json:"keys"`
}

// accessKey is a key of a user. Active is nil on releases without this flag.
type accessKey struct {
	ID     string `json:"access_key"`
	Secret string `json:"secret_key"`
	Active *bool  `json:"active"`
}

func (k accessKey) inactive() bool { return k.Active != nil && !*k.Active }

// startZones starts a realm of the three clusters and returns the gateways by zone. The
// multisite section of setup.yaml would run all gateways from the image under test.
func startZones(lab *harness.Lab) map[string]*rgw.Gateway {
	lab.T.Helper()
	reef := lab.Setup.Clusters["master"].Image
	realm, err := multisite.Run(lab.Ctx, reef, multisite.WithTopologyConfig(multisite.TopologyConfig{
		Zones: []multisite.ZoneConfig{
			{Name: "master", Cluster: lab.On("master").Cluster},
			{Name: "witness", Cluster: lab.On("witness").Cluster},
		},
	}))
	if realm != nil {
		lab.T.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			if err := realm.Terminate(ctx); err != nil {
				lab.T.Errorf("terminate the realm: %v", err)
			}
		})
	}
	if err != nil {
		lab.T.Fatal(err)
	}
	if _, err := realm.AddZone(lab.Ctx, lab.Image, multisite.ZoneConfig{Name: "secondary", Cluster: lab.On("secondary").Cluster}); err != nil {
		lab.T.Fatal(err)
	}
	gateways := map[string]*rgw.Gateway{}
	for _, zone := range realm.Zones() {
		gateways[zone.Name] = zone.Gateway
		lab.T.Logf("zone %s: %s", zone.Name, lab.ExecIn(zone.Gateway, "radosgw", "--version"))
	}
	return gateways
}

func createUser(lab *harness.Lab, gateway *rgw.Gateway, uid string) accessKey {
	lab.T.Helper()
	created := harness.Decode[account](lab.T, string(harness.RGWAdmin(lab.T, lab.Ctx, gateway, "user", "create", "--uid", uid, "--display-name", uid)))
	if len(created.Keys) != 1 {
		lab.T.Fatalf("condition not established: the user has %d keys, want 1", len(created.Keys))
	}
	return created.Keys[0]
}

// waitUser waits until a zone has the user with its key and returns the key as the zone has
// it.
func waitUser(lab *harness.Lab, gateway *rgw.Gateway, uid string, key accessKey) accessKey {
	lab.T.Helper()
	var last error
	found, err := harness.Poll(lab.Ctx, 3*time.Minute, 30*time.Second, 2*time.Second, func(ctx context.Context) (accessKey, bool, error) {
		out, err := gateway.Admin(ctx, "user", "info", "--uid", uid)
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
		lab.T.Fatalf("condition not established: the replicated user: %v; last answer: %v", err, last)
	}
	flag := "missing"
	if found.Value.Active != nil {
		flag = fmt.Sprint(*found.Value.Active)
	}
	lab.T.Logf("the flag \"active\" of the replicated key: %s", flag)
	return found.Value
}

// listBuckets sends a request with the key and returns the status.
func listBuckets(lab *harness.Lab, gateway *rgw.Gateway, key accessKey) int {
	lab.T.Helper()
	client := lab.S3Client(gateway)
	client.AccessKey, client.SecretKey = key.ID, key.Secret
	return harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodGet, "/", nil, nil).Code
}

func requireStatus(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: a request in a Reef zone has the status %d, want %d", got, want)
	}
}
