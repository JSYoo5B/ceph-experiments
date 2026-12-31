package harness

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
	"github.com/testcontainers/testcontainers-go"
)

// Lab is the running fixture of an experiment: what setup.yaml in its directory
// describes, on the image under test. Its methods fail T, so a subtest uses the
// Lab that In returns.
type Lab struct {
	T *testing.T
	// Ctx ends at the timeout of setup.yaml.
	Ctx context.Context
	// Image is the image under test.
	Image string
	Setup Setup
	// Site is the cluster of a setup.yaml with one. On returns the clusters of
	// one that names several.
	Site
	// Gateway and S3, a client with its user's credentials, exist if setup.yaml
	// has a gateway.
	Gateway *rgw.Gateway
	S3      S3Client
	// Realm exists if setup.yaml has multisite. Zone returns its zones.
	Realm *multisite.Fixture
	// RBDMirror exists if setup.yaml has rbd_mirror.
	RBDMirror RBDMirrorPair

	sites           map[string]Site
	roots           *x509.CertPool
	defect, variant string
}

// Site is one cluster with an administrative client, both from one image.
type Site struct {
	Cluster *ceph.Container
	Client  testcontainers.Container
	// FS is the first filesystem of the cluster, if it has any.
	FS *cephfs.Filesystem

	options CephOptions
}

// Option changes what Start creates.
type Option func(*startConfig)

type startConfig struct{ network string }

// OnNetwork selects the "bridge" or the "host" network, which also names the
// variant that a result names.
func OnNetwork(network string) Option {
	return func(c *startConfig) { c.network = network }
}

// Start creates the fixture that the experiment's directory describes and
// waits until it is usable: every PG is clean, every filesystem is ready, every
// Ceph option of setup.yaml is in effect and the clusters are connected.
// Everything is removed when t ends. Without an image to test it skips t.
func Start(t *testing.T, opts ...Option) *Lab {
	t.Helper()
	image := experiment.Image(t)
	setup, err := LoadSetup(".")
	if err != nil {
		t.Fatal(err)
	}
	var config startConfig
	for _, opt := range opts {
		opt(&config)
	}
	deadline, limited := t.Deadline()
	ctx, cancel := context.WithTimeout(t.Context(), timeLeft(time.Duration(setup.Timeout), deadline, limited))
	t.Cleanup(cancel)
	l := &Lab{T: t, Ctx: ctx, Image: image, Setup: setup, variant: config.network, sites: map[string]Site{}}
	t.Logf("image: %s", image)
	if setup.Cluster != nil {
		l.Site = l.startSite(*setup.Cluster, config.network)
	}
	for _, name := range slices.Sorted(maps.Keys(setup.Clusters)) {
		t.Logf("cluster %s:", name)
		l.sites[name] = l.startSite(setup.Clusters[name], config.network)
	}
	if setup.Gateway != nil {
		l.startSetupGateway(*setup.Gateway)
	}
	if setup.Multisite != nil {
		l.startRealm(*setup.Multisite)
	}
	if setup.RBDMirror != nil {
		l.startRBDMirror(*setup.RBDMirror)
	}
	return l
}

// cleanupTime is what Start leaves for the cleanup before go test ends the
// process, which would leave the containers behind: the diagnostics and the
// release of a cluster.
const cleanupTime = 3 * time.Minute

// timeLeft shortens the timeout of a test if the deadline of the whole run is
// closer, such as after other cases with clusters of their own.
func timeLeft(timeout time.Duration, deadline time.Time, limited bool) time.Duration {
	if !limited {
		return timeout
	}
	return min(timeout, time.Until(deadline)-cleanupTime)
}

// On returns the cluster that setup.yaml calls name.
func (l *Lab) On(name string) Site {
	l.T.Helper()
	site, ok := l.sites[name]
	if !ok {
		l.T.Fatalf("%s has no cluster %q", SetupName, name)
	}
	return site
}

