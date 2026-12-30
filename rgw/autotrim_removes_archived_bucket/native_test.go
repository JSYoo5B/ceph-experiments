package autotrim_removes_archived_bucket_test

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

// TestAutotrim reports whether a trim by hand removes what an archive zone keeps of a deleted
// bucket.
func TestAutotrim(t *testing.T) {
	// Given an archive zone that has kept a bucket which the normal zone has deleted. A trim in
	// the normal zone does not change this.
	lab := harness.Start(t)
	makeArchive(t, lab)
	client := lab.S3Client(lab.Zone("normal").Gateway)
	send(t, lab, client, http.MethodPut, "", http.StatusOK)
	for i := range 3 {
		send(t, lab, client, http.MethodPut, fmt.Sprintf("/object-%d", i), http.StatusOK)
	}
	// A zone that gets the instance only after the deletion does not mark it.
	synced := waitArchive(t, lab, "the bucket and its instance", func(z zone) bool {
		return slices.Contains(z.Buckets, bucket) && len(z.Instances) == 1
	})
	t.Logf("the archive zone before the deletion %+v", synced)
	for i := range 3 {
		send(t, lab, client, http.MethodDelete, fmt.Sprintf("/object-%d", i), http.StatusNoContent)
	}
	send(t, lab, client, http.MethodDelete, "", http.StatusNoContent)
	normal, err := readZone(lab.Ctx, lab, "normal")
	if err != nil {
		t.Fatal(err)
	}
	o := observation{Marked: len(normal.Removable) > 0}
	kept := waitArchive(t, lab, "the renamed bucket and the mark of the deletion", func(z zone) bool {
		return !slices.Contains(z.Buckets, bucket) && len(z.Removable) > 0 == o.Marked &&
			slices.ContainsFunc(z.Buckets, func(name string) bool { return strings.HasPrefix(name, bucket+"-deleted-") })
	})
	t.Logf("the normal zone %+v, the archive zone %+v", normal, kept)
	if code, output := autotrim(t, lab, "normal"); code != 0 {
		t.Fatalf("control not established: exit status %d in the normal zone: %s", code, output)
	}
	if left := archive(t, lab); !slices.Equal(left.Instances, kept.Instances) || !slices.Equal(left.Removable, kept.Removable) {
		t.Fatalf("control not established: the archive zone changed from %+v to %+v", kept, left)
	}

	// When an operator runs the trim in the archive zone.
	o.Removable, o.Kept, o.Left = len(kept.Removable), len(kept.Instances), len(kept.Instances)
	for range 5 {
		o.Exit, o.Output = autotrim(t, lab, "archive")
		left := archive(t, lab)
		t.Logf("exit status %d, %+v", o.Exit, left)
		o.Left = len(left.Instances)
		if o.Exit != 0 || o.Left != o.Kept {
			break
		}
	}

	// Then an instance of the bucket is gone on an affected version, and all are left on the
	// others.
	lab.Report(judge(o))
}

// makeArchive changes the type of the second zone and restarts its gateway, which reads the
// type when it starts.
func makeArchive(t *testing.T, lab *harness.Lab) {
	t.Helper()
	admin(t, lab, "zone", "modify", "--tier-type", "archive")
	admin(t, lab, "period", "update", "--commit")
	gateway := lab.Zone("archive").Gateway
	timeout := 10 * time.Second
	if err := gateway.Stop(lab.Ctx, &timeout); err != nil {
		t.Fatal(err)
	}
	if err := gateway.Start(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "archive", "normal"); err != nil {
		t.Fatal(err)
	}
}

// admin runs radosgw-admin in the archive zone.
func admin(t *testing.T, lab *harness.Lab, args ...string) string {
	t.Helper()
	return string(harness.RGWAdmin(t, lab.Ctx, lab.Zone("archive").Gateway, args...))
}

func send(t *testing.T, lab *harness.Lab, client harness.S3Client, method, path string, status int) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, client, "s3", method, "/"+bucket+path, nil, nil), status)
}

// zone is what a zone has of the bucket. Removable has the instances whose last log has the
// type Deleted, which the trim can remove.
type zone struct {
	Buckets, Instances, Removable []string
}

func readZone(ctx context.Context, lab *harness.Lab, name string) (zone, error) {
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
			z.Removable = append(z.Removable, instance)
		}
	}
	return z, nil
}

func archive(t *testing.T, lab *harness.Lab) zone {
	t.Helper()
	z, err := readZone(lab.Ctx, lab, "archive")
	if err != nil {
		t.Fatal(err)
	}
	return z
}

// waitArchive waits until the archive zone is as expected and has synced all metadata.
func waitArchive(t *testing.T, lab *harness.Lab, what string, done func(zone) bool) zone {
	t.Helper()
	var lastErr error
	last, err := harness.Poll(lab.Ctx, 4*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (zone, bool, error) {
		z, err := readZone(ctx, lab, "archive")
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
		t.Fatalf("condition not established: %s in the archive zone: %+v: %v; last error: %v", what, last.Value, err, lastErr)
	}
	return last.Value
}

// autotrim runs the trim in a zone and returns its exit status and its output.
func autotrim(t *testing.T, lab *harness.Lab, zone string) (int, string) {
	t.Helper()
	code, output, err := harness.ExecCombined(lab.Ctx, lab.Zone(zone).Gateway, "radosgw-admin", "bilog", "autotrim")
	if err != nil {
		t.Fatal(err)
	}
	return code, string(output)
}
