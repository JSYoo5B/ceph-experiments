package lifecycle_delete_marker_test

import (
	"encoding/xml"
	"fmt"
	"slices"
)

type version struct {
	Key    string
	ID     string `xml:"VersionId"`
	Latest bool   `xml:"IsLatest"`
}
type listing struct {
	XMLName   xml.Name  `xml:"ListVersionsResult"`
	Truncated bool      `xml:"IsTruncated"`
	Markers   []version `xml:"DeleteMarker"`
	Data      []version `xml:"Version"`
}

// checkInventory requires that a complete listing holds exactly markers and
// data, with their IDs and latest flags.
func checkInventory(got listing, markers, data []version) error {
	if got.Truncated || len(got.Data) != len(data) || len(got.Markers) != len(markers) {
		return fmt.Errorf("unexpected inventory: %+v", got)
	}
	for _, v := range markers {
		if !slices.Contains(got.Markers, v) {
			return fmt.Errorf("missing marker %+v in %+v", v, got)
		}
	}
	for _, v := range data {
		if !slices.Contains(got.Data, v) {
			return fmt.Errorf("missing data %+v in %+v", v, got)
		}
	}
	return nil
}
