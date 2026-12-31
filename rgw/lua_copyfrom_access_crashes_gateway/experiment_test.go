package lua_copyfrom_access_crashes_gateway

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestScriptReadsCopySource copies an object while the gateway has a Lua script that reads the
// source of a copy.
func TestScriptReadsCopySource(t *testing.T) {
	// Given a gateway that copies an object without a script, and then the script
	// copy_source.lua, which runs after each request. It logs the operation and, for a copy,
	// Request.CopyFrom.Object.Name. It works for an upload.
	lab := harness.Start(t)
	createBuckets(lab)
	upload(lab, "original")
	requireCopied(t, copyObject(lab, "original", "without-script"))
	installScript(lab, "postRequest")
	upload(lab, "other")
	requireLogged(t, waitForMessage(lab, "tc operation put_obj"))

	// When an object is copied, so that the script reads Request.CopyFrom.
	copied := copyObject(lab, "original", "with-script")
	gateway := waitForMessage(lab, "tc copied from original")

	// Then the script logs the name of the source. The defect is reproduced if the gateway
	// crashes instead. The answer to the copy does not matter then, because the script runs
	// after the operation.
	switch {
	case !gateway.Running && !gateway.Logged && gateway.hasSegmentationFault():
		lab.Reproduced("the gateway crashed with a segmentation fault when the script read the source of the copy")
	case copied && gateway.Running && gateway.Logged && gateway.Crash == "":
		lab.NotReproduced()
	default:
		t.Fatalf("the script neither crashed the gateway nor logged the source: copied %t, %+v", copied, gateway)
	}
}
