# More than ten lifecycle workers

## Defect

`rgw_lc_max_worker` is the number of lifecycle threads of a gateway. With more
than ten the affected versions abort at the start (Ceph Tracker 69459).

`RGWLC::start_processor` in
[v18.2.4 rgw_lc.cc](https://github.com/ceph/ceph/blob/v18.2.4/src/rgw/rgw_lc.cc)
names each thread `lifecycle_thr_` with a number from 0. The name with the number
10 has 16 characters, and `Thread::create` in `src/common/Thread.cc` asserts that
a name is shorter. [v18.2.5](https://github.com/ceph/ceph/blob/v18.2.5/src/rgw/rgw_lc.cc)
uses the prefix `rgw_lc_`.

Quincy has no correction. Reef is corrected in 18.2.5 and Squid in 19.2.3.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/lc_max_worker_above_ten_aborts
```

One cluster with one OSD and one gateway. The test sets the option in the
configuration of the monitors and starts the gateway again.

1. As a control, the gateway must start with 10 workers and report this value.
2. The trigger is a start with 11 workers.

## Result

- `REPRODUCED`: the gateway ended, and its log has the failed assertion about the
  length of a name in `Thread::create`.
- `NOT_REPRODUCED`: the gateway runs and reports 11 workers.
- A gateway that ended for another reason or runs with another value fails the
  run.

## Not covered

Other options that set a number of threads. The test does not check that each
worker processes a bucket.
