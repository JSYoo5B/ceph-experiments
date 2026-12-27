package harness

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/testcontainers/testcontainers-go"
)

const (
	// cleanupDiagnosticsTimeout bounds all failure diagnostics of one cleanup.
	cleanupDiagnosticsTimeout = time.Minute
	// containerDiagnosticsTimeout keeps one stalled container from using up
	// the diagnostics of the others.
	containerDiagnosticsTimeout = 5 * time.Second
	logTailLimit                = 16000
)

// ReleaseAfterDiagnostics is the body of a fixture cleanup. When t failed it
// runs diagnose (state and logs of the failed fixture) under a bounded context
// of its own, and then release (Terminate, Remove) under a fresh context of
// releaseTimeout. A diagnostic read that Docker stalls until its deadline
// therefore cannot hand release an expired context and leave the fixture
// behind. release also runs if diagnose calls Fatal or Goexit.
func ReleaseAfterDiagnostics(t testing.TB, releaseTimeout time.Duration, diagnose, release func(context.Context)) {
	t.Helper()
	releaseAfterDiagnostics(t.Failed(), cleanupDiagnosticsTimeout, releaseTimeout, diagnose, release)
}

func releaseAfterDiagnostics(failed bool, diagnosticsTimeout, releaseTimeout time.Duration, diagnose, release func(context.Context)) {
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), releaseTimeout)
		defer cancel()
		release(ctx)
	}()
	if failed && diagnose != nil {
		ctx, cancel := context.WithTimeout(context.Background(), diagnosticsTimeout)
		defer cancel()
		diagnose(ctx)
	}
}

// LogClusterContainers logs the state and the log tail of every container the
// cluster owns now. A daemon that was replaced during the test is not listed.
func LogClusterContainers(t testing.TB, ctx context.Context, cluster *ceph.Container) {
	t.Helper()
	seen := make(map[string]bool)
	log := func(name string, ctr testcontainers.Container) {
		t.Helper()
		if ctr == nil || seen[ctr.GetContainerID()] {
			return
		}
		seen[ctr.GetContainerID()] = true
		LogContainer(t, ctx, name, ctr)
	}
	log("cluster", cluster.Container)
	log("control", diagnosticRead(t, ctx, "control", cluster.ControlContainer))
	for _, monitor := range diagnosticRead(t, ctx, "MONs", cluster.Monitors) {
		if monitor != nil {
			log("mon."+monitor.DaemonName, monitor.Container)
		}
	}
	for _, manager := range diagnosticRead(t, ctx, "MGRs", cluster.Managers) {
		if manager != nil {
			log("mgr."+manager.DaemonName, manager.Container)
		}
	}
	for _, osd := range diagnosticRead(t, ctx, "OSDs", cluster.OSDs) {
		if osd != nil {
			log(fmt.Sprintf("osd.%d", osd.ID), osd.Container)
		}
	}
	observer, err := ceph.Observe(cluster)
	if err != nil {
		t.Logf("diagnostic service observer unavailable: %s", redactLog(err.Error()))
		return
	}
	for _, service := range diagnosticRead(t, ctx, "services", observer.ServiceContainers) {
		log("service", service)
	}
}

// diagnosticRead logs an inventory that is unavailable: it must not prevent
// the release of the fixture.
func diagnosticRead[T any](t testing.TB, ctx context.Context, name string, read func(context.Context) (T, error)) T {
	t.Helper()
	result, err := read(ctx)
	if err != nil {
		t.Logf("diagnostic %s inventory unavailable: %s", name, redactLog(err.Error()))
	}
	return result
}

// LogContainer logs the state of ctr and the end of its log, with credentials
// masked. It is for failure diagnostics and never fails the test itself.
func LogContainer(t testing.TB, ctx context.Context, name string, ctr testcontainers.Container) {
	t.Helper()
	if ctr == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, containerDiagnosticsTimeout)
	defer cancel()
	if state, err := ctr.State(ctx); err != nil {
		t.Logf("%s state unavailable: %s", name, redactLog(err.Error()))
	} else if state != nil {
		t.Logf("%s state: status=%s exit=%d oom=%t started=%s finished=%s", name, state.Status, state.ExitCode, state.OOMKilled, state.StartedAt, state.FinishedAt)
	}
	logs, err := ctr.Logs(ctx)
	if err != nil {
		t.Logf("%s log unavailable: %s", name, redactLog(err.Error()))
		return
	}
	tail, err := readLogTail(ctx, logs)
	if err != nil {
		t.Logf("%s log incomplete: %s", name, redactLog(err.Error()))
	}
	if tail != "" {
		t.Logf("%s log tail:\n%s", name, tail)
	}
}

type logTail []byte

func (tail *logTail) Write(p []byte) (int, error) {
	n := len(p)
	*tail = append(*tail, p[max(0, n-logTailLimit):]...)
	if excess := len(*tail) - logTailLimit; excess > 0 {
		*tail = append((*tail)[:0], (*tail)[excess:]...)
	}
	return n, nil
}

// readLogTail returns the last complete lines of logs, at most logTailLimit
// bytes. A clipped line is left out, because a part of a credential would not
// be recognized.
func readLogTail(ctx context.Context, logs io.ReadCloser) (string, error) {
	var tail logTail
	n, err := io.Copy(&tail, logs)
	err = errors.Join(err, ctx.Err(), logs.Close())
	data := string(tail)
	if n > logTailLimit {
		_, data, _ = strings.Cut(data, "\n")
	}
	if err != nil {
		data = data[:strings.LastIndexByte(data, '\n')+1]
	}
	data = redactLog(data)
	return data[max(0, len(data)-logTailLimit):], err
}

var (
	// A CephX key is the base64 of its type, creation time, length and
	// secret. MON audit lines repeat the keys that mirror peers store. JSON
	// output can escape the slash.
	cephxKeyPattern = regexp.MustCompile(`A[Qg](?:[A-Za-z0-9+/]|\\+/){36,}={1,2}`)
	bearerPattern   = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]+`)
	secretPattern   = regexp.MustCompile(`(?i)((?:secret|(?:secret|access|private|customer)[-_ ]?key|password|credential|signature|token)(?:\\*["'])?\s*[:=]\s*(?:\\*["'])?)(?:[^"'\\\s,;&}\]]|\\+/)+`)
)

// redactLog masks CephX keys, bearer tokens and the values of fields with a
// secret-looking name.
func redactLog(text string) string {
	text = cephxKeyPattern.ReplaceAllString(text, "[redacted]")
	text = bearerPattern.ReplaceAllString(text, "${1}[redacted]")
	return secretPattern.ReplaceAllString(text, "${1}[redacted]")
}
