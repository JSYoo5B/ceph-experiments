# Authorization of a client that already has other rights

## Defect

`ceph fs authorize` gives a client access to a filesystem. If the client exists, the monitor
adds the new rights to the old ones and writes all of them again. It drops parts of the old
rights (Ceph Tracker 82226):

- A right for one pool or one namespace becomes a right for all pools.
- All rights on the monitors, `allow *`, become the right to read.

The command succeeds without a warning.

`OSDCapGrant::to_string` in
[v21.2.2 OSDCap.cc](https://github.com/ceph/ceph/blob/v21.2.2/src/osd/OSDCap.cc) writes no pool
and no namespace. `MonCapGrant::to_string` in
[MonCap.cc](https://github.com/ceph/ceph/blob/v21.2.2/src/mon/MonCap.cc) writes only the first
right that it finds.

The update of an existing client arrived with the defect in Squid 19.2.0. Older releases refuse
the command. No release has a correction. [experiment.json](experiment.json) lists the
comparison set.

## Procedure

```sh
./experiment run mon/fs_authorize_changes_existing_caps
```

One cluster with a filesystem and the pools `tc-own` and `tc-other`. A client has `allow *` on
the monitors and `allow rw pool=tc-own namespace=tc-space` on the OSDs.

1. As the control, the client writes an object to its namespace and changes the central
   configuration. A write to `tc-other` must be refused.
2. The trigger is `ceph fs authorize` for this client.
3. The test reads the capabilities and tries the same three actions again.

## Result

- `REPRODUCED`: the client can write to `tc-other` and can no longer change the configuration.
- `NOT_REPRODUCED`: the client has its old capabilities and the same access as before. In 18.2.8
  this is because the monitor refuses the command.

Any other combination fails the run.

## Not covered

Other parts of a capability, such as an object prefix, a profile or a network.
