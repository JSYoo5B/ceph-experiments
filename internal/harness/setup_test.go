package harness

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

func TestLoadSetupValidates(t *testing.T) {
	const (
		smallest = "timeout: 5m\ncluster:\n  osds: 1\n"
		two      = "timeout: 5m\nclusters:\n  a: {osds: 1}\n  b: {osds: 1}\n"
		pools    = "timeout: 5m\nclusters:\n  a: &site\n    osds: 1\n    pools: [{name: p, application: rbd}]\n  b: *site\n  c: {osds: 1}\n"
	)
	for name, tc := range map[string]struct{ yaml, want string }{
		"smallest": {smallest, ""},
		"everything": {`timeout: 5m
cluster:
  image: quay.io/ceph/ceph:v19.2.5
  mons: 3
  osds: 3
  replicas: 3
  min_size: 2
  cephx_key_type: aes
  startup_timeout: 5m
  filesystems:
    - a
    - b
  pools:
    - name: p
      application: rbd
      pgs: 2
      replicas: 3
      min_size: 2
gateway:
  tls: true
  no_user: true
  storage_classes:
    STANDARD: {compression: zlib}
    COLD: {pool: cold}
s3_client:
  timeout: 2m
  new_connections: true
`, ""},
		"empty gateway":              {smallest + "gateway: {}\n", ""},
		"empty file":                 {"# nothing\n", "EOF"},
		"unknown key":                {smallest + "  osd: 2\n", "not found"},
		"unknown top-level key":      {smallest + "gatway: {}\n", "not found"},
		"repeated key":               {smallest + "  osds: 2\n", "already defined"},
		"repeated top-level key":     {smallest + "timeout: 6m\n", "already defined"},
		"second document":            {smallest + "---\n" + smallest, "data after"},
		"empty second document":      {smallest + "---\n", "data after"},
		"key without a value":        {smallest + "gateway:\n", "value is missing"},
		"nested key without a value": {smallest + "  replicas:\n", "value is missing"},
		"no timeout":                 {"cluster:\n  osds: 1\n", "no timeout"},
		"bad timeout":                {"timeout: soon\ncluster:\n  osds: 1\n", "invalid duration"},
		"negative timeout":           {"timeout: -5m\ncluster:\n  osds: 1\n", "not positive"},
		"number as timeout":          {"timeout: 5\ncluster:\n  osds: 1\n", "missing unit"},
		"text as number":             {"timeout: 5m\ncluster:\n  osds: one\n", "cannot unmarshal"},
		"no OSD":                     {"timeout: 5m\ncluster: {}\n", "needs an OSD"},
		"no cluster":                 {"timeout: 5m\n", "either cluster or clusters"},
		"cluster and clusters":       {two + "cluster: {osds: 1}\n", "either cluster or clusters"},
		"one named cluster":          {"timeout: 5m\nclusters:\n  a: {osds: 1}\n", "several"},
		"named cluster without OSD":  {"timeout: 5m\nclusters:\n  a: {osds: 1}\n  b: {mons: 1}\n", "cluster b: a cluster needs an OSD"},
		"gateway of two clusters":    {two + "gateway: {}\n", "gateway needs cluster"},
		"unknown key of a cluster":   {"timeout: 5m\nclusters:\n  a: {osds: 1}\n  b: {osd: 1}\n", "not found"},
		"class without pool":         {smallest + "gateway: {storage_classes: {COLD: {compression: zlib}}}\n", "names its pool"},
		"STANDARD with pool":         {smallest + "gateway: {storage_classes: {STANDARD: {pool: p}}}\n", "names its pool"},
		"classes share a pool":       {smallest + "gateway: {storage_classes: {A: {pool: p}, B: {pool: p}}}\n", "repeated"},
		"unknown compression":        {smallest + "gateway: {storage_classes: {STANDARD: {compression: zip}}}\n", "unknown compression"},
		"two zones":                  {two + "multisite: {zonegroups: {us: [b, a]}}\n", ""},
		"two zonegroups":             {two + "multisite: {master: us, zonegroups: {us: [a], eu: [b]}}\n", ""},
		"zonegroups without master":  {two + "multisite: {zonegroups: {us: [a], eu: [b]}}\n", "master"},
		"unknown master":             {two + "multisite: {master: ap, zonegroups: {us: [a], eu: [b]}}\n", "master"},
		"master of one zonegroup":    {two + "multisite: {master: us, zonegroups: {us: [a, b]}}\n", "master"},
		"zone without cluster":       {two + "multisite: {zonegroups: {us: [a, c]}}\n", "no cluster"},
		"repeated zone":              {two + "multisite: {zonegroups: {us: [a, a]}}\n", "repeated"},
		"cluster without zone":       {two + "multisite: {zonegroups: {us: [a]}}\n", "every cluster"},
		"multisite of one cluster":   {smallest + "multisite: {zonegroups: {us: [a]}}\n", "no cluster"},
		"mirror":                     {pools + "rbd_mirror: {pool: p, from: a, to: b, two_way: true}\n", ""},
		"mirror to itself":           {pools + "rbd_mirror: {pool: p, from: a, to: a}\n", "same cluster"},
		"mirror to no cluster":       {pools + "rbd_mirror: {pool: p, from: a, to: d}\n", "no cluster"},
		"mirror without pool":        {pools + "rbd_mirror: {pool: p, from: a, to: c}\n", "no RBD pool"},
		"negative OSD size":          {smallest + "  osd_gib: -1\n", "negative"},
		"too many replicas":          {smallest + "  replicas: 2\n  min_size: 1\n", "do not fit"},
		"replicas alone":             {smallest + "  replicas: 1\n", "go together"},
		"unknown key type":           {smallest + "  cephx_key_type: des\n", "unknown cephx_key_type"},
		"repeated filesystem":        {smallest + "  filesystems: [a, a]\n", "repeated"},
		"repeated pool":              {smallest + "  pools:\n    - {name: p, application: rbd}\n    - {name: p, application: rbd}\n", "repeated"},
		"unknown application":        {smallest + "  pools:\n    - {name: p, application: rdb}\n", "unknown application"},
		"pool does not fit":          {smallest + "  pools:\n    - {name: p, application: rbd, replicas: 3, min_size: 2}\n", "do not fit"},
		"contradictory timeouts":     {smallest + "s3_client:\n  timeout: 1m\n  no_timeout: true\n", "no_timeout"},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, SetupName), []byte(tc.yaml), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := LoadSetup(dir)
		if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want %q", name, err, tc.want)
		}
	}
}

