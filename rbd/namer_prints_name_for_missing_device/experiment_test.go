package namer_prints_name_for_missing_device

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestMissingDevice asks the helper of udev for the name of a device that does not exist.
func TestMissingDevice(t *testing.T) {
	// Given the helper, and no device rbd999. As the control, a copy of the helper prints the
	// name of a mapped snapshot. The test cannot map one, so the copy reads the files of the
	// device from another directory than /sys/devices/rbd.
	lab := harness.Start(t)
	makeDevice(lab, "/tmp/tc-rbd/7", "tc-pool", "tc-image", "tc-snap")
	copyHelper(lab, "/tmp/tc-rbdnamer", "/tmp/tc-rbd")
	requireName(t, runHelper(lab, "/tmp/tc-rbdnamer", "rbd7"), "tc-pool/tc-image@tc-snap")
	lab.Exec("test", "!", "-e", "/sys/devices/rbd/999")

	// When udev asks for the name of the missing device.
	got := runHelper(lab, helper, "rbd999")

	// Then the helper fails. The defect is reproduced if it succeeds and prints only the
	// separators between the names.
	switch got {
	case answer{Exit: 0, Output: "/@"}:
		lab.Reproduced("the helper prints only separators for a missing device and succeeds")
	case answer{Exit: 1, Output: ""}:
		lab.NotReproduced()
	default:
		t.Fatalf("a missing device: %+v", got)
	}
}
