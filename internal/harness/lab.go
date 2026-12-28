package harness

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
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
	// Site is the first of Sites.
	Site
	Sites []Site
	// Gateway and S3, a client with its user's credentials, exist if setup.yaml
	// has a gateway.
	Gateway *rgw.Gateway
	S3      S3Client

	roots           *x509.CertPool
	defect, variant string
}

// Site is one cluster with an administrative client, both from one image.
type Site struct {
	Cluster *ceph.Container
	Client  testcontainers.Container
	// FS is the first filesystem of the cluster, if it has any.
	FS *cephfs.Filesystem
}

// Option changes what Start creates.
type Option func(*startConfig)

type startConfig struct {
	clusterImage, network string
	before                func(*testing.T, context.Context, string)
}

// ClustersFrom runs the clusters and the gateway of setup.yaml from image
// instead of the image under test.
func ClustersFrom(image string) Option {
	return func(c *startConfig) { c.clusterImage = image }
}

// OnNetwork selects the "bridge" or the "host" network, which also names the
// variant that Report prints.
func OnNetwork(network string) Option {
	return func(c *startConfig) { c.network = network }
}

// AfterCheck runs check before the clusters start, with the image under test.
// The timeout of setup.yaml covers it.
func AfterCheck(check func(t *testing.T, ctx context.Context, image string)) Option {
	return func(c *startConfig) { c.before = check }
}

// Start creates the fixture that the experiment's directory describes and
// waits until it is usable: every PG is clean, every filesystem is ready and
// every Ceph option of setup.yaml is in effect. Everything is removed when t ends.
// Without an image to test it skips t.
func Start(t *testing.T, opts ...Option) *Lab {
	t.Helper()
	image := experiment.Image(t)
	setup, err := LoadSetup(".")
	if err != nil {
		t.Fatal(err)
	}
	config := startConfig{clusterImage: image}
	for _, opt := range opts {
		opt(&config)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Duration(setup.Timeout))
	t.Cleanup(cancel)
	l := &Lab{T: t, Ctx: ctx, Image: image, Setup: setup, variant: config.network}
	t.Logf("image: %s", image)
	if config.before != nil {
		config.before(t, ctx, image)
	}
	for range max(1, setup.Clusters) {
		l.Sites = append(l.Sites, l.startSite(config))
	}
	l.Site = l.Sites[0]
	if g := setup.Gateway; g != nil {
		var material *rgw.TLSConfig
		if g.TLS {
			material, l.roots = TLSCertificate(t)
		}
		l.Gateway = l.StartGateway(rgw.Config{TLS: material, SkipUserCreation: g.NoUser})
		l.S3 = l.S3Client(l.Gateway)
	}
	return l
}

