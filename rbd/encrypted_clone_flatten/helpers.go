package encrypted_clone_flatten

import (
	"bytes"
	_ "embed"
	"strconv"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rbd"
)

const pool = "clone-test"

// The rbd command can format an image, but it cannot read or write one with its encryption
// loaded.
var (
	//go:embed write_encrypted_image.py
	writeProgram string
	//go:embed read_encrypted_image.py
	readProgram string
	//go:embed flatten_encrypted_clone.py
	flattenProgram string
)

// payload returns bytes without a zero.
func payload(size int) []byte {
	data := make([]byte, size)
	for i := range data {
		data[i] = byte((i*37+17)%251 + 1)
	}
	return data
}

func format(lab *harness.Lab, image, key string) {
	lab.T.Helper()
	lab.Exec("sh", "-ec", `printf %s "$1" >/tmp/key && exec rbd encryption format --cipher-alg aes-256 "$0" luks2 /tmp/key`, image, key)
}

// write writes data to the start of the image with the passphrases of the image and then of
// its parent, if it needs both.
func write(lab *harness.Lab, image string, data []byte, keys ...string) {
	lab.T.Helper()
	const path = "/tmp/data"
	if err := lab.Client.CopyToContainer(lab.Ctx, data, path, 0o600); err != nil {
		lab.T.Fatal(err)
	}
	lab.Python(writeProgram, append([]string{image, path}, keys...)...)
}

func flatten(lab *harness.Lab, image string, keys ...string) {
	lab.T.Helper()
	lab.Python(flattenProgram, append([]string{image}, keys...)...)
}

// content is what an image returned. Without passphrases it is the encrypted data.
type content struct {
	// Refused tells that librbd refused the passphrases with EPERM. Any other error ends the
	// program.
	Refused bool
	// Size is the size of the image that a client sees with the encryption loaded.
	Size int
	Data []byte
}

func read(lab *harness.Lab, image string, offset, length int, keys ...string) content {
	lab.T.Helper()
	return harness.Decode[content](lab.T, lab.Python(readProgram, append([]string{image, strconv.Itoa(offset), strconv.Itoa(length)}, keys...)...))
}

func requireOpens(lab *harness.Lab, image string, want []byte, keys ...string) {
	lab.T.Helper()
	if got := read(lab, image, 0, len(want), keys...); got.Refused || !bytes.Equal(got.Data, want) {
		lab.T.Fatalf("%s does not return its data with %q: refused %t, %d bytes: %.32x", image, keys, got.Refused, len(got.Data), got.Data)
	}
}

func requireRefused(lab *harness.Lab, image, key string) {
	lab.T.Helper()
	if got := read(lab, image, 0, 0, key); !got.Refused {
		lab.T.Fatalf("%s opens with %q alone", image, key)
	}
}

// requireEncrypted requires that the image without its encryption has a LUKS header and no
// plaintext behind it.
func requireEncrypted(lab *harness.Lab, image string, plaintext []byte, key string) {
	lab.T.Helper()
	const rawSize = 64 << 20
	magic, opened := read(lab, image, 0, 6), read(lab, image, 0, 0, key)
	header := rawSize - opened.Size
	if magic.Size != rawSize || string(magic.Data) != "LUKS\xba\xbe" || header <= 0 || header >= rawSize-len(plaintext) {
		lab.T.Fatalf("%s has no LUKS header: %d bytes begin with %x, and %d bytes with the encryption", image, magic.Size, magic.Data, opened.Size)
	}
	if raw := read(lab, image, header, 4096); len(raw.Data) != 4096 || bytes.Equal(raw.Data, plaintext[:4096]) {
		lab.T.Fatalf("%s has plaintext behind its header", image)
	}
}

func requireNoParent(lab *harness.Lab, image string) {
	lab.T.Helper()
	info := harness.Decode[struct {
		Parent *struct{ Pool, Image, Snapshot string }
	}](lab.T, lab.Exec("rbd", "info", "--format", "json", image))
	if info.Parent != nil {
		lab.T.Fatalf("%s has the parent %+v", image, *info.Parent)
	}
}

// restoreFromBackup exports the image without its encryption and restores it as another one.
func restoreFromBackup(lab *harness.Lab, image, restored string) {
	lab.T.Helper()
	var archive bytes.Buffer
	if err := rbd.ExportBackup(lab.Ctx, lab.Client, image, &archive); err != nil {
		lab.T.Fatal(err)
	}
	if err := rbd.RestoreBackup(lab.Ctx, lab.Client, restored, &archive); err != nil {
		lab.T.Fatal(err)
	}
}
