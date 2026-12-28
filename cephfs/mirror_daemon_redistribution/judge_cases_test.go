package mirror_daemon_redistribution_test

import (
	"testing"
	"time"
)

func TestRedistributionCandidate(t *testing.T) {
	prior := map[string]bool{"1": true, "2": true}
	for _, tc := range []struct {
		name    string
		current map[string]bool
		want    string
	}{
		{"only survivor", map[string]bool{"2": true}, ""},
		{"former owner", map[string]bool{"1": true, "2": true}, ""},
		{"survivor lost", map[string]bool{"1": true, "3": true}, ""},
		{"new registered member", map[string]bool{"2": true, "3": true}, "3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := redistributionCandidate(prior, tc.current, "2"); got != tc.want {
				t.Fatalf("candidate = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRedistributionRequiresCompleteCurrentEvidence(t *testing.T) {
	if redistributionWindowElapsed(3*time.Minute) || redistributionWindowElapsed(300*time.Second) || !redistributionWindowElapsed(6*time.Minute) {
		t.Fatal("the final sample must allow the throttle plus a minute")
	}
	paired := map[string]bool{"2": true, "3": true}
	admitted := redistributionMembership{services: map[string]bool{"42": true, "43": true}, watchers: paired}
	stuck := `{"mapping":{"2":"4 directories","3":"0 directories"}}`
	for _, tc := range []struct {
		name, raw string
		after     map[string]bool
		spread    bool
		invalid   bool
	}{
		{"all remain on survivor", stuck, paired, false, false},
		{"both hold directories", `{"mapping":{"2":"2 directories","3":"2 directories"}}`, paired, true, false},
		{"duplicate watcher", `{"mapping":{"2":"3 directories","2":"4 directories","3":"0 directories"}}`, paired, false, true},
		{"case alias", `{"mapping":{},"Mapping":{"2":"4 directories","3":"0 directories"}}`, paired, false, true},
		{"excess tally", `{"mapping":{"2":"3 directories","3":"2 directories"}}`, paired, false, true},
		{"missing mapping", `{}`, paired, false, true},
		{"null mapping", `{"mapping":null}`, paired, false, true},
		{"one reported member", `{"mapping":{"2":"4 directories"}}`, paired, false, true},
		{"malformed count", `{"mapping":{"2":"unknown","3":"0 directories"}}`, paired, false, true},
		{"negative count", `{"mapping":{"2":"5 directories","3":"-1 directories"}}`, paired, false, true},
		{"unlabelled count", `{"mapping":{"2":"4","3":"0 directories"}}`, paired, false, true},
		{"incomplete tally", `{"mapping":{"2":"3 directories","3":"0 directories"}}`, paired, false, true},
		{"another distribution member", `{"mapping":{"2":"4 directories","4":"0 directories"}}`, paired, false, true},
		{"another registered member", stuck, map[string]bool{"2": true, "4": true}, false, true},
		{"replacement lost after registering", stuck, map[string]bool{"2": true}, false, true},
		{"everything moved to replacement", `{"mapping":{"2":"0 directories","3":"4 directories"}}`, paired, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			after := redistributionMembership{services: admitted.services, watchers: tc.after}
			symptoms, err := judgeRedistribution(redistributionSample{Distribution: []byte(tc.raw), Admitted: admitted, Before: admitted, After: after, Survivor: "2", Replacement: "3", Directories: 4})
			if (err == errRedistributionInFlight) != (tc.name == "incomplete tally") {
				t.Fatalf("unexpected retry classification: %v", err)
			}
			if stuck := !tc.spread && !tc.invalid; (len(symptoms) != 0) != stuck || (err != nil) != tc.invalid {
				t.Fatalf("symptoms=%q error=%v, want spread=%t invalid=%t", symptoms, err, tc.spread, tc.invalid)
			}
		})
	}
}

func TestRedistributionJoinsSeparateServiceAndWatcherIdentities(t *testing.T) {
	dump := []byte(`{"services":{"cephfs-mirror":{"daemons":{"4273":{"metadata":{"id":"owned"}},"4301":{"metadata":{"id":"owned"}},"5000":{"metadata":{"id":"other"}}}}}}`)
	status := []byte(`[{"daemon_id":4273,"filesystems":[{"name":"source","peers":[{"uuid":"peer"}]}]},{"daemon_id":4301,"filesystems":[{"name":"source","peers":[{"uuid":"peer"}]}]}]`)
	services, err := redistributionRegisteredServices(dump, status, "owned", "source", "peer")
	if err != nil || len(services) != 2 || !services["4273"] || !services["4301"] {
		t.Fatalf("registered services %v: %v", services, err)
	}
	watchers, err := redistributionWatchers(map[string]string{"4288": "address-a", "4311": "address-b"}, map[string][]byte{
		"survivor":    []byte(`{"rados_inst":"address-a","peers":{"peer":{}}}`),
		"replacement": []byte(`{"rados_inst":"address-b","peers":{"peer":{}}}`),
	}, "peer")
	if err != nil || !watchers["4288"] || !watchers["4311"] {
		t.Fatalf("filesystem watchers %v: %v", watchers, err)
	}
	admitted := redistributionMembership{services: services, watchers: watchers}
	sample := redistributionSample{Distribution: []byte(`{"mapping":{"4288":"4 directories","4311":"0 directories"}}`),
		Admitted: admitted, Before: admitted, After: admitted, Survivor: "4288", Replacement: "4311", Directories: 4}
	if symptoms, err := judgeRedistribution(sample); err != nil || len(symptoms) != 1 {
		t.Fatalf("four directories at the survivor: symptoms=%q, %v", symptoms, err)
	}
	sample.After = redistributionMembership{watchers: watchers, services: map[string]bool{"4273": true, "4302": true}}
	if _, err := judgeRedistribution(sample); err == nil {
		t.Fatal("admitted a different service session with the same watchers")
	}
}

func TestRefuseUnprovenPeer(t *testing.T) {
	dump := []byte(`{"services":{"cephfs-mirror":{"daemons":{"1":{"metadata":{"id":"owned"}}}}}}`)
	for _, raw := range []string{
		`[]`,
		`[{"daemon_id":1,"filesystems":[{"name":"other","peers":[{"uuid":"peer"}]}]}]`,
		`[{"daemon_id":1,"filesystems":[{"name":"source","peers":[{"uuid":"other"}]}]}]`,
		`[{"daemon_id":1,"filesystems":[{"name":"source","peers":[{"uuid":"peer"},{"uuid":"peer"}]}]}]`,
	} {
		if _, err := redistributionRegisteredServices(dump, []byte(raw), "owned", "source", "peer"); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, raw := range []string{
		`{"rados_inst":"a","peers":{"peer":{}}}`,
		`{"rados_inst":"b","peers":{"other":{}}}`,
		`{"rados_inst":"b","peers":{"peer":null}}`,
	} {
		if _, err := redistributionWatchers(map[string]string{"1": "a", "2": "b"}, map[string][]byte{"first": []byte(`{"rados_inst":"a","peers":{"peer":{}}}`), "second": []byte(raw)}, "peer"); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	if _, err := CephFSPeerStatusDirectories([]byte(`{"metrics":{"/a":{"peer":{"other":{}}}}}`), "peer"); err == nil {
		t.Error("accepted foreign peer metrics")
	}
}
