package namer_prints_name_for_missing_device_test

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	helper = "/usr/bin/ceph-rbdnamer"
	// copyHelper makes a mapped snapshot in another directory and a copy of the helper for it.
	copyHelper = `set -e
mkdir -p /tmp/tc-rbd/7
echo tc-pool > /tmp/tc-rbd/7/pool
echo tc-image > /tmp/tc-rbd/7/name
echo tc-snap > /tmp/tc-rbd/7/current_snap
sed "s#/sys/devices/rbd#/tmp/tc-rbd#g" ` + helper + ` > /tmp/tc-rbdnamer`
)

// TestMissingDevice reports whether the helper prints a name for a missing device.
func TestMissingDevice(t *testing.T) {
	// Given the helper, which prints the name of a mapped snapshot, and no device rbd999.
	lab := harness.Start(t)
	lab.Exec("sh", "-c", copyHelper)
	if o := name(t, lab, "/tmp/tc-rbdnamer", "rbd7"); o != (observation{Output: "tc-pool/tc-image@tc-snap"}) {
		t.Fatalf("control not established: a mapped snapshot: %+v", o)
	}
	lab.Exec("sh", "-c", "test ! -e /sys/devices/rbd/999")

	// When udev asks for the name of the missing device.
	o := name(t, lab, helper, "rbd999")

	// Then an affected version prints only separators, and a fixed one fails.
	lab.Report(judge(o))
}

func name(t *testing.T, lab *harness.Lab, program, device string) observation {
	t.Helper()
	code, output, err := harness.ExecCombined(lab.Ctx, lab.Client, "sh", "-c", `sh "$0" "$1" 2>/dev/null`, program, device)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s %s: exit status %d, %q", program, device, code, output)
	return observation{Exit: code, Output: string(output)}
}
