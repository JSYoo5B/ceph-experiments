package sync_lease_lapse_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
)

const (
	// leaseLapseLogWindow is the time in which the source records one data
	// log entry per bucket shard (rgw_data_log_window); a round waits it
	// out so that its writes make entries of their own.
	leaseLapseLogWindow = 30 * time.Second
	// leaseLapseWindow is the number of sync coroutines of one coroutine
	// manager that may wait for I/O at a time (RGW_ASYNC_OPS_MGR_WINDOW):
	// while that many wait, the manager runs no other coroutine. A zone has
	// 128 data log shards, so the reads of one source that does not answer
	// reach it.
	leaseLapseWindow  = 100
	leaseLapseBuckets = 6
)

// leaseLapse is the realm of the case. The data sync of the destination's
// gateway is what is observed.
type leaseLapse struct {
	t     *testing.T
	ctx   context.Context
	lab   *harness.Lab
	realm *multisite.Fixture
	// pids are the gateway processes before the first round.
	pids map[string]int

	source, destination harness.S3Client
	buckets             []string
	lastWrite           time.Time
	paused              map[string]bool
}

// leaseLapseRound is one round of writes to the source around a freeze of the
// destination's gateway.
type leaseLapseRound struct {
	Name, Key string
	Body      []byte
	// Started is when the round began; Frozen and Resumed bound the time the
	// round is about: the freeze of the destination's gateway, or the time the
	// destination's sync coroutines waited for the source's frozen gateway.
	Started, Frozen, Resumed time.Time
	// Shards are the data log shards of the source that the round's writes
	// added entries to, with the source's newest marker of each.
	Shards map[int]string
}

// leaseLapseSeen is one look at the destination after a round: the round's
// objects the destination does not serve, and the round's shards whose marker
// stored in the destination is not the source's.
type leaseLapseSeen struct {
	Missing []string
	Behind  []RGWShardLag
	Err     string
}

func (s leaseLapseSeen) done() bool {
	return len(s.Missing) == 0 && len(s.Behind) == 0 && s.Err == ""
}

func (s leaseLapseSeen) String() string {
	return fmt.Sprintf("objects not served %v; shards behind %+v; error %q", s.Missing, s.Behind, s.Err)
}

// newLeaseLapse waits until the destination serves the seeds and leaves the
// source's data log as the only way for the destination to learn of a write.
func newLeaseLapse(t *testing.T, lab *harness.Lab) *leaseLapse {
	t.Helper()
	l := &leaseLapse{t: t, ctx: lab.Ctx, lab: lab, realm: lab.Realm, paused: map[string]bool{}}
	// This runs before the realm is terminated: a paused gateway cannot be
	// stopped in an orderly way.
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 3*time.Minute)
		defer stop()
		for name := range l.paused {
			if err := l.resume(cleanup, name); err != nil {
				t.Error(err)
			}
		}
	})
	l.source, l.destination = lab.S3Client(lab.Zone("source").Gateway), lab.S3Client(lab.Zone("destination").Gateway)
	l.seed()
	l.traceSync()
	l.stopNotifications()
	l.pids = l.gatewayPIDs()
	return l
}

