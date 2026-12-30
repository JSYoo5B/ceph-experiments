# PG autoscaler without a budget for bulk pools

## Defect

The PG autoscaler has a budget of PG copies for the OSDs below a CRUSH root. It first
takes the copies of the pools without autoscaling from it. If they use exactly the whole
budget, nothing is left for the bulk pools. The affected versions then divide by zero. The
module stops, and its command fails (Ceph Tracker 81130).

`_calculate_final_pool_pg_target` in
[v20.2.6 module.py](https://github.com/ceph/ceph/blob/v20.2.6/src/pybind/mgr/pg_autoscaler/module.py) divides by the rest of the budget.
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/pybind/mgr/pg_autoscaler/module.py) returns early if there is none.
[v20.2.4](https://github.com/ceph/ceph/blob/v20.2.4/src/pybind/mgr/pg_autoscaler/module.py) does not take the pools without autoscaling from the budget.

Tentacle has the defect since 20.2.5, without a correction up to 20.2.6. Umbrella has it
in 21.2.0 and is corrected in 21.2.1. Squid 19.2.9 does not have it.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mgr/autoscaler_unmanaged_pool_uses_budget
```

One cluster with three OSDs. With `mon_target_pg_per_osd` 64 the budget is 192 copies. The
pool `.mgr` has one PG in three copies. The test turns its autoscaling off and creates a
second pool without autoscaling, and two bulk pools with autoscaling and different target
ratios. The autoscaler runs every five seconds.

1. As the control, the second pool has 31 PGs. `ceph osd pool autoscale-status` must
   succeed, and the module must run for half a minute.
2. The trigger is an increase to 63 PGs, with which both pools use all 192 copies.

## Result

- `REPRODUCED`: the command fails with a division by zero, and the health of the cluster
  has an error of the module with the same cause.
- `NOT_REPRODUCED`: the command succeeds and lists the pool with 63 PGs. The module has no
  error for half a minute.
- Any other combination fails the run.

## Not covered

The recommendation for the bulk pools, and pools that use more than the budget.
