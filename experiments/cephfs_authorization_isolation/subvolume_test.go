package cephfs_authorization_isolation_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs/subvolume"
)

// tenantObservation is one subvolume and what its reader could read.
type tenantObservation struct {
	Group, Pool, Namespace string
	// OSDCaps are the caps of the subvolume's reader.
	OSDCaps string
	// OwnFile is read through libcephfs and the objects through librados.
	// Each is the bytes read or an errno.
	OwnFile, OwnObject, OtherObject string
}

func tenantBytes(group string) string { return "bytes-of-" + group }

// observeSameNamedSubvolumes checks whether namespace-isolated subvolumes that
// have one name in two groups also share one RADOS namespace, which lets the
// reader of each read the file data of the other.
func observeSameNamedSubvolumes(t *testing.T, ctx context.Context, f fixture) ([]string, error) {
	type tenant struct {
		tenantObservation
		path, object string
		reader       *subvolume.Authorization
	}
	var tenants []*tenant
	for _, name := range []string{"tenant-a", "tenant-b"} {
		group, err := subvolume.CreateGroup(ctx, f.fsA, subvolume.GroupConfig{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		volume, err := subvolume.Create(ctx, f.fsA, subvolume.Config{Name: "shared-name", GroupName: group.Name, SizeBytes: 8 << 20, NamespaceIsolated: true})
		if err != nil {
			t.Fatal(err)
		}
		info, err := subvolume.Info(ctx, f.fsA, volume.Name, volume.GroupName)
		if err != nil {
			t.Fatal(err)
		}
		reader, err := volume.Authorize(ctx, subvolume.AuthorizationConfig{ClientID: "reader-" + name, Access: "r"})
		if err != nil {
			t.Fatal(err)
		}
		caps, err := reader.Client.Capabilities(ctx)
		if err != nil {
			t.Fatal(err)
		}
		seeded := probe[struct{ Object string }](t, ctx, f.admin, tenantSeed, f.fsA.FilesystemName, volume.Path, tenantBytes(name))
		tenants = append(tenants, &tenant{
			tenantObservation: tenantObservation{Group: name, Pool: info.DataPool, Namespace: info.PoolNamespace, OSDCaps: caps.OSD},
			path:              volume.Path, object: seeded.Object, reader: reader,
		})
	}
	var observed []tenantObservation
	for i, own := range tenants {
		other := tenants[1-i]
		identity := own.reader.Client
		reads := probe[struct{ OwnFile, OwnObject, OtherObject string }](t, ctx, f.client(t, ctx, identity), tenantProbe,
			identity.User(), identity.KeyringPath(), f.fsA.FilesystemName, own.path, own.Pool,
			own.Namespace, own.object, other.Namespace, other.object)
		own.OwnFile, own.OwnObject, own.OtherObject = reads.OwnFile, reads.OwnObject, reads.OtherObject
		observed = append(observed, own.tenantObservation)
	}
	return judgeSubvolumes(observed)
}

func judgeSubvolumes(observed []tenantObservation) ([]string, error) {
	if len(observed) != 2 {
		return nil, fmt.Errorf("observed %d subvolumes, want 2", len(observed))
	}
	a, b := observed[0], observed[1]
	if a.Namespace == "" || b.Namespace == "" || a.Pool == "" || a.Pool != b.Pool {
		return nil, fmt.Errorf("subvolumes without a namespace or in different pools: %+v, %+v", a, b)
	}
	var symptoms []string
	shared := a.Namespace == b.Namespace
	if shared {
		symptoms = append(symptoms, fmt.Sprintf("both subvolumes use the RADOS namespace %q", a.Namespace))
	}
	for _, pair := range [][2]tenantObservation{{a, b}, {b, a}} {
		own, other := pair[0], pair[1]
		if !capsNameNamespace(own.OSDCaps, own.Namespace) {
			return nil, fmt.Errorf("reader of %s has OSD caps %q without its namespace %q", own.Group, own.OSDCaps, own.Namespace)
		}
		if own.OwnFile != tenantBytes(own.Group) || own.OwnObject != tenantBytes(own.Group) {
			return nil, fmt.Errorf("reader of %s cannot read its own data: %+v", own.Group, own)
		}
		if !shared && capsNameNamespace(own.OSDCaps, other.Namespace) {
			symptoms = append(symptoms, fmt.Sprintf("reader of %s has OSD caps %q for the other namespace", own.Group, own.OSDCaps))
		}
		switch own.OtherObject {
		case "EPERM":
		case tenantBytes(other.Group):
			symptoms = append(symptoms, fmt.Sprintf("reader of %s read the object of %s", own.Group, other.Group))
		default:
			return nil, fmt.Errorf("reader of %s got %q for the object of %s", own.Group, own.OtherObject, other.Group)
		}
	}
	return symptoms, nil
}

// capsNameNamespace reports whether an OSD cap names exactly namespace, which
// may be a prefix of another one.
func capsNameNamespace(caps, namespace string) bool {
	fields := strings.FieldsFunc(caps, func(r rune) bool { return r == ' ' || r == ',' })
	return slices.Contains(fields, "namespace="+namespace)
}

// tenantSeed writes one file as the administrator and prints the name of the
// RADOS object that holds its first bytes.
const tenantSeed = `
name, path, data = sys.argv[1:]
fs = handle()
fs.mount(filesystem_name=name.encode())
write(fs, path + '/data', data)
ino = fs.stat((path + '/data').encode()).st_ino
fs.unmount()
fs.shutdown()
print('PROBE ' + json.dumps({'Object': '%x.00000000' % ino}))
`

const tenantProbe = `import rados
user, keyring, name, path, pool, namespace, obj, other_namespace, other_obj = sys.argv[1:]
fs = handle(user, keyring)
fs.mount(mount_root=path.encode(), filesystem_name=name.encode())
out = {'OwnFile': read(fs, '/data')}
fs.unmount()
fs.shutdown()
cluster = rados.Rados(conffile='/etc/ceph/ceph.conf', name='client.' + user, conf={'keyring': keyring})
cluster.connect(timeout=10)
try:
    with cluster.open_ioctx(pool) as io:
        for key, ns, o in (('OwnObject', namespace, obj), ('OtherObject', other_namespace, other_obj)):
            io.set_namespace(ns)
            try:
                out[key] = io.read(o).decode()
            except rados.Error as error:
                out[key] = errno.errorcode.get(abs(error.errno), str(error.errno)) if error.errno else type(error).__name__
finally:
    cluster.shutdown()
print('PROBE ' + json.dumps(out))
`
