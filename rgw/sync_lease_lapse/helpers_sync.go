package sync_lease_lapse

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	// logWindow is the time in which the source records one data log entry for each bucket
	// shard (rgw_data_log_window). A round waits until it is over, so that its writes make
	// entries of their own.
	logWindow   = 30 * time.Second
	bucketCount = 6
)

// zones are the two zones. The data sync of the gateway of the destination is what is
// observed.
type zones struct {
	lab                 *harness.Lab
	source, destination harness.S3Client
	buckets             []string
	lastWrite           time.Time
	// paused has the zones whose gateway is paused.
	paused map[string]bool
	// pids are the processes of the gateways before the first round.
	pids map[string]int
}

// connectZones creates the buckets and waits until the destination has them. It leaves the
// data log of the source as the only way for the destination to learn of a write.
func connectZones(lab *harness.Lab) *zones {
	lab.T.Helper()
	z := &zones{lab: lab, paused: map[string]bool{}}
	// This runs before the realm is terminated.
	lab.T.Cleanup(z.resumeAll)
	z.source, z.destination = lab.S3Client(lab.Zone("source").Gateway), lab.S3Client(lab.Zone("destination").Gateway)
	z.createBuckets()
	// The gateway of the destination logs each pass of each shard.
	z.setGatewayOption("destination", "debug_rgw_sync", "20/20", "20/20")
	// The source does not tell the destination which shards have changed. The destination
	// would then sync the named bucket shard apart from its position in the data log, which
	// would hide an entry that this position has passed.
	z.setGatewayOption("source", "rgw_data_notify_interval_msec", "0", `"0"`)
	z.pids = z.gatewayPIDs()
	return z
}

// createBuckets creates the buckets with one object each in the source and waits until the
// destination has the objects.
func (z *zones) createBuckets() {
	z.lab.T.Helper()
	seed := []byte("synced before any freeze")
	for i := range bucketCount {
		bucket := fmt.Sprintf("/tc-lease-lapse-%d", i)
		z.buckets = append(z.buckets, bucket)
		// The data sync of a new bucket can lose objects that are written before every zone
		// has its metadata.
		z.put(bucket, nil)
		for _, zone := range []string{"source", "destination"} {
			if _, err := z.lab.Realm.WaitSyncReady(z.lab.Ctx, zone); err != nil {
				z.lab.T.Fatalf("metadata of %s in zone %s: %v", bucket, zone, err)
			}
		}
		z.put(bucket+"/seed", seed)
	}
	z.lastWrite = time.Now()
	served, err := harness.Poll(z.lab.Ctx, 6*time.Minute, time.Minute, 2*time.Second, func(probe context.Context) ([]string, bool, error) {
		missing, err := z.missingObjects(probe, "seed", seed)
		return missing, len(missing) == 0, err
	})
	if err != nil {
		z.lab.T.Fatalf("the destination does not have the first objects of %v: %v", served.Value, err)
	}
	if _, err := z.lab.Realm.WaitSyncReady(z.lab.Ctx, "destination", "source"); err != nil {
		z.lab.T.Fatal(err)
	}
}

// put stores a bucket or an object in the source.
func (z *zones) put(path string, data []byte) {
	z.lab.T.Helper()
	harness.S3Require(z.lab.T, harness.S3Do(z.lab.T, z.lab.Ctx, z.source, "s3", http.MethodPut, path, data, nil), http.StatusOK)
}

// missingObjects returns the buckets that do not have the object with the data in the
// destination.
func (z *zones) missingObjects(ctx context.Context, key string, data []byte) ([]string, error) {
	var missing []string
	for _, bucket := range z.buckets {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, z.destination.Endpoint+bucket+"/"+key, nil)
		if err != nil {
			return nil, err
		}
		harness.S3Sign(request, z.destination, nil, time.Now().UTC(), "s3")
		response, err := z.destination.HTTP.Do(request)
		if err != nil {
			return nil, err
		}
		got, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		absent, err := isMissing(response.StatusCode, got, data, err)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", bucket, err)
		}
		if absent {
			missing = append(missing, bucket)
		}
	}
	return missing, nil
}

// isMissing reports whether a GET answered that the object does not exist. Any answer but
// that and exactly the data is an error.
func isMissing(status int, got, want []byte, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	if status == http.StatusOK && bytes.Equal(got, want) {
		return false, nil
	}
	if status == http.StatusNotFound && harness.S3ErrorCode(got) == "NoSuchKey" {
		return true, nil
	}
	return false, fmt.Errorf("unexpected GET response (HTTP %d, %d bytes)", status, len(got))
}

// sourceMarkers reads the newest marker of each data log shard of the source. The command
// reads the cluster of the source, not its gateway.
func (z *zones) sourceMarkers() []string {
	z.lab.T.Helper()
	out, err := z.lab.Realm.ZoneAdmin(z.lab.Ctx, "source", "datalog", "status")
	if err != nil {
		z.lab.T.Fatalf("datalog status of the source: %v", err)
	}
	var shards []struct {
		Marker *string `json:"marker"`
	}
	if err := json.Unmarshal(out, &shards); err != nil || len(shards) != 128 {
		z.lab.T.Fatalf("datalog status of the source: %v: %s", err, out)
	}
	markers := make([]string, len(shards))
	for i, shard := range shards {
		if shard.Marker == nil {
			z.lab.T.Fatalf("source shard %d has no marker field", i)
		}
		markers[i] = *shard.Marker
	}
	return markers
}

// requireNoSyncErrors requires that the destination recorded no sync error, which would be
// another reason to stay behind.
func (z *zones) requireNoSyncErrors() {
	z.lab.T.Helper()
	errors, err := z.lab.Realm.ZoneAdmin(z.lab.Ctx, "destination", "sync", "error", "list")
	if err != nil || !json.Valid(errors) || bytes.Contains(errors, []byte(`"error_code"`)) {
		z.lab.T.Fatalf("cannot rule out sync errors: %v", err)
	}
}

func (z *zones) sleep(d time.Duration) {
	z.lab.T.Helper()
	select {
	case <-z.lab.Ctx.Done():
		z.lab.T.Fatal(z.lab.Ctx.Err())
	case <-time.After(d):
	}
}
