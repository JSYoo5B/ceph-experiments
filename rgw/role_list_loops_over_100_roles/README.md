# Listing of more than 100 RGW roles

## Defect

`radosgw-admin role list` must print every role of the zone once. In the
affected versions it never ends when there are more than 100 roles, and prints
all the roles that it has read so far again and again (Ceph Tracker 76776).

The command reads pages of up to 100 roles until the marker for the next page is
empty. Two faults come together:

- The command passes the same string as the marker of the page and as the output
  for the next marker. `list_tenant` in
  [v20.2.4 role.cc](https://github.com/ceph/ceph/blob/v20.2.4/src/rgw/driver/rados/role.cc)
  sets the output only if there is another page, so the marker of the last page
  stays and that page is read again.
- `list_tenant` appends each page to the list of roles. `ROLE_LIST` in
  [v20.2.4 radosgw-admin.cc](https://github.com/ceph/ceph/blob/v20.2.4/src/rgw/radosgw-admin/radosgw-admin.cc)
  never clears this list and prints all of it after each page. With 150 roles it
  prints 100, then 150, 200, 250 and so on.

[v20.2.5 radosgw-admin.cc](https://github.com/ceph/ceph/blob/v20.2.5/src/rgw/radosgw-admin/radosgw-admin.cc)
corrects both. Before each page it copies the marker, and clears the list of roles
and the next marker. With a correction of the marker alone, the command would end
but print 250 roles for 150.

Reef does not read pages. Squid does, but `RadosStore::list_roles` in
[v19.2.8 rgw_sal_rados.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/rgw/driver/rados/rgw_sal_rados.cc)
clears the marker after the last page, so its listing ends. Tentacle has the
defect from 20.2.0 to 20.2.4, and Umbrella has the correction from 21.2.0.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/role_list_loops_over_100_roles
```

One cluster with one OSD and one gateway. The roles are created with the IAM API
of the gateway by a user with the `roles` capability.

1. As the control, `radosgw-admin role list` must end and print each of 50 roles
   once.
2. The trigger is the same command with 150 roles. It is stopped after 1000
   printed roles or one minute.

## Result

- `REPRODUCED`: the command printed 1000 roles, repeating the ones that exist,
  and did not end.
- `NOT_REPRODUCED`: the command ended successfully and printed each of the 150
  roles once.
- Any other listing, such as one page or a command that hangs without output,
  fails the run.

## Not covered

Roles of an account (`--account-id`), which another function lists, and the
`--max-entries` option.
