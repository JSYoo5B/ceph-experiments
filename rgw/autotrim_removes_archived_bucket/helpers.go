package autotrim_removes_archived_bucket

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-bucket"

// makeArchiveZone changes the type of the zone "archive" and restarts its gateway, which reads
// the type when it starts.
func makeArchiveZone(lab *harness.Lab) {
	lab.T.Helper()
	gateway := lab.Zone("archive").Gateway
	harness.RGWAdmin(lab.T, lab.Ctx, gateway, "zone", "modify", "--tier-type", "archive")
	harness.RGWAdmin(lab.T, lab.Ctx, gateway, "period", "update", "--commit")
	timeout := 10 * time.Second
	if err := gateway.Stop(lab.Ctx, &timeout); err != nil {
		lab.T.Fatal(err)
	}
	if err := gateway.Start(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "archive", "normal"); err != nil {
		lab.T.Fatal(err)
	}
}

func createBucket(lab *harness.Lab, zone string, objects ...string) {
	lab.T.Helper()
	client := lab.S3Client(lab.Zone(zone).Gateway)
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodPut, "/"+bucket, nil, nil), http.StatusOK)
	for _, object := range objects {
		harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodPut, "/"+bucket+"/"+object, nil, nil), http.StatusOK)
	}
}

func deleteBucket(lab *harness.Lab, zone string, objects ...string) {
	lab.T.Helper()
	client := lab.S3Client(lab.Zone(zone).Gateway)
	for _, object := range objects {
		harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodDelete, "/"+bucket+"/"+object, nil, nil), http.StatusNoContent)
	}
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodDelete, "/"+bucket, nil, nil), http.StatusNoContent)
}

// zone is what a zone has of the bucket. Marked has the instances whose last log has the type
// Deleted. The trim can remove these.
type zone struct {
	Buckets, Instances, Marked []string
}

func readZone(lab *harness.Lab, name string) zone {
	lab.T.Helper()
	z, err := tryReadZone(lab.Ctx, lab, name)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("zone %s: %+v", name, z)
	return z
}

func tryReadZone(ctx context.Context, lab *harness.Lab, name string) (zone, error) {
	var z zone
	gateway := lab.Zone(name).Gateway
	get := func(result any, args ...string) error {
		out, err := gateway.Admin(ctx, args...)
		if err != nil {
			return err
		}
		return json.Unmarshal(out, result)
	}
	if err := get(&z.Buckets, "metadata", "list", "bucket"); err != nil {
		return z, err
	}
	if err := get(&z.Instances, "metadata", "list", "bucket.instance"); err != nil {
		return z, err
	}
	z.Instances = slices.DeleteFunc(z.Instances, func(name string) bool { return !strings.HasPrefix(name, bucket) })
	for _, instance := range z.Instances {
		// The metadata of the instance as JSON does not have the logs of its layout.
		var answer struct {
			Layout struct {
				Logs []struct{ Layout struct{ Type string } }
			}
		}
		name, id, _ := strings.Cut(instance, ":")
		if err := get(&answer, "bucket", "layout", "--bucket", name, "--bucket-id", id); err != nil {
			return z, err
		}
		logs := answer.Layout.Logs
		if len(logs) == 0 {
			return z, fmt.Errorf("the instance %s has no log layout", instance)
		}
		if logs[len(logs)-1].Layout.Type == "Deleted" {
			z.Marked = append(z.Marked, instance)
		}
	}
	return z, nil
}

// waitForBucket waits until the archive zone has the bucket and its instance.
func waitForBucket(lab *harness.Lab) {
	lab.T.Helper()
	waitForArchive(lab, "the bucket and its instance", func(z zone) bool {
		return slices.Contains(z.Buckets, bucket) && len(z.Instances) == 1
	})
}

// waitForKeptBucket waits until the archive zone has renamed the deleted bucket, and until it
// has a marked instance if marks is set. Without marks it must have none.
func waitForKeptBucket(lab *harness.Lab, marks bool) zone {
	lab.T.Helper()
	return waitForArchive(lab, "the renamed bucket and the mark of the deletion", func(z zone) bool {
		renamed := slices.ContainsFunc(z.Buckets, func(name string) bool { return strings.HasPrefix(name, bucket+"-deleted-") })
		return !slices.Contains(z.Buckets, bucket) && renamed && len(z.Instances) > 0 && len(z.Marked) > 0 == marks
	})
}

// waitForArchive waits until the archive zone is as expected and has synced all metadata.
func waitForArchive(lab *harness.Lab, what string, done func(zone) bool) zone {
	lab.T.Helper()
	var lastErr error
	last, err := harness.Poll(lab.Ctx, 4*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (zone, bool, error) {
		z, err := tryReadZone(ctx, lab, "archive")
		if err != nil {
			// An instance can go away between the list and the read.
			lastErr = err
			return z, false, nil
		}
		status, err := lab.Zone("archive").Gateway.Admin(ctx, "sync", "status")
		if err != nil {
			return z, false, err
		}
		return z, done(z) && strings.Contains(string(status), "metadata is caught up with master"), nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: %s in the archive zone: %+v: %v; last error: %v", what, last.Value, err, lastErr)
	}
	lab.T.Logf("the archive zone has %s: %+v", what, last.Value)
	return last.Value
}

// result has the exit status and the output of a trim.
type result struct {
	Exit   int
	Output string
}

func autotrim(lab *harness.Lab, zone string) result {
	lab.T.Helper()
	code, output, err := harness.ExecCombined(lab.Ctx, lab.Zone(zone).Gateway, "radosgw-admin", "bilog", "autotrim")
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("trim in the zone %s: exit status %d", zone, code)
	return result{code, string(output)}
}

// refusedInZone tells whether the command does not run in this type of zone. A crash and any
// other error are no such refusal.
func (r result) refusedInZone() bool {
	return r.Exit == 1 && strings.Contains(r.Output, "This zone's sync module does not export data")
}

func requireSuccess(t *testing.T, trim result) {
	t.Helper()
	if trim.Exit != 0 {
		t.Fatalf("control not established: the trim in the normal zone: %+v", trim)
	}
}

func requireSame(t *testing.T, got, before zone) {
	t.Helper()
	if !slices.Equal(got.Instances, before.Instances) || !slices.Equal(got.Marked, before.Marked) {
		t.Fatalf("control not established: the trim in the normal zone changed the archive zone from %+v to %+v", before, got)
	}
}
