package stretch_election_stuck_after_return

import (
	"maps"
	"testing"
)

func TestSumScores(t *testing.T) {
	const dump = `{"rank": 0, "reports": {
		"report": {"rank": -1, "peer_scores": {}},
		"report": {"rank": 0, "peer_scores": {
			"peer": {"peer_rank": 1, "peer_score": 0.5, "peer_alive": true},
			"peer": {"peer_rank": 2, "peer_score": 0.25, "peer_alive": false}}},
		"report": {"rank": 1, "peer_scores": {
			"peer": {"peer_rank": 0, "peer_score": 1, "peer_alive": true},
			"peer": {"peer_rank": 2, "peer_score": 0.5, "peer_alive": true}}}}}`
	got, err := sumScores([]byte(dump))
	if want := map[int]float64{0: 1, 1: 0.5, 2: 0.75}; err != nil || !maps.Equal(got, want) {
		t.Errorf("got %v, %v, want %v", got, err, want)
	}
	if got, err := sumScores([]byte(`{"reports": []}`)); err == nil {
		t.Errorf("a list: got %v, want an error", got)
	}
}
