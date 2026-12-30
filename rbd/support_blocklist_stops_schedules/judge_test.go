package support_blocklist_stops_schedules_test

import (
	"errors"
	"fmt"
	"strings"
)

// manager is the active manager in "ceph mgr dump".
type manager struct {
	ID      int      `json:"active_gid"`
	Clients []client `json:"active_clients"`
}

type client struct {
	Addresses []struct {
		Address string `json:"addr"`
		Nonce   uint64 `json:"nonce"`
	} `json:"addrvec"`
}

// addresses returns the addresses of the clients as the blocklist takes them.
func (m manager) addresses() []string {
	var all []string
	for _, client := range m.Clients {
		for _, a := range client.Addresses {
			all = append(all, fmt.Sprintf("%s/%d", a.Address, a.Nonce))
		}
	}
	return all
}

// snapshot is an entry of "rbd snap ls --all".
type snapshot struct {
	ID        int `json:"id"`
	Namespace struct {
		Type string `json:"type"`
	} `json:"namespace"`
}

// lastMirror returns the highest ID of a mirror snapshot. The IDs only grow, also
// when old snapshots are removed.
func lastMirror(snapshots []snapshot) int {
	last := 0
	for _, s := range snapshots {
		if strings.HasPrefix(s.Namespace.Type, "mirror") {
			last = max(last, s.ID)
		}
	}
	return last
}

// judge returns the symptom that the schedule made no snapshot in the five
// minutes after the blocklist. Without it there must be at least two. The manager
// must be the same as before, because a new one starts the schedules again.
func judge(made int, sameManager bool) ([]string, error) {
	switch {
	case !sameManager:
		return nil, errors.New("the manager started again after the blocklist")
	case made == 0:
		return []string{"the schedule made no mirror snapshot after the blocklist"}, nil
	case made < 2:
		return nil, fmt.Errorf("the last snapshot ID grew only by %d", made)
	}
	return nil, nil
}
