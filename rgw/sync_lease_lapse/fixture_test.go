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

// leaseLapse is the two-zone realm of the case: zone a is the source, and
// zone b's gateway is the one whose data sync from a is observed.
type leaseLapse struct {
	t       *testing.T
	ctx     context.Context
	lab     *harness.Lab
	fixture *multisite.Fixture
	zones   []multisite.Zone
	// pids are the gateway processes before the first round.
	pids map[string]int

	a, b      harness.S3Client
	buckets   []string
	lastWrite time.Time
	paused    map[string]bool
}

// leaseLapseRound is one round of writes to zone a around a freeze of zone
// b's gateway.
type leaseLapseRound struct {
	Name, Key string
	Body      []byte
	// Started is when the round began; Frozen and Resumed bound the time
	// the round is about: the freeze of zone b's gateway, or the time zone
	// b's sync coroutines waited for zone a's frozen gateway.
	Started, Frozen, Resumed time.Time
	// Shards are the data log shards of zone a that the round's writes
	// added entries to, with a's newest marker of each.
	Shards map[int]string
}

// leaseLapseSeen is one look at zone b after a round: the round's objects b
// does not serve, and the round's shards whose marker stored in b is not
// a's.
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

// newLeaseLapse starts the realm, waits until zone b serves the seeds and
// leaves zone a's data log as the only way for b to learn of a write.
func newLeaseLapse(t *testing.T, lab *harness.Lab) *leaseLapse {
	t.Helper()
	fixture := lab.StartRealm(multisite.WithTopologyConfig(multisite.TopologyConfig{
		Zonegroup: "us", MetadataMaster: "a",
		Zones: []multisite.ZoneConfig{{Name: "a", Cluster: lab.Sites[0].Cluster}, {Name: "b", Cluster: lab.Sites[1].Cluster}},
	}))
	l := &leaseLapse{t: t, ctx: lab.Ctx, lab: lab, fixture: fixture, paused: map[string]bool{}}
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
	l.zones = fixture.Zones()
	if len(l.zones) != 2 || l.zones[0].Name != "a" || l.zones[1].Name != "b" {
		t.Fatal("expected zones a and b in order")
	}
	l.a, l.b = lab.S3Client(l.zones[0].Gateway), lab.S3Client(l.zones[1].Gateway)
	l.seed()
	l.traceSync()
	l.stopNotifications()
	l.pids = l.gatewayPIDs()
	return l
}

