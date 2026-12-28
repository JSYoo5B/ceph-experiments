package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

func TestDigest(t *testing.T) {
	const lines = "docker.io/other@sha256:1\nlocalhost:5000/ceph@sha256:2\n"
	for image, want := range map[string]string{
		"localhost:5000/ceph:v1":       "sha256:2",
		"localhost:5000/ceph":          "sha256:2",
		"localhost:5000/ceph@sha256:2": "sha256:2",
		"quay.io/ceph/ceph:v1":         "",
	} {
		if got := digest(lines, image); got != want {
			t.Errorf("%s: %q, want %q", image, got, want)
		}
	}
}

func TestReport(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "rbd", "a")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	reproduced := []experiment.Finding{{Result: experiment.Reproduced}}
	for _, r := range []experiment.Record{
		{Time: "2026-01-01T00:00:00Z", Version: "19.2.0", Arch: "x86_64", Findings: reproduced},
		{Time: "2026-01-02T00:00:00Z", Version: "19.2.0", Arch: "aarch64", Findings: []experiment.Finding{{Result: experiment.NotReproduced}}},
		{Time: "2026-01-03T00:00:00Z", Version: "20.2.0", Arch: "x86_64", Findings: reproduced},
		{Time: "2026-01-04T00:00:00Z", Image: "local", Arch: "x86_64", Findings: reproduced},
	} {
		if err := r.Append(filepath.Join(dir, experiment.RecordsName)); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		filter experiment.Filter
		want   []string
	}{
		"all": {experiment.Filter{Service: "rbd"}, []string{
			"| `rbd/a` | 1 | 19.2.0 | affected | REPRODUCED<br>NOT_REPRODUCED | 2 | 2026-01-02 aarch64 |",
			"| `rbd/a` | 1 | 19.2.1 | fixed | none | 0 |  |",
			"| `rbd/a` | 1 | 20.2.0 | unknown | REPRODUCED | 1 | 2026-01-03 x86_64 |",
		}},
		"unlisted version": {experiment.Filter{Version: "20.2.0", Service: "rbd"}, []string{
			"| `rbd/a` | 1 | 20.2.0 | unknown | REPRODUCED | 1 | 2026-01-03 x86_64 |",
		}},
	} {
		var out bytes.Buffer
		if err := report(&out, root, testCases(), tc.filter); err != nil {
			t.Fatal(err)
		}
		if got := strings.Split(strings.TrimSpace(out.String()), "\n")[2:]; strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
			t.Errorf("%s:\n%s", name, strings.Join(got, "\n"))
		}
	}
}
