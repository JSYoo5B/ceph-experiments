# Monitor with an unknown location in stretch mode

## Defect

In stretch mode the data and the monitors of a cluster are in two datacenters,
with one more monitor as a tiebreaker. A new monitor needs a location. If its name
is not in the CRUSH map, such as after a typing error, the monitors of the
affected versions abort one after the other (Ceph Tracker 63861).

The leader looks at the locations without a running monitor and checks whether
their OSDs are down too. `OSDMonitor::check_for_dead_crush_zones` in
[v18.2.7 OSDMonitor.cc](https://github.com/ceph/ceph/blob/v18.2.7/src/mon/OSDMonitor.cc)
asserts that CRUSH has the name.
[v18.2.8](https://github.com/ceph/ceph/blob/v18.2.8/src/mon/OSDMonitor.cc) skips an
unknown one.

Quincy has no correction. Reef is corrected in 18.2.8 and Squid in 19.2.3.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/stretch_bad_mon_location_abort
```

One cluster with five monitors and four OSDs. The test puts two monitors and two
OSDs into each of two datacenters, gives the fifth monitor a location of its own,
adds a CRUSH rule for both datacenters and enables stretch mode. All placement
groups must be clean.

1. As the control, `ceph mon add` adds a monitor in one of the datacenters. After
   90 seconds all five monitors must run, and `ceph status` must answer.
2. The trigger is the same command with a datacenter that does not exist.
3. The test waits another 90 seconds, or until two monitors ended and 30 seconds
   more. The map has seven monitors by then, so the other three have no quorum, but
   they can still answer for a moment. The test then runs `ceph status` with a
   limit of 45 seconds and reads the state and the log of each monitor container.

The two added monitors have addresses that nothing uses and never start.

## Result

- `REPRODUCED`: at least one monitor aborted on the assertion about the name, and
  `ceph status` got no answer.
- `NOT_REPRODUCED`: all five monitors run, and `ceph status` succeeded. The
  command may have added the monitor or refused it.
- A monitor that ended for another reason and any other result fail the run.

## Not covered

Tentacle and Umbrella. The test does not restart the aborted monitors.
