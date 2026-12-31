package harness

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
	"github.com/testcontainers/testcontainers-go"
	"go.yaml.in/yaml/v3"
)

// SetupName is the file in an experiment's directory that describes the
// fixture that Start creates.
const SetupName = "setup.yaml"

// Setup is a setup.yaml: the clusters that an experiment needs and how they are
// connected. Start creates exactly this. What the test does on it, and values
// that decide the result, belong in the test. A condition that is part of the
// topology is here, with a comment in the file that says what depends on it.
type Setup struct {
	// Timeout bounds the test without its cleanup, or each case that calls
	// Start. It is shorter than the timeout in experiment.json, which would skip
	// the cleanup. Start shortens it when that one is close.
	Timeout Duration `yaml:"timeout"`
	// Cluster is the cluster of an experiment that needs one. An experiment
	// that needs several has Clusters by name instead.
	Cluster  *ClusterSetup           `yaml:"cluster"`
	Clusters map[string]ClusterSetup `yaml:"clusters"`
	// Gateway starts an RGW gateway on Cluster.
	Gateway *GatewaySetup `yaml:"gateway"`
	// Multisite joins Clusters to an RGW realm.
	Multisite *MultisiteSetup `yaml:"multisite"`
	// RBDMirror replicates a pool between two of Clusters.
	RBDMirror *RBDMirrorSetup `yaml:"rbd_mirror"`
	// S3Client changes the HTTP client of Lab.S3Client.
	S3Client S3ClientSetup `yaml:"s3_client"`
}

// MultisiteSetup describes one realm with a gateway per zone.
type MultisiteSetup struct {
	// Zonegroups lists the zones of each zonegroup, its master zone first. A
	// zone has the name of the cluster that holds it.
	Zonegroups map[string][]string `yaml:"zonegroups"`
	// Master is the master zonegroup. Its master zone is the metadata master
	// of the realm. Only a realm of several zonegroups names it.
	Master string `yaml:"master"`
}

// RBDMirrorSetup describes snapshot mirroring of single images. Each receiving
// cluster has one rbd-mirror daemon.
type RBDMirrorSetup struct {
	// Pool exists on both clusters.
	Pool string `yaml:"pool"`
	// From and To are the clusters that send and receive.
	From string `yaml:"from"`
	To   string `yaml:"to"`
	// TwoWay adds the way back, which a failback needs.
	TwoWay bool `yaml:"two_way"`
}

// ClusterSetup describes one cluster. What is left out has the default of
// ceph-testcontainers-go.
type ClusterSetup struct {
	// Image runs the cluster and its gateway instead of the image under test.
	Image string `yaml:"image"`
	Mons  int    `yaml:"mons"`
	OSDs  int    `yaml:"osds"`
	// OSDGiB is the size of each OSD. The files of the OSDs are sparse.
	OSDGiB int `yaml:"osd_gib"`
	// Replicas and MinSize are the defaults of pools that name none.
	Replicas int `yaml:"replicas"`
	MinSize  int `yaml:"min_size"`
	// CephxKeyType is the type of the keys that the fixture generates.
	CephxKeyType string `yaml:"cephx_key_type"`
	// StartupTimeout bounds the start of the cluster.
	StartupTimeout Duration `yaml:"startup_timeout"`
	// Filesystems are the names of the CephFS filesystems.
	Filesystems []string    `yaml:"filesystems"`
	Pools       []PoolSetup `yaml:"pools"`
	// CephOptions are in effect from the start of the cluster, in every
	// container of the fixture.
	CephOptions CephOptions `yaml:"ceph_options"`
}

// PoolSetup is a pool that exists before the experiment begins.
type PoolSetup struct {
	Name        string `yaml:"name"`
	Application string `yaml:"application"`
	PGs         int    `yaml:"pgs"`
	Replicas    int    `yaml:"replicas"`
	MinSize     int    `yaml:"min_size"`
}

