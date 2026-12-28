package experiment

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestParseFindings(t *testing.T) {
	one := Finding{Defect: "one", Result: Reproduced, Image: "img", Symptoms: []string{"line\nbreak " + linePrefix + "<x>"}}
	two := Finding{Defect: "two", Variant: "host", Result: NotReproduced, Image: "img"}
	log := "=== RUN\n    x_test.go:2: " + two.line() + "\n    x_test.go:1: " + one.line() + "\nPASS\n"
	got, err := ParseFindings(log)
	if want := []Finding{one, two}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v", got, err)
	}
	one.Result = NotReproduced
	if _, err := ParseFindings(log + one.line() + "\n"); err == nil {
		t.Error("accepted contradictory results")
	}
	if _, err := ParseFindings(linePrefix + "{\n"); err == nil {
		t.Error("accepted a broken result line")
	}
}

func testCase() Case {
	return Case{"rgw/x", Manifest{Variants: []string{"bridge", "host"}, Defects: []Defect{
		{Name: "a", Refs: []Ref{{Tracker: 1}, {Tracker: 2, Relation: "backport", Release: "squid"}},
			Versions: map[string]Status{"19.2.10": Fixed, "19.2.9": Affected}},
		{Name: "b", Refs: []Ref{{Tracker: 2}}, Optional: "depends on timing", Versions: map[string]Status{"19.2.9": Before}},
	}}}
}

