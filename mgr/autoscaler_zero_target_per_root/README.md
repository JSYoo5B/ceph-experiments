# PG autoscaler with overlapping roots and a small target

## Defect

The PG autoscaler gives each CRUSH root a number of PG copies. The affected versions
divide `mon_target_pg_per_osd` of an OSD by the number of roots that have it, as whole
numbers. With two roots and a target of one, both get zero. The autoscaler then divides by
this number. The module stops, and the manager refuses its command (Ceph Tracker 81357).
The root of a device class overlaps the default root like this.

`get_subtree_resource_status` and `_append_result` in
[v20.2.6 module.py](https://github.com/ceph/ceph/blob/v20.2.6/src/pybind/mgr/pg_autoscaler/module.py) have the two divisions.
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/pybind/mgr/pg_autoscaler/module.py) takes a ratio of zero for a root without a target.
[v20.2.4](https://github.com/ceph/ceph/blob/v20.2.4/src/pybind/mgr/pg_autoscaler/module.py) and
[v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/pybind/mgr/pg_autoscaler/module.py) do not scale pools on overlapping roots and do not divide the target.

Tentacle has the defect since 20.2.5, without a correction up to 20.2.6. Umbrella shares
the target between roots since 21.2.1, which already has the correction. Squid 19.2.9 and
Umbrella 21.2.0 do not have the defect.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mgr/autoscaler_zero_target_per_root
```

One cluster with three OSDs of one device class. The test sets the interval of the
autoscaler to five seconds and waits until the wait of a minute before it has ended.

1. As controls, the autoscaler must work with a target of one PG and a pool on the default
   root, and with a target of 100 and a second pool on the root of the device class.
2. The trigger is a target of one PG with both pools.

Each time the module gets half a minute. The test then reads the health of the cluster and
runs `ceph osd pool autoscale-status`.

## Result

- `REPRODUCED`: the health of the cluster has an error of the module with a division by
  zero. The manager refuses the command with `EIO`, because the module has stopped with
  this error. The answer does not come from a calculation of the command itself.
- `NOT_REPRODUCED`: the command succeeds, and the module has no error.
- Any other combination fails the run.

## Not covered

The recommendation for the pools, and roots that share only a part of their OSDs.
