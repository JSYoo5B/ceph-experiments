package create_crashes_client_when_async_dirops_disabled

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/testcontainers/testcontainers-go"
)

// createFilesProgram creates files and reports the error of the first create that fails.
//
//go:embed create_files_until_error.py
var createFilesProgram string

// mountWithFUSE starts a container that has the filesystem in directory.
func mountWithFUSE(lab *harness.Lab, directory string) testcontainers.Container {
	lab.T.Helper()
	identity, err := lab.Cluster.CreateClient(lab.Ctx, "tc-fuse", ceph.ClientCaps{
		Mon: "allow r", MDS: "allow rw", OSD: "allow rw tag cephfs data=" + lab.FS.FilesystemName,
	})
	if err != nil {
		lab.T.Fatal(err)
	}
	client, err := testcontainers.Run(lab.Ctx, lab.Image, identity.WithIdentity(), ceph.WithIdleEntrypoint(), withFUSE(testcontainers.WithHostConfigModifier))
	testcontainers.CleanupContainer(lab.T, client)
	if err != nil {
		lab.T.Fatalf("a container with /dev/fuse and SYS_ADMIN: %v", err)
	}
	lab.ExecIn(client, "sh", "-c", `nohup ceph-fuse -f --id "$0" --client_fs "$1" --client_mount_timeout 30 "$2" >/tmp/ceph-fuse.log 2>&1 &
for i in $(seq 60); do mountpoint -q "$2" && exit; sleep 1; done
cat /tmp/ceph-fuse.log >&2; exit 1`, identity.User(), lab.FS.FilesystemName, directory)
	return client
}

// withFUSE lets a container mount filesystems with FUSE. It takes the type of the Docker
// configuration from the option of testcontainers.
func withFUSE[T any](with func(func(*T)) testcontainers.CustomizeRequestOption) testcontainers.CustomizeRequestOption {
	return with(func(host *T) {
		if err := json.Unmarshal([]byte(`{
			"CapAdd": ["SYS_ADMIN"],
			"SecurityOpt": ["apparmor=unconfined"],
			"Devices": [{"PathOnHost": "/dev/fuse", "PathInContainer": "/dev/fuse", "CgroupPermissions": "rwm"}]
		}`), host); err != nil {
			panic(err)
		}
	})
}

// waitMDSOption waits until the MDS itself has the value of an option.
func waitMDSOption(lab *harness.Lab, option, value string) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "ceph", "tell", "mds."+lab.FS.FilesystemName+":0", "config", "get", option)
		if err != nil {
			return err.Error(), false, nil
		}
		return string(out), code == 0 && strings.Contains(string(out), strconv.Quote(value)), nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the MDS has %s: %v", last.Value, err)
	}
}

// creation has the number of files that were created, the error of the next one, whether
// ceph-fuse is still running, whether it reported an abort, and whether the cause was that
// it could not decode the long form of the reply.
type creation struct {
	Created                     int
	Error                       string
	Running, Aborted, Undecoded bool
}

// allCreated is a creation without an error on a mount that still works.
func allCreated(files int) creation { return creation{Created: files, Running: true} }

// undecoded is the report of the exception that no code catches.
var undecoded = regexp.MustCompile(`terminate called after throwing an instance of '[^']*malformed_input'\s+what\(\):[^\n]*openc_response_t::decode`)

// createFiles creates files in the mount and then looks at ceph-fuse and its log.
func createFiles(lab *harness.Lab, client testcontainers.Container, prefix string, files int) creation {
	lab.T.Helper()
	got := harness.Decode[creation](lab.T, lab.ExecIn(client, "python3", "-c", createFilesProgram, prefix, fmt.Sprint(files)))
	// A process that writes its crash report is still there for a moment.
	log := lab.ExecIn(client, "sh", "-c", `[ "$0" = "" ] || sleep 10; cat /tmp/ceph-fuse.log`, got.Error)
	got.Running = lab.ExecIn(client, "sh", "-c", `for p in /proc/[0-9]*; do [ "$(cat $p/comm 2>/dev/null)" = ceph-fuse ] && ! grep -q '^State:.Z' $p/status && echo running && break; done; true`) == "running"
	got.Aborted, got.Undecoded = strings.Contains(log, "Caught signal (Aborted)"), undecoded.MatchString(log)
	lab.T.Logf("%s: %+v", prefix, got)
	if got.Error != "" {
		lab.T.Logf("%.3000s", log)
	}
	return got
}

func requireAllCreated(t *testing.T, got creation, files int) {
	t.Helper()
	if got != allCreated(files) {
		t.Fatalf("control not established: the creates with asynchronous operations: %+v", got)
	}
}