// GatewaySetup describes the gateway.
type GatewaySetup struct {
	// TLS adds an HTTPS listener with a certificate of a new private CA, which
	// Lab.S3 then uses and verifies.
	TLS bool `yaml:"tls"`
	// NoUser leaves out the S3 user of the gateway, and with it the
	// credentials of Lab.S3.
	NoUser bool `yaml:"no_user"`
	// StorageClasses changes the classes of the default placement.
	StorageClasses map[string]StorageClassSetup `yaml:"storage_classes"`
}

// StorageClassSetup describes a storage class. STANDARD always exists, and
// another class needs a pool of its own.
type StorageClassSetup struct {
	Pool        string `yaml:"pool"`
	Compression string `yaml:"compression"`
}

// S3ClientSetup describes the HTTP client that sends S3 requests.
type S3ClientSetup struct {
	// Timeout bounds one request. The default is 30s.
	Timeout Duration `yaml:"timeout"`
	// NoTimeout leaves requests to the deadlines of the test.
	NoTimeout bool `yaml:"no_timeout"`
	// NewConnections opens a connection for each request, so that none is
	// sent twice over a connection that the gateway closed.
	NewConnections bool `yaml:"new_connections"`
}

// Duration is a time.Duration written as a string, such as "15m".
type Duration time.Duration

func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	var text string
	if err := node.Decode(&text); err != nil {
		return err
	}
	value, err := time.ParseDuration(text)
	if err != nil {
		return err
	}
	if value <= 0 {
		return fmt.Errorf("duration %q is not positive", text)
	}
	*d = Duration(value)
	return nil
}

// LoadSetup reads and validates the setup.yaml in dir.
func LoadSetup(dir string) (Setup, error) {
	path := filepath.Join(dir, SetupName)
	data, err := os.ReadFile(path)
	if err != nil {
		return Setup{}, err
	}
	s, err := parseSetup(data)
	if err != nil {
		return Setup{}, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

func parseSetup(data []byte) (Setup, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return Setup{}, err
	}
	if err := refuseEmpty(&document); err != nil {
		return Setup{}, err
	}
	var s Setup
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&s); err != nil {
		return Setup{}, err
	}
	if err := decoder.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return Setup{}, errors.New("data after the setup")
	}
	return s, s.validate()
}

// refuseEmpty refuses a key without a value. YAML reads it as null, which
// would leave out what the key asks for, such as a gateway.
func refuseEmpty(node *yaml.Node) error {
	if node.Tag == "!!null" {
		return fmt.Errorf("line %d: a value is missing", node.Line)
	}
	for _, child := range node.Content {
		if err := refuseEmpty(child); err != nil {
			return err
		}
	}
	return nil
}

var setupName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

func (s Setup) validate() error {
	switch {
	case s.Timeout == 0:
		return errors.New("no timeout")
	case (s.Cluster == nil) == (len(s.Clusters) == 0):
		return errors.New("want either cluster or clusters")
	case len(s.Clusters) == 1:
		return errors.New("clusters names several clusters; a single one is cluster")
	case s.Gateway != nil && s.Cluster == nil:
		return errors.New("gateway needs cluster; multisite starts the gateways of several clusters")
	case s.S3Client.NoTimeout && s.S3Client.Timeout != 0:
		return errors.New("s3_client has a timeout and no_timeout")
	}
	if s.Cluster != nil {
		if err := s.Cluster.validate(); err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s.Clusters)) {
		if !setupName.MatchString(name) {
			return fmt.Errorf("cluster %q is malformed", name)
		}
		if err := s.Clusters[name].validate(); err != nil {
			return fmt.Errorf("cluster %s: %w", name, err)
		}
	}
	if s.Gateway != nil {
		if err := s.Gateway.validate(); err != nil {
			return err
		}
	}
	if s.Multisite != nil {
		if err := s.Multisite.validate(s.Clusters); err != nil {
			return fmt.Errorf("multisite: %w", err)
		}
	}
	if s.RBDMirror != nil {
		if err := s.RBDMirror.validate(s.Clusters); err != nil {
			return fmt.Errorf("rbd_mirror: %w", err)
		}
	}
	return nil
}

