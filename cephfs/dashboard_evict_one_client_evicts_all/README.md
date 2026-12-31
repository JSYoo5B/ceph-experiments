# Eviction of one client in the Dashboard

## Defect

The Dashboard lists the clients of a filesystem and can evict one of them. In the
affected versions this evicts every client (Ceph Tracker 59418).

`CephFS._evict` in
[v17.2.6 cephfs.py](https://github.com/ceph/ceph/blob/v17.2.6/src/pybind/mgr/dashboard/controllers/cephfs.py)
sends the ID of the client to the MDS as the parameter `id`. The command
`client evict` only reads `filters`, and without a filter it takes all sessions.
[v17.2.7](https://github.com/ceph/ceph/blob/v17.2.7/src/pybind/mgr/dashboard/controllers/cephfs.py)
sends the ID as a filter.

Quincy is corrected in 17.2.7, and Reef has the correction from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/dashboard_evict_one_client_evicts_all
```

One cluster with one OSD, one filesystem and the Dashboard with an administrator.
Each case starts two new clients that write to a file each and flush it twice in a
second, and evicts one of them. The cases share the cluster, because each looks only at
its own clients.

- In the control the test evicts the client with `ceph tell mds client evict` and the
  filter `id=`. The other one must keep its session and write.
- In the other case it sends a `DELETE` request to the API of the Dashboard, which must
  list both clients before.

After 20 seconds the test reads the sessions of the MDS and whether the clients write.

## Result

- `REPRODUCED`: both clients have lost their session and cannot write.
- `NOT_REPRODUCED`: only the chosen client has.
- Any other combination fails the run.

## Not covered

The web page of the Dashboard, which uses the same request.
