package rgw_sync_policy_translation_test

import (
	"fmt"
	"testing"
)

type replica struct {
	class            string
	missing, changed bool
}

type observation struct {
	blue, red, fallback, afterBlue, afterRed replica
	excluded                                 []string
}

func judge(o observation) ([]string, error) {
	var symptoms []string
	for _, sample := range []struct {
		name string
		r    replica
		want string
	}{
		{"blue", o.blue, "STANDARD_IA"}, {"red", o.red, "STANDARD_IA"},
		{"fallback", o.fallback, "STANDARD"}, {"blue after removal", o.afterBlue, "STANDARD_IA"}, {"red after removal", o.afterRed, "STANDARD_IA"},
	} {
		r := sample.r
		if r.missing {
			if r.class != "" || r.changed || sample.name == "blue" {
				return nil, fmt.Errorf("invalid or missing control: %s", sample.name)
			}
			if sample.name != "red after removal" || !o.red.missing {
				symptoms = append(symptoms, sample.name+" missing")
			}
			continue
		}
		if r.class != "STANDARD" && r.class != "STANDARD_IA" {
			return nil, fmt.Errorf("unknown class for %s", sample.name)
		}
		if r.changed {
			if sample.name == "blue" || sample.name == "red" || sample.name == "fallback" {
				return nil, fmt.Errorf("wrong initial bytes for %s", sample.name)
			}
			symptoms = append(symptoms, sample.name+" changed bytes")
		}
		if r.class != sample.want {
			symptoms = append(symptoms, fmt.Sprintf("%s has %s, want %s", sample.name, r.class, sample.want))
		}
	}
	for _, path := range o.excluded {
		symptoms = append(symptoms, "unexpected replica "+path)
	}
	return symptoms, nil
}

func TestJudge(t *testing.T) {
	ia := replica{class: "STANDARD_IA"}
	standard := replica{class: "STANDARD"}
	missing := replica{missing: true}
	for _, tc := range []struct {
		name    string
		change  func(*observation)
		count   int
		invalid bool
	}{
		{"both selected", func(o *observation) {}, 0, false},
		{"low pipe alone wins", func(o *observation) { o.blue, o.afterBlue = standard, standard; o.red, o.afterRed = missing, missing }, 3, false},
		{"red absent", func(o *observation) { o.red, o.afterRed = missing, missing }, 1, false},
		{"wrong red class", func(o *observation) { o.red = standard }, 1, false},
		{"excluded", func(o *observation) { o.excluded = []string{"/published/green"} }, 1, false},
		{"fallback missing", func(o *observation) { o.fallback = missing }, 1, false},
		{"fallback wrong class", func(o *observation) { o.fallback = ia }, 1, false},
		{"blue disappears", func(o *observation) { o.afterBlue = missing }, 1, false},
		{"red changes", func(o *observation) { o.afterRed.changed = true }, 1, false},
		{"no positive control", func(o *observation) { o.blue = missing }, 0, true},
		{"no listing", func(o *observation) { o.red = replica{} }, 0, true},
		{"inconsistent absence", func(o *observation) { o.red.missing = true }, 0, true},
		{"wrong initial bytes", func(o *observation) { o.blue.changed = true }, 0, true},
		{"missing final evidence", func(o *observation) { o.afterBlue = replica{} }, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := observation{blue: ia, red: ia, fallback: standard, afterBlue: ia, afterRed: ia}
			tc.change(&o)
			symptoms, err := judge(o)
			if (err != nil) != tc.invalid || len(symptoms) != tc.count {
				t.Fatalf("symptoms %v, error %v; want %d symptoms, invalid %t", symptoms, err, tc.count, tc.invalid)
			}
		})
	}
}
