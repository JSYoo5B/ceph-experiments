# Gap list and keys with an underscore

## Defect

The tool `rgw-gap-list` reports objects whose data is lost. It compares the RADOS objects
that should exist with the output of `rados ls`. RGW stores a key that begins with an
underscore with a locator, and `rados ls` prints the locator after the name. The affected
versions compare the whole line, so that the names never match, and report the object as
lost (Ceph Tracker 80918).

`rados_ls` in
[v21.2.0 rgw-gap-list](https://github.com/ceph/ceph/blob/v21.2.0/src/rgw/rgw-gap-list) sorts the
output as it is. [v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/rgw/rgw-gap-list)
removes the locator first.

Umbrella is corrected in 21.2.1. The older series have no correction up to Quincy 17.2.8,
Reef 18.2.8, Squid 19.2.9 and Tentacle 20.2.6.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/gap_list_reports_existing_objects
```

One cluster with one OSD and one gateway. A bucket has the objects `_underscore`, `large`
and `small`. The object `large` has 8 MiB, so that a part of its data is in a tail object.

1. The test runs `rgw-gap-list`. All objects can be read, so that it should report none.
2. As the control, the test removes the tail object of `large` and runs the tool again.
   The tool must now report `large` and never `small`.

## Result

- `REPRODUCED`: the tool reports `_underscore` both times.
- `NOT_REPRODUCED`: it reports nothing at first, and only `large` after the removal.
- Any other report fails the run.

## Not covered

Objects with a locator for other reasons, and the option for several threads.
