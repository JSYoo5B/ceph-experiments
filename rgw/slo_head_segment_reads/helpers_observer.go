package slo_head_segment_reads

import (
	cryptorand "crypto/rand"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// historySize is the number of operations that the OSD keeps, more than the test causes.
const historySize = 20000

// recordOperations makes the OSD keep every operation for an hour. With the messages of the op
// tracker, it describes an operation when it receives it, so that the history names the method
// of a class call and the extent that a read asks for.
func recordOperations(lab *harness.Lab) {
	lab.T.Helper()
	for option, value := range map[string]string{"osd_op_history_size": strconv.Itoa(historySize), "osd_op_history_duration": "3600", "debug_optracker": "0/6"} {
		if out, err := onlyOSD(lab).AdminSocket(lab.Ctx, "config", "set", option, value); err != nil {
			lab.T.Fatalf("set %s: %v: %s", option, err, out)
		}
	}
}

func onlyOSD(lab *harness.Lab) *ceph.OSDContainer {
	lab.T.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil || len(osds) != 1 {
		lab.T.Fatalf("got %d OSDs, want one: %v", len(osds), err)
	}
	return osds[0]
}

// observer reads what the OSD did between two moments: its history of client operations and its
// counter of bytes returned for reads.
type observer struct {
	osd  *ceph.OSDContainer
	pool int64
	// seen counts the operations before the next window by their request ID.
	seen map[string]int
}

// newObserver returns an observer for which everything until now is over.
func newObserver(lab *harness.Lab) *observer {
	lab.T.Helper()
	pool, err := lab.Cluster.Pool(lab.Ctx, dataPool)
	if err != nil {
		lab.T.Fatal(err)
	}
	state, err := pool.Status(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	o := &observer{osd: onlyOSD(lab), pool: state.ID}
	history, _ := o.historyUntilNow(lab)
	o.seen = countRequests(history)
	return o
}

// window is what the OSD did in a window: the operations on the objects of the data pool, and
// how many bytes it returned to its clients for reads from all pools.
type window struct {
	ops           map[string]objectOps
	returnedBytes int64
}

// during sends the request, if there is one, and returns what the OSD has done since the window
// before.
func (o *observer) during(lab *harness.Lab, request func()) window {
	lab.T.Helper()
	before := o.returnedBytes(lab)
	if request != nil {
		request()
	}
	history, marker := o.historyUntilNow(lab)
	for _, op := range history.Ops {
		if o.seen[op.ReqID] == 0 && op.Pool == o.pool && op.Object != marker {
			lab.T.Logf("operation on %s: %q", op.Object, op.Subs)
		}
	}
	ops, err := windowOps(history, o.seen, o.pool, marker)
	if err != nil {
		lab.T.Fatal(err)
	}
	returned, err := readOutDelta(before, o.returnedBytes(lab))
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("the OSD returned %d bytes in the window: %+v", returned, ops)
	return window{ops: ops, returnedBytes: returned}
}

// historyUntilNow creates a new object in the data pool, the marker, and returns the history as
// soon as it has this operation, and with it all operations before.
func (o *observer) historyUntilNow(lab *harness.Lab) (opHistory, string) {
	lab.T.Helper()
	marker := "tc-window-" + cryptorand.Text()
	lab.Exec("timeout", "60", "rados", "-p", dataPool, "create", marker)
	hasMarker := func(op osdOp) bool { return op.Pool == o.pool && op.Object == marker }
	history := o.history(lab)
	for deadline := time.Now().Add(time.Minute); !slices.ContainsFunc(history.Ops, hasMarker); history = o.history(lab) {
		if time.Now().After(deadline) {
			lab.T.Fatalf("window not observed: the op history does not have the operation on %s", marker)
		}
		time.Sleep(200 * time.Millisecond)
	}
	return history, marker
}

func (o *observer) history(lab *harness.Lab) opHistory {
	lab.T.Helper()
	report, err := o.osd.AdminSocket(lab.Ctx, "dump_historic_ops")
	if err != nil {
		lab.T.Fatal(err)
	}
	history, err := parseOpHistory(report)
	if err != nil {
		lab.T.Fatal(err)
	}
	if history.Size != historySize {
		lab.T.Fatalf("condition not established: the op history keeps %d entries, want %d", history.Size, historySize)
	}
	return history
}

func (o *observer) returnedBytes(lab *harness.Lab) int64 {
	lab.T.Helper()
	report, err := o.osd.AdminSocket(lab.Ctx, "perf", "dump", "osd")
	if err != nil {
		lab.T.Fatal(err)
	}
	bytes, err := parseReadOutBytes(report)
	if err != nil {
		lab.T.Fatal(err)
	}
	return bytes
}

// requireIdle requires a window without a request to be empty, so that nothing else uses the
// data pool and no operation arrives late.
func (o *observer) requireIdle(lab *harness.Lab) {
	lab.T.Helper()
	if got := o.during(lab, nil); len(got.ops) != 0 {
		lab.T.Fatalf("control not established: the data pool has operations without a request: %+v", got.ops)
	}
}

// readsAllOf tells whether the reads return every byte of each segment.
func (w window) readsAllOf(segments []segment) bool {
	return len(segments) > 0 && !slices.ContainsFunc(segments, func(s segment) bool { return !w.ops[s.Object].covers(s.Size) })
}

// readsNothingOf tells whether there is no data read on any segment.
func (w window) readsNothingOf(segments []segment) bool {
	return len(segments) > 0 && !slices.ContainsFunc(segments, func(s segment) bool { return len(w.ops[s.Object].Reads) > 0 })
}

// checkKnown returns an error unless the request has reached the head object, and has only
// touched this and the segments, with operations of which it is known whether they read data.
func (w window) checkKnown(head string, segments []segment) error {
	if w.ops[head].Requests == 0 {
		return fmt.Errorf("condition not established: no operation on %s, so the request did not reach the OSD: %+v", head, w.ops)
	}
	for name, ops := range w.ops {
		if name != head && !slices.ContainsFunc(segments, func(s segment) bool { return s.Object == name }) {
			return fmt.Errorf("window not observed: an operation on %s, which does not belong to the request: %+v", name, w.ops)
		}
		if len(ops.Other) > 0 {
			return fmt.Errorf("window not observed: unclassified sub-operations %q on %s", ops.Other, name)
		}
	}
	return nil
}

func requireKnownOperations(t *testing.T, w window, o object) {
	t.Helper()
	if err := w.checkKnown(o.head, o.segments); err != nil {
		t.Fatal(err)
	}
}

// requireOnlyMetadata requires that the request has only read attributes of the head object. It
// has not touched a segment.
func requireOnlyMetadata(t *testing.T, w window, o object) {
	t.Helper()
	if err := w.checkKnown(o.head, nil); err != nil {
		t.Fatal(err)
	}
	if reads := w.ops[o.head].Reads; len(reads) > 0 {
		t.Fatalf("control not established: the HEAD read data of %s: %v", o.head, reads)
	}
}

// requireFullRead requires that the OSD has returned at least size bytes and, for a large object
// of Swift, that the window shows the reads of every segment.
func requireFullRead(t *testing.T, w window, o object, size int) {
	t.Helper()
	if w.returnedBytes < int64(size) {
		t.Fatalf("control not established: the OSD returned %d bytes during the full GET, less than the payload of %d", w.returnedBytes, size)
	}
	if !o.swift {
		return
	}
	requireKnownOperations(t, w, o)
	if !w.readsAllOf(o.segments) {
		t.Fatalf("control not established: the full GET shows no data reads that cover every segment: %+v", w.ops)
	}
}
