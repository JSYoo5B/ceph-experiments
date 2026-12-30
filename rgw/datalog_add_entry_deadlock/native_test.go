package datalog_add_entry_deadlock_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
)

const (
	logPool   = "first.rgw.log"
	indexPool = "first.rgw.buckets.index"
	dataPool  = "first.rgw.buckets.data"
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
	// The gateway creates the pools of the index and the data at their first use.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, client, "s3", http.MethodPut, "/tc-first", nil, nil), http.StatusOK)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, client, "s3", http.MethodPut, "/tc-first/object", []byte("data"), nil), http.StatusOK)
	logOSD := separate(t, lab)
	if o := uploadInPause(t, lab, client, logOSD, "/tc-one", 1); o != (observation{Succeeded: 1, Other: http.StatusOK}) {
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
	for _, pool := range strings.Fields(lab.ExecIn(first.Client, "ceph", "osd", "pool", "ls")) {
		rule := "tc-other"
		if pool == logPool {
			rule = "tc-logs"
		}
		lab.ExecIn(first.Client, "ceph", "osd", "pool", "set", pool, "crush_rule", rule)
	}
	lab.WaitClean(first)
	requireSeparate(t, lab)
	lab.ExecIn(first.Client, "ceph", "osd", "set", "noout")
	lab.ExecIn(first.Client, "ceph", "osd", "set", "nodown")
	return osds[0]
}

// requireSeparate requires that the pool of the logs, and no other one, uses the OSD of the
// logs. A pool that the gateway has created since then has the default rule, which uses both.
func requireSeparate(t *testing.T, lab *harness.Lab) {
	t.Helper()
	client := lab.On("first").Client
	rules := map[string]int{}
	for _, name := range []string{"tc-logs", "tc-other"} {
		rules[name] = harness.Decode[struct {
			ID int `json:"rule_id"`
		}](t, lab.ExecIn(client, "ceph", "osd", "crush", "rule", "dump", name, "--format", "json")).ID
	}
	found := map[string]bool{}
	for _, pool := range harness.Decode[[]struct {
		Name string `json:"pool_name"`
		Rule int    `json:"crush_rule"`
	}](t, lab.ExecIn(client, "ceph", "osd", "pool", "ls", "detail", "--format", "json")) {
		want := "tc-other"
		if pool.Name == logPool {
			want = "tc-logs"
		}
		if pool.Rule != rules[want] {
			t.Fatalf("condition not established: the pool %s has the rule %d, want %s", pool.Name, pool.Rule, want)
		}
		found[pool.Name] = true
	}
	for _, name := range []string{logPool, indexPool, dataPool} {
		if !found[name] {
			t.Fatalf("condition not established: there is no pool %s", name)
		}
	}
}

// requireLogs requires that the paused OSD does a write again.
func requireLogs(t *testing.T, lab *harness.Lab) {
	t.Helper()
	ctx, cancel := context.WithTimeout(lab.Ctx, time.Minute)
	defer cancel()
	code, out, err := harness.ExecCombined(ctx, lab.On("first").Client, "timeout", "30", "rados", "--pool", logPool, "put", "tc-probe", "/etc/hostname")
	if err != nil || code != 0 {
		t.Fatalf("condition not established: a write to %s after the pause: exit status %d, %v: %s", logPool, code, err, out)
	}
}

// uploadInPause creates a bucket and uploads one object count times at once while the OSD of
// the logs is paused. It then reports how the uploads end and whether the gateway still
// answers. Without an answer, its process must still run.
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
	requireLogs(t, lab)
	var o observation
	var all []int
	for range count {
		status := <-statuses
		all = append(all, status)
		switch status {
		case http.StatusOK:
			o.Succeeded++
		case silent:
			o.Silent++
		}
	}
	o.Other = send(t, lab, client, http.MethodGet, bucket, "")
	requireLogs(t, lab)
	requireSeparate(t, lab)
	state, err := lab.Zone("first").Gateway.State(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !state.Running {
		t.Fatalf("condition not established: the gateway has ended with exit status %d", state.ExitCode)
	}
	t.Logf("%d uploads to %s: %v, %+v", count, bucket, all, o)
	return o
}

// send returns the status of a request, silent if the client gives up after its timeout, or
// broken after any other error.
func send(t *testing.T, lab *harness.Lab, client harness.S3Client, method, path, body string) int {
	request, err := http.NewRequestWithContext(lab.Ctx, method, client.Endpoint+path, strings.NewReader(body))
	if err != nil {
		t.Error(err)
		return broken
	}
	harness.S3Sign(request, client, []byte(body), time.Now().UTC(), "s3")
	response, err := client.HTTP.Do(request)
	if err != nil {
		t.Logf("%s %s: %v", method, path, err)
		var stopped net.Error
		if lab.Ctx.Err() == nil && errors.As(err, &stopped) && stopped.Timeout() {
			return silent
		}
		return broken
	}
	_ = response.Body.Close()
	return response.StatusCode
}
