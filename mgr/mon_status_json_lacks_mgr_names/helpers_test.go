package mon_status_json_lacks_mgr_names

import "testing"

func TestParseStatus(t *testing.T) {
	all := managers{"a", true, []string{"b", "c"}, 2}
	for name, c := range map[string]struct {
		parse    func(string) (managers, error)
		document string
		want     managers
		refused  bool
	}{
		"plain":                  {parsePlain, "  services:\n    mon: 1 daemons, quorum a (age 5m)\n    mgr: a(active, since 5m), standbys: c, b\n    osd: 1 osds\n", all, false},
		"plain without standbys": {parsePlain, "    mgr: a(active, since 5m)\n", managers{}, true},
		"JSON with names":        {parseJSON, `{"mgrmap":{"available":true,"active_name":"a","active_since":"2026-01-01T00:00:00.0+0000","num_standbys":2,"standbys":["c","b"]}}`, all, false},
		"JSON without a time":    {parseJSON, `{"mgrmap":{"active_name":"a","num_standbys":2,"standbys":["c","b"]}}`, managers{"a", false, []string{"b", "c"}, 2}, false},
		"JSON without names":     {parseJSON, `{"mgrmap":{"available":true,"num_standbys":2}}`, managers{Count: 2}, false},
		"JSON without a map":     {parseJSON, `{}`, managers{}, true},
		"no JSON":                {parseJSON, `x`, managers{}, true},
		"XML with names":         {parseXML, `<status><mgrmap><available>true</available><active_name>a</active_name><active_since>x</active_since><num_standbys>2</num_standbys><standbys><name>c</name><name>b</name></standbys></mgrmap></status>`, all, false},
		"XML without names":      {parseXML, `<status><mgrmap><num_standbys>2</num_standbys></mgrmap></status>`, managers{Count: 2}, false},
		"XML without a map":      {parseXML, `<status></status>`, managers{}, true},
	} {
		got, err := c.parse(c.document)
		if (err != nil) != c.refused || !got.equal(c.want) {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
	}
}
