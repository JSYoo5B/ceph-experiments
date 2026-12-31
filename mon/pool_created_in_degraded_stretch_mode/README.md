# Pool created while a stretch cluster has lost a datacenter

## Defect

In stretch mode a cluster keeps copies of all data in two datacenters. After the loss of
one, the monitors enter the degraded stretch mode, in which the other one serves I/O
alone. A pool that is created then gets half the copies. When the datacenter returns, the
affected versions do not correct this (Ceph Tracker 81390). The placement groups of the
pool need both datacenters again, but all their copies are in one, so the pool serves no
I/O.

`OSDMonitor::prepare_new_pool` in
[v20.2.6 OSDMonitor.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/mon/OSDMonitor.cc)
halves the size of the new pool. `trigger_healthy_stretch_mode` restores the number of
datacenters and `min_size` of all pools, but not the size.
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/mon/OSDMonitor.cc) creates the pool
with its full size.

Squid is corrected in 19.2.9 and Umbrella in 21.2.1. Quincy, Reef and Tentacle have no
release with the correction. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/pool_created_in_degraded_stretch_mode
```

One cluster with four OSDs and three monitors. Two datacenters have two OSDs and a monitor
each, and the third monitor is the tiebreaker. The CRUSH rule of the pools puts two copies
into each datacenter.

1. The test creates the pool `healthy` and writes an object to it.
2. It stops all daemons of one datacenter and waits for the degraded stretch mode. The
   trigger is the pool `degraded`, which it creates now and which also gets an object.
3. It starts the daemons again and waits until the cluster has left the degraded mode.
4. It reads the size of both pools and their objects. A read has 60 seconds.

As the control, the pool `healthy` must have four copies and serve its object.

## Result

- `REPRODUCED`: the pool `degraded` has the size 2, and the read of its object does not end.
- `NOT_REPRODUCED`: it has the size 4, and the read returns the object.
- Any other combination fails the run.

## Not covered

Erasure coded pools, and a change of the size by an administrator as a workaround.
