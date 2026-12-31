package stretch_election_stuck_after_return

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// repeated is a JSON object in which all entries have the same key.
type repeated[T any] []T

func (r *repeated[T]) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if start, err := decoder.Token(); err != nil || start != json.Delim('{') {
		return fmt.Errorf("got %v, want an object: %v", start, err)
	}
	*r = nil
	for decoder.More() {
		if _, err := decoder.Token(); err != nil {
			return err
		}
		var entry T
		if err := decoder.Decode(&entry); err != nil {
			return err
		}
		*r = append(*r, entry)
	}
	return nil
}

// sumScores returns the connection score of each rank: the sum of what the other monitors
// report about it. It also counts the reports of a monitor that is down, because these count
// again after its return.
func sumScores(dump []byte) (map[int]float64, error) {
	var tracker struct {
		Reports repeated[struct {
			Rank  int `json:"rank"`
			Peers repeated[struct {
				Rank  int     `json:"peer_rank"`
				Score float64 `json:"peer_score"`
			}] `json:"peer_scores"`
		}] `json:"reports"`
	}
	if err := json.Unmarshal(dump, &tracker); err != nil {
		return nil, err
	}
	scores := map[int]float64{}
	for _, report := range tracker.Reports {
		for _, peer := range report.Peers {
			if peer.Rank != report.Rank {
				scores[peer.Rank] += peer.Score
			}
		}
	}
	return scores, nil
}

// requireBetterScores requires that the best monitor of the lost datacenter has a higher
// score than those of the other one. Only then does it want to lead after its return.
func requireBetterScores(lab *harness.Lab, lost, other datacenter) {
	lab.T.Helper()
	mons := monitors(lab)
	i := slices.IndexFunc(mons, func(mon *ceph.MonitorContainer) bool { return mon.DaemonName == other.Mons[0] })
	if i < 0 {
		lab.T.Fatalf("found no monitor %s", other.Mons[0])
	}
	scores, err := sumScores([]byte(lab.ExecIn(mons[i], "ceph", "daemon", "mon."+other.Mons[0], "connection", "scores", "dump")))
	if err != nil || len(scores) != 5 {
		lab.T.Fatalf("the connection scores: %v, %v", scores, err)
	}
	lab.T.Logf("connection scores by rank: %v", scores)
	best := func(dc datacenter) float64 { return max(scores[dc.Ranks[0]], scores[dc.Ranks[1]]) }
	if best(lost) <= best(other) {
		lab.T.Fatalf("condition not established: the lost datacenter has the best score %f, the other one %f", best(lost), best(other))
	}
}
