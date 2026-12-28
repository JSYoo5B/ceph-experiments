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

func TestParseCephConf(t *testing.T) {
	got, err := parseCephConf("# Lifecycle runs by hand.\n[client.admin]\nrgw_enable_lc_threads = false\n\n[osd]\nosd_mclock_skip_benchmark=true\n")
	want := []ConfOption{{"client.admin", "rgw_enable_lc_threads", "false"}, {"osd", "osd_mclock_skip_benchmark", "true"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v", got, err)
	}
	for name, tc := range map[string]struct{ conf, want string }{
		"empty":           {"# nothing\n", "no options"},
		"unknown option":  {"[osd]\nosd_mclock_skip_benchmrk = true\n", "unknown option"},
		"unknown section": {"[ods]\nosd_mclock_skip_benchmark = true\n", "unknown section"},
		"open section":    {"[osd\nosd_mclock_skip_benchmark = true\n", "unknown section"},
		"no section":      {"osd_mclock_skip_benchmark = true\n", "outside a section"},
		"no value":        {"[osd]\nosd_mclock_skip_benchmark\n", "want name = value"},
		"bad bool":        {"[osd]\nosd_mclock_skip_benchmark = yes\n", "invalid value"},
		"bad number":      {"[client]\nrgw_lc_debug_interval = 2s\n", "invalid value"},
		"bad choice":      {"[client]\nrgw_crypt_s3_kms_backend = volt\n", "invalid value"},
		"comment behind":  {"[client]\nrgw_crypt_vault_prefix = /v1 # prefix\n", "invalid value"},
		"repeated":        {"[osd]\nosd_mclock_skip_benchmark = true\nosd_mclock_skip_benchmark = false\n", "repeated"},
	} {
		if _, err := parseCephConf(tc.conf); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want %q", name, err, tc.want)
		}
	}
}

// TestRepositorySetups requires valid fixture files in every experiment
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
		if _, err := LoadCephConf(dir); err != nil {
			t.Error(err)
		}
		if limit, err := time.ParseDuration(c.Timeout); err != nil || time.Duration(setup.Timeout) >= limit {
			t.Errorf("%s: the timeout in %s is not below the one in %s (%v)", c.ID, SetupName, experiment.ManifestName, err)
		}
	}
}
