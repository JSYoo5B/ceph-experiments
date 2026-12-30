package create_crashes_client_when_async_dirops_disabled_test

import (
	"context"
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/testcontainers/testcontainers-go"
)

const files = 1000

//go:embed create.py
var create string

// TestCreate reports whether ceph-fuse survives a create if the MDS allows no asynchronous
// directory operations.
func TestCreate(t *testing.T) {
	// Given a mount with ceph-fuse in which a program can create files.
	lab := harness.Start(t)
	client := mount(t, lab)
	if o := createFiles(t, lab, client, "control"); o != (observation{Created: files, Running: true}) {
		t.Fatalf("control not established: %+v", o)
	}

	// When the operator turns the asynchronous operations off, and the program creates more.
	lab.Exec("ceph", "config", "set", "mds", "mds_allow_async_dirops", "false")
	last, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "ceph", "tell", "mds."+lab.FS.FilesystemName+":0", "config", "get", "mds_allow_async_dirops")
		if err != nil {
			return err.Error(), false, nil
		}
		return string(out), code == 0 && strings.Contains(string(out), `"false"`), nil
	})
	if err != nil {
		t.Fatalf("condition not established: the MDS has %s: %v", last.Value, err)
	}
	o := createFiles(t, lab, client, "trigger")

	// Then ceph-fuse aborts on an affected version, and a fixed one creates all files.
	lab.Report(judge(o))
}

// mount starts a container that has the filesystem in /mnt.
func mount(t *testing.T, lab *harness.Lab) testcontainers.Container {
	t.Helper()
	identity, err := lab.Cluster.CreateClient(lab.Ctx, "tc-fuse", ceph.ClientCaps{
		Mon: "allow r", MDS: "allow rw", OSD: "allow rw tag cephfs data=" + lab.FS.FilesystemName,
	})
	if err != nil {
		t.Fatal(err)
	}
	client, err := testcontainers.Run(lab.Ctx, lab.Image, identity.WithIdentity(), ceph.WithIdleEntrypoint(), withFUSE(testcontainers.WithHostConfigModifier))
	testcontainers.CleanupContainer(t, client)
	if err != nil {
		t.Fatalf("a container with /dev/fuse and SYS_ADMIN: %v", err)
	}
	lab.ExecIn(client, "sh", "-c", `nohup ceph-fuse -f --id "$0" --client_fs "$1" --client_mount_timeout 30 /mnt >/tmp/ceph-fuse.log 2>&1 &
for i in $(seq 60); do mountpoint -q /mnt && exit; sleep 1; done
cat /tmp/ceph-fuse.log >&2; exit 1`, identity.User(), lab.FS.FilesystemName)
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

// createFiles creates files in the mount and then looks at ceph-fuse and its log.
func createFiles(t *testing.T, lab *harness.Lab, client testcontainers.Container, prefix string) observation {
	t.Helper()
	o := harness.Decode[observation](t, lab.ExecIn(client, "python3", "-c", create, "/mnt/"+prefix, strconv.Itoa(files)))
	// A process that writes its crash report is still there for a moment.
	log := lab.ExecIn(client, "sh", "-c", `[ "$0" = "" ] || sleep 10; cat /tmp/ceph-fuse.log`, o.Error)
	o.Running = strings.TrimSpace(lab.ExecIn(client, "sh", "-c", `for p in /proc/[0-9]*; do [ "$(cat $p/comm 2>/dev/null)" = ceph-fuse ] && ! grep -q '^State:.Z' $p/status && echo running && break; done; true`)) == "running"
	o.Aborted, o.Undecoded = strings.Contains(log, "Caught signal (Aborted)"), undecoded.MatchString(log)
	t.Logf("%s: %+v", prefix, o)
	if o.Error != "" {
		t.Logf("%.3000s", log)
	}
	return o
}
