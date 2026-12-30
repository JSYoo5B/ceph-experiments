# Prometheus module and a shorter list of RBD pools

## Defect

The manager module `prometheus` exports metrics of the images in the pools that the option
`rbd_stats_pools` lists. When a pool leaves this list, the affected versions delete it
from a dictionary in a loop over the same dictionary. Python ends such a loop with an
error. The module loses this collection of all metrics, not only those of RBD, and logs a
traceback (Ceph Tracker 81782). The next collection works.

`get_rbd_stats` in
[v20.2.6 module.py](https://github.com/ceph/ceph/blob/v20.2.6/src/pybind/mgr/prometheus/module.py) has the loop.
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/pybind/mgr/prometheus/module.py) loops over a copy of the keys.

Squid is corrected in 19.2.9 and Umbrella in 21.2.1. Quincy 17.2.8, Reef 18.2.8 and
Tentacle 20.2.6 have no correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mgr/prometheus_rbd_pool_list_change_breaks_scrape
```

One cluster with three OSDs and two pools with one image each. The module collects its
metrics every five seconds.

1. The list has one pool, and the module must export the metrics of its image.
2. As the control, the second pool joins the list, and the test writes to both images. The
   module must export the metrics of both, without a failed collection in the log of the
   manager.
3. The trigger is the list with only the first pool. The test waits until the module
   exports only the metrics of this pool and then reads the log.

## Result

- `REPRODUCED`: the log has one failed collection, with the error that the dictionary
  changed its size during iteration.
- `NOT_REPRODUCED`: the log has no failed collection.
- Any other failed collection, and metrics that do not follow the list, fail the run.

## Not covered

A pool that is deleted while it is in the list.
