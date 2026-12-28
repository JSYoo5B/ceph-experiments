package authorization_isolation_test

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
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

var (
	//go:embed tenant_seed.py
	tenantSeed string
	//go:embed tenant_probe.py
	tenantProbe string
)

// tenant is a subvolume with one file and an identity that may read it.
type tenant struct {
	tenantObservation
	path string
	// object is the RADOS object that holds the first bytes of the file.
	object string
	reader *ceph.ClientConfig
}

// newTenant creates the group, in it a namespace-isolated subvolume called
// name, the subvolume's reader and its file.
func newTenant(lab *harness.Lab, groupName, name string) *tenant {
	lab.T.Helper()
	if lab.FS == nil || lab.FS.FilesystemName != filesystemA {
		lab.T.Fatalf("the cluster has no filesystem %s", filesystemA)
	}
	group, err := subvolume.CreateGroup(lab.Ctx, lab.FS, subvolume.GroupConfig{Name: groupName})
	if err != nil {
		lab.T.Fatal(err)
	}
	volume, err := subvolume.Create(lab.Ctx, lab.FS, subvolume.Config{Name: name, GroupName: group.Name, SizeBytes: 8 << 20, NamespaceIsolated: true})
	if err != nil {
		lab.T.Fatal(err)
	}
	info, err := subvolume.Info(lab.Ctx, lab.FS, volume.Name, volume.GroupName)
	if err != nil {
		lab.T.Fatal(err)
	}
	reader, err := volume.Authorize(lab.Ctx, subvolume.AuthorizationConfig{ClientID: "reader-" + groupName, Access: "r"})
	if err != nil {
		lab.T.Fatal(err)
	}
	caps, err := reader.Client.Capabilities(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	seeded := probe[struct{ Object string }](lab, lab.Client, tenantSeed, lab.FS.FilesystemName, volume.Path, tenantBytes(groupName))
	return &tenant{
		tenantObservation: tenantObservation{Group: groupName, Pool: info.DataPool, Namespace: info.PoolNamespace, OSDCaps: caps.OSD},
		path:              volume.Path, object: seeded.Object, reader: reader.Client,
	}
}

// readAcross lets the reader of each of the two tenants read its own file and
// object and the object of the other one, in the namespace of the other one.
func readAcross(lab *harness.Lab, tenants []*tenant) []tenantObservation {
	lab.T.Helper()
	var observed []tenantObservation
	for i, own := range tenants {
		other := tenants[1-i]
		reader := principal{own.reader, startClient(lab, own.reader)}
		reads := probe[struct{ OwnFile, OwnObject, OtherObject string }](lab, reader.client, tenantProbe,
			reader.args(lab.FS.FilesystemName, own.path, own.Pool, own.Namespace, own.object, other.Namespace, other.object)...)
		own.OwnFile, own.OwnObject, own.OtherObject = reads.OwnFile, reads.OwnObject, reads.OtherObject
		observed = append(observed, own.tenantObservation)
	}
	return observed
}

// judgeSubvolumes takes the two subvolumes with what their readers read.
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
