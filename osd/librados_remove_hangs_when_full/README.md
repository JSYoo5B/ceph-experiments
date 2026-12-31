# Removal of an object from a full pool

## Defect

A full pool holds writes back until there is room. A client must still be able to
remove objects, because this is how it makes room. In the affected versions
`rados_remove`, the default remove call of librados, waits like a write and gets
no answer while the pool is full (Ceph Tracker 64558).

`IoCtxImpl::remove` in
[v18.2.4 IoCtxImpl.cc](https://github.com/ceph/ceph/blob/v18.2.4/src/librados/IoCtxImpl.cc)
means to force the removal, but passes a flag of the librados API where a flag of
the OSD protocol is expected.
[v18.2.5](https://github.com/ceph/ceph/blob/v18.2.5/src/librados/IoCtxImpl.cc)
passes the right one.

Quincy is corrected in 17.2.8, Reef in 18.2.5 and Squid in 19.2.1.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run osd/librados_remove_hangs_when_full
```

One cluster with one OSD and one pool. The client of the same version writes with
the `rados` command and removes with the Python binding, whose `remove_object` calls
`rados_remove`. Both wait at most 20 seconds for an answer.

1. As controls, a write and a removal must succeed while the pool is not full.
2. The client writes 8 objects, and the pool gets a quota of 5 objects. The test
   waits until the monitors report that the quota is exceeded. As a control, a
   write must get no answer.
3. The trigger is the removal of one of the objects. The pool must still be full
   after it.

## Result

- `REPRODUCED`: the removal got no answer, and the object is still there.
- `NOT_REPRODUCED`: the removal succeeded, and the object is gone.
- An answer that contradicts the object and any other error fail the run.

## Not covered

A cluster that is full because its OSDs are, and the asynchronous remove calls of
librados. The test does not wait longer than 20 seconds for the removal.
