package multisite_attr_change_on_secondary_not_synced

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-attributes"

// zones has a client for the gateway of each zone.
type zones map[string]harness.S3Client

func connectZones(lab *harness.Lab) zones {
	lab.T.Helper()
	return zones{"first": lab.S3Client(lab.Zone("first").Gateway), "second": lab.S3Client(lab.Zone("second").Gateway)}
}

// attributes are the value of the tag "state" of an object and whether everyone may read it.
type attributes struct {
	Tag    string
	Public bool
}

func (a attributes) acl() string {
	if a.Public {
		return "public-read"
	}
	return "private"
}

// createBucket creates the bucket in the first zone and waits until the second one has it.
func createBucket(lab *harness.Lab, z zones) {
	lab.T.Helper()
	z.must(lab, "first", http.MethodPut, "/"+bucket, "", nil)
	waitFor(lab, "the second zone has the bucket", func(ctx context.Context) (bool, error) {
		code, _, err := z.do(ctx, "second", http.MethodHead, "/"+bucket, "", nil)
		return code == http.StatusOK, err
	})
}

func store(lab *harness.Lab, z zones, zone, key string, a attributes) {
	lab.T.Helper()
	z.must(lab, zone, http.MethodPut, "/"+bucket+"/"+key, "data", http.Header{"X-Amz-Acl": {a.acl()}, "X-Amz-Tagging": {"state=" + a.Tag}})
}

// change gives an object the attributes without storing it again.
func change(lab *harness.Lab, z zones, zone, key string, a attributes) {
	lab.T.Helper()
	tags := "<Tagging><TagSet><Tag><Key>state</Key><Value>" + a.Tag + "</Value></Tag></TagSet></Tagging>"
	z.must(lab, zone, http.MethodPut, "/"+bucket+"/"+key+"?tagging", tags, nil)
	z.must(lab, zone, http.MethodPut, "/"+bucket+"/"+key+"?acl", "", http.Header{"X-Amz-Acl": {a.acl()}})
}

// waitForAttributes waits until the zone has the object with the attributes.
func waitForAttributes(lab *harness.Lab, z zones, zone, key string, want attributes) {
	lab.T.Helper()
	waitFor(lab, fmt.Sprintf("%s has %+v in the zone %s", key, want, zone), func(ctx context.Context) (bool, error) {
		got, err := z.read(ctx, zone, key)
		return got == want, err
	})
}

// readWithin waits for at most bound until the object has the attributes, and returns those
// that it has then.
func readWithin(lab *harness.Lab, z zones, bound time.Duration, zone, key string, want attributes) attributes {
	lab.T.Helper()
	_, _ = harness.Poll(lab.Ctx, bound, 30*time.Second, time.Second, func(ctx context.Context) (attributes, bool, error) {
		got, err := z.read(ctx, zone, key)
		return got, err == nil && got == want, nil
	})
	got, err := z.read(lab.Ctx, zone, key)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("%s in the zone %s: %+v", key, zone, got)
	return got
}

func requireAttributes(lab *harness.Lab, z zones, zone, key string, want attributes) {
	lab.T.Helper()
	got, err := z.read(lab.Ctx, zone, key)
	if err != nil || got != want {
		lab.T.Fatalf("condition not established: %s has %+v in the zone %s, want %+v: %v", key, got, zone, want, err)
	}
}

// read returns the attributes of an object in a zone. They are empty if the zone does not
// have it.
func (z zones) read(ctx context.Context, zone, key string) (attributes, error) {
	var documents [2]string
	for i, name := range []string{"tagging", "acl"} {
		code, body, err := z.do(ctx, zone, http.MethodGet, "/"+bucket+"/"+key+"?"+name, "", nil)
		switch {
		case err != nil:
			return attributes{}, err
		case code == http.StatusNotFound:
			return attributes{}, nil
		case code != http.StatusOK:
			return attributes{}, fmt.Errorf("the %s of %s in the zone %s: status %d %s", name, key, zone, code, harness.S3ErrorCode(body))
		}
		documents[i] = string(body)
	}
	return parseAttributes(documents[0], documents[1])
}

// parseAttributes reads the documents that S3 returns for the tags and the access control
// list.
func parseAttributes(tagging, acl string) (attributes, error) {
	var tags struct {
		Value string `xml:"TagSet>Tag>Value"`
	}
	if err := xml.Unmarshal([]byte(tagging), &tags); err != nil {
		return attributes{}, err
	}
	return attributes{Tag: tags.Value, Public: strings.Contains(acl, "http://acs.amazonaws.com/groups/global/AllUsers")}, nil
}

// waitFor waits up to five minutes until done reports true. A request that fails counts as
// not ready.
func waitFor(lab *harness.Lab, what string, done func(context.Context) (bool, error)) {
	lab.T.Helper()
	var last error
	_, err := harness.Poll(lab.Ctx, 5*time.Minute, time.Minute, time.Second, func(ctx context.Context) (bool, bool, error) {
		ok, err := done(ctx)
		last = err
		return ok, ok && err == nil, nil
	})
	if err != nil {
		lab.T.Fatalf("control not established: %s: %v (last request: %v)", what, err, last)
	}
}

// do sends a request to a zone. It does not end the test, so a wait can use it.
func (z zones) do(ctx context.Context, zone, method, path, body string, headers http.Header) (int, []byte, error) {
	client := z[zone]
	request, err := http.NewRequestWithContext(ctx, method, client.Endpoint+path, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	maps.Copy(request.Header, headers)
	harness.S3Sign(request, client, []byte(body), time.Now().UTC(), "s3")
	response, err := client.HTTP.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	got, err := io.ReadAll(response.Body)
	return response.StatusCode, got, err
}

// must sends a request that has to succeed with the status 200.
func (z zones) must(lab *harness.Lab, zone, method, path, body string, headers http.Header) {
	lab.T.Helper()
	if code, got, err := z.do(lab.Ctx, zone, method, path, body, headers); err != nil || code != http.StatusOK {
		lab.T.Fatalf("%s %s in the zone %s: status %d %s, %v", method, path, zone, code, harness.S3ErrorCode(got), err)
	}
}