// seed creates the buckets with one object each in zone a and waits until
// zone b serves the objects.
func (l *leaseLapse) seed() {
	l.t.Helper()
	seed := []byte("synced before any freeze")
	for i := range leaseLapseBuckets {
		bucket := fmt.Sprintf("/tc-lease-lapse-%d", i)
		l.buckets = append(l.buckets, bucket)
		// Objects written before every zone has the bucket's metadata can
		// be lost by the data sync of a new bucket; wait for the metadata.
		harness.S3Require(l.t, harness.S3Do(l.t, l.ctx, l.a, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
		for _, zone := range l.zones {
			if _, err := l.fixture.WaitSyncReady(l.ctx, zone.Name); err != nil {
				l.t.Fatalf("metadata of %s in zone %s: %v", bucket, zone.Name, err)
			}
		}
		harness.S3Require(l.t, harness.S3Do(l.t, l.ctx, l.a, "s3", http.MethodPut, bucket+"/seed", seed, nil), http.StatusOK)
	}
	l.lastWrite = time.Now()
	served, err := harness.Poll(l.ctx, 6*time.Minute, time.Minute, 2*time.Second, func(probe context.Context) ([]string, bool, error) {
		missing, err := l.missing(probe, "seed", seed)
		return missing, len(missing) == 0, err
	})
	if err != nil {
		l.t.Fatalf("zone b does not serve the seeds of %v: %v", served.Value, err)
	}
	if _, err := l.fixture.WaitSyncReady(l.ctx, "b", "a"); err != nil {
		l.t.Fatal(err)
	}
}

// traceSync makes zone b's gateway log each data sync shard's passes.
func (l *leaseLapse) traceSync() {
	l.t.Helper()
	if out, err := l.gatewayExec(1, `for s in /var/run/ceph/*.asok; do ceph --admin-daemon "$s" config set debug_rgw_sync 20/20 >/dev/null && ceph --admin-daemon "$s" config get debug_rgw_sync; done`); err != nil || !strings.Contains(out, "20/20") {
		l.t.Fatalf("debug_rgw_sync of zone b's gateway: %s, %v", out, err)
	}
}

// stopNotifications makes zone a's gateway stop telling b which shards
// changed, so that b learns of a write only by reading a's data log. A
// notification makes b sync the named bucket shard apart from its data log
// position, which would hide an entry that the position passed.
func (l *leaseLapse) stopNotifications() {
	l.t.Helper()
	if out, err := l.gatewayExec(0, `for s in /var/run/ceph/*.asok; do ceph --admin-daemon "$s" config set rgw_data_notify_interval_msec 0 >/dev/null && ceph --admin-daemon "$s" config get rgw_data_notify_interval_msec; done`); err != nil || !strings.Contains(out, `"0"`) {
		l.t.Fatalf("rgw_data_notify_interval_msec of zone a's gateway: %s, %v", out, err)
	}
}

// gatewayExec runs a shell script in a zone's gateway container.
func (l *leaseLapse) gatewayExec(zone int, script string) (string, error) {
	code, reader, err := l.zones[zone].Gateway.Exec(l.ctx, []string{"sh", "-c", script}, tcexec.Multiplexed())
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
	return l.zones[slices.IndexFunc(l.zones, func(zone multisite.Zone) bool { return zone.Name == name })].Gateway
}

func (l *leaseLapse) wait(d time.Duration) {
	l.t.Helper()
	select {
	case <-l.ctx.Done():
		l.t.Fatal(l.ctx.Err())
	case <-time.After(d):
	}
}

// sourceMarkers reads the newest marker of each data log shard of zone a.
// The command reads a's cluster, not its gateway.
func (l *leaseLapse) sourceMarkers() []string {
	l.t.Helper()
	out, err := l.fixture.ZoneAdmin(l.ctx, "a", "datalog", "status")
	if err != nil {
		l.t.Fatalf("datalog status of zone a: %v", err)
	}
	var shards []struct {
		Marker *string `json:"marker"`
	}
	if err := json.Unmarshal(out, &shards); err != nil || len(shards) != 128 {
		l.t.Fatalf("datalog status of zone a: %v: %s", err, out)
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

// missing returns the buckets whose object key zone b does not serve with
// body.
func (l *leaseLapse) missing(ctx context.Context, key string, body []byte) ([]string, error) {
	var missing []string
	for _, bucket := range l.buckets {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, l.b.Endpoint+bucket+"/"+key, nil)
		if err != nil {
			return nil, err
		}
		harness.S3Sign(request, l.b, nil, time.Now().UTC(), "s3")
		response, err := l.b.HTTP.Do(request)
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

// traces reads what zone b's data sync shards logged since the round began.
func (l *leaseLapse) traces(round *leaseLapseRound) map[int]*shardTrace {
	l.t.Helper()
	return readShardTraces(l.gatewayLog(), round.Started)
}

// write starts a round: it freezes zone b's gateway and writes one object per
// bucket to zone a, so that b learns of them from a's data log afterwards.
// Zone b's gateway is still frozen when write returns.
func (l *leaseLapse) write(name string) *leaseLapseRound {
	l.t.Helper()
	if since := time.Since(l.lastWrite); since < leaseLapseLogWindow+5*time.Second {
		l.wait(leaseLapseLogWindow + 5*time.Second - since)
	}
	l.polling(name)
	round := &leaseLapseRound{Name: name, Key: "late-" + name, Body: []byte("written to zone a in the round " + name), Shards: map[int]string{}}
	before := l.sourceMarkers()
	// The gateway's log stamps have milliseconds.
	round.Started = time.Now().Truncate(time.Millisecond)
	round.Frozen = l.pause("b")
	for _, bucket := range l.buckets {
		harness.S3Require(l.t, harness.S3Do(l.t, l.ctx, l.a, "s3", http.MethodPut, bucket+"/"+round.Key, round.Body, nil), http.StatusOK)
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
		l.t.Fatalf("condition not established in round %s: the writes added no entry to zone a's data log", name)
	}
	return round
}

// freezeDestination writes to zone a while zone b's gateway is frozen and
// keeps it frozen for freeze after the writes. Zone a's gateway answers: b's
// shards are idle when b is frozen and when it resumes.
func (l *leaseLapse) freezeDestination(name string, freeze time.Duration) *leaseLapseRound {
	l.t.Helper()
	round := l.write(name)
	l.wait(freeze)
	round.Resumed = l.unpause("b")
	return round
}

// freezeSource freezes zone a's gateway right after the writes and resumes
// b's. Each of b's shards reads a's data log within its poll interval and gets
// no answer, and once leaseLapseWindow of b's sync coroutines wait for I/O,
// b's gateway runs no other sync coroutine: no shard starts a read and no
// lease is renewed. From then on a's gateway stays frozen for freeze and is
// resumed; its answers end the waits.
func (l *leaseLapse) freezeSource(name string, freeze time.Duration) *leaseLapseRound {
	l.t.Helper()
	round := l.write(name)
	l.pause("a")
	running := l.unpause("b").Truncate(time.Millisecond)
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
		l.t.Fatalf("condition not established in round %s: %d of zone b's shards wait in a read of zone a's data log, fewer than %d: %v", name, waiting.Value, leaseLapseWindow, err)
	}
	round.Frozen = time.Now()
	l.wait(freeze)
	round.Resumed = l.unpause("a")
	l.t.Logf("round %s: %d of zone b's shards waited in a read of zone a's data log for %s", name, waiting.Value, round.Resumed.Sub(round.Frozen).Round(time.Millisecond))
	return round
}

// polling waits until every data sync shard of zone b has started a read of
// zone a's data log since the call. A shard that ended on a lost lease reads
// again only after it has taken its lease anew.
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
		l.t.Fatalf("condition not established in round %s: shards %v of zone b read nothing from zone a's data log in 4m0s: %v\n%s", round, silent.Value, err, strings.Join(tails, "\n"))
	}
	l.t.Logf("round %s: every one of zone b's %d shards read zone a's data log within %s", round, shards, time.Since(since).Round(time.Millisecond))
}

func (l *leaseLapse) gatewayLog() string {
	reader, err := l.gateway("b").Logs(l.ctx)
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
	datalog, err := l.fixture.ZoneAdmin(ctx, "a", "datalog", "status")
	if err == nil {
		var markers []byte
		if markers, err = l.fixture.ZoneAdmin(ctx, "b", "data", "sync", "status", "--source-zone=a"); err == nil {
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

// catchUp looks at zone b every five seconds until it serves the round's
// objects and has stored a's markers of the round's shards, for at most
// bound. It returns the last look and how long it took.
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
	for _, zone := range l.zones {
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
		out = append(out, fmt.Sprintf("shard %d (a's marker %s): lease lost in a batch %d, before a read %d, otherwise %d; entries started %v; reads from %q; read held over that time %v",
			shard, round.Shards[shard], trace.LostInBatch, trace.LostAtStart, trace.LostOther, trace.Entries, trace.Marker, trace.held(round.Frozen, round.Resumed)))
	}
	return strings.Join(out, "\n")
}
