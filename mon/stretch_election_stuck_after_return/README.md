# Monitor elections after the return of a datacenter in stretch mode

## Defect

In stretch mode the monitors mark those of a lost datacenter as down, and these may not
lead until the cluster has recovered. When the datacenter returns, its monitors get this
list from the others. In the affected versions they do not use it, because they are not in
stretch mode yet (Ceph Tracker 63183). They stand for election while the other monitors do
not accept them as leaders. The elections do not end, and the cluster does not answer.

`Monitor::set_elector_disallowed_leaders` in
[v17.2.7 Monitor.cc](https://github.com/ceph/ceph/blob/v17.2.7/src/mon/Monitor.cc) reads
the list only in stretch mode.
[v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/mon/Monitor.cc) reads it always.

Quincy is corrected in 17.2.8 and Reef in 18.2.1. Squid has the correction from 19.2.0.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/stretch_election_stuck_after_return
```

One cluster with five monitors and four OSDs. The datacenters `tc-dc1` and `tc-dc2` have
two monitors and two OSDs each, and the fifth monitor is the tiebreaker.

1. As the control, the monitors of `tc-dc2` stop for two minutes. All five monitors must
   form a quorum after their return.
2. All daemons of `tc-dc1` stop, and the test waits for the degraded stretch mode.
3. The trigger is the return of the two monitors of `tc-dc1`, one 30 seconds after the
   other. The OSDs stay down, so that the cluster does not recover in this time.

A returned monitor and the others only disagree if it has the best connection score, because
it then wants to lead. This needs two conditions, and the test provides both:

- Its earlier score is the best. Each time without a connection lowers the score a little.
  The monitors of `tc-dc2` were down for longer, and the test requires that those of `tc-dc1`
  have the best score.
- It is connected to the others again before an election. Right after its return its score is
  low, and it accepts another leader. The return of the second monitor starts the next
  election. If both return at the same time, the result differs from run to run.

The test asks each monitor for its state over the local socket, which works without a
quorum.

## Result

- `REPRODUCED`: there is no quorum of all five monitors within three minutes, and all of
  them still begin one election after the other.
- `NOT_REPRODUCED`: all five monitors form a quorum.

## Not covered

The way out of the endless elections, and the return of the OSDs.
