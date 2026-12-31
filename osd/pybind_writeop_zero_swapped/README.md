# The range that WriteOp.zero of the Python binding zeroes

## Defect

A Python program can zero a part of an object with `WriteOp.zero(offset, length)`. The
affected versions of the binding swap the two numbers (Ceph Tracker 67471). The
operation succeeds, but it destroys other data and leaves the requested range.

`WriteOp.zero` in
[v19.2.3 rados.pyx](https://github.com/ceph/ceph/blob/v19.2.3/src/pybind/rados/rados.pyx)
passes the length before the offset to `rados_write_op_zero`.
[v19.2.4](https://github.com/ceph/ceph/blob/v19.2.4/src/pybind/rados/rados.pyx)
passes them in the right order.

Quincy and Reef have no correction. Squid is corrected in 19.2.4, and Tentacle has
the correction from its first release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run osd/pybind_writeop_zero_swapped
```

One cluster with one OSD and a replicated pool. The Python binding is the one of the
image under test. Each case has an object with 64 KiB of `0xAA`, which must have no
zeros. A program zeroes a range of it with `WriteOp.zero`, and the test reads the object
again.

1. As the control, it zeroes 8 KiB at the offset 8 KiB. Swapped numbers are the same
   there, so this range must have the zeros on every version.
2. The trigger is a call with the offset 32768 and the length 4096.

## Result

- `REPRODUCED`: the object has zeros from 4096 to 36863, which is the range with
  swapped numbers.
- `NOT_REPRODUCED`: it has zeros from 32768 to 36863 only.
- Zeros in any other place, or before the call, fail the run.

## Not covered

The C and C++ interfaces, and other methods of `WriteOp`.
