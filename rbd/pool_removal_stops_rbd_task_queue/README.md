# RBD task of a deleted pool

## Defect

The manager runs long RBD operations in the background, such as the flatten of a
clone, as tasks of one queue. In the affected versions the queue stops for all
pools when it reaches a task whose pool was deleted (Ceph Tracker 52932). Later
tasks wait until the manager module starts again.

`TaskHandler.execute_task` in
[v17.2.5 task.py](https://github.com/ceph/ceph/blob/v17.2.5/src/pybind/mgr/rbd_support/task.py)
removes the task if its pool is gone, but passes the handle of the pool, which was
never opened. The exception ends the only thread of the queue.
[v17.2.6](https://github.com/ceph/ceph/blob/v17.2.6/src/pybind/mgr/rbd_support/task.py)
removes such a task only from the memory of the manager.

Quincy is corrected in 17.2.6, and Reef has the correction from its first
release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rbd/pool_removal_stops_rbd_task_queue
```

One cluster with one OSD and two pools with small images, each with clones. One
pool also has a clone of an empty image of 1 TiB, whose flatten takes long because
it looks at every object.

1. As controls, a flatten task in each pool must be done.
2. The test queues the flatten of the large clone and, behind it, one in the other
   pool. It deletes this pool. The first task must be running before and after the
   deletion.
3. After the slow task the test waits 15 seconds, in which the manager reaches the
   task of the deleted pool. It then queues the flatten of a small clone in the
   pool that is left and waits at most one minute for it.

## Result

- `REPRODUCED`: the queue has exactly the task of the deleted pool and the last one,
  neither is running, the manager never tried the last one, and its clone still has
  its parent.
- `NOT_REPRODUCED`: the last clone is flattened, and the queue is empty.
- Any other combination fails the run, such as a last task that failed and waits for
  another attempt.

## Not covered

Other kinds of tasks, and the restart of the manager module, which starts the
queue again.
