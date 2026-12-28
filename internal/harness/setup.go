package harness

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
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

const (
	// SetupName is the file in an experiment's directory that describes the
	// fixture that Start creates.
	SetupName = "setup.yaml"
	// CephConfName is the optional file with the Ceph options of its clusters.
	CephConfName = "ceph.conf"
)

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

// ConfOption is one line of a ceph.conf.
type ConfOption struct{ Section, Name, Value string }

// The kinds of values of Ceph options.
var (
	confBool = func(v string) bool { return v == "true" || v == "false" }
	confInt  = func(v string) bool { _, err := strconv.ParseUint(v, 10, 63); return err == nil }
	confText = func(v string) bool { return v != "" }
)

func confOneOf(values ...string) func(string) bool {
	return func(v string) bool { return slices.Contains(values, v) }
}

// confOptions are the options that a ceph.conf may set. Ceph ignores an option
// that it does not know, so a misspelled one would silently change what an
// experiment tests. Add an option here before the first use.
var confOptions = map[string]func(string) bool{
	"osd_mclock_skip_benchmark":            confBool,
	"rgw_crypt_require_ssl":                confBool,
	"rgw_crypt_s3_kms_backend":             confOneOf("vault"),
	"rgw_crypt_sse_s3_backend":             confOneOf("vault"),
	"rgw_crypt_sse_s3_vault_addr":          confText,
	"rgw_crypt_sse_s3_vault_auth":          confOneOf("token", "agent"),
	"rgw_crypt_sse_s3_vault_prefix":        confText,
	"rgw_crypt_sse_s3_vault_secret_engine": confOneOf("transit"),
	"rgw_crypt_sse_s3_vault_ssl_cacert":    confText,
	"rgw_crypt_sse_s3_vault_token_file":    confText,
	"rgw_crypt_sse_s3_vault_verify_ssl":    confBool,
	"rgw_crypt_vault_addr":                 confText,
	"rgw_crypt_vault_auth":                 confOneOf("token", "agent"),
	"rgw_crypt_vault_prefix":               confText,
	"rgw_crypt_vault_secret_engine":        confOneOf("kv", "transit"),
	"rgw_crypt_vault_ssl_cacert":           confText,
	"rgw_crypt_vault_token_file":           confText,
	"rgw_crypt_vault_verify_ssl":           confBool,
	"rgw_curl_low_speed_time":              confInt,
	"rgw_enable_lc_threads":                confBool,
	"rgw_enable_usage_log":                 confBool,
	"rgw_lc_debug_interval":                confInt,
	"rgw_usage_log_flush_threshold":        confInt,
	"rgw_usage_log_tick_interval":          confInt,
}

// LoadCephConf reads and validates the ceph.conf in dir. No file means no
// options. It accepts sections, comment lines and "name = value" with the
// name in its snake_case form.
func LoadCephConf(dir string) ([]ConfOption, error) {
	path := filepath.Join(dir, CephConfName)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	options, err := parseCephConf(string(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return options, nil
}

func parseCephConf(data string) ([]ConfOption, error) {
	var options []ConfOption
	section := ""
	for i, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if name, ok := strings.CutPrefix(line, "["); ok {
			section, ok = strings.CutSuffix(name, "]")
			if !ok || !slices.Contains([]string{"global", "mon", "mgr", "osd", "mds", "client", "client.admin"}, section) {
				return nil, fmt.Errorf("line %d: unknown section %q", i+1, line)
			}
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		valid, known := confOptions[name]
		switch {
		case !ok:
			return nil, fmt.Errorf("line %d: want name = value", i+1)
		case section == "":
			return nil, fmt.Errorf("line %d: %s is outside a section", i+1, name)
		case !known:
			return nil, fmt.Errorf("line %d: unknown option %q", i+1, name)
		case !valid(value) || strings.ContainsAny(value, "#;"):
			return nil, fmt.Errorf("line %d: invalid value %q of %s", i+1, value, name)
		case slices.ContainsFunc(options, func(o ConfOption) bool { return o.Section == section && o.Name == name }):
			return nil, fmt.Errorf("line %d: %s is repeated", i+1, name)
		}
		options = append(options, ConfOption{section, name, value})
	}
	if len(options) == 0 {
		return nil, errors.New("no options")
	}
	return options, nil
}

// entity returns a daemon or client that reads the option's section.
func (o ConfOption) entity() string {
	switch o.Section {
	case "global", "client", "client.admin":
		return "client.admin"
	default:
		return o.Section + ".0"
	}
}