// seed creates the buckets with one object each in the source and waits until
// the destination serves the objects.
func (l *leaseLapse) seed() {
	l.t.Helper()
	seed := []byte("synced before any freeze")
	for i := range leaseLapseBuckets {
		bucket := fmt.Sprintf("/tc-lease-lapse-%d", i)
		l.buckets = append(l.buckets, bucket)
		// Objects written before every zone has the bucket's metadata can
		// be lost by the data sync of a new bucket; wait for the metadata.
		harness.S3Require(l.t, harness.S3Do(l.t, l.ctx, l.source, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
		for _, zone := range []string{"source", "destination"} {
			if _, err := l.realm.WaitSyncReady(l.ctx, zone); err != nil {
				l.t.Fatalf("metadata of %s in zone %s: %v", bucket, zone, err)
			}
		}
		harness.S3Require(l.t, harness.S3Do(l.t, l.ctx, l.source, "s3", http.MethodPut, bucket+"/seed", seed, nil), http.StatusOK)
	}
	l.lastWrite = time.Now()
	served, err := harness.Poll(l.ctx, 6*time.Minute, time.Minute, 2*time.Second, func(probe context.Context) ([]string, bool, error) {
		missing, err := l.missing(probe, "seed", seed)
		return missing, len(missing) == 0, err
	})
	if err != nil {
		l.t.Fatalf("the destination does not serve the seeds of %v: %v", served.Value, err)
	}
	if _, err := l.realm.WaitSyncReady(l.ctx, "destination", "source"); err != nil {
		l.t.Fatal(err)
	}
}

// traceSync makes the destination's gateway log each data sync shard's passes.
func (l *leaseLapse) traceSync() {
	l.t.Helper()
	if out, err := l.gatewayExec("destination", `for s in /var/run/ceph/*.asok; do ceph --admin-daemon "$s" config set debug_rgw_sync 20/20 >/dev/null && ceph --admin-daemon "$s" config get debug_rgw_sync; done`); err != nil || !strings.Contains(out, "20/20") {
		l.t.Fatalf("debug_rgw_sync of the destination's gateway: %s, %v", out, err)
	}
}

// stopNotifications makes the source's gateway stop telling the destination
// which shards changed, so that the destination learns of a write only by
// reading the source's data log. A notification makes the destination sync the
// named bucket shard apart from its data log position, which would hide an
// entry that the position passed.
func (l *leaseLapse) stopNotifications() {
	l.t.Helper()
	if out, err := l.gatewayExec("source", `for s in /var/run/ceph/*.asok; do ceph --admin-daemon "$s" config set rgw_data_notify_interval_msec 0 >/dev/null && ceph --admin-daemon "$s" config get rgw_data_notify_interval_msec; done`); err != nil || !strings.Contains(out, `"0"`) {
		l.t.Fatalf("rgw_data_notify_interval_msec of the source's gateway: %s, %v", out, err)
	}
}

// gatewayExec runs a shell script in a zone's gateway container.
func (l *leaseLapse) gatewayExec(zone, script string) (string, error) {
	code, reader, err := l.gateway(zone).Exec(l.ctx, []string{"sh", "-c", script}, tcexec.Multiplexed())
	if err != nil {
		return "", err
	}
	out, err := io.ReadAll(reader)
	if err == nil && code != 0 {
		err = fmt.Errorf("exit %d", code)
	}
	return strings.TrimSpace(string(out)), err
}

// pause freezes a zone's gateway container: every connection stays up, and
// nothing is answered. The gateway is recorded as owed a resume before the
// engine is asked: a request whose answer is lost can still have frozen the
// container. The time returned is taken after the engine reported the
// container paused.
func (l *leaseLapse) pause(name string) time.Time {
	l.t.Helper()
	l.paused[name] = true
	err := exec.CommandContext(l.ctx, "docker", "pause", l.gateway(name).GetContainerID()).Run()
	if err := l.settle(l.ctx, name, true, err); err != nil {
		l.t.Fatal(err)
	}
	return time.Now()
}

// unpause resumes a zone's gateway container and returns the time right
// before it asked for that: the gateway runs again no earlier. A round goes
// on only with a gateway the engine reports as running and not paused.
func (l *leaseLapse) unpause(name string) time.Time {
	l.t.Helper()
	asked := time.Now()
	if err := l.resume(l.ctx, name); err != nil {
		l.t.Fatal(err)
	}
	return asked
}

// resume asks the engine to resume a zone's gateway container. It returns an
// error unless the engine then reports the container as running and not
// paused, whatever the request returned.
func (l *leaseLapse) resume(ctx context.Context, name string) error {
	err := exec.CommandContext(ctx, "docker", "unpause", l.gateway(name).GetContainerID()).Run()
	return l.settle(ctx, name, false, err)
}

// settle reads a zone's gateway container from the engine after a pause
// (wantPaused) or a resume was asked for and records whether the gateway is
// owed a resume as judgeGateway decides. A state that cannot be read leaves
// the record as it is, and the cleanup tries again.
func (l *leaseLapse) settle(ctx context.Context, name string, wantPaused bool, request error) error {
	state, err := l.gateway(name).State(ctx)
	if err != nil {
		return fmt.Errorf("the gateway container of zone %s: request %v; reading its state: %w", name, request, err)
	}
	owed, err := judgeGateway(name, wantPaused, gatewayRun{Running: state.Running, Paused: state.Paused, Status: string(state.Status), ExitCode: state.ExitCode})
	if owed {
		l.paused[name] = true
	} else {
		delete(l.paused, name)
	}
	if err != nil {
		return fmt.Errorf("%w; the request returned %v", err, request)
	}
	return nil
}

func (l *leaseLapse) gateway(name string) testcontainers.Container {
	return l.lab.Zone(name).Gateway
}

func (l *leaseLapse) wait(d time.Duration) {
	l.t.Helper()
	select {
	case <-l.ctx.Done():
		l.t.Fatal(l.ctx.Err())
	case <-time.After(d):
	}
}

// sourceMarkers reads the newest marker of each data log shard of the source.
// The command reads the source's cluster, not its gateway.
func (l *leaseLapse) sourceMarkers() []string {
	l.t.Helper()
	out, err := l.realm.ZoneAdmin(l.ctx, "source", "datalog", "status")
	if err != nil {
		l.t.Fatalf("datalog status of the source: %v", err)
	}
	var shards []struct {
		Marker *string `json:"marker"`
	}
	if err := json.Unmarshal(out, &shards); err != nil || len(shards) != 128 {
		l.t.Fatalf("datalog status of the source: %v: %s", err, out)
	}
	markers := make([]string, len(shards))
	for i, shard := range shards {
		if shard.Marker == nil {
			l.t.Fatalf("source shard %d has no marker field", i)
		}
		markers[i] = *shard.Marker
	}
	return markers
}

// missing returns the buckets whose object key the destination does not serve
// with body.
func (l *leaseLapse) missing(ctx context.Context, key string, body []byte) ([]string, error) {
	var missing []string
	for _, bucket := range l.buckets {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, l.destination.Endpoint+bucket+"/"+key, nil)
		if err != nil {
			return nil, err
		}
		harness.S3Sign(request, l.destination, nil, time.Now().UTC(), "s3")
		response, err := l.destination.HTTP.Do(request)
		if err != nil {
			return nil, err
		}
		got, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		absent, err := missingObject(response.StatusCode, got, body, err)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", bucket, err)
		}
		if absent {
			missing = append(missing, bucket)
		}
	}
	return missing, nil
}

