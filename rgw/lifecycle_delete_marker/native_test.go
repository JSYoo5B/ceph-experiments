package lifecycle_delete_marker_test

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/override"
)

func TestRGWLifecycleDeleteMarker(t *testing.T) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
	defer cancel()
	cluster, _ := harness.NewSingleImageCluster(t, ceph.Run, image, ceph.WithClusterConfig(ceph.ClusterConfig{}.WithOSDCount(1)))
	for _, setting := range []ceph.ConfigSetting{
		{Section: "client.admin", Name: "rgw_enable_lc_threads", Value: "false"},
		{Section: "client.admin", Name: "rgw_lc_debug_interval", Value: "2"},
	} {
		if _, err := override.SetConfig(ctx, cluster, setting); err != nil {
			t.Fatal(err)
		}
	}
	const bucket = "lc-marker-inventory"
	gateway, client := harness.RGWVersionBuckets(t, ctx, cluster, bucket)
	req := func(method, suffix, data string, status int) ([]byte, http.Header) {
		t.Helper()
		r := harness.S3Do(t, ctx, client, "s3", method, "/"+bucket+suffix, []byte(data), nil)
		harness.S3Require(t, r, status)
		return r.Body, r.Headers
	}
	harness.RGWSetVersioning(t, ctx, client, bucket, "Enabled")
	versionOf := func(method, key, data string, latest bool) version {
		t.Helper()
		status := http.StatusOK
		if method == http.MethodDelete {
			status = http.StatusNoContent
		}
		_, h := req(method, "/"+key, data, status)
		id := h.Get("X-Amz-Version-Id")
		if id == "" || id == "null" {
			t.Fatalf("%s %s returned no version ID", method, key)
		}
		if method == http.MethodDelete && h.Get("X-Amz-Delete-Marker") != "true" {
			t.Fatalf("DELETE %s did not create a marker", key)
		}
		return version{key, id, latest}
	}
	eligible := versionOf(http.MethodDelete, "marker/alone", "", true)
	held := versionOf(http.MethodPut, "marker/held", "underlying data", false)
	ineligible := versionOf(http.MethodDelete, "marker/held", "", true)
	old := versionOf(http.MethodPut, "witness", "old data", false)
	current := versionOf(http.MethodPut, "witness", "current data", true)
	inventory := func(markers, data []version) {
		t.Helper()
		raw, _ := req(http.MethodGet, "?versions", "", http.StatusOK)
		var got listing
		if err := xml.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if err := checkInventory(got, markers, data); err != nil {
			t.Fatal(err)
		}
	}
	inventory([]version{eligible, ineligible}, []version{held, old, current})
	const rules = `<LifecycleConfiguration>
 <Rule><ID>markers</ID><Prefix>marker/</Prefix><Status>Enabled</Status><Expiration><ExpiredObjectDeleteMarker>true</ExpiredObjectDeleteMarker></Expiration></Rule>
 <Rule><ID>witness</ID><Prefix>witness</Prefix><Status>Enabled</Status><NoncurrentVersionExpiration><NoncurrentDays>1</NoncurrentDays></NoncurrentVersionExpiration></Rule>
 </LifecycleConfiguration>`
	req(http.MethodPut, "?lifecycle", rules, http.StatusOK)
	// Two debug days ensure the witness's noncurrent version has aged a full day.
	time.Sleep(4 * time.Second)
	if _, err := gateway.Admin(ctx, "lc", "process", "--bucket", bucket); err != nil {
		t.Fatal(err)
	}
	inventory([]version{ineligible}, []version{held, current})
	experiment.Observe(t, "delete marker without other versions", "removed")
	experiment.Observe(t, "delete marker above a data version", "kept")
}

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

func TestInventory(t *testing.T) {
	marker := version{"held", "marker", true}
	held := version{"held", "data", false}
	current := version{"witness", "new", true}
	markers, data := []version{marker}, []version{held, current}
	if err := checkInventory(listing{Markers: markers, Data: []version{current, held}}, markers, data); err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]listing{
		"truncated":            {Truncated: true, Markers: markers, Data: data},
		"lost marker":          {Data: data},
		"eligible remains":     {Markers: []version{marker, {"alone", "extra", true}}, Data: data},
		"lost underlying data": {Markers: markers, Data: []version{current}},
		"old witness remains":  {Markers: markers, Data: []version{held, current, {"witness", "old", false}}},
		"wrong latest":         {Markers: markers, Data: []version{held, {"witness", "new", false}}},
		"wrong id":             {Markers: markers, Data: []version{held, {"witness", "old", true}}},
	} {
		if checkInventory(got, markers, data) == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
