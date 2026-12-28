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
	const smallest = "timeout: 5m\ncluster:\n  osds: 1\n"
	for name, tc := range map[string]struct{ yaml, want string }{
		"smallest": {smallest, ""},
		"everything": {`timeout: 5m
clusters: 2
cluster:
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
		"negative clusters":          {smallest + "clusters: -1\n", "negative"},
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
