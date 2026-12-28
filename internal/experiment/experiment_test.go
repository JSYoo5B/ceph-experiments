package experiment

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseResults(t *testing.T) {
	log := "=== RUN\n    x_test.go:1: " + resultLine("a/one", "img", Reproduced, []string{"result=NOT_REPRODUCED "}) +
		"\n    x_test.go:2: " + resultLine("a/two", "img", NotReproduced, nil) + "\nPASS\n"
	got, err := ParseResults(log)
	want := map[string]Result{"a/one": Reproduced, "a/two": NotReproduced}
	if err != nil || !maps.Equal(got, want) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := ParseResults(log + resultLine("a/one", "img", NotReproduced, nil) + "\n"); err == nil {
		t.Fatal("accepted contradictory results")
	}
}

func TestCheck(t *testing.T) {
	run := Run{Want: map[string]Result{"a": Reproduced, "b": NotReproduced}}
	for name, tc := range map[string]struct {
		results map[string]Result
		reasons int
	}{
		"met":        {map[string]Result{"a": Reproduced, "b": NotReproduced}, 0},
		"undeclared": {map[string]Result{"a": Reproduced, "b": NotReproduced, "c": Reproduced}, 0},
		"mismatch":   {map[string]Result{"a": NotReproduced, "b": NotReproduced}, 1},
		"none":       {nil, 2},
	} {
		if got := run.Check(tc.results); len(got) != tc.reasons {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestLoadValidates(t *testing.T) {
	const affected = `{"role":"affected","image":"i1","want":{"a":"REPRODUCED"}}`
	const fixed = `{"role":"fixed","image":"i2","want":{"a":"NOT_REPRODUCED"}}`
	const noBefore = `"unavailable":{"before":"in every release"}`
	for name, tc := range map[string]struct{ json, want string }{
		"comparison":           {`{"timeout":"20m","runs":[` + affected + `,` + fixed + `],` + noBefore + `}`, ""},
		"observe":              {`{"timeout":"20m","runs":[{"role":"observe","image":"i1"}]}`, ""},
		"missing role":         {`{"timeout":"20m","runs":[` + affected + `],` + noBefore + `}`, "role fixed has neither"},
		"unavailable with run": {`{"timeout":"20m","runs":[` + affected + `,` + fixed + `],"unavailable":{"before":"x","fixed":"x"}}`, "also unavailable"},
		"repeated image":       {`{"timeout":"20m","runs":[` + affected + `,` + affected + `]}`, "repeated"},
		"no reproduction":      {`{"timeout":"20m","runs":[{"role":"affected","image":"i","want":{"a":"NOT_REPRODUCED"}}]}`, "reproduces nothing"},
		"no want":              {`{"timeout":"20m","runs":[{"role":"fixed","image":"i"}]}`, "no want"},
		"mixed observe":        {`{"timeout":"20m","runs":[` + affected + `,{"role":"observe","image":"i2"}]}`, "does not mix"},
		"unknown field":        {`{"timeout":"20m","run":[]}`, "unknown field"},
		"bad timeout":          {`{"timeout":"soon","runs":[` + affected + `]}`, "positive duration"},
		"trailing data":        {`{"timeout":"20m","runs":[{"role":"observe","image":"i1"}]} {}`, "data after"},
	} {
		path := filepath.Join(t.TempDir(), "versions.json")
		if err := os.WriteFile(path, []byte(tc.json), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Load(path)
		if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want %q", name, err, tc.want)
		}
	}
}

// TestRepositoryExperiments requires a manual and a valid manifest in every
// experiment directory.
func TestRepositoryExperiments(t *testing.T) {
	var dirs []string
	for _, service := range []string{"cephfs", "mgr", "mon", "rbd", "rgw"} {
		found, err := filepath.Glob("../../" + service + "/*")
		if err != nil || len(found) == 0 {
			t.Fatalf("%s: %v, %v", service, found, err)
		}
		dirs = append(dirs, found...)
	}
	for _, dir := range dirs {
		if _, err := Load(filepath.Join(dir, "versions.json")); err != nil {
			t.Error(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "README.md")); err != nil {
			t.Error(err)
		}
	}
}
