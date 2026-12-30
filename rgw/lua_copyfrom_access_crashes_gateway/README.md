# Lua script of RGW that reads the source of a copy

## Defect

A Lua script of the gateway can read the source of a copy request in
`Request.CopyFrom`. In the affected versions reading a field of this table
crashes radosgw (Ceph Tracker 59381).

The table needs a pointer to the request. In
[v18.2.2 rgw_lua_request.cc](https://github.com/ceph/ceph/blob/v18.2.2/src/rgw/rgw_lua_request.cc)
its creation leaves out an argument, so the pointer is taken for a flag and the
table has none. The access to a field then follows a null pointer.
[v18.2.4](https://github.com/ceph/ceph/blob/v18.2.4/src/rgw/rgw_lua_request.cc)
passes all arguments.

Quincy is corrected in 17.2.8 and Reef in 18.2.4.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/lua_copyfrom_access_crashes_gateway
```

One cluster with one OSD, one gateway and two buckets. The gateway logs at level
20, because it writes the messages of scripts at this level.

1. As a control, a copy from one bucket to the other must succeed without a
   script.
2. `radosgw-admin script put` installs [copy_source.lua](copy_source.lua) in the
   `postRequest` context. It logs each operation and, for a copy,
   `Request.CopyFrom.Object.Name`. As a control, it must run for a plain PUT.
3. The trigger is the same copy to another key.
4. The test then waits until the script has logged the source or the gateway has
   ended, for at most one minute.

## Result

- `REPRODUCED`: the gateway ended, its log reports a segmentation fault, and the
  script did not log the source.
- `NOT_REPRODUCED`: the copy succeeded, the script logged the name of the source
  object, and the gateway is running.
- A gateway that ended for another reason, a script without a message and a failed
  copy fail the run.

## Not covered

The other fields of `Request.CopyFrom` and the `preRequest` context. The test does
not restart the crashed gateway.
