package mirror_daemon_redistribution

import (
	"maps"
	"testing"
)

func TestParseDistribution(t *testing.T) {
	got, err := parseDistribution([]byte(`{"mapping": {"2": "4 directories", "3": "0 directories"}}`))
	if err != nil || !maps.Equal(got, map[string]int{"2": 4, "3": 0}) {
		t.Errorf("got %v, %v", got, err)
	}
	for _, data := range []string{
		`{}`,
		`{"mapping": null}`,
		`{"mapping": {"2": "unknown"}}`,
		`{"mapping": {"2": "-1 directories"}}`,
		`{"mapping": {"2": "4"}}`,
		`{"mapping": {"": "4 directories"}}`,
	} {
		if got, err := parseDistribution([]byte(data)); err == nil {
			t.Errorf("%s: got %v", data, got)
		}
	}
}

func TestParseWatchers(t *testing.T) {
	got, err := parseWatchers("watcher=10.0.0.2:0/12 client.4288 cookie=1\nwatcher=10.0.0.3:0/34 client.4311 cookie=1\n")
	if err != nil || !maps.Equal(got, map[string]string{"10.0.0.2:0/12": "4288", "10.0.0.3:0/34": "4311"}) {
		t.Errorf("got %v, %v", got, err)
	}
	if got, err := parseWatchers("\n"); err != nil || len(got) != 0 {
		t.Errorf("no watchers: got %v, %v", got, err)
	}
	for _, output := range []string{
		"error opening the pool",
		"watcher=10.0.0.2:0/12 client.0 cookie=1",
		"watcher=10.0.0.2:0/12 mds.4 cookie=1",
		"watcher=10.0.0.2:0/12 client.4 cookie=1\nwatcher=10.0.0.3:0/12 client.4 cookie=1",
	} {
		if got, err := parseWatchers(output); err == nil {
			t.Errorf("%q: got %v", output, got)
		}
	}
}

func TestWatchersOfDaemons(t *testing.T) {
	byAddress := map[string]string{"address-a": "4288", "address-b": "4311"}
	a := []byte(`{"rados_inst": "address-a", "peers": {"peer": {}}}`)
	got, err := watchersOfDaemons(byAddress, map[string][]byte{"a": a, "b": []byte(`{"rados_inst": "address-b", "peers": {"peer": {}}}`)}, "peer")
	if err != nil || !maps.Equal(got, map[string]string{"a": "4288", "b": "4311"}) {
		t.Errorf("got %v, %v", got, err)
	}
	if got, err := watchersOfDaemons(byAddress, map[string][]byte{"a": a}, "peer"); err == nil {
		t.Errorf("a watcher without a daemon: got %v", got)
	}
	for name, b := range map[string]string{
		"address of another daemon": string(a),
		"unknown address":           `{"rados_inst": "address-c", "peers": {"peer": {}}}`,
		"another peer":              `{"rados_inst": "address-b", "peers": {"other": {}}}`,
		"peer without a session":    `{"rados_inst": "address-b", "peers": {"peer": null}}`,
	} {
		if got, err := watchersOfDaemons(byAddress, map[string][]byte{"a": a, "b": []byte(b)}, "peer"); err == nil {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestMirrorServices(t *testing.T) {
	const dump = `{"services": {"cephfs-mirror": {"daemons": {"summary": "", "4273": {"metadata": {"id": "own"}}, "5000": {"metadata": {"id": "other"}}}}}}`
	const registered = `{"daemon_id": 4273, "filesystems": [{"name": "source", "peers": [{"uuid": "peer"}]}]}`
	got, err := mirrorServices([]byte(dump), []byte("["+registered+"]"), "own", "source", "peer")
	if err != nil || !maps.Equal(got, map[string]bool{"4273": true}) {
		t.Errorf("got %v, %v", got, err)
	}
	for name, status := range map[string]string{
		"not registered":       `[]`,
		"another filesystem":   `[{"daemon_id": 4273, "filesystems": [{"name": "other", "peers": [{"uuid": "peer"}]}]}]`,
		"another peer":         `[{"daemon_id": 4273, "filesystems": [{"name": "source", "peers": [{"uuid": "other"}]}]}]`,
		"the same peer twice":  `[{"daemon_id": 4273, "filesystems": [{"name": "source", "peers": [{"uuid": "peer"}, {"uuid": "peer"}]}]}]`,
		"a service without ID": `[{"filesystems": []}]`,
		"service of others":    `[` + registered + `, {"daemon_id": 5000, "filesystems": [{"name": "source", "peers": [{"uuid": "peer"}]}]}]`,
	} {
		if got, err := mirrorServices([]byte(dump), []byte(status), "own", "source", "peer"); err == nil {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestReportedDirectories(t *testing.T) {
	want := map[string]bool{"/a": true, "/b": true}
	for _, data := range []string{
		`{"/a": {"state": "idle"}, "/b": {"state": "idle"}}`,
		`{"metrics": {"/a": {"peer": {"peer": {}}}, "/b": {"peer": {"peer": {}}}}}`,
	} {
		if got, err := reportedDirectories([]byte(data), "peer"); err != nil || !maps.Equal(got, want) {
			t.Errorf("%s: got %v, %v", data, got, err)
		}
	}
	for _, data := range []string{
		`null`,
		`{"metrics": null}`,
		`{"metrics": {}, "/a": {}}`,
		`{"metrics": {"/a": {"peer": {"other": {}}}}}`,
	} {
		if got, err := reportedDirectories([]byte(data), "peer"); err == nil {
			t.Errorf("%s: got %v", data, got)
		}
	}
}
