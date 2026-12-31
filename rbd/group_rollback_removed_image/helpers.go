package group_rollback_removed_image

import (
	"encoding/binary"
	"path"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	pool = "tc-group"
	// first and second are what an image has before and after the snapshot.
	first, second = "first", "second"
	einval        = 22
)

// blocks are the first 4 KiB of an image for each content.
var blocks = map[string]string{first: strings.Repeat("1", 4096), second: strings.Repeat("2", 4096)}

// contents has the content of the image that stays in the group and of the other one.
type contents struct{ Kept, Other string }

func groupOfCase(lab *harness.Lab) string { return pool + "/" + path.Base(lab.T.Name()) }

// write writes the content to the start of the image. It imports a diff, because the rbd
// command has no other way to write a file into an existing image.
func write(lab *harness.Lab, image, content string) {
	lab.T.Helper()
	diff := append([]byte("rbd diff v1\n"), 's')
	diff = binary.LittleEndian.AppendUint64(diff, 4<<20)
	diff = append(diff, 'w')
	diff = binary.LittleEndian.AppendUint64(diff, 0)
	diff = binary.LittleEndian.AppendUint64(diff, uint64(len(blocks[content])))
	diff = append(append(diff, blocks[content]...), 'e')
	const path = "/tmp/write.diff"
	if err := lab.Client.CopyToContainer(lab.Ctx, diff, path, 0o600); err != nil {
		lab.T.Fatal(err)
	}
	lab.Exec("rbd", "import-diff", path, image, "--no-progress")
}

func readImages(lab *harness.Lab, kept, other string) contents {
	lab.T.Helper()
	got := contents{read(lab, kept), read(lab, other)}
	lab.T.Logf("%s and %s have %q", kept, other, got)
	return got
}

// read returns the name of the content of an image, or "unknown".
func read(lab *harness.Lab, image string) string {
	lab.T.Helper()
	block := lab.Exec("sh", "-ec", `rm -f /tmp/image; rbd export --no-progress "$0" /tmp/image; head -c 4096 /tmp/image`, image)
	for content, want := range blocks {
		if block == want {
			return content
		}
	}
	return "unknown"
}

// rollBack returns the exit code of rbd, which is an error number.
func rollBack(lab *harness.Lab, snapshot string) int {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "rbd", "group", "snap", "rollback", "--no-progress", snapshot)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("the rollback to %s has the exit code %d: %s", snapshot, code, out)
	return code
}

func requireSuccess(t *testing.T, exit int) {
	t.Helper()
	if exit != 0 {
		t.Fatalf("control not established: the rollback of an unchanged group has the exit code %d", exit)
	}
}

func requireContents(t *testing.T, got, want contents) {
	t.Helper()
	if got != want {
		t.Fatalf("condition not established: the images have %q, want %q", got, want)
	}
}
