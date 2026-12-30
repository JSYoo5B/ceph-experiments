# Destruction of an OSD during a config-key change

## Defect

`ceph osd destroy` also removes the config-keys of the OSD. In the affected
versions the leader of the monitors aborts if another change of a config-key is
still on its way to the other monitors (Ceph Tracker 59813).

`KVMonitor::do_osd_destroy` in
[v18.2.4 KVMonitor.cc](https://github.com/ceph/ceph/blob/v18.2.4/src/mon/KVMonitor.cc)
proposes the removal at once. During a proposal the service has no next change to
which it could add, and `PaxosService::propose_pending` asserts that there is one.
`OSDMonitor::prepare_command_osd_destroy` in
[v18.2.5 OSDMonitor.cc](https://github.com/ceph/ceph/blob/v18.2.5/src/mon/OSDMonitor.cc)
first looks whether the service can be written. If not, it queues the command until then
and returns `-EAGAIN`. Its caller compares this with the positive `EAGAIN`, so the client
gets `EAGAIN` as an answer too. The monitor later runs the queued command by itself.

Quincy has no correction. Reef is corrected in 18.2.5, and Squid has the correction
from its first release. [experiment.json](experiment.json) lists the comparison
set.

## Procedure

```sh
./experiment run mon/osd_destroy_during_kv_proposal_mon_abort
```

One cluster with three monitors and three OSDs, of which the test stops two and
gives each a config-key. Every packet of the leader to the other monitors gets a
delay of two seconds, so a change needs at least this time. The lease of the
monitors is five seconds, and the quorum stays. The clients connect to the leader
and send `osd destroy-actual`, the command that the manager sends to the monitors
for `ceph osd destroy`.

1. As a control, one OSD must be destroyed with the delay and without another
   change.
2. The trigger is a new config-key and, 1.5 seconds later, the destruction of the
   other OSD. The leader can wait up to one second before it proposes a change, and
   the change then needs two seconds, so it is on its way at this moment.
3. A client that gets `EAGAIN` sends its command again. The fixed versions give this
   answer to the destruction while the other change is on its way, which shows that
   both met. The second request can find the OSD destroyed by the queued command, and
   then succeeds too. A version that only waits would give no `EAGAIN`, and the run would
   fail, because it could not show that both met.
4. The test reads the state and the log of the leader.

## Result

- `REPRODUCED`: the leader ended with the failed assertion `have_pending`.
- `NOT_REPRODUCED`: the leader runs, and both commands succeeded, the destruction
  after at least one `EAGAIN`.
- A leader that ended for another reason, a command that failed and a destruction
  that did not meet the other change fail the run.

## Not covered

`ceph osd purge`, which takes the same path.