func TestCheck(t *testing.T) {
	finding := func(defect, variant string, result Result) Finding {
		return Finding{Defect: defect, Variant: variant, Result: result}
	}
	bridge, host := finding("a", "bridge", Reproduced), finding("a", "host", Reproduced)
	for name, tc := range map[string]struct {
		version  string
		findings []Finding
		reasons  int
	}{
		"met":                {"19.2.9", []Finding{bridge, host, finding("b", "host", NotReproduced)}, 0},
		"optional missing":   {"19.2.9", []Finding{bridge, host}, 0},
		"optional wrong":     {"19.2.9", []Finding{bridge, host, finding("b", "host", Reproduced)}, 1},
		"variant missing":    {"19.2.9", []Finding{bridge}, 1},
		"wrong":              {"19.2.10", []Finding{bridge, host}, 2},
		"none":               {"19.2.9", nil, 2},
		"unknown version":    {"20.2.0", []Finding{bridge}, 0},
		"undeclared defect":  {"20.2.0", []Finding{finding("c", "host", Reproduced)}, 1},
		"undeclared variant": {"20.2.0", []Finding{finding("a", "", Reproduced)}, 1},
	} {
		if got := testCase().Check(tc.version, tc.findings); len(got) != tc.reasons {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// TestRows selects by every indexed field.
func TestRows(t *testing.T) {
	for name, tc := range map[string]struct {
		filter Filter
		want   string
	}{
		"all in version order":  {Filter{}, "a@19.2.9 a@19.2.10 b@19.2.9"},
		"name":                  {Filter{Names: []string{"rgw/x"}}, "a@19.2.9 a@19.2.10 b@19.2.9"},
		"other name":            {Filter{Names: []string{"rgw/y"}}, ""},
		"service":               {Filter{Service: "rgw"}, "a@19.2.9 a@19.2.10 b@19.2.9"},
		"service prefix":        {Filter{Service: "rg"}, ""},
		"tracker":               {Filter{Tracker: 1}, "a@19.2.9 a@19.2.10"},
		"tracker of two":        {Filter{Tracker: 2}, "a@19.2.9 a@19.2.10 b@19.2.9"},
		"version":               {Filter{Version: "19.2.9"}, "a@19.2.9 b@19.2.9"},
		"status":                {Filter{Status: Fixed}, "a@19.2.10"},
		"version and status":    {Filter{Version: "19.2.9", Status: Before}, "b@19.2.9"},
		"tracker and no status": {Filter{Tracker: 1, Status: Before}, ""},
	} {
		var got []string
		for _, r := range testCase().Rows(tc.filter) {
			got = append(got, r.Defect+"@"+r.Version)
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s: %v, want %s", name, got, tc.want)
		}
	}
}

func TestLoadValidates(t *testing.T) {
	manifest := func(rest string) string { return `{"title":"t","timeout":"20m",` + rest + `}` }
	const ref = `"refs":[{"tracker":1}]`
	const compared = `"versions":{"19.2.0":"affected","19.2.1":"fixed"},"unavailable":{"before":"in every release"}`
	defect := func(fields string) string { return manifest(`"defects":[{` + fields + `}]`) }
	for name, tc := range map[string]struct{ json, want string }{
		"comparison":           {defect(ref + "," + compared), ""},
		"untracked":            {defect(`"untracked":"none known",` + compared), ""},
		"only its origin":      {defect(`"refs":[{"tracker":1,"relation":"introduced-by"}],"untracked":"none known",` + compared), ""},
		"origin unexplained":   {defect(`"refs":[{"tracker":1,"relation":"introduced-by"}],` + compared), "either a ref"},
		"reported untracked":   {defect(ref + `,"untracked":"none known",` + compared), "either a ref"},
		"observe":              {manifest(`"observe":["19.2.0"]`), ""},
		"no reference":         {defect(compared), "either a ref"},
		"no versions":          {manifest(`"variants":["host"]`), "either defects or observe"},
		"mixed observe":        {manifest(`"observe":["19.2.0"],"defects":[{` + ref + "," + compared + `}]`), "either defects or observe"},
		"missing status":       {defect(ref + `,"versions":{"19.2.0":"affected"},"unavailable":{"before":"x"}`), "status fixed has neither"},
		"unavailable with run": {defect(ref + `,"versions":{"19.2.0":"affected","19.2.1":"fixed"},"unavailable":{"before":"x","fixed":"x"}`), "also unavailable"},
		"image as version":     {defect(ref + `,"versions":{"v19.2.0":"affected"}`), "malformed version"},
		"unknown status":       {defect(ref + `,"versions":{"19.2.0":"broken"}`), "unknown status"},
		"unnamed among two":    {manifest(`"defects":[{` + ref + "," + compared + `},{"name":"b","title":"b",` + ref + "," + compared + `}]`), "needs a name"},
		"repeated tracker":     {defect(`"refs":[{"tracker":1},{"tracker":1}],` + compared), "repeated"},
		"backport of nothing":  {defect(`"refs":[{"tracker":1,"relation":"backport"}],` + compared), "needs its release"},
		"unknown field":        {manifest(`"runs":[]`), "unknown field"},
		"bad timeout":          {`{"title":"t","timeout":"soon","observe":["19.2.0"]}`, "positive duration"},
		"trailing data":        {manifest(`"observe":["19.2.0"]`) + ` {}`, "data after"},
	} {
		path := filepath.Join(t.TempDir(), ManifestName)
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
// experiment directory, and records that fit the manifest.
func TestRepositoryExperiments(t *testing.T) {
	const root = "../.."
	cases, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		records, err := LoadRecords(filepath.Join(root, c.ID, RecordsName))
		if err != nil {
			t.Error(err)
		}
		// Without a version, Check only looks for undeclared findings.
		for _, r := range records {
			for _, reason := range c.Check("", r.Findings) {
				t.Errorf("%s of %s: %s", RecordsName, r.Time, reason)
			}
		}
	}
	for _, service := range []string{"cephfs", "mgr", "mon", "rbd", "rgw"} {
		dirs, err := filepath.Glob(filepath.Join(root, service, "*"))
		if err != nil || len(dirs) == 0 {
			t.Fatalf("%s: %v, %v", service, dirs, err)
		}
		for _, dir := range dirs {
			for _, file := range []string{ManifestName, "README.md"} {
				if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
					t.Error(err)
				}
			}
		}
	}
}

// TestManuals requires the sections that CONTRIBUTING.md describes.
func TestManuals(t *testing.T) {
	const root = "../.."
	cases, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		manual, err := os.ReadFile(filepath.Join(root, c.ID, "README.md"))
		if err != nil {
			t.Error(err)
			continue
		}
		var got []string
		for _, line := range strings.Split(string(manual), "\n") {
			if strings.HasPrefix(line, "## ") {
				got = append(got, line[3:])
			}
		}
		want := []string{"Defect", "Procedure", "Result", "Not covered"}
		if c.Kind() == KindObservation {
			want[0] = "Behavior"
		}
		if !slices.Equal(got, want) && !slices.Equal(got, want[:3]) {
			t.Errorf("%s: sections %q, want %q with the last one optional", c.ID, got, want)
		}
		if !strings.Contains(string(manual), "go run ./cmd/experiment run "+c.ID) {
			t.Errorf("%s: the manual does not say how to run it", c.ID)
		}
	}
}

func TestRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), RecordsName)
	if records, err := LoadRecords(path); err != nil || records != nil {
		t.Fatalf("no file: %v, %v", records, err)
	}
	want := []Record{
		{Time: "2026-01-02T03:04:05Z", Version: "19.2.0", Findings: []Finding{{Result: Reproduced, Symptoms: []string{"a\nb"}}}},
		{Time: "2026-01-03T03:04:05Z", Image: "local", Observations: []Observation{{"key", "kept"}}},
	}
	for _, r := range want {
		if err := r.Append(path); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := LoadRecords(path); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v", got, err)
	}
	log := "    x_test.go:1: " + want[1].Observations[0].line() + "\nPASS\n"
	if got, err := ParseObservations(log); err != nil || !reflect.DeepEqual(got, want[1].Observations) {
		t.Fatalf("got %v, %v", got, err)
	}
}
