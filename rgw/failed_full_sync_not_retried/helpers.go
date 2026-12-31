package failed_full_sync_not_retried

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "tc-bucket"
	// failOption is the share of the objects whose sync the gateway lets fail.
	failOption = "rgw_sync_data_inject_err_probability"
)

// admin runs radosgw-admin in a zone, whose gateway does not have to run.
func admin(lab *harness.Lab, zone string, args ...string) string {
	lab.T.Helper()
	out, err := lab.Realm.ZoneAdmin(lab.Ctx, zone, args...)
	if err != nil {
		lab.T.Fatalf("%s: radosgw-admin %q: %v", zone, args, err)
	}
	return string(out)
}

func stopGateway(lab *harness.Lab, zone string) {
	lab.T.Helper()
	timeout := 10 * time.Second
	if err := lab.Zone(zone).Gateway.Stop(lab.Ctx, &timeout); err != nil {
		lab.T.Fatal(err)
	}
}

func startGateway(lab *harness.Lab, zone string) {
	lab.T.Helper()
	if err := lab.Zone(zone).Gateway.Start(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
}

// createBucket creates the bucket in the first zone and waits until the second one has it.
func createBucket(lab *harness.Lab) {
	lab.T.Helper()
	put(lab, "/"+bucket, nil)
	_, err := harness.Poll(lab.Ctx, 3*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		_, err := lab.Realm.ZoneAdmin(ctx, "second", "bucket", "stats", "--bucket", bucket)
		return "", err == nil, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the second zone does not get the bucket: %v", err)
	}
}

func writeObjects(lab *harness.Lab, count int) {
	lab.T.Helper()
	for i := range count {
		put(lab, fmt.Sprintf("/%s/object-%d", bucket, i), []byte("content"))
	}
}

func put(lab *harness.Lab, path string, content []byte) {
	lab.T.Helper()
	client := lab.S3Client(lab.Zone("first").Gateway)
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodPut, path, content, nil), http.StatusOK)
}

// countObjects returns how many objects of the bucket the second zone has.
func countObjects(lab *harness.Lab) int {
	lab.T.Helper()
	client := lab.S3Client(lab.Zone("second").Gateway)
	response := harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodGet, "/"+bucket, nil, nil)
	harness.S3Require(lab.T, response, http.StatusOK)
	var list struct {
		Contents []struct{ Key string }
	}
	if err := xml.Unmarshal(response.Body, &list); err != nil {
		lab.T.Fatalf("the list of the bucket: %v", err)
	}
	return len(list.Contents)
}

// failSync lets the sync of all objects to the second zone fail.
func failSync(lab *harness.Lab) {
	lab.T.Helper()
	lab.ExecIn(lab.On("second").Client, "ceph", "config", "set", "client", failOption, "1")
}

// allowSync ends failSync, also in the running gateway.
func allowSync(lab *harness.Lab) {
	lab.T.Helper()
	lab.ExecIn(lab.On("second").Client, "ceph", "config", "rm", "client", failOption)
}

// waitIncremental waits until the second zone has finished the full sync of all shards of
// the data log.
func waitIncremental(lab *harness.Lab) {
	lab.T.Helper()
	type status struct {
		Total, Incremental int
	}
	start := time.Now()
	last, err := harness.Poll(lab.Ctx, 5*time.Minute, 30*time.Second, 2*time.Second, func(context.Context) (status, bool, error) {
		var s status
		for _, shard := range harness.Decode[struct {
			Status struct {
				Markers []struct {
					Val struct {
						Status string `json:"status"`
					} `json:"val"`
				} `json:"markers"`
			} `json:"sync_status"`
		}](lab.T, admin(lab, "second", "data", "sync", "status", "--source-zone", "first")).Status.Markers {
			s.Total++
			if shard.Val.Status == "incremental-sync" {
				s.Incremental++
			}
		}
		return s, s.Total > 0 && s.Incremental == s.Total, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the full sync does not end: %+v: %v", last.Value, err)
	}
	lab.T.Logf("full sync of %d shards ended after %s", last.Value.Total, time.Since(start).Round(time.Second))
}

// countErrors returns how many failed syncs of the bucket the second zone has recorded.
func countErrors(lab *harness.Lab) int {
	lab.T.Helper()
	n := 0
	for _, shard := range harness.Decode[[]struct {
		Entries []struct {
			Name string `json:"name"`
		} `json:"entries"`
	}](lab.T, admin(lab, "second", "sync", "error", "list")) {
		n += len(shard.Entries)
	}
	return n
}

// waitObjects waits up to three minutes until the second zone has all objects, and returns
// how many it has.
func waitObjects(lab *harness.Lab, want int) int {
	lab.T.Helper()
	start := time.Now()
	for {
		got, elapsed := countObjects(lab), time.Since(start).Round(time.Second)
		if got == want || elapsed >= 3*time.Minute {
			lab.T.Logf("the second zone has %d of %d objects after %s", got, want, elapsed)
			return got
		}
		time.Sleep(2 * time.Second)
	}
}
