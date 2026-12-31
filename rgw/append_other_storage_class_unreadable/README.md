# RGW append with another storage class

## Defect

RGW can append data to an object. The object keeps the storage class of its first
part. In the affected versions an append with another class to an object that was
stored without one succeeds, but the object cannot be read afterwards
(Ceph Tracker 53902).

`AppendObjectProcessor::prepare` in
[v17.2.7 rgw_putobj_processor.cc](https://github.com/ceph/ceph/blob/v17.2.7/src/rgw/rgw_putobj_processor.cc)
takes the class from the object. If the object has none, the class of the request
stays, and the new data goes to the pool of this class. A read looks for it in
the pool of `STANDARD`.
[v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_putobj_processor.cc)
sets `STANDARD` in this case.

Quincy is corrected in 17.2.8, and Reef has the correction from its first
release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/append_other_storage_class_unreadable
```

One cluster with one OSD, one gateway and a storage class `COLD` with a data pool
of its own. The test makes two objects with two appends of 1 MiB each. The first
append names no class. The objects use one cluster, because neither changes it for
the other.

1. As the control, the second append to one object names no class either. A read
   must return both parts.
2. The trigger is a second append with the class `COLD` to the other object. The
   test then reads this object.

All appends must succeed. The log shows the objects of both pools.

## Result

- `REPRODUCED`: the object cannot be found, or the answer ends before the second
  part.
- `NOT_REPRODUCED`: the answer has both parts.
- Any other answer fails the run.

## Not covered

An object whose first append names a class.
