package datalog_add_entry_deadlock_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
)

const (
	logPool = "first.rgw.log"
	// The gateway has four threads.
	many      = 12
	pauseTime = 10 * time.Second
)

// TestDataLog reports whether uploads that wait for the data log block the gateway for ever.
func TestDataLog(t *testing.T) {
	// Given a gateway that writes a data log, and an OSD that has only the logs. An
	// upload that waits for no other one survives a pause of this OSD.
	lab := harness.Start(t)
	client := lab.S3Client(lab.Zone("first").Gateway)
	logOSD := separate(t, lab)
	if o := uploadInPause(t, lab, client, logOSD, "/tc-one", 1); o != (observation{Succeeded: 1, Serves: true}) {
		t.Fatalf("control not established: one upload: %+v", o)
	}

	// When more uploads than the gateway has threads wait for the entry of one shard.
	o := uploadInPause(t, lab, client, logOSD, "/tc-many", many)

	// Then an affected gateway never answers again, and a fixed one ends all uploads.
	lab.Report(judge(o))
}

// separate puts the pool of the logs on one OSD of the first cluster and every other pool on
// the other one. It returns the first and keeps both up.
func separate(t *testing.T, lab *harness.Lab) *ceph.OSDContainer {
	t.Helper()
	first := lab.On("first")
	osds, err := first.Cluster.OSDs(lab.Ctx)
	if err != nil || len(osds) != 2 {
		t.Fatalf("got %d OSDs, want 2: %v", len(osds), err)
	}
	for i, class := range []string{"tc-logs", "tc-other"} {
		name := fmt.Sprintf("osd.%d", osds[i].ID)
		lab.ExecIn(first.Client, "ceph", "osd", "crush", "rm-device-class", name)
		lab.ExecIn(first.Client, "ceph", "osd", "crush", "set-device-class", class, name)
		lab.ExecIn(first.Client, "ceph", "osd", "crush", "rule", "create-replicated", class, "default", "osd", class)
	}
	found := false
	for _, pool := range strings.Fields(lab.ExecIn(first.Client, "ceph", "osd", "pool", "ls")) {
		rule := "tc-other"
		if pool == logPool {
			rule, found = "tc-logs", true
		}
		lab.ExecIn(first.Client, "ceph", "osd", "pool", "set", pool, "crush_rule", rule)
	}
	if !found {
		t.Fatalf("condition not established: there is no pool %s", logPool)
	}
	lab.WaitClean(first)
	lab.ExecIn(first.Client, "ceph", "osd", "set", "noout")
	lab.ExecIn(first.Client, "ceph", "osd", "set", "nodown")
	return osds[0]
}

// uploadInPause creates a bucket and uploads one object count times at once while the OSD of
// the logs is paused. It then reports how many uploads succeed and whether the gateway still
// answers.
func uploadInPause(t *testing.T, lab *harness.Lab, client harness.S3Client, osd *ceph.OSDContainer, bucket string, count int) observation {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, client, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	pause, err := fault.Pause(lab.Ctx, lab.On("first").Cluster, osd.Container)
	if err != nil {
		t.Fatal(err)
	}
	// All uploads have the same name, so that they change the same shard.
	statuses := make(chan int, count)
	for range count {
		go func() { statuses <- send(t, lab, client, http.MethodPut, bucket+"/object", "data") }()
	}
	time.Sleep(pauseTime)
	early := len(statuses)
	if err := pause.Resume(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	if early != 0 {
		t.Fatalf("condition not established: %d of %d uploads to %s ended during the pause", early, count, bucket)
	}
	var o observation
	var all []int
	for range count {
		status := <-statuses
		all = append(all, status)
		if status == http.StatusOK {
			o.Succeeded++
		}
	}
	o.Serves = send(t, lab, client, http.MethodGet, bucket, "") == http.StatusOK
	t.Logf("%d uploads to %s: %v, %+v", count, bucket, all, o)
	return o
}

// send returns the status of a request, or 0 if there is no answer in time.
func send(t *testing.T, lab *harness.Lab, client harness.S3Client, method, path, body string) int {
	request, err := http.NewRequestWithContext(lab.Ctx, method, client.Endpoint+path, strings.NewReader(body))
	if err != nil {
		t.Error(err)
		return 0
	}
	harness.S3Sign(request, client, []byte(body), time.Now().UTC(), "s3")
	response, err := client.HTTP.Do(request)
	if err != nil {
		t.Logf("%s %s: %v", method, path, err)
		return 0
	}
	_ = response.Body.Close()
	return response.StatusCode
}
