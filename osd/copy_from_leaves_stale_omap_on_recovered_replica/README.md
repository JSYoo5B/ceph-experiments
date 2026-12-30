# Copy over an object with omap while its replicas are down

## Defect

A copy onto an existing object, such as `rados cp`, first removes the old object with its
omap. If the source has no omap, the affected versions note in the log of the placement
group that the omap did not change. A replica that was down during the copy recovers the
object from this entry. It updates the data and keeps the old omap (Ceph Tracker 81367).

`PrimaryLogPG::finish_copyfrom` in
[v20.2.6 PrimaryLogPG.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/osd/PrimaryLogPG.cc) marks the omap as changed only if the source has one.
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/osd/PrimaryLogPG.cc) also does so when it removes an existing object.

Umbrella is corrected in 21.2.1. The older series have no correction up to Quincy 17.2.8,
Reef 18.2.8, Squid 19.2.9 and Tentacle 20.2.6.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run osd/copy_from_leaves_stale_omap_on_recovered_replica
```

One cluster with three OSDs and one pool with one placement group and three copies.
[objects.py](objects.py) writes three targets with 50 omap keys each.

1. As a control, the first target is overwritten by the copy of an object without omap
   while all OSDs are up.
2. The trigger is the same copy to another target while both replicas are down. As a
   control, the third target gets the copy of an object with one omap key.
3. The replicas start and recover. The test runs a deep scrub and lists the inconsistent
   objects.
4. The primary stops, and the test counts the omap keys that a former replica lists.

## Result

- `REPRODUCED`: the scrub finds a different omap digest for the target of the trigger, and
  for no other object.
- `NOT_REPRODUCED`: the scrub finds nothing.
- Any other combination fails the run.

On every version the former replica lists no omap keys of the target. The replica of an
affected version still stores them, but it also recovers the object info, which no longer
marks the object as one with an omap. An OSD then does not read the omap for a client.
Only the scrub shows the defect.

## Not covered

The repair of the object, and a copy into an erasure-coded pool.
