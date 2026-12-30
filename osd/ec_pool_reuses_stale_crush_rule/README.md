# CRUSH rule of a deleted erasure coded pool

## Defect

A new erasure coded pool gets a CRUSH rule with its own name, made from its
profile. In the affected versions this rule stays when the pool is deleted. A new
pool with the same name then uses the old rule, whatever its profile says, and
the command does not warn (Ceph Tracker 62826).

The removal of a pool in
[v20.2.2 OSDMonitor.cc](https://github.com/ceph/ceph/blob/v20.2.2/src/mon/OSDMonitor.cc)
does not touch the rule, and the creation takes a rule with the right name if
there is one. [v20.2.3](https://github.com/ceph/ceph/blob/v20.2.3/src/mon/OSDMonitor.cc)
removes the rule with the pool unless another pool uses it.

Quincy, Reef and Squid have no correction. Tentacle is corrected in 20.2.3, and
Umbrella has the correction from 21.2.0. [experiment.json](experiment.json) lists
the comparison set.

## Procedure

```sh
./experiment run osd/ec_pool_reuses_stale_crush_rule
```

One cluster with three OSDs, which the test moves to one CRUSH host, and two
profiles with two data shards and one coding shard. One spreads the shards over
hosts, the other over OSDs. For each pool the test reads the failure domain of its
rule, waits at most one minute until its placement groups are active and writes an
object.

1. As the control, a pool with the profile for OSDs must have a rule for OSDs and
   take the write.
2. A pool with another name and the profile for hosts must not take the write,
   because there is only one host. It is then deleted.
3. The trigger is a new pool with the name of the deleted one and the profile for
   OSDs.

## Result

- `REPRODUCED`: the rule of the new pool is for hosts, its placement groups are
  not active, and the write got no answer.
- `NOT_REPRODUCED`: the rule is for OSDs, the placement groups are active, and the
  write succeeded.
- Any other combination and placement groups whose states cannot be read fail the
  run.

## Not covered

A profile with another device class or CRUSH root, and a rule that several pools
share.
