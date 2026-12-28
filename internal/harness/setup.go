package harness

import (
	"bytes"
	"errors"
	"fmt"
	"io"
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

// Setup is a setup.yaml: what an experiment needs to run but a reader does not
// need in order to understand the defect. Values that decide the result belong
// in the test.
type Setup struct {
	// Timeout bounds the test without its cleanup. It is shorter than the
	// timeout in experiment.json, which would skip the cleanup.
	Timeout Duration `yaml:"timeout"`
	// Clusters is the number of clusters, all like Cluster. The default is 1.
	Clusters int          `yaml:"clusters"`
	Cluster  ClusterSetup `yaml:"cluster"`
	// Gateway starts an RGW gateway on the first cluster.
	Gateway *GatewaySetup `yaml:"gateway"`
	// S3Client changes the HTTP client of Lab.S3Client.
	S3Client S3ClientSetup `yaml:"s3_client"`
}

// ClusterSetup describes one cluster. What is left out has the default of
// ceph-testcontainers-go.
type ClusterSetup struct {
	Mons int `yaml:"mons"`
	OSDs int `yaml:"osds"`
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
	c := s.Cluster
	switch {
	case s.Timeout == 0:
		return errors.New("no timeout")
	case s.Clusters < 0 || c.Mons < 0:
		return errors.New("a count is negative")
	case c.OSDs < 1:
		return errors.New("a cluster needs an OSD")
	case c.CephxKeyType != "" && c.CephxKeyType != string(ceph.CipherAES):
		return fmt.Errorf("unknown cephx_key_type %q", c.CephxKeyType)
	case s.S3Client.NoTimeout && s.S3Client.Timeout != 0:
		return errors.New("s3_client has a timeout and no_timeout")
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
	"osd_mclock_skip_benchmark":            optionBool,
	"rgw_crypt_require_ssl":                optionBool,
	"rgw_crypt_s3_kms_backend":             optionOneOf("vault"),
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
	"rgw_enable_lc_threads":                optionBool,
	"rgw_enable_usage_log":                 optionBool,
	"rgw_lc_debug_interval":                optionInt,
	"rgw_usage_log_flush_threshold":        optionInt,
	"rgw_usage_log_tick_interval":          optionInt,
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
