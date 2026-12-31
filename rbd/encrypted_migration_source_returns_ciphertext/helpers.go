package encrypted_migration_source_returns_ciphertext

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"io"
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	pool       = "tc-migration"
	passphrase = "temporary-fixture-key"
)

// The rbd command cannot read or write an image with its encryption loaded.
var (
	//go:embed write_encrypted_image.py
	writeProgram string
	//go:embed read_encrypted_image.py
	readProgram string
)

// allBytes returns each value of a byte once.
func allBytes() []byte {
	data := make([]byte, 256)
	for i := range data {
		data[i] = byte(i)
	}
	return data
}

func formatLUKS1(lab *harness.Lab, image string) {
	lab.T.Helper()
	lab.Exec("sh", "-ec", `printf %s "$1" >/tmp/key && exec rbd encryption format --cipher-alg aes-256 "$0" luks1 /tmp/key`, image, passphrase)
}

// writeEncrypted writes data to the start of the image with the encryption loaded.
func writeEncrypted(lab *harness.Lab, image string, data []byte) {
	lab.T.Helper()
	const path = "/tmp/data"
	if err := lab.Client.CopyToContainer(lab.Ctx, data, path, 0o600); err != nil {
		lab.T.Fatal(err)
	}
	lab.Python(writeProgram, image, passphrase, path)
}

// readEncrypted reads the start of the image with the encryption loaded.
func readEncrypted(lab *harness.Lab, image string, length int) []byte {
	lab.T.Helper()
	data, err := base64.StdEncoding.DecodeString(lab.Python(readProgram, image, passphrase, strconv.Itoa(length)))
	if err != nil {
		lab.T.Fatal(err)
	}
	if len(data) != length {
		lab.T.Fatalf("a read of %s returned %d bytes, want %d", image, len(data), length)
	}
	return data
}

// exportRaw writes the image without its encryption to a file of the client and returns it.
func exportRaw(lab *harness.Lab, image, path string) []byte {
	lab.T.Helper()
	lab.Exec("rbd", "export", "--no-progress", image, path)
	reader, err := lab.Client.CopyFileFromContainer(lab.Ctx, path)
	if err != nil {
		lab.T.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	data, err := io.ReadAll(reader)
	if err != nil {
		lab.T.Fatal(err)
	}
	return data
}

func requirePattern(t *testing.T, got, pattern []byte) {
	t.Helper()
	if !bytes.Equal(got, pattern) {
		t.Fatalf("control not established: a read before or after the migration does not return the pattern: %.32x", got)
	}
}

func requireEncrypted(t *testing.T, raw, pattern []byte) {
	t.Helper()
	if !bytes.HasPrefix(raw, []byte("LUKS\xba\xbe")) || bytes.Contains(raw, pattern) {
		t.Fatalf("condition not established: the image is not encrypted: %d bytes begin with %.32x", len(raw), raw)
	}
}
