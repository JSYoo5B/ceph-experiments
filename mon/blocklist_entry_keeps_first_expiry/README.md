# New expiry time for an entry of the blocklist

## Defect

An entry of the blocklist refuses a client until its expiry time. An administrator can add
the same entry again to change this time. The command succeeds, but the entry keeps the first
time (Ceph Tracker 85690). A client can thus come back earlier than the administrator expects,
or stays refused for longer.

`OSDMap::apply_incremental` in
[v21.2.2 OSDMap.cc](https://github.com/ceph/ceph/blob/v21.2.2/src/osd/OSDMap.cc) uses
`insert` for the new entries, which does not change an existing one.

All releases from Quincy to Umbrella have the defect, and none has a correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/blocklist_entry_keeps_first_expiry
```

One cluster and four entries: two addresses and two ranges of addresses. For each, the test
reads the expiry time from the OSD map.

1. The trigger is the second `ceph osd blocklist add` for the same entry. One address and one
   range get an hour instead of ten minutes, and the others ten minutes instead of an hour.
2. As the control, the test removes each entry and adds it with the second duration. The
   expiry time must be the new one.

## Result

- `REPRODUCED`: all four entries keep the first expiry time.
- `NOT_REPRODUCED`: all four entries have the time of the second command.

A mix of both fails the run.

## Not covered

The end of an entry, and clients with an entry.
