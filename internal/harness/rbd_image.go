package harness

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
)

// RBDPayload returns size bytes without a zero that differ between seeds.
func RBDPayload(size, seed int) []byte {
	data := make([]byte, size)
	for i := range data {
		data[i] = byte((i*37+seed)%251 + 1)
	}
	return data
}

// RBDWriteRange writes data at offset of an image with size bytes.
func RBDWriteRange(t *testing.T, ctx context.Context, client testcontainers.Container, image string, size, offset uint64, data []byte) {
	t.Helper()
	if offset > size || uint64(len(data)) > size-offset {
		t.Fatal("RBD fixture write exceeds image bounds")
	}
	diff := []byte("rbd diff v1\n")
	diff = append(diff, 's')
	diff = binary.LittleEndian.AppendUint64(diff, size)
	diff = append(diff, 'w')
	diff = binary.LittleEndian.AppendUint64(diff, offset)
	diff = binary.LittleEndian.AppendUint64(diff, uint64(len(data)))
	diff = append(diff, data...)
	diff = append(diff, 'e')
	const path = "/tmp/rbd-fixture-write.diff"
	if err := client.CopyToContainer(ctx, diff, path, 0o600); err != nil {
		t.Fatal(err)
	}
	ExecOutput(t, ctx, client, "rbd", "import-diff", path, image, "--no-progress")
	ExecOutput(t, ctx, client, "rm", "-f", path)
}

// RBDExport returns the content of an image.
func RBDExport(probeCtx context.Context, client testcontainers.Container, image string) ([]byte, error) {
	code, out, err := ExecCombined(probeCtx, client, "rm", "-f", "/tmp/rbd-export")
	if err != nil || code != 0 {
		return nil, fmt.Errorf("remove previous export: exit %d, %v: %s", code, err, out)
	}
	code, out, err = ExecCombined(probeCtx, client, "rbd", "export", image, "/tmp/rbd-export", "--no-progress")
	if err != nil || code != 0 {
		return nil, fmt.Errorf("export exit %d, %v: %s", code, err, out)
	}
	reader, err := client.CopyFileFromContainer(probeCtx, "/tmp/rbd-export")
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()
	return io.ReadAll(reader)
}

// RBDWaitBytes waits until image has exactly the content want.
func RBDWaitBytes(t *testing.T, ctx context.Context, client testcontainers.Container, image string, want []byte) {
	t.Helper()
	observed, err := Poll(ctx, 4*time.Minute, time.Minute, 2*time.Second, func(probe context.Context) (string, bool, error) {
		data, err := RBDExport(probe, client, image)
		return fmt.Sprintf("%d bytes, %v", len(data), err), err == nil && bytes.Equal(data, want), nil
	})
	if err != nil {
		t.Fatalf("wait for exact replica of %s: %v, last %s", image, err, observed.Value)
	}
}
