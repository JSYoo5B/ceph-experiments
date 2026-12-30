package mon_status_json_lacks_mgr_names_test

import "testing"

var all = managers{"a", true, []string{"b", "c"}}

func TestParsePlain(t *testing.T) {
	got, err := parsePlain("  services:\n    mon: 1 daemons, quorum a (age 5m)\n    mgr: a(active, since 5m), standbys: c, b\n    osd: 1 osds\n")
	if err != nil || !got.equal(all) {
		t.Errorf("got %+v, %v", got, err)
	}
	if got, err := parsePlain("    mgr: a(active, since 5m)\n"); err == nil {
		t.Errorf("got %+v", got)
	}
}

func TestParseStructured(t *testing.T) {
	for name, c := range map[string]struct {
		parse    func(string) (structured, error)
		document string
		want     managers
		refused  bool
	}{
		"JSON with names":    {parseJSON, `{"mgrmap":{"available":true,"active_name":"a","active_since":"2026-01-01T00:00:00.0+0000","num_standbys":2,"standbys":["c","b"]}}`, all, false},
		"JSON without names": {parseJSON, `{"mgrmap":{"available":true,"num_standbys":2}}`, managers{}, false},
		"JSON without a map": {parseJSON, `{}`, managers{}, true},
		"no JSON":            {parseJSON, `x`, managers{}, true},
		"XML with names":     {parseXML, `<status><mgrmap><available>true</available><active_name>a</active_name><active_since>x</active_since><num_standbys>2</num_standbys><standbys><name>c</name><name>b</name></standbys></mgrmap></status>`, all, false},
		"XML without names":  {parseXML, `<status><mgrmap><num_standbys>2</num_standbys></mgrmap></status>`, managers{}, false},
		"XML without a map":  {parseXML, `<status></status>`, managers{}, true},
	} {
		got, err := c.parse(c.document)
		if (err != nil) != c.refused || !got.equal(c.want) || (!c.refused && got.Count != 2) {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
	}
}

func TestJudge(t *testing.T) {
	with, without := structured{all, 2}, structured{managers{}, 2}
	for name, c := range map[string]struct {
		json, xml             structured
		reproduced, wantError bool
	}{
		"no names":        {without, without, true, false},
		"all names":       {with, with, false, false},
		"names in one":    {with, without, false, true},
		"no time":         {structured{managers{"a", false, []string{"b", "c"}}, 2}, with, false, true},
		"another count":   {structured{managers{}, 0}, without, false, true},
		"another standby": {structured{managers{"a", true, []string{"b", "d"}}, 2}, with, false, true},
	} {
		symptoms, err := judge(all, map[string]structured{"json": c.json, "xml": c.xml})
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
	if _, err := judge(all, nil); err == nil {
		t.Error("no formats: no error")
	}
}