func (g GatewaySetup) validate() error {
	pools := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(g.StorageClasses)) {
		class := g.StorageClasses[name]
		switch {
		case !setupName.MatchString(name):
			return fmt.Errorf("storage class %q is malformed", name)
		case (class.Pool == "") != (name == "STANDARD"):
			return fmt.Errorf("storage class %s: every class except STANDARD names its pool", name)
		case class.Pool != "" && (!setupName.MatchString(class.Pool) || pools[class.Pool]):
			return fmt.Errorf("storage class %s: pool %q is malformed or repeated", name, class.Pool)
		case !slices.Contains([]string{"", "zlib", "snappy", "zstd", "lz4"}, class.Compression):
			return fmt.Errorf("storage class %s: unknown compression %q", name, class.Compression)
		}
		pools[class.Pool] = true
	}
	return nil
}

func (m MultisiteSetup) validate(clusters map[string]ClusterSetup) error {
	seen := map[string]bool{}
	for _, group := range slices.Sorted(maps.Keys(m.Zonegroups)) {
		zones := m.Zonegroups[group]
		if !setupName.MatchString(group) || len(zones) == 0 {
			return fmt.Errorf("zonegroup %q is malformed or has no zone", group)
		}
		for _, zone := range zones {
			if _, known := clusters[zone]; !known || seen[zone] {
				return fmt.Errorf("zone %q is no cluster or repeated", zone)
			}
			seen[zone] = true
		}
	}
	if len(seen) != len(clusters) {
		return errors.New("want a zone on every cluster")
	}
	if _, known := m.Zonegroups[m.Master]; known != (len(m.Zonegroups) > 1) || !known && m.Master != "" {
		return errors.New("a realm of several zonegroups, and no other, names one of them as master")
	}
	return nil
}

func (m RBDMirrorSetup) validate(clusters map[string]ClusterSetup) error {
	if m.From == m.To {
		return errors.New("from and to are the same cluster")
	}
	for _, name := range []string{m.From, m.To} {
		cluster, known := clusters[name]
		if !known {
			return fmt.Errorf("%q is no cluster", name)
		}
		if !slices.ContainsFunc(cluster.Pools, func(p PoolSetup) bool { return p.Name == m.Pool && p.Application == "rbd" }) {
			return fmt.Errorf("cluster %s has no RBD pool %q", name, m.Pool)
		}
	}
	return nil
}

func (c ClusterSetup) validate() error {
	switch {
	case c.Mons < 0 || c.OSDGiB < 0:
		return errors.New("a count is negative")
	case c.OSDs < 1:
		return errors.New("a cluster needs an OSD")
	case c.CephxKeyType != "" && c.CephxKeyType != string(ceph.CipherAES):
		return fmt.Errorf("unknown cephx_key_type %q", c.CephxKeyType)
	}
	if err := validateReplicas(c.Replicas, c.MinSize, c.OSDs); err != nil {
		return err
	}
	names := map[string]bool{}
	for _, fs := range c.Filesystems {
		if !setupName.MatchString(fs) || names[fs] {
			return fmt.Errorf("filesystem %q is malformed or repeated", fs)
		}
		names[fs] = true
	}
	clear(names)
	for _, p := range c.Pools {
		if !setupName.MatchString(p.Name) || names[p.Name] {
			return fmt.Errorf("pool %q is malformed or repeated", p.Name)
		}
		names[p.Name] = true
		if !slices.Contains([]string{"rados", "rbd", "rgw"}, p.Application) {
			return fmt.Errorf("pool %s: unknown application %q", p.Name, p.Application)
		}
		if p.PGs < 0 {
			return fmt.Errorf("pool %s: negative number of PGs", p.Name)
		}
		if err := validateReplicas(p.Replicas, p.MinSize, c.OSDs); err != nil {
			return fmt.Errorf("pool %s: %w", p.Name, err)
		}
	}
	return nil
}