// traces reads what the destination's data sync shards logged since the round
// began.
func (l *leaseLapse) traces(round *leaseLapseRound) map[int]*shardTrace {
	l.t.Helper()
	return readShardTraces(l.gatewayLog(), round.Started)
}

// write starts a round: it freezes the destination's gateway and writes one
// object per bucket to the source, so that the destination learns of them from
// the source's data log afterwards. The destination's gateway is still frozen
// when write returns.
func (l *leaseLapse) write(name string) *leaseLapseRound {
	l.t.Helper()
	if since := time.Since(l.lastWrite); since < leaseLapseLogWindow+5*time.Second {
		l.wait(leaseLapseLogWindow + 5*time.Second - since)
	}
	l.polling(name)
	round := &leaseLapseRound{Name: name, Key: "late-" + name, Body: []byte("written to the source in the round " + name), Shards: map[int]string{}}
	before := l.sourceMarkers()
	// The gateway's log stamps have milliseconds.
	round.Started = time.Now().Truncate(time.Millisecond)
	round.Frozen = l.pause("destination")
	for _, bucket := range l.buckets {
		harness.S3Require(l.t, harness.S3Do(l.t, l.ctx, l.source, "s3", http.MethodPut, bucket+"/"+round.Key, round.Body, nil), http.StatusOK)
	}
	l.lastWrite = time.Now()
	after := l.sourceMarkers()
	for shard, marker := range after {
		if marker != before[shard] {
			if marker == "" {
				l.t.Fatalf("source marker disappeared for shard %d", shard)
			}
			round.Shards[shard] = marker
		}
	}
	if len(round.Shards) == 0 {
		l.t.Fatalf("condition not established in round %s: the writes added no entry to the source's data log", name)
	}
	return round
}

// freezeDestination writes to the source while the destination's gateway is
// frozen and keeps it frozen for freeze after the writes. The source's gateway
// answers: the destination's shards are idle when the destination is frozen and
// when it resumes.
func (l *leaseLapse) freezeDestination(name string, freeze time.Duration) *leaseLapseRound {
	l.t.Helper()
	round := l.write(name)
	l.wait(freeze)
	round.Resumed = l.unpause("destination")
	return round
}