func (l *Lab) startSite(setup ClusterSetup, network string) Site {
	l.T.Helper()
	opts := setup.options()
	if options := setup.CephOptions; len(options) > 0 {
		path := filepath.Join(l.T.TempDir(), "ceph.conf")
		if err := os.WriteFile(path, options.file(), 0o600); err != nil {
			l.T.Fatal(err)
		}
		opts = append(opts, ceph.WithConfigFile(path))
	}
	switch network {
	case "", "bridge":
	case "host":
		opts = append(opts, ceph.WithHostNetwork())
	default:
		l.T.Fatalf("unknown network %q", network)
	}
	cluster, client := newSingleImageCluster(l.T, l.Ctx, cmp.Or(setup.Image, l.Image), opts...)
	s := Site{Cluster: cluster, Client: client, options: setup.CephOptions}
	l.requireOptions(client, s.options, func(CephOption) bool { return true })
	for _, fs := range cephfs.Filesystems(cluster) {
		if err := fs.WaitReady(l.Ctx); err != nil {
			l.T.Fatal(err)
		}
		if fs.FilesystemName == setup.Filesystems[0] {
			s.FS = fs
		}
	}
	// Without a pool there are no PGs to wait for. Old releases create none.
	if l.ExecIn(client, "ceph", "osd", "pool", "ls") != "" {
		l.WaitClean(s)
	}
	l.T.Logf("daemons: %s", strings.Join(strings.Fields(l.ExecIn(client, "ceph", "versions")), " "))
	return s
}

// requireOptions requires that Ceph in ctr knows the selected ones of options
// and reads their values.
func (l *Lab) requireOptions(ctr testcontainers.Container, options CephOptions, selected func(CephOption) bool) {
	l.T.Helper()
	for _, o := range options {
		if !selected(o) {
			continue
		}
		if got := l.ExecIn(ctr, "ceph-conf", "--name", o.entity(), "--show-config-value", o.Name); got != o.Value {
			l.T.Fatalf("%s: %s reads %s = %q, want %q", SetupName, o.entity(), o.Name, got, o.Value)
		}
	}
}

// In returns the Lab for the subtest t.
func (l *Lab) In(t *testing.T) *Lab {
	sub := *l
	sub.T = t
	return &sub
}

// WaitClean waits until every PG of s is active and clean.
func (l *Lab) WaitClean(s Site) {
	l.T.Helper()
	observer, err := ceph.Observe(s.Cluster)
	if err != nil {
		l.T.Fatal(err)
	}
	if err := observer.WaitForClean(l.Ctx); err != nil {
		l.T.Fatal(err)
	}
}

// StartGateway starts another gateway on the cluster, from the image of the
// cluster unless opts select another one.
func (l *Lab) StartGateway(config rgw.Config, opts ...testcontainers.ContainerCustomizer) *rgw.Gateway {
	l.T.Helper()
	gateway, err := rgw.Start(l.Ctx, l.Cluster, config, opts...)
	if err != nil {
		l.T.Fatal(err)
	}
	l.requireOptions(gateway, l.options, func(o CephOption) bool { return o.entity() == "client.admin" })
	l.T.Logf("gateway %s: %s", gateway.DaemonName, l.ExecIn(gateway, "radosgw", "--version"))
	return gateway
}

// S3Client returns a client for gateway with its user's credentials and the
// HTTP client of setup.yaml. It uses HTTPS if setup.yaml has a TLS gateway. A
// restarted gateway has a new endpoint and needs a new client.
func (l *Lab) S3Client(gateway *rgw.Gateway) S3Client {
	l.T.Helper()
	setup := l.Setup.S3Client
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives = setup.NewConnections
	find := gateway.S3Endpoint
	if l.roots != nil {
		find = gateway.S3SecureEndpoint
		transport.DisableKeepAlives = true
		transport.TLSClientConfig = &tls.Config{RootCAs: l.roots, MinVersion: tls.VersionTLS12}
	}
	l.T.Cleanup(transport.CloseIdleConnections)
	endpoint, err := find(l.Ctx)
	if err != nil {
		l.T.Fatal(err)
	}
	client := &http.Client{Transport: transport, Timeout: 30 * time.Second}
	if setup.Timeout > 0 {
		client.Timeout = time.Duration(setup.Timeout)
	}
	if setup.NoTimeout {
		client.Timeout = 0
	}
	return S3Client{Endpoint: endpoint, Region: gateway.Region, AccessKey: gateway.AccessKey, SecretKey: gateway.SecretKey, HTTP: client}
}

