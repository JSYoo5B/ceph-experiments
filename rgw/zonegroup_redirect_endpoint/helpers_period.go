package zonegroup_redirect_endpoint

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// readZonegroups requires one committed period in every zone, in which the two zonegroups
// advertise different endpoints. It returns the zonegroups with a client for the gateway of
// each, which does not follow redirects. In setup.yaml the one zone of a zonegroup has its
// name.
func readZonegroups(lab *harness.Lab, first, second string) (a, b zonegroup) {
	lab.T.Helper()
	var periods []periodView
	for _, zone := range lab.Realm.Zones() {
		report, err := lab.Realm.ZoneAdmin(lab.Ctx, zone.Name, "period", "get")
		if err != nil {
			lab.T.Fatalf("zone %s: period get: %v", zone.Name, err)
		}
		period, err := parsePeriod(report)
		if err != nil {
			lab.T.Fatalf("zone %s: %v", zone.Name, err)
		}
		lab.T.Logf("the period in the zone %s: %+v", zone.Name, period)
		periods = append(periods, period)
	}
	firstSite, secondSite, err := advertisedSites(periods, first, second)
	if err != nil {
		lab.T.Fatal(err)
	}
	withClient := func(s site) zonegroup {
		client := lab.S3Client(lab.Zone(s.Name).Gateway)
		client.HTTP.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		return zonegroup{site: s, s3: client}
	}
	return withClient(firstSite), withClient(secondSite)
}

// zonegroupView is one zonegroup of a committed period: its name, the name
// the S3 API calls it by, and the endpoints it advertises.
type zonegroupView struct {
	Name, APIName string
	Endpoints     []string
}

// periodView is the part of a committed period that the experiment reads: its ID, its
// epoch and its zonegroups.
type periodView struct {
	ID         string
	Epoch      int64
	Zonegroups []zonegroupView
}

// parsePeriod reads a "period get" report. The period must carry its ID,
// its epoch and its zonegroup list, and every zonegroup its name, its API
// name and its endpoint list, which may be empty but not absent or null.
func parsePeriod(report []byte) (periodView, error) {
	var raw struct {
		ID    *string `json:"id"`
		Epoch *int64  `json:"epoch"`
		Map   *struct {
			Zonegroups *[]struct {
				Name      *string   `json:"name"`
				APIName   *string   `json:"api_name"`
				Endpoints *[]string `json:"endpoints"`
			} `json:"zonegroups"`
		} `json:"period_map"`
	}
	if err := json.Unmarshal(report, &raw); err != nil {
		return periodView{}, fmt.Errorf("period: %w", err)
	}
	if raw.ID == nil || *raw.ID == "" || raw.Epoch == nil || raw.Map == nil || raw.Map.Zonegroups == nil {
		return periodView{}, fmt.Errorf("period: the ID, the epoch or the zonegroup list is missing")
	}
	period := periodView{ID: *raw.ID, Epoch: *raw.Epoch}
	for i, group := range *raw.Map.Zonegroups {
		if group.Name == nil || *group.Name == "" || group.APIName == nil || group.Endpoints == nil {
			return periodView{}, fmt.Errorf("period: zonegroup %d has no name, no API name or no endpoint list", i)
		}
		period.Zonegroups = append(period.Zonegroups, zonegroupView{Name: *group.Name, APIName: *group.APIName, Endpoints: *group.Endpoints})
	}
	return period, nil
}

// site is one zonegroup as the experiment uses it: its name, the name the S3 API
// calls it by and the one endpoint it advertises.
type site struct {
	Name, APIName, Endpoint string
}

// advertisedSites returns the two zonegroups first and second of a
// committed period, as every zone of the realm holds it. periods are the
// reports of the zones. They must all be the same period at the same epoch
// and agree on the zonegroups, each of the two zonegroups must be in the
// period exactly once with exactly one endpoint, which is what a redirect to
// the zonegroup is built from, and the two endpoints and API names must
// differ, so a redirect names one zonegroup and not the other. They are
// compared the way the experiment later reads them: the endpoints as the start of
// a Location (redirectBase), the API names as a bucket location, which is
// read without surrounding space.
func advertisedSites(periods []periodView, first, second string) (a, b site, err error) {
	if len(periods) < 2 {
		return site{}, site{}, fmt.Errorf("condition not established: %d periods, want the period of every zone", len(periods))
	}
	sites := make([]site, 2)
	for i, name := range []string{first, second} {
		for j, period := range periods {
			if period.ID != periods[0].ID || period.Epoch != periods[0].Epoch {
				return site{}, site{}, fmt.Errorf("condition not established: the zones hold different periods: %s at epoch %d and %s at epoch %d", periods[0].ID, periods[0].Epoch, period.ID, period.Epoch)
			}
			var found []zonegroupView
			for _, group := range period.Zonegroups {
				if group.Name == name {
					found = append(found, group)
				}
			}
			if len(found) != 1 || len(found[0].Endpoints) != 1 || found[0].Endpoints[0] == "" || found[0].APIName == "" {
				return site{}, site{}, fmt.Errorf("condition not established: period %s does not hold the zonegroup %s once with one endpoint and an API name: %+v", period.ID, name, found)
			}
			got := site{Name: name, APIName: found[0].APIName, Endpoint: found[0].Endpoints[0]}
			if j > 0 && got != sites[i] {
				return site{}, site{}, fmt.Errorf("condition not established: the zones disagree on the zonegroup %s: %+v and %+v", name, sites[i], got)
			}
			sites[i] = got
		}
	}
	for _, s := range sites {
		if redirectBase(s.Endpoint) == "" || s.APIName != strings.TrimSpace(s.APIName) {
			return site{}, site{}, fmt.Errorf("condition not established: the zonegroup %s advertises an endpoint that starts no Location or an API name with surrounding space: %+v", s.Name, s)
		}
	}
	if redirectBase(sites[0].Endpoint) == redirectBase(sites[1].Endpoint) || sites[0].APIName == sites[1].APIName {
		return site{}, site{}, fmt.Errorf("condition not established: the zonegroups %s and %s do not advertise distinct endpoints and API names: %+v", first, second, sites)
	}
	return sites[0], sites[1], nil
}

// redirectBase is what a Location to a zonegroup starts with: its endpoint
// without one trailing slash. Two endpoints lead to the same Location when
// their bases are equal, whatever they look like in the period.
func redirectBase(endpoint string) string {
	return strings.TrimSuffix(endpoint, "/")
}