func validateReplicas(replicas, minSize, osds int) error {
	if (replicas == 0) != (minSize == 0) {
		return errors.New("replicas and min_size go together")
	}
	if replicas < 0 || replicas > osds || minSize < 0 || minSize > replicas {
		return fmt.Errorf("%d replicas with min_size %d do not fit on %d OSDs", replicas, minSize, osds)
	}
	return nil
}

// options returns the customizers of one cluster.
func (c ClusterSetup) options() []testcontainers.ContainerCustomizer {
	cluster := ceph.ClusterConfig{}.WithOSDCount(c.OSDs)
	if c.Mons > 0 {
		cluster = cluster.WithMonitorCount(c.Mons)
	}
	if c.Replicas > 0 {
		cluster = cluster.WithPoolDefaults(c.Replicas, c.MinSize)
	}
	var pools []ceph.PoolConfig
	for _, p := range c.Pools {
		pools = append(pools, ceph.PoolConfig{Name: p.Name, Application: p.Application, PGNum: p.PGs, Replicas: p.Replicas, MinSize: p.MinSize})
	}
	if len(pools) > 0 {
		cluster = cluster.WithPools(pools...)
	}
	opts := []testcontainers.ContainerCustomizer{ceph.WithClusterConfig(cluster)}
	if c.OSDGiB > 0 {
		opts = append(opts, ceph.WithOSDStorage(ceph.OSDStorage{}.WithBlockSize(int64(c.OSDGiB)<<30)))
	}
	if c.StartupTimeout > 0 {
		opts = append(opts, ceph.WithStartupTimeout(time.Duration(c.StartupTimeout)))
	}
	if c.CephxKeyType != "" {
		opts = append(opts, ceph.WithAuthConfig(ceph.AuthConfig{KeyType: ceph.CephxCipher(c.CephxKeyType)}))
	}
	var filesystems []cephfs.Config
	for _, name := range c.Filesystems {
		filesystems = append(filesystems, cephfs.Config{Name: name})
	}
	if len(filesystems) > 0 {
		opts = append(opts, cephfs.WithFilesystems(filesystems...))
	}
	return opts
}

// CephOptions are Ceph options by section. RGW reads "client.admin".
type CephOptions []CephOption

// CephOption is one option in a section.
type CephOption struct{ Section, Name, Value string }

// The kinds of values of Ceph options.
var (
	optionBool = func(v string) bool { return v == "true" || v == "false" }
	optionInt  = func(v string) bool { _, err := strconv.ParseUint(v, 10, 63); return err == nil }
	optionText = func(v string) bool { return v != "" }
)

func optionOneOf(values ...string) func(string) bool {
	return func(v string) bool { return slices.Contains(values, v) }
}

