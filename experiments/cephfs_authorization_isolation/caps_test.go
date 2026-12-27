package cephfs_authorization_isolation_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// capsVariant is one set of MDS caps with a read-only and a writable
// filesystem.
type capsVariant struct{ mds, readOnly, writable string }

func mdsClause(access, fs string) string { return "allow " + access + " fsname=" + fs }

// capsVariants gives each filesystem the read-only clause once in either
// clause order.
func capsVariants() []capsVariant {
	const a, b = CephFSIsolationFSA, CephFSIsolationFSB
	return []capsVariant{
		{mdsClause("r", a) + ", " + mdsClause("rw", b), a, b},
		{mdsClause("rw", b) + ", " + mdsClause("r", a), a, b},
		{mdsClause("rw", a) + ", " + mdsClause("r", b), b, a},
		{mdsClause("r", b) + ", " + mdsClause("rw", a), b, a},
	}
}

// capsAccess is what a principal could do on one filesystem: "ok" or an errno
// for each operation, and the bytes or an errno for Read.
type capsAccess struct{ Mount, Read, Create, Mkdir string }

// capsObservation holds the access that one variant gave on each filesystem.
type capsObservation struct {
	capsVariant
	onReadOnly, onWritable capsAccess
}

// observeFilesystemCaps checks whether a writable clause for one filesystem
// also grants writes on the other one, whose clause is read-only. The OSD caps
// allow writes to both data pools and /shared is world-writable, so only the
// MDS caps can refuse a create.
func observeFilesystemCaps(t *testing.T, ctx context.Context, f fixture) ([]string, error) {
	harness.ExecOutput(t, ctx, f.admin, "python3", "-c", CephFSIsolationPreamble+capsSeed, CephFSIsolationFSA, CephFSIsolationFSB)
	variants := capsVariants()
	caps := ceph.ClientCaps{
		Mon: "allow r",
		MDS: variants[0].mds,
		OSD: "allow rw tag cephfs data=" + CephFSIsolationFSA + ", allow rw tag cephfs data=" + CephFSIsolationFSB,
	}
	identity := f.principal(t, ctx, "iso-multi", caps)
	client := f.client(t, ctx, identity)
	var observed []capsObservation
	for i, variant := range variants {
		if i > 0 {
			caps.MDS = variant.mds
			if err := identity.UpdateCaps(ctx, caps); err != nil {
				t.Fatal(err)
			}
		}
		stored, err := identity.Capabilities(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if stored.MDS != variant.mds {
			t.Fatalf("stored MDS caps %q, want %q", stored.MDS, variant.mds)
		}
		// Every probe is a new client and authenticates with the current caps.
		access := func(fs string) capsAccess {
			return probe[capsAccess](t, ctx, client, capsProbe, identity.User(), identity.KeyringPath(), fs, fmt.Sprint("v", i))
		}
		observed = append(observed, capsObservation{variant, access(variant.readOnly), access(variant.writable)})
	}

	only := f.principal(t, ctx, "iso-only-a", ceph.ClientCaps{
		Mon: "allow r",
		MDS: mdsClause("rw", CephFSIsolationFSA),
		OSD: "allow rw tag cephfs data=" + CephFSIsolationFSA,
	})
	onlyClient := f.client(t, ctx, only)
	access := func(fs string) capsAccess {
		return probe[capsAccess](t, ctx, onlyClient, capsProbe, only.User(), only.KeyringPath(), fs, "only")
	}
	return judgeCaps(observed, access(CephFSIsolationFSA), access(CephFSIsolationFSB))
}

// judgeCaps takes the access of every variant, and the access of a principal
// with a clause for iso-a alone on its own filesystem and on iso-b.
func judgeCaps(observed []capsObservation, own, foreign capsAccess) ([]string, error) {
	full := func(fs string) capsAccess {
		return capsAccess{Mount: "ok", Read: "seed-of-" + fs, Create: "ok", Mkdir: "ok"}
	}
	if own != full(CephFSIsolationFSA) || foreign != (capsAccess{Mount: "EPERM"}) {
		return nil, fmt.Errorf("invalid single-filesystem control: own %+v, foreign %+v", own, foreign)
	}
	if len(observed) != len(capsVariants()) {
		return nil, fmt.Errorf("observed %d caps variants, want %d", len(observed), len(capsVariants()))
	}
	var symptoms []string
	for _, o := range observed {
		if o.onWritable != full(o.writable) {
			return nil, fmt.Errorf("caps %q on writable %s: %+v", o.mds, o.writable, o.onWritable)
		}
		if o.onReadOnly.Mount != "ok" || o.onReadOnly.Read != "seed-of-"+o.readOnly {
			return nil, fmt.Errorf("caps %q on read-only %s: %+v", o.mds, o.readOnly, o.onReadOnly)
		}
		for _, op := range []struct{ name, result string }{{"create", o.onReadOnly.Create}, {"mkdir", o.onReadOnly.Mkdir}} {
			switch op.result {
			case "EACCES":
			case "ok":
				symptoms = append(symptoms, fmt.Sprintf("caps %q: %s succeeded in read-only %s", o.mds, op.name, o.readOnly))
			default:
				return nil, fmt.Errorf("caps %q: %s in read-only %s gave %q", o.mds, op.name, o.readOnly, op.result)
			}
		}
	}
	return symptoms, nil
}

const capsSeed = `
for name in sys.argv[1:]:
    fs = handle()
    fs.mount(filesystem_name=name.encode())
    fs.mkdir(b'/shared', 0o777)
    fs.chmod(b'/shared', 0o777)
    write(fs, '/shared/seed', 'seed-of-' + name)
    fs.unmount()
    fs.shutdown()
`

const capsProbe = `
user, keyring, name, tag = sys.argv[1:]
fs = handle(user, keyring)
out = {'Mount': attempt(lambda: fs.mount(filesystem_name=name.encode()))}
if out['Mount'] == 'ok':
    out['Read'] = read(fs, '/shared/seed')
    out['Create'] = attempt(lambda: write(fs, '/shared/file-' + tag, tag))
    out['Mkdir'] = attempt(lambda: fs.mkdir(('/shared/dir-' + tag).encode(), 0o755))
    fs.unmount()
fs.shutdown()
print('PROBE ' + json.dumps(out))
`
