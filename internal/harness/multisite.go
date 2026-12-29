package harness

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
)

// startRealm starts the realm of setup.yaml, with gateways from the image under
// test, and terminates it before the clusters. A failed test first logs the
// sync status of every zone.
func (l *Lab) startRealm(setup MultisiteSetup) {
	l.T.Helper()
	config := multisite.TopologyConfig{MasterZonegroup: setup.Master}
	for _, name := range slices.Sorted(maps.Keys(setup.Zonegroups)) {
		group := multisite.ZonegroupConfig{Name: name}
		for _, zone := range setup.Zonegroups[name] {
			group.Zones = append(group.Zones, multisite.ZoneConfig{Name: zone, Cluster: l.On(zone).Cluster})
		}
		config.Zonegroups = append(config.Zonegroups, group)
	}
	realm, err := multisite.Run(l.Ctx, l.Image, multisite.WithTopologyConfig(config))
	if realm != nil {
		l.T.Cleanup(func() {
			if l.T.Failed() {
				for _, zone := range realm.Zones() {
					ctx, stop := context.WithTimeout(context.Background(), 35*time.Second)
					status, err := realm.SyncStatus(ctx, zone.Name)
					stop()
					l.T.Logf("sync status of zone %s: %+v (%v)", zone.Name, status, err)
				}
			}
			ctx, stop := context.WithTimeout(context.Background(), 3*time.Minute)
			defer stop()
			if err := realm.Terminate(ctx); err != nil {
				l.T.Errorf("terminate the realm: %v", err)
			}
		})
	}
	if err != nil {
		l.T.Fatalf("the realm did not start: %v", err)
	}
	for _, zone := range realm.Zones() {
		l.T.Logf("zone %s of zonegroup %s, id %s: %s", zone.Name, zone.Zonegroup, zone.ID, l.ExecIn(zone.Gateway, "radosgw", "--version"))
	}
	l.Realm = realm
}

// Zone returns the zone on the cluster that setup.yaml calls name.
func (l *Lab) Zone(name string) multisite.Zone {
	l.T.Helper()
	if l.Realm != nil {
		for _, zone := range l.Realm.Zones() {
			if zone.Name == name {
				return zone
			}
		}
	}
	l.T.Fatalf("%s has no zone %q", SetupName, name)
	return multisite.Zone{}
}
