package harness

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
)

// A diagnostic read that Docker stalls returns only when its context
// expires. The release that follows must still get its whole budget.
func TestReleaseAfterDiagnosticsGivesReleaseAFreshContext(t *testing.T) {
	const releaseTimeout = time.Minute
	released := false
	releaseAfterDiagnostics(true, 20*time.Millisecond, releaseTimeout, func(ctx context.Context) { <-ctx.Done() }, func(ctx context.Context) {
		released = true
		deadline, ok := ctx.Deadline()
		if ctx.Err() != nil || !ok || time.Until(deadline) < releaseTimeout-10*time.Second {
			t.Errorf("release got error %v and deadline %v (%t)", ctx.Err(), deadline, ok)
		}
	})
	if !released {
		t.Fatal("release did not run after the stalled diagnostics")
	}
}

func TestReleaseAfterDiagnosticsSkipsDiagnosticsOfAPassingTest(t *testing.T) {
	diagnosed, released := false, false
	ReleaseAfterDiagnostics(t, time.Minute,
		func(context.Context) { diagnosed = true },
		func(context.Context) { released = true })
	if diagnosed || !released {
		t.Fatalf("passing test: diagnosed=%t released=%t, want only the release", diagnosed, released)
	}
}

// Fatal uses Goexit; its unwinding must still release the fixture.
func TestReleaseAfterDiagnosticsSurvivesDiagnosticGoexit(t *testing.T) {
	done, released := make(chan struct{}), false
	go func() {
		defer close(done)
		releaseAfterDiagnostics(true, time.Minute, time.Minute,
			func(context.Context) { runtime.Goexit() },
			func(ctx context.Context) { released = ctx.Err() == nil })
	}()
	<-done
	if !released {
		t.Fatal("diagnostic Goexit skipped the release")
	}
}

type closeFailure struct{ io.Reader }

func (closeFailure) Close() error { return io.ErrClosedPipe }

func TestReadLogTail(t *testing.T) {
	const key = "secret_key=abcdef"
	clipped := key + "\n" + strings.Repeat("x", logTailLimit-len(key)-4) + "\n" + key + "\n"
	got, err := readLogTail(t.Context(), io.NopCloser(iotest.OneByteReader(strings.NewReader(clipped))))
	if err != nil || len(got) > logTailLimit || strings.Contains(got, "def") || !strings.HasSuffix(got, "\nsecret_key=[redacted]\n") {
		t.Errorf("clipped log: %d bytes ending in %q, error %v", len(got), got[max(0, len(got)-40):], err)
	}
	got, err = readLogTail(t.Context(), closeFailure{io.MultiReader(strings.NewReader("whole\nsecret_k"), iotest.ErrReader(io.ErrUnexpectedEOF))})
	if got != "whole\n" || !errors.Is(err, io.ErrUnexpectedEOF) || !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("interrupted log: %q, error %v", got, err)
	}
}

func TestRedactLog(t *testing.T) {
	// Keys of the two CephX types, generated for this test.
	const aes = "AQAAAAAAAAAAABAAAAECAwQFBgcICQoLDA0ODw=="
	const aes256k = "AgAAAAAAAAAAACAAAAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	for _, tc := range []struct{ in, want string }{
		{"\tkey = " + aes, "\tkey = [redacted]"},
		{`"val": "{\"mon_host\": \"v2:10.0.0.1\", \"key\": \"` + aes256k + `\"}"`, `"val": "{\"mon_host\": \"v2:10.0.0.1\", \"key\": \"[redacted]\"}"`},
		{`{"prefix": "fs snapshot mirror peer_bootstrap import", "token": "eyJmc2lk"}`, `{"prefix": "fs snapshot mirror peer_bootstrap import", "token": "[redacted]"}`},
		{`"access_key": "ID", "secret_key": "a\/b+c"`, `"access_key": "[redacted]", "secret_key": "[redacted]"`},
		{"Authorization: Bearer abc.def", "Authorization: Bearer [redacted]"},
		{"GET /b?X-Amz-Signature=0123&X-Amz-Expires=5", "GET /b?X-Amz-Signature=[redacted]&X-Amz-Expires=5"},
		{"HTTP_X_AMZ_SERVER_SIDE_ENCRYPTION_CUSTOMER_KEY=c2Vj", "HTTP_X_AMZ_SERVER_SIDE_ENCRYPTION_CUSTOMER_KEY=[redacted]"},
		{"osd.0 pg_epoch: 12 key=3 state active+clean", "osd.0 pg_epoch: 12 key=3 state active+clean"},
	} {
		if got := redactLog(tc.in); got != tc.want {
			t.Errorf("redactLog(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// containerFake is a stopped container with a log.
type containerFake struct {
	testcontainers.Container
	log string
}

func (f containerFake) State(context.Context) (*container.State, error) {
	return &container.State{Status: "exited", ExitCode: 134}, nil
}

func (f containerFake) Logs(context.Context) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(f.log)), nil
}

type logRecorder struct {
	testing.TB
	lines []string
}

func (r *logRecorder) Helper() {}
func (r *logRecorder) Logf(format string, args ...any) {
	r.lines = append(r.lines, fmt.Sprintf(format, args...))
}

func TestLogContainer(t *testing.T) {
	recorder := &logRecorder{TB: t}
	LogContainer(recorder, t.Context(), "mgr.a", containerFake{log: "assert failed\ntoken=abc\n"})
	got := strings.Join(recorder.lines, "\n")
	if !strings.Contains(got, "mgr.a state: status=exited exit=134") || !strings.Contains(got, "assert failed\ntoken=[redacted]\n") {
		t.Fatalf("diagnostics %q", got)
	}
}
