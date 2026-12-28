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
	for name, tc := range map[string]struct{ json, want string }{
		"smallest": {`{"timeout":"5m","cluster":{"osds":1}}`, ""},
		"everything": {`{"timeout":"5m","clusters":2,"cluster":{"mons":3,"osds":3,"replicas":3,"min_size":2,"cephx_key_type":"aes","startup_timeout":"5m",
			"filesystems":["a","b"],"pools":[{"name":"p","application":"rbd","pgs":2,"replicas":3,"min_size":2}]},
			"gateway":{"tls":true,"no_user":true},"s3_client":{"timeout":"2m","new_connections":true}}`, ""},
		"unknown key":            {`{"timeout":"5m","cluster":{"osds":1,"osd":2}}`, "unknown field"},
		"unknown top-level key":  {`{"timeout":"5m","cluster":{"osds":1},"gatway":{}}`, "unknown field"},
		"trailing data":          {`{"timeout":"5m","cluster":{"osds":1}} {}`, "data after"},
		"no timeout":             {`{"cluster":{"osds":1}}`, "no timeout"},
		"bad timeout":            {`{"timeout":"soon","cluster":{"osds":1}}`, "invalid duration"},
		"negative timeout":       {`{"timeout":"-5m","cluster":{"osds":1}}`, "not positive"},
		"number as timeout":      {`{"timeout":5,"cluster":{"osds":1}}`, "cannot unmarshal"},
		"no OSD":                 {`{"timeout":"5m","cluster":{}}`, "needs an OSD"},
		"negative clusters":      {`{"timeout":"5m","clusters":-1,"cluster":{"osds":1}}`, "negative"},
		"too many replicas":      {`{"timeout":"5m","cluster":{"osds":1,"replicas":2,"min_size":1}}`, "do not fit"},
		"replicas alone":         {`{"timeout":"5m","cluster":{"osds":1,"replicas":1}}`, "go together"},
		"unknown key type":       {`{"timeout":"5m","cluster":{"osds":1,"cephx_key_type":"des"}}`, "unknown cephx_key_type"},
		"repeated filesystem":    {`{"timeout":"5m","cluster":{"osds":1,"filesystems":["a","a"]}}`, "repeated"},
		"repeated pool":          {`{"timeout":"5m","cluster":{"osds":1,"pools":[{"name":"p","application":"rbd"},{"name":"p","application":"rbd"}]}}`, "repeated"},
		"unknown application":    {`{"timeout":"5m","cluster":{"osds":1,"pools":[{"name":"p","application":"rdb"}]}}`, "unknown application"},
		"pool does not fit":      {`{"timeout":"5m","cluster":{"osds":1,"pools":[{"name":"p","application":"rbd","replicas":3,"min_size":2}]}}`, "do not fit"},
		"contradictory timeouts": {`{"timeout":"5m","cluster":{"osds":1},"s3_client":{"timeout":"1m","no_timeout":true}}`, "no_timeout"},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, SetupName), []byte(tc.json), 0o600); err != nil {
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
		if !callsStart(t, dir) {
			continue
		}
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

// callsStart reports whether the experiment in dir creates its fixture with
// Start, which needs a setup.json. The others still build it in Go.
func callsStart(t *testing.T, dir string) bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(source), "harness.Start(") {
			return true
		}
	}
	return false
}