func (l *Lab) startSite(config startConfig) Site {
	l.T.Helper()
	opts := l.Setup.Cluster.options()
	if options := l.Setup.Cluster.CephOptions; len(options) > 0 {
		path := filepath.Join(l.T.TempDir(), "ceph.conf")
		if err := os.WriteFile(path, options.file(), 0o600); err != nil {
			l.T.Fatal(err)
		}
		opts = append(opts, ceph.WithConfigFile(path))
	}
	switch config.network {
	case "", "bridge":
	case "host":
		opts = append(opts, ceph.WithHostNetwork())
	default:
		l.T.Fatalf("unknown network %q", config.network)
	}
	cluster, client := newSingleImageCluster(l.T, l.Ctx, config.clusterImage, opts...)
	s := Site{Cluster: cluster, Client: client}
	l.requireOptions(client, func(CephOption) bool { return true })
	for _, fs := range cephfs.Filesystems(cluster) {
		if err := fs.WaitReady(l.Ctx); err != nil {
			l.T.Fatal(err)
		}
		if fs.FilesystemName == l.Setup.Cluster.Filesystems[0] {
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

// requireOptions requires that Ceph in ctr knows the selected options of
// setup.yaml and reads their values.
func (l *Lab) requireOptions(ctr testcontainers.Container, selected func(CephOption) bool) {
	l.T.Helper()
	for _, o := range l.Setup.Cluster.CephOptions {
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

// StartGateway starts a gateway on the first cluster from the cluster's image,
// unless opts select another one.
func (l *Lab) StartGateway(config rgw.Config, opts ...testcontainers.ContainerCustomizer) *rgw.Gateway {
	l.T.Helper()
	gateway, err := rgw.Start(l.Ctx, l.Cluster, config, opts...)
	if err != nil {
		l.T.Fatal(err)
	}
	l.requireOptions(gateway, func(o CephOption) bool { return o.entity() == "client.admin" })
	l.T.Logf("gateway %s: %s", gateway.DaemonName, l.ExecIn(gateway, "radosgw", "--version"))
	return gateway
}

// StartRealm starts the multisite realm that config describes, with gateways
// from the image under test, and terminates it before the clusters. A failed
// test first logs the sync status of every zone.
func (l *Lab) StartRealm(config testcontainers.ContainerCustomizer) *multisite.Fixture {
	l.T.Helper()
	realm, err := multisite.Run(l.Ctx, l.Image, config)
	if realm != nil {
		l.T.Cleanup(func() {
			if l.T.Failed() {
				for _, zone := range realm.Zones() {
					ctx, stop := context.WithTimeout(context.Background(), 35*time.Second)
					status, err := realm.SyncStatus(ctx, zone.Name)
					stop()
					l.T.Logf("sync status of zone %s: %+v (%v)", zone.Name, status, err)
				}
			}
			ctx, stop := context.WithTimeout(context.Background(), 3*time.Minute)
			defer stop()
			if err := realm.Terminate(ctx); err != nil {
				l.T.Errorf("terminate the realm: %v", err)
			}
		})
	}
	if err != nil {
		l.T.Fatalf("the realm did not start: %v", err)
	}
	for _, zone := range realm.Zones() {
		l.T.Logf("zone %s of zonegroup %s, id %s: %s", zone.Name, zone.Zonegroup, zone.ID, l.ExecIn(zone.Gateway, "radosgw", "--version"))
	}
	return realm
}

// S3Client returns a client for gateway with its user's credentials and the
// HTTP client of setup.yaml. It uses HTTPS if setup.yaml has a TLS gateway. A
// restarted gateway has a new endpoint and needs a new client.
func (l *Lab) S3Client(gateway *rgw.Gateway) S3Client {
	l.T.Helper()
	return l.s3Client(gateway, l.roots)
}

// s3Client uses HTTPS if roots is not nil.
func (l *Lab) s3Client(gateway *rgw.Gateway, roots *x509.CertPool) S3Client {
	l.T.Helper()
	setup := l.Setup.S3Client
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives = setup.NewConnections
	find := gateway.S3Endpoint
	if roots != nil {
		find = gateway.S3SecureEndpoint
		transport.DisableKeepAlives = true
		transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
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

// Exec runs a command in the client of the first cluster. See ExecOutput.
func (l *Lab) Exec(args ...string) string {
	l.T.Helper()
	return l.ExecIn(l.Client, args...)
}

// ExecIn is Exec in another container.
func (l *Lab) ExecIn(ctr testcontainers.Container, args ...string) string {
	l.T.Helper()
	return ExecOutput(l.T, l.Ctx, ctr, args...)
}

// Python runs a Python program in the client of the first cluster and returns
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

// PythonLimits bounds one Python program. Zero fields have the defaults of
// RunPython.
type PythonLimits struct {
	Timeout              time.Duration
	MaxStdout, MaxStderr int
}

// RunPython runs a Python program in the client of the first cluster for at
// most three minutes, under a supervisor that also ends it in the container,
// and decodes the JSON document that it prints. It returns the document as
// well. Cleanups use it with a context of their own, because Ctx has ended.
func (l *Lab) RunPython(ctx context.Context, into any, program string, args ...string) (string, error) {
	return l.RunPythonLimited(ctx, PythonLimits{}, into, program, args...)
}

// RunPythonLimited is RunPython with other limits. Output beyond a limit is an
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

// Defect returns the Lab whose Report is about the named defect of
// experiment.json.
func (l *Lab) Defect(name string) *Lab {
	named := *l
	named.defect = name
	return &named
}

// Report prints the result that a judgement returned: REPRODUCED with
// symptoms and NOT_REPRODUCED without. An error of the judgement means that
// the observations do not answer the question, which fails the test. So does
// everything that failed before; then there is no result.
func (l *Lab) Report(symptoms []string, err error) {
	l.T.Helper()
	if err != nil {
		l.T.Fatal(err)
	}
	if !l.T.Failed() {
		experiment.ReportVariant(l.T, l.Image, l.defect, l.variant, symptoms)
	}
}

// Observe prints an observation unless something failed before.
func (l *Lab) Observe(name, value string) {
	l.T.Helper()
	if !l.T.Failed() {
		experiment.Observe(l.T, name, value)
	}
}