// cephOptions are the options that a setup.yaml may set. Ceph ignores an option
// that it does not know, so a misspelled one would silently change what an
// experiment tests. Add an option here before the first use.
var cephOptions = map[string]func(string) bool{
	"debug_rgw":                            optionText,
	"osd_heartbeat_grace":                  optionInt,
	"osd_max_object_name_len":              optionInt,
	"osd_mclock_skip_benchmark":            optionBool,
	"rados_osd_op_timeout":                 optionInt,
	"rgw_crypt_require_ssl":                optionBool,
	"rgw_crypt_s3_kms_backend":             optionOneOf("vault", "testing"),
	"rgw_crypt_s3_kms_encryption_keys":     optionText,
	"rgw_crypt_sse_s3_backend":             optionOneOf("vault"),
	"rgw_crypt_sse_s3_vault_addr":          optionText,
	"rgw_crypt_sse_s3_vault_auth":          optionOneOf("token", "agent"),
	"rgw_crypt_sse_s3_vault_prefix":        optionText,
	"rgw_crypt_sse_s3_vault_secret_engine": optionOneOf("transit"),
	"rgw_crypt_sse_s3_vault_ssl_cacert":    optionText,
	"rgw_crypt_sse_s3_vault_token_file":    optionText,
	"rgw_crypt_sse_s3_vault_verify_ssl":    optionBool,
	"rgw_crypt_vault_addr":                 optionText,
	"rgw_crypt_vault_auth":                 optionOneOf("token", "agent"),
	"rgw_crypt_vault_prefix":               optionText,
	"rgw_crypt_vault_secret_engine":        optionOneOf("kv", "transit"),
	"rgw_crypt_vault_ssl_cacert":           optionText,
	"rgw_crypt_vault_token_file":           optionText,
	"rgw_crypt_vault_verify_ssl":           optionBool,
	"rgw_curl_low_speed_time":              optionInt,
	"rgw_dns_name":                         optionText,
	"rgw_dns_s3website_name":               optionText,
	"rgw_enable_gc_threads":                optionBool,
	"rgw_enable_lc_threads":                optionBool,
	"rgw_enable_static_website":            optionBool,
	"rgw_enable_usage_log":                 optionBool,
	"rgw_gc_max_objs":                      optionInt,
	"rgw_gc_obj_min_wait":                  optionInt,
	"rgw_gc_processor_period":              optionInt,
	"rgw_lc_debug_interval":                optionInt,
	"rgw_list_buckets_max_chunk":           optionInt,
	"rgw_mp_lock_max_time":                 optionInt,
	"rgw_opa_url":                          optionText,
	"rgw_override_bucket_index_max_shards": optionInt,
	"rgw_restore_processor_period":         optionInt,
	"rgw_s3_auth_use_sts":                  optionBool,
	"rgw_sts_key":                          optionText,
	"rgw_swift_account_in_url":             optionBool,
	"rgw_usage_log_flush_threshold":        optionInt,
	"rgw_usage_log_tick_interval":          optionInt,
	"rgw_user_quota_bucket_sync_interval":  optionInt,
}

var cephSections = []string{"global", "mon", "mgr", "osd", "mds", "client", "client.admin"}

func (options *CephOptions) UnmarshalYAML(node *yaml.Node) error {
	err := eachKey(node, func(section string, names *yaml.Node) error {
		if !slices.Contains(cephSections, section) {
			return fmt.Errorf("line %d: unknown section %q", names.Line, section)
		}
		return eachKey(names, func(name string, value *yaml.Node) error {
			valid, known := cephOptions[name]
			switch {
			case !known:
				return fmt.Errorf("line %d: unknown option %q", value.Line, name)
			case value.Kind != yaml.ScalarNode || !valid(value.Value) || strings.ContainsAny(value.Value, "#;\\\"'\r\n") || strings.TrimSpace(value.Value) != value.Value:
				return fmt.Errorf("line %d: invalid value %q of %s", value.Line, value.Value, name)
			}
			*options = append(*options, CephOption{section, name, value.Value})
			return nil
		})
	})
	if err != nil {
		return fmt.Errorf("ceph_options: %w", err)
	}
	return nil
}

// eachKey calls f for every key of a mapping, which must have one and repeat
// none.
func eachKey(node *yaml.Node, f func(key string, value *yaml.Node) error) error {
	if node.Kind != yaml.MappingNode || len(node.Content) == 0 {
		return fmt.Errorf("line %d: want keys with values", node.Line)
	}
	seen := map[string]bool{}
	for i := 0; i < len(node.Content); i += 2 {
		key := node.Content[i].Value
		if seen[key] {
			return fmt.Errorf("line %d: %s is repeated", node.Content[i].Line, key)
		}
		seen[key] = true
		if err := f(key, node.Content[i+1]); err != nil {
			return err
		}
	}
	return nil
}

// file returns the options as a Ceph configuration file.
func (options CephOptions) file() []byte {
	var out bytes.Buffer
	section := ""
	for _, o := range options {
		if o.Section != section {
			section = o.Section
			fmt.Fprintf(&out, "[%s]\n", section)
		}
		fmt.Fprintf(&out, "%s = %s\n", o.Name, o.Value)
	}
	return out.Bytes()
}

// entity returns a daemon or client that reads the option's section.
func (o CephOption) entity() string {
	switch o.Section {
	case "global", "client", "client.admin":
		return "client.admin"
	default:
		return o.Section + ".0"
	}
}
