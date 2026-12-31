package pg_merge_primary_override

import (
	"fmt"
	"slices"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The PG counts of the pools: each pool starts with two PGs, and the
// reduction to one merges the source PG <pool>.1 into its parent <pool>.0.
const (
	mergeFrom = 2
	mergeTo   = 1
)

// mergeHold is how long the pool with the override must stay blocked,
// sample after sample, to count as blocked. mergeLimit is how long the
// test samples a pool that has neither merged nor been blocked that long.
const (
	mergeHold  = 2 * time.Minute
	mergeLimit = 6 * time.Minute
)

// mergeSample is one observation of the pool whose PG count was reduced:
// the time since the first sample, the epoch, the pool's counts and the
// primary overrides of the whole OSDMap, read from one map, and the PGs the
// manager reports for the pool, with its word that it has the PGs' reports
// (Ready).
type mergeSample struct {
	At        time.Duration
	Epoch     int
	Ready     bool
	Counts    poolCounts
	Primaries map[string]int
	PGs       map[string]pgReport
}

// mergePlan names what the test set up: the merge source of the target pool and
// its parent, the OSD that the parent's override names, the PG and the OSD of
// the override in the control pool, and the PG counts that the control pool
// must keep.
type mergePlan struct {
	Source, Parent string
	ParentOSD      int
	Control        string
	ControlOSD     int
	ControlCounts  poolCounts
}

// The states of a sample, and the outcomes of the test.
const (
	mergeMerged  = "merged"
	mergeBlocked = "blocked"
	mergeMoving  = "moving"
)

// state classifies one sample.
//
// It is merged when the pool has reached the reduced count in every count,
// the manager reports exactly the parent PG, served, and the OSDMap has no
// override of the parent.
//
// It is blocked when the pool still has both PGs and no merge under way
// although its placement count is already reduced, the parent's override is
// still in the OSDMap, and both PGs are served on the same OSDs with
// different reported primaries, the parent's being the OSD of its override:
// the state in which the manager, which merges two PGs only when their
// acting sets are equal, waits for an override it does not remove.
//
// Everything else is moving, and so is every sample for which the manager
// does not say that it has the PGs' reports. In every state the control
// pool's override must be exactly as the case made it, and the OSDMap may
// hold no override the case did not make; a sample that breaks either is an
// error.
func (plan mergePlan) state(sample mergeSample) (string, error) {
	for pg, osd := range sample.Primaries {
		if (pg != plan.Control || osd != plan.ControlOSD) && (pg != plan.Parent || osd != plan.ParentOSD) {
			return "", fmt.Errorf("another fault: the OSDMap has the primary override %s -> osd.%d, which the case did not make: %v", pg, osd, sample.Primaries)
		}
	}
	if osd, held := sample.Primaries[plan.Control]; !held || osd != plan.ControlOSD {
		return "", fmt.Errorf("control not established: the override %s -> osd.%d of the pool that keeps its PG count is gone: %v", plan.Control, plan.ControlOSD, sample.Primaries)
	}
	_, overridden := sample.Primaries[plan.Parent]
	source, hasSource := sample.PGs[plan.Source]
	parent, hasParent := sample.PGs[plan.Parent]
	counts := sample.Counts
	switch {
	case !sample.Ready:
	case counts.PGNum == mergeTo && counts.Target == mergeTo && counts.PGPNum == mergeTo && counts.Pending == mergeTo &&
		!overridden && len(sample.PGs) == mergeTo && hasParent && parent.served():
		return mergeMerged, nil
	case counts.PGNum == mergeFrom && counts.Pending == mergeFrom && counts.Target == mergeTo && counts.PGPNum == mergeTo &&
		overridden && len(sample.PGs) == mergeFrom && hasSource && hasParent && source.served() && parent.served() &&
		parent.Primary == plan.ParentOSD && source.Primary != plan.ParentOSD && len(source.Acting) == len(parent.Acting) &&
		slices.Equal(slices.Sorted(slices.Values(source.Acting)), slices.Sorted(slices.Values(parent.Acting))):
		return mergeBlocked, nil
	}
	return mergeMoving, nil
}

// outcome decides what the samples show: mergeMerged when the last sample is
// merged, and mergeBlocked when the samples end in a run of at least two
// blocked samples that spans mergeHold. Samples before that run may be in
// any state: the PGs are placed anew when the placement count is reduced,
// and are not clean while they peer. Everything else is mergeMoving, which
// is neither outcome. Samples whose times do not increase or whose OSDMap
// epochs decrease are not one series of observations, which is an error.
func (plan mergePlan) outcome(samples []mergeSample) (string, error) {
	states := make([]string, len(samples))
	for i, sample := range samples {
		state, err := plan.state(sample)
		if err != nil {
			return "", fmt.Errorf("sample %d: %w", i, err)
		}
		states[i] = state
		if i > 0 && (sample.At <= samples[i-1].At || sample.Epoch < samples[i-1].Epoch) {
			return "", fmt.Errorf("sample %d, after %v at epoch %d, does not follow sample %d, after %v at epoch %d",
				i, sample.At, sample.Epoch, i-1, samples[i-1].At, samples[i-1].Epoch)
		}
	}
	if len(states) > 0 && states[len(states)-1] == mergeMerged {
		return mergeMerged, nil
	}
	first := len(samples)
	for first > 0 && states[first-1] == mergeBlocked {
		first--
	}
	if run := samples[first:]; len(run) >= 2 && run[len(run)-1].At-run[0].At >= mergeHold {
		return mergeBlocked, nil
	}
	return mergeMoving, nil
}

// checkControl returns an error unless the control pool has its PG counts.
func (plan mergePlan) checkControl(current mergeMap) error {
	if counts, ok := current.Pools[controlPool]; !ok || counts != plan.ControlCounts {
		return fmt.Errorf("control pool missing or changed, got %+v, want %+v", counts, plan.ControlCounts)
	}
	return nil
}

// watchMerge samples the target pool every five seconds until it has merged, has been blocked
// for mergeHold or mergeLimit has passed, and returns the outcome.
func watchMerge(lab *harness.Lab, target *mergePool, plan mergePlan) string {
	lab.T.Helper()
	var samples []mergeSample
	for started := time.Now(); ; {
		next := readSample(lab, target, plan)
		next.At = time.Since(started)
		samples = append(samples, next)
		outcome, err := plan.outcome(samples)
		if err != nil {
			lab.T.Fatal(err)
		}
		if outcome != mergeMoving || next.At >= mergeLimit {
			lab.T.Logf("%s after %d samples in %s", outcome, len(samples), next.At.Round(time.Second))
			return outcome
		}
		select {
		case <-lab.Ctx.Done():
			lab.T.Fatal(lab.Ctx.Err())
		case <-time.After(5 * time.Second):
		}
	}
}

// requireMerged requires that the target pool has merged once the cluster is clean.
func requireMerged(lab *harness.Lab, target *mergePool, plan mergePlan) {
	lab.T.Helper()
	lab.WaitClean(lab.Site)
	after := readSample(lab, target, plan)
	if state, err := plan.state(after); err != nil || state != mergeMerged {
		lab.T.Fatalf("another fault: the pool is %q after the override of %s was removed: %+v: %v", state, plan.Parent, after, err)
	}
}

// readSample observes the target pool once.
func readSample(lab *harness.Lab, target *mergePool, plan mergePlan) mergeSample {
	lab.T.Helper()
	current := readCheckedMap(lab, plan)
	counts, ok := current.Pools[targetPool]
	if !ok {
		lab.T.Fatalf("the OSDMap has no pool %s", targetPool)
	}
	got := mergeSample{Epoch: current.Epoch, Counts: counts, Primaries: current.Primaries}
	got.PGs, got.Ready = readReports(lab, target)
	lab.T.Logf("sample epoch=%d counts=%+v primaries=%v ready=%t pgs=%+v", got.Epoch, got.Counts, got.Primaries, got.Ready, got.PGs)
	return got
}