// freezeSource freezes the source's gateway right after the writes and resumes
// the destination's. Each of the destination's shards reads the source's data
// log within its poll interval and gets no answer, and once leaseLapseWindow of
// the destination's sync coroutines wait for I/O, the destination's gateway
// runs no other sync coroutine: no shard starts a read and no lease is renewed.
// From then on the source's gateway stays frozen for freeze and is resumed; its
// answers end the waits.
func (l *leaseLapse) freezeSource(name string, freeze time.Duration) *leaseLapseRound {
	l.t.Helper()
	round := l.write(name)
	l.pause("source")
	running := l.unpause("destination").Truncate(time.Millisecond)
	// Each shard reads within rgw_data_sync_poll_interval, 20 seconds.
	waiting, err := harness.Poll(l.ctx, 50*time.Second, 20*time.Second, 2*time.Second, func(context.Context) (int, bool, error) {
		waiting := 0
		for _, trace := range readShardTraces(l.gatewayLog(), running) {
			if n := len(trace.Reads); n > 0 && trace.Reads[n-1].End.IsZero() {
				waiting++
			}
		}
		return waiting, waiting >= leaseLapseWindow, nil
	})
	if err != nil {
		l.t.Fatalf("condition not established in round %s: %d of the destination's shards wait in a read of the source's data log, fewer than %d: %v", name, waiting.Value, leaseLapseWindow, err)
	}
	round.Frozen = time.Now()
	l.wait(freeze)
	round.Resumed = l.unpause("source")
	l.t.Logf("round %s: %d of the destination's shards waited in a read of the source's data log for %s", name, waiting.Value, round.Resumed.Sub(round.Frozen).Round(time.Millisecond))
	return round
}

// polling waits until every data sync shard of the destination has started a
// read of the source's data log since the call. A shard that ended on a lost
// lease reads again only after it has taken its lease anew.
func (l *leaseLapse) polling(round string) {
	l.t.Helper()
	since := time.Now().Truncate(time.Millisecond)
	shards := len(l.sourceMarkers())
	silent, err := harness.Poll(l.ctx, 4*time.Minute, 30*time.Second, 2*time.Second, func(context.Context) ([]int, bool, error) {
		traces := readShardTraces(l.gatewayLog(), since)
		var silent []int
		for shard := range shards {
			if trace := traces[shard]; trace == nil || len(trace.Reads) == 0 {
				silent = append(silent, shard)
			}
		}
		return silent, len(silent) == 0, nil
	})
	if err != nil {
		log := l.gatewayLog()
		var tails []string
		for _, shard := range silent.Value[:min(len(silent.Value), 3)] {
			tails = append(tails, fmt.Sprintf("shard %d:\n%s", shard, strings.Join(shardLines(log, shard, 8), "\n")))
		}
		l.t.Fatalf("condition not established in round %s: shards %v of the destination read nothing from the source's data log in 4m0s: %v\n%s", round, silent.Value, err, strings.Join(tails, "\n"))
	}
	l.t.Logf("round %s: every one of the destination's %d shards read the source's data log within %s", round, shards, time.Since(since).Round(time.Millisecond))
}