// Exec runs a command in the client of the cluster. See ExecOutput.
func (l *Lab) Exec(args ...string) string {
	l.T.Helper()
	if l.Client == nil {
		l.T.Fatalf("%s names several clusters: use ExecIn with one of them", SetupName)
	}
	return l.ExecIn(l.Client, args...)
}

// ExecIn is Exec in another container.
func (l *Lab) ExecIn(ctr testcontainers.Container, args ...string) string {
	l.T.Helper()
	return ExecOutput(l.T, l.Ctx, ctr, args...)
}

// Python runs a Python program in the client of the cluster and returns
// its standard output. A nonzero exit fails the test.
func (l *Lab) Python(program string, args ...string) string {
	l.T.Helper()
	return l.Exec(append([]string{"python3", "-c", program}, args...)...)
}

// Decode decodes the JSON document that a program printed.
func Decode[T any](t *testing.T, document string) T {
	t.Helper()
	var value T
	if err := json.Unmarshal([]byte(document), &value); err != nil {
		t.Fatalf("%v: %s", err, document)
	}
	return value
}

// PythonLimits bounds one Python program. Zero fields are three minutes, 256
// KiB of standard output and 16 KiB of standard error.
type PythonLimits struct {
	Timeout              time.Duration
	MaxStdout, MaxStderr int
}

// RunPythonLimited runs a Python program in the client of the cluster, under a
// supervisor that also ends it in the container, and decodes the JSON document
// that it prints. It returns the document as well. Output beyond a limit is an
// error.
func (l *Lab) RunPythonLimited(ctx context.Context, limits PythonLimits, into any, program string, args ...string) (string, error) {
	result, err := l.Cluster.RunNativeCommand(ctx, l.Client, ceph.NativeCommand{
		Argv:    append([]string{"python3", "-c", program}, args...),
		Timeout: cmp.Or(limits.Timeout, 3*time.Minute), MaxStdout: cmp.Or(limits.MaxStdout, 256<<10), MaxStderr: cmp.Or(limits.MaxStderr, 16<<10),
		Label: "Python program",
	})
	out := string(result.Stdout)
	if err != nil || result.ExitCode != 0 || !result.Complete() {
		return out, fmt.Errorf("exit=%d err=%v stderr=%.2048s", result.ExitCode, err, result.Stderr)
	}
	if err := json.Unmarshal(result.Stdout, into); err != nil {
		return out, fmt.Errorf("%w: %.2048s", err, out)
	}
	return out, nil
}

// Defect returns the Lab whose result is about the named defect of
// experiment.json.
func (l *Lab) Defect(name string) *Lab {
	named := *l
	named.defect = name
	return &named
}

// Reproduced prints that the defect showed the symptom, unless something
// failed before.
func (l *Lab) Reproduced(symptom string) {
	l.T.Helper()
	l.report(symptom)
}

// NotReproduced prints that every condition held and the defect did not show,
// unless something failed before.
func (l *Lab) NotReproduced() {
	l.T.Helper()
	l.report()
}

func (l *Lab) report(symptoms ...string) {
	l.T.Helper()
	if !l.T.Failed() {
		experiment.Report(l.T, l.Image, l.defect, l.variant, symptoms)
	}
}

// Observe prints an observation unless something failed before.
func (l *Lab) Observe(name, value string) {
	l.T.Helper()
	if !l.T.Failed() {
		experiment.Observe(l.T, name, value)
	}
}
