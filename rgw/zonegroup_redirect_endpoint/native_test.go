package zonegroup_redirect_endpoint_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
)

const (
	// The two zonegroups, each with one zone on its own cluster. The first
	// is the master zonegroup of the realm.
	firstGroup, firstZone   = "us", "a"
	secondGroup, secondZone = "eu", "b"
	redirectKey             = "object"
	absentBucket            = "tc-redirect-absent"
)

// TestMultiClusterRGWZonegroupRedirectEndpoint reports whether a gateway
// that receives a request for a bucket of another zonegroup redirects the
// client back to its own zonegroup's endpoint.
func TestMultiClusterRGWZonegroupRedirectEndpoint(t *testing.T) {
	// Given a realm of two zonegroups that advertise distinct endpoints, each
	// with a bucket of its own. Both gateways know the owner of both buckets
	// and redirect no request for a bucket that does not exist.
	lab := harness.Start(t)
	c := newRedirectCase(t, lab)
	us, eu := c.advertised()
	c.waitUser(us, eu)
	buckets := []ownedBucket{{"tc-redirect-us", us, eu}, {"tc-redirect-eu", eu, us}}
	c.createBuckets(buckets)
	c.waitLocations(buckets)
	c.requireAbsentNotRedirected(us, eu)

	// When each gateway is asked for an object and a listing of the other
	// zonegroup's bucket.
	redirects := c.askReceivers(buckets)

	// Then an affected gateway redirects the client to its own endpoint, and
	// the others to the endpoint of the bucket's zonegroup.
	lab.Report(judgeRedirects(redirects))
}

// redirectCase is the realm with one S3 client per zonegroup. The clients
// do not follow redirects.
type redirectCase struct {
	t       *testing.T
	ctx     context.Context
	realm   *multisite.Fixture
	clients map[string]harness.S3Client
}

// ownedBucket is a bucket of the zonegroup owner, which the gateway of the
// zonegroup receiver is asked for.
type ownedBucket struct {
	name            string
	owner, receiver site
}

func newRedirectCase(t *testing.T, lab *harness.Lab) *redirectCase {
	t.Helper()
	realm := lab.StartRealm(multisite.WithTopologyConfig(multisite.TopologyConfig{
		MasterZonegroup: firstGroup,
		Zonegroups: []multisite.ZonegroupConfig{
			{Name: firstGroup, Zones: []multisite.ZoneConfig{{Name: firstZone, Cluster: lab.Sites[0].Cluster}}},
			{Name: secondGroup, Zones: []multisite.ZoneConfig{{Name: secondZone, Cluster: lab.Sites[1].Cluster}}},
		},
	}))
	zones := realm.Zones()
	if len(zones) != 2 || zones[0].Name != firstZone || zones[0].Zonegroup != firstGroup || zones[1].Name != secondZone || zones[1].Zonegroup != secondGroup {
		t.Fatalf("unavailable prerequisite: zones %+v", zones)
	}
	c := &redirectCase{t: t, ctx: lab.Ctx, realm: realm, clients: map[string]harness.S3Client{}}
	for _, zone := range zones {
		client := lab.S3Client(zone.Gateway)
		client.HTTP.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		c.clients[zone.Zonegroup] = client
	}
	return c
}

// advertised requires one committed period in every zone, in which the two
// zonegroups advertise distinct endpoints, and returns the zonegroups.
func (c *redirectCase) advertised() (first, second site) {
	c.t.Helper()
	var periods []periodView
	for _, zone := range c.realm.Zones() {
		report, err := c.realm.ZoneAdmin(c.ctx, zone.Name, "period", "get")
		if err != nil {
			c.t.Fatalf("zone %s: period get: %v", zone.Name, err)
		}
		period, err := parsePeriod(report)
		if err != nil {
			c.t.Fatalf("zone %s: %v", zone.Name, err)
		}
		c.t.Logf("RGW_REDIRECT period zone=%s id=%s epoch=%d zonegroups=%+v", zone.Name, period.ID, period.Epoch, period.Zonegroups)
		periods = append(periods, period)
	}
	first, second, err := advertisedSites(periods, firstGroup, secondGroup)
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Logf("RGW_REDIRECT advertised %s=%s %s=%s", first.Name, first.Endpoint, second.Name, second.Endpoint)
	return first, second
}

// waitUser waits until both gateways accept the user's key. The user is
// created in the master zonegroup and reaches the other one through metadata
// sync.
func (c *redirectCase) waitUser(groups ...site) {
	c.t.Helper()
	for _, group := range groups {
		seen, err := harness.Poll(c.ctx, 5*time.Minute, 20*time.Second, time.Second, func(probe context.Context) (string, bool, error) {
			response, body, err := c.do(probe, group.Name, http.MethodGet, "/", nil)
			if err != nil {
				return err.Error(), false, nil
			}
			return harness.S3ErrorCode(body), response.StatusCode == http.StatusOK, nil
		})
		c.t.Logf("RGW_REDIRECT user zonegroup=%s reads=%d after=%s", group.Name, seen.Attempts, seen.Elapsed.Round(time.Millisecond))
		if err != nil {
			c.t.Fatalf("condition not established: the zonegroup %s does not accept the user's key (last answer %q): %v", group.Name, seen.Value, err)
		}
	}
}

