package authorization_isolation_test

import (
	_ "embed"
	"fmt"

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
	const a, b = filesystemA, filesystemB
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

var (
	//go:embed caps_seed.py
	capsSeed string
	//go:embed caps_probe.py
	capsProbe string
)

// capsOnBoth returns the MDS caps of variant with OSD caps that allow writes to
// both data pools.
func capsOnBoth(variant capsVariant) ceph.ClientCaps {
	return ceph.ClientCaps{
		Mon: "allow r",
		MDS: variant.mds,
		OSD: "allow rw tag cephfs data=" + filesystemA + ", allow rw tag cephfs data=" + filesystemB,
	}
}

// capsOnA returns caps for iso-a alone.
func capsOnA() ceph.ClientCaps {
	return ceph.ClientCaps{
		Mon: "allow r",
		MDS: mdsClause("rw", filesystemA),
		OSD: "allow rw tag cephfs data=" + filesystemA,
	}
}

// seedSharedDirectory creates the world-writable /shared with a seed file on
// each filesystem.
func seedSharedDirectory(lab *harness.Lab, filesystems ...string) {
	lab.T.Helper()
	lab.Python(preamble+capsSeed, filesystems...)
}

// accessWithEach gives the principal the MDS caps of each variant in turn and
// returns what they let it do on both filesystems. The principal was created
// with the caps of the first variant.
func accessWithEach(lab *harness.Lab, p principal, variants []capsVariant) []capsObservation {
	lab.T.Helper()
	var observed []capsObservation
	for i, variant := range variants {
		if i > 0 {
			if err := p.identity.UpdateCaps(lab.Ctx, capsOnBoth(variant)); err != nil {
				lab.T.Fatal(err)
			}
		}
		stored, err := p.identity.Capabilities(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		if stored.MDS != variant.mds {
			lab.T.Fatalf("stored MDS caps %q, want %q", stored.MDS, variant.mds)
		}
		tag := fmt.Sprint("v", i)
		observed = append(observed, capsObservation{variant, p.access(lab, variant.readOnly, tag), p.access(lab, variant.writable, tag)})
	}
	return observed
}

// access mounts the filesystem and tries to read and to create names with tag.
// Every call is a new client and authenticates with the current caps.
func (p principal) access(lab *harness.Lab, filesystem, tag string) capsAccess {
	lab.T.Helper()
	return probe[capsAccess](lab, p.client, capsProbe, p.args(filesystem, tag)...)
}

// judgeCaps takes the access of every variant, and the access of a principal
// with a clause for iso-a alone on its own filesystem and on iso-b.
func judgeCaps(observed []capsObservation, own, foreign capsAccess) ([]string, error) {
	full := func(fs string) capsAccess {
		return capsAccess{Mount: "ok", Read: "seed-of-" + fs, Create: "ok", Mkdir: "ok"}
	}
	if own != full(filesystemA) || foreign != (capsAccess{Mount: "EPERM"}) {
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
