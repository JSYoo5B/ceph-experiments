package multisite_attr_change_on_secondary_not_synced

import "testing"

func TestParseAttributes(t *testing.T) {
	const tagging = `<Tagging xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><TagSet><Tag><Key>state</Key><Value>old</Value></Tag></TagSet></Tagging>`
	const everyone = `<Grantee><URI>http://acs.amazonaws.com/groups/global/AllUsers</URI></Grantee>`
	if got, err := parseAttributes(tagging, everyone); got != (attributes{Tag: "old", Public: true}) || err != nil {
		t.Errorf("public object: %+v, %v", got, err)
	}
	if got, err := parseAttributes(`<Tagging><TagSet></TagSet></Tagging>`, `<Grantee><ID>owner</ID></Grantee>`); got != (attributes{}) || err != nil {
		t.Errorf("private object without a tag: %+v, %v", got, err)
	}
	if _, err := parseAttributes("", everyone); err == nil {
		t.Error("accepted a missing document")
	}
}