// createBuckets creates each bucket with one object through the gateway of
// its owner, which must serve the object.
func (c *redirectCase) createBuckets(buckets []ownedBucket) {
	c.t.Helper()
	payload := []byte("stored in the zonegroup that holds the bucket\n")
	for _, b := range buckets {
		c.must(b.owner.Name, http.MethodPut, "/"+b.name, nil, http.StatusOK)
		c.must(b.owner.Name, http.MethodPut, "/"+b.name+"/"+redirectKey, payload, http.StatusOK)
		if got := c.must(b.owner.Name, http.MethodGet, "/"+b.name+"/"+redirectKey, nil, http.StatusOK); !bytes.Equal(got, payload) {
			c.t.Fatalf("condition not established: the zonegroup %s does not serve the object of its bucket %s", b.owner.Name, b.name)
		}
	}
}

// waitLocations waits until both gateways hold the metadata of each bucket
// and name the owning zonegroup as its location. GET ?location is not
// redirected.
func (c *redirectCase) waitLocations(buckets []ownedBucket) {
	c.t.Helper()
	for _, b := range buckets {
		for _, group := range []site{b.owner, b.receiver} {
			seen, err := harness.Poll(c.ctx, 5*time.Minute, 20*time.Second, time.Second, func(probe context.Context) (string, bool, error) {
				response, body, err := c.do(probe, group.Name, http.MethodGet, "/"+b.name+"?location", nil)
				if err != nil || response.StatusCode != http.StatusOK {
					return harness.S3ErrorCode(body), false, nil
				}
				location, err := parseLocationConstraint(body)
				return location, err == nil && location == b.owner.APIName, nil
			})
			c.t.Logf("RGW_REDIRECT location bucket=%s asked=%s answer=%q reads=%d after=%s", b.name, group.Name, seen.Value, seen.Attempts, seen.Elapsed.Round(time.Millisecond))
			if err != nil {
				c.t.Fatalf("condition not established: the zonegroup %s does not name %s as the location of %s (last answer %q): %v", group.Name, b.owner.APIName, b.name, seen.Value, err)
			}
		}
	}
}

// requireAbsentNotRedirected is the control that asks for a bucket that does
// not exist.
func (c *redirectCase) requireAbsentNotRedirected(groups ...site) {
	c.t.Helper()
	for _, group := range groups {
		response, body, err := c.do(c.ctx, group.Name, http.MethodGet, "/"+absentBucket+"/"+redirectKey, nil)
		if err != nil || response.StatusCode != http.StatusNotFound || harness.S3ErrorCode(body) != "NoSuchBucket" || len(response.Header.Values("Location")) != 0 {
			c.t.Fatalf("control not established: the zonegroup %s does not answer 404 NoSuchBucket without a Location for a bucket that does not exist: %v %v", group.Name, response, err)
		}
	}
}

// askReceivers asks the receiving gateway of each bucket for the object and
// for a listing and classifies the redirects.
func (c *redirectCase) askReceivers(buckets []ownedBucket) []redirectObservation {
	c.t.Helper()
	var observations []redirectObservation
	for _, b := range buckets {
		for _, uri := range []string{"/" + b.name + "/" + redirectKey, "/" + b.name + "?list-type=2&prefix=obj"} {
			response, body, err := c.do(c.ctx, b.receiver.Name, http.MethodGet, uri, nil)
			if err != nil {
				c.t.Fatalf("zonegroup %s GET %s: %v", b.receiver.Name, uri, err)
			}
			answer := redirectAnswer{Status: response.StatusCode, Locations: response.Header.Values("Location")}
			c.t.Logf("RGW_REDIRECT answer receiver=%s owner=%s request=%q status=%d location=%q body=%q", b.receiver.Name, b.owner.Name, "GET "+uri, answer.Status, answer.Locations, body[:min(len(body), 512)])
			target, err := classifyRedirect(answer, b.owner, b.receiver, uri)
			if err != nil {
				c.t.Fatal(err)
			}
			observations = append(observations, redirectObservation{Request: "GET " + uri, Receiver: b.receiver.Name, Owner: b.owner.Name, Location: answer.Locations[0], Target: target})
		}
	}
	return observations
}

// do sends one signed S3 request to the gateway of a zonegroup and returns
// the answer without stopping the test, so that it can be used in a probe.
func (c *redirectCase) do(ctx context.Context, group, method, uri string, payload []byte) (*http.Response, []byte, error) {
	client := c.clients[group]
	request, err := http.NewRequestWithContext(ctx, method, client.Endpoint+uri, bytes.NewReader(payload))
	if err != nil {
		return nil, nil, err
	}
	harness.S3Sign(request, client, payload, time.Now().UTC(), "s3")
	response, err := client.HTTP.Do(request)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	return response, body, err
}

// must is do for a step that the case cannot continue without.
func (c *redirectCase) must(group, method, uri string, payload []byte, want int) []byte {
	c.t.Helper()
	response, body, err := c.do(c.ctx, group, method, uri, payload)
	if err != nil || response.StatusCode != want {
		status := 0
		if response != nil {
			status = response.StatusCode
		}
		c.t.Fatalf("condition not established: zonegroup %s %s %s: status=%d code=%q error=%v, want %d", group, method, uri, status, harness.S3ErrorCode(body), err, want)
	}
	return body
}