func TestCephOptions(t *testing.T) {
	const smallest = "timeout: 5m\ncluster:\n  osds: 1\n  ceph_options:"
	setup, err := parseSetup([]byte(smallest + `
    client.admin:
      # Lifecycle runs by hand.
      rgw_enable_lc_threads: false
      rgw_lc_debug_interval: 2
    osd:
      osd_mclock_skip_benchmark: true
`))
	want := CephOptions{{"client.admin", "rgw_enable_lc_threads", "false"}, {"client.admin", "rgw_lc_debug_interval", "2"}, {"osd", "osd_mclock_skip_benchmark", "true"}}
	if got := setup.Cluster.CephOptions; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v", got, err)
	}
	const file = "[client.admin]\nrgw_enable_lc_threads = false\nrgw_lc_debug_interval = 2\n[osd]\nosd_mclock_skip_benchmark = true\n"
	if got := string(want.file()); got != file {
		t.Errorf("file %q, want %q", got, file)
	}
	for name, tc := range map[string]struct{ options, want string }{
		"empty":            {" {}", "want keys"},
		"no value":         {"", "value is missing"},
		"no mapping":       {" osd", "want keys"},
		"empty section":    {" {osd: {}}", "want keys"},
		"no section":       {" {osd_mclock_skip_benchmark: true}", "unknown section"},
		"unknown section":  {" {ods: {osd_mclock_skip_benchmark: true}}", "unknown section"},
		"repeated section": {" {osd: {osd_mclock_skip_benchmark: true}, osd: {osd_mclock_skip_benchmark: true}}", "repeated"},
		"unknown option":   {" {osd: {osd_mclock_skip_benchmrk: true}}", "unknown option"},
		"option no value":  {" {osd: {osd_mclock_skip_benchmark: }}", "value is missing"},
		"list as value":    {" {osd: {osd_mclock_skip_benchmark: [true]}}", "invalid value"},
		"bad bool":         {" {osd: {osd_mclock_skip_benchmark: yes}}", "invalid value"},
		"bad number":       {" {client: {rgw_lc_debug_interval: 2s}}", "invalid value"},
		"bad choice":       {" {client: {rgw_crypt_s3_kms_backend: volt}}", "invalid value"},
		"comment in value": {` {client: {rgw_crypt_vault_prefix: "/v1 # prefix"}}`, "invalid value"},
		"line in value":    {` {client: {rgw_crypt_vault_prefix: "/v1\nx = y"}}`, "invalid value"},
		"repeated":         {" {osd: {osd_mclock_skip_benchmark: true, osd_mclock_skip_benchmark: false}}", "repeated"},
	} {
		if _, err := parseSetup([]byte(smallest + tc.options + "\n")); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want %q", name, err, tc.want)
		}
	}
}

// The cases of an experiment share the timeout of the run, so a late one gets
// less than setup.yaml gives.
func TestTimeLeft(t *testing.T) {
	for name, tc := range map[string]struct {
		left    time.Duration
		limited bool
		want    time.Duration
	}{
		"no deadline":     {0, false, 15 * time.Minute},
		"distant":         {time.Hour, true, 15 * time.Minute},
		"close":           {10 * time.Minute, true, 10*time.Minute - cleanupTime},
		"only a clean-up": {time.Minute, true, time.Minute - cleanupTime},
	} {
		got := timeLeft(15*time.Minute, time.Now().Add(tc.left), tc.limited)
		if difference := tc.want - got; difference < 0 || difference > time.Second {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

// TestRepositorySetups requires a valid setup.yaml in every experiment
// directory and a timeout that leaves time for the cleanup.
func TestRepositorySetups(t *testing.T) {
	const root = "../.."
	cases, err := experiment.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		dir := filepath.Join(root, c.ID)
		setup, err := LoadSetup(dir)
		if err != nil {
			t.Error(err)
			continue
		}
		if limit, err := time.ParseDuration(c.Timeout); err != nil || time.Duration(setup.Timeout) >= limit {
			t.Errorf("%s: the timeout in %s is not below the one in %s (%v)", c.ID, SetupName, experiment.ManifestName, err)
		}
	}
}
