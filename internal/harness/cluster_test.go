package harness

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"testing"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/exec"
)

// execFake answers Exec with a fixed exit code and Docker's multiplexed
// stream, to which it applies the options as a real container does.
type execFake struct {
	testcontainers.Container
	code   int
	stream []byte
}

func (f execFake) Exec(_ context.Context, cmd []string, options ...exec.ProcessOption) (int, io.Reader, error) {
	processed := exec.NewProcessOptions(cmd)
	processed.Reader = bytes.NewReader(f.stream)
	for _, option := range options {
		option.Apply(processed)
	}
	return f.code, processed.Reader, nil
}

func frame(stream stdcopy.StdType, text string) []byte {
	header := []byte{byte(stream), 0, 0, 0}
	return append(binary.BigEndian.AppendUint32(header, uint32(len(text))), text...)
}

func TestExecSeparatesStreams(t *testing.T) {
	stream := bytes.Join([][]byte{
		frame(stdcopy.Stderr, "early warning\n"),
		frame(stdcopy.Stdout, "{\"a\":1}\n"),
		frame(stdcopy.Stderr, "late warning\n"),
	}, nil)
	if got := ExecOutput(t, t.Context(), execFake{stream: stream}, "probe"); got != `{"a":1}` {
		t.Errorf("ExecOutput = %q, want stdout alone", got)
	}
	const interleaved = "early warning\n{\"a\":1}\nlate warning\n"
	for _, tc := range []struct {
		name     string
		code     int
		combined bool
		want     string
	}{
		{"stdout after success", 0, false, "{\"a\":1}\n"},
		{"both streams after failure", 3, false, "{\"a\":1}\nearly warning\nlate warning\n"},
		{"combined after success", 0, true, interleaved},
		{"combined after failure", 3, true, interleaved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, got, err := execContainer(t.Context(), execFake{code: tc.code, stream: stream}, tc.combined, "probe")
			if err != nil || code != tc.code || got != tc.want {
				t.Fatalf("exit %d, output %q, error %v; want exit %d, output %q", code, got, err, tc.code, tc.want)
			}
		})
	}
	if _, got, err := RBDMultiClusterExec(t.Context(), execFake{stream: stream}, "rbd"); err != nil || string(got) != interleaved {
		t.Errorf("RBDMultiClusterExec = %q, %v; want both streams interleaved", got, err)
	}
}
