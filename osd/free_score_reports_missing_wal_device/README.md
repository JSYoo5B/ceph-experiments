# Free space scores and devices that an OSD does not have

## Defect

`ceph-bluestore-tool free-score` prints how fragmented the free space of each device of a
stopped OSD is, and `free-dump` prints the free space itself. Without a choice of the
device, the affected versions ask for the data, DB and WAL devices of every OSD. For a
device that the OSD does not have, they print a failure after the good answers (Ceph
Tracker 77462).

The handling of `free-score` in
[v20.2.6 bluestore_tool.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/os/bluestore/bluestore_tool.cc) asks for all three.
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/os/bluestore/bluestore_tool.cc) skips a device whose file is not there.

Umbrella is corrected in 21.2.1. The older series have no correction up to Quincy 17.2.8,
Reef 18.2.8, Squid 19.2.9 and Tentacle 20.2.6.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run osd/free_score_reports_missing_wal_device
```

`ceph-osd --mkfs` makes the stores of three OSDs in files, and no daemon uses them. The
test runs `free-score` and `free-dump` for each store.

1. As the control, both commands must answer for all devices of a store with data, DB and
   WAL files, without a failure.
2. The trigger is a store with a data file only, and one with data and DB files.

The stores share the cluster, because the commands only read the files of one store.

## Result

- `REPRODUCED`: both commands answer for the devices of a store that lacks some, and also
  print `failure querying` for each device that is missing. Their exit status is 0.
- `NOT_REPRODUCED`: they answer for the devices of the store and print no failure.
- Any other result, and a failure for only one of the two stores, fails the run.

## Not covered

The option `--allocator`, and stores of an OSD that has served I/O.
