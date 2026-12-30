# Data log blocks all threads

## Defect

A gateway of a zone that others replicate writes an entry to the data log when a shard of
a bucket changes. While one request writes the entry for a shard, other requests for this
shard wait. In the affected versions the first one gives its thread back during the write,
but the others keep theirs. If they have all threads, no thread is left to continue the
first request, and the gateway answers nobody any more (Ceph Tracker 63373).

`RGWDataChangesLog::add_entry` in
[v18.2.2 rgw_datalog.cc](https://github.com/ceph/ceph/blob/v18.2.2/src/rgw/driver/rados/rgw_datalog.cc)
passes its coroutine to `push`, and the others call `cond->wait()`.
[v18.2.4](https://github.com/ceph/ceph/blob/v18.2.4/src/rgw/driver/rados/rgw_datalog.cc)
passes `null_yield`, so that the first one keeps its thread too and always goes on. Quincy
does the same ([v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_datalog.cc)).

Quincy does not have the defect. Reef has it from 18.2.0 and is corrected in 18.2.4.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/datalog_add_entry_deadlock
```

Two clusters with one gateway each are two zones of one zonegroup. The pool of the logs of
the first zone is alone on one of its two OSDs. A first upload creates the pools of the
index and the data before, so that they are on the other one. The test checks the place of
all pools again after each pause. The gateways run with four threads.

1. As the control, the test pauses this OSD for ten seconds and sends one upload to the
   first gateway. It waits for no other upload and must succeed after the pause.
2. The trigger is the same pause with twelve uploads of one object to a new bucket. No
   upload may end during the pause.
3. After the pause the pool of the logs must accept a write, before and after the uploads
   have ended. The uploads have 80 seconds for this. The test then sends another request.
   The process of the gateway must still run.

## Result

- `REPRODUCED`: the client gives up all uploads and the other request after its timeout.
- `NOT_REPRODUCED`: all uploads and the other request succeed.
- Any other combination, and any other error of a connection, fail the run.

## Not covered

The first use of a log object, which holds a mutex in the same way, is not told apart from
the case above.
