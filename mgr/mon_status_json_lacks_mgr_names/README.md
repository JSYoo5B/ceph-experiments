# Names of the managers in the structured cluster status

## Defect

The plain output of `ceph status` names the active manager and the standbys, and shows for
how long the active one has been active. The structured output of the affected versions
has only the number of standbys (Ceph Tracker 78182). A program has to read the plain text
or run a second command.

`MgrMap::print_summary` in
[v20.2.6 MgrMap.h](https://github.com/ceph/ceph/blob/v20.2.6/src/mon/MgrMap.h) and
[v21.2.0 MgrMap.cc](https://github.com/ceph/ceph/blob/v21.2.0/src/mon/MgrMap.cc) prints them only as text.
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/mon/MgrMap.cc) also puts `active_name`, `active_since` and `standbys` in the structured output.

Umbrella has them from 21.2.1. The older series do not have them up to Quincy 17.2.8, Reef
18.2.8, Squid 19.2.9 and Tentacle 20.2.6.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mgr/mon_status_json_lacks_mgr_names
```

One cluster with one monitor and one manager. The test starts two more managers, which
become standbys. All formats are read from this cluster.

1. As the control, the plain status must have the same names as `ceph mgr dump`.
2. The trigger is `ceph status` in the formats `json`, `json-pretty` and `xml`.

## Result

- `REPRODUCED`: all three formats have the number of standbys, but no name and no time.
- `NOT_REPRODUCED`: all three have the names of the plain status, and a time for the
  active manager.
- Any other result fails the run, also if only some of the formats lack the names.

## Not covered

The value of the time, and a cluster without an active manager.