func (l *leaseLapse) gatewayLog() string {
	reader, err := l.gateway("destination").Logs(l.ctx)
	if err != nil {
		l.t.Fatal(err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		l.t.Fatal(err)
	}
	return string(data)
}

// see reads one leaseLapseSeen of a round.
func (l *leaseLapse) see(ctx context.Context, round *leaseLapseRound) leaseLapseSeen {
	missing, err := l.missing(ctx, round.Key, round.Body)
	if err != nil {
		return leaseLapseSeen{Err: err.Error()}
	}
	seen := leaseLapseSeen{Missing: missing}
	datalog, err := l.realm.ZoneAdmin(ctx, "source", "datalog", "status")
	if err == nil {
		var markers []byte
		if markers, err = l.realm.ZoneAdmin(ctx, "destination", "data", "sync", "status", "--source-zone=source"); err == nil {
			var lag []RGWShardLag
			if lag, err = RGWDataSyncLag(datalog, markers, round.Shards); err == nil {
				for _, shard := range lag {
					if _, ok := round.Shards[shard.Shard]; ok {
						seen.Behind = append(seen.Behind, shard)
					}
				}
			}
		}
	}
	if err != nil {
		seen.Err = err.Error()
	}
	return seen
}

// catchUp looks at the destination every five seconds until it serves the
// round's objects and has stored the source's markers of the round's shards,
// for at most bound. It returns the last look and how long it took.
func (l *leaseLapse) catchUp(round *leaseLapseRound, bound time.Duration) (leaseLapseSeen, time.Duration, bool) {
	return l.observeCatchUp(round, round.Resumed, bound, false)
}

// The restarted gateway may briefly refuse requests during startup.
// Only a complete observation can establish recovery.
func (l *leaseLapse) catchUpAfterRestart(round *leaseLapseRound, restarted time.Time) (leaseLapseSeen, time.Duration, bool) {
	return l.observeCatchUp(round, restarted, 5*time.Minute, true)
}

func (l *leaseLapse) observeCatchUp(round *leaseLapseRound, since time.Time, bound time.Duration, restarting bool) (leaseLapseSeen, time.Duration, bool) {
	l.t.Helper()
	// Keep the measurement deadline separate from the per-probe timeout.
	// ZoneAdmin derives a command timeout from its context. Passing the
	// last fraction of the observation window can kill a healthy command.
	deadline := since.Add(bound)
	for {
		started := time.Now()
		probe, cancel := context.WithTimeout(l.ctx, time.Minute)
		seen := l.see(probe, round)
		probeErr := probe.Err()
		cancel()
		finished := time.Now()
		if probeErr != nil {
			l.t.Fatal(probeErr)
		}
		if seen.Err != "" && !restarting {
			l.t.Fatal(seen.Err)
		}
		ready, expired, err := sampleWindow(started, finished, deadline, seen.done())
		if err != nil {
			l.t.Fatal(err)
		}
		if ready || expired {
			if seen.Err != "" {
				l.t.Fatal(seen.Err)
			}
			return seen, finished.Sub(since).Round(time.Millisecond), ready
		}
		l.wait(min(5*time.Second, max(0, time.Until(deadline))))
	}
}

// Only a complete sample inside the window proves timely catch-up.
// For persistent lag, require a fresh sample started at or after the
// deadline, even if the previous sample straddled it.
func sampleWindow(start, finish, deadline time.Time, done bool) (ready, expired bool, err error) {
	if done && finish.After(deadline) {
		return false, false, fmt.Errorf("catch-up at deadline is ambiguous")
	}
	return done, !start.Before(deadline), nil
}

// gatewayPIDs returns the process of each zone's gateway.
func (l *leaseLapse) gatewayPIDs() map[string]int {
	l.t.Helper()
	pids := map[string]int{}
	for _, zone := range l.realm.Zones() {
		state, err := zone.Gateway.State(l.ctx)
		if err != nil || !state.Running || state.Paused {
			l.t.Fatalf("gateway of zone %s: %+v, %v", zone.Name, state, err)
		}
		pids[zone.Name] = state.Pid
	}
	return pids
}

// requireSameProcesses requires that no gateway has restarted since the first
// round began.
func (l *leaseLapse) requireSameProcesses(round string) {
	l.t.Helper()
	if now := l.gatewayPIDs(); !maps.Equal(now, l.pids) {
		l.t.Fatalf("round %s: the gateway processes changed from %v to %v", round, l.pids, now)
	}
}

// leaseLapseShards formats the traces of a round's shards.
func leaseLapseShards(round *leaseLapseRound, traces map[int]*shardTrace) string {
	var out []string
	for _, shard := range slices.Sorted(maps.Keys(round.Shards)) {
		trace := traces[shard]
		if trace == nil {
			trace = &shardTrace{}
		}
		out = append(out, fmt.Sprintf("shard %d (the source's marker %s): lease lost in a batch %d, before a read %d, otherwise %d; entries started %v; reads from %q; read held over that time %v",
			shard, round.Shards[shard], trace.LostInBatch, trace.LostAtStart, trace.LostOther, trace.Entries, trace.Marker, trace.held(round.Frozen, round.Resumed)))
	}
	return strings.Join(out, "\n")
}
