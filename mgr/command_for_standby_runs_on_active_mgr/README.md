# Manager command for a named standby

## Defect

A client of librados can name the manager that must run a command. In the affected versions the
active manager runs the command also when the client names a standby (Ceph Tracker 83015). The
client gets a normal answer, but from the wrong daemon.

`MgrClient::start_tell_command` moves the name into the pending command, and then reads the
moved name to compare it with the active manager. The name is empty at this point, which means
any manager. See
[v21.2.2 MgrClient.cc](https://github.com/ceph/ceph/blob/v21.2.2/src/mgr/MgrClient.cc).

Umbrella has the defect from 21.2.0 on. Tentacle copies the name and does not have it. No
release has a correction. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mgr/command_for_standby_runs_on_active_mgr
```

The cluster has an active manager and a standby. Each client first runs another command, so
that it has a session with the active manager. Then it sends `config show` to a manager by its
name. The answer has the name of the daemon that gave it.

1. As the control, the client names the active manager, which must answer.
2. The trigger is the same command for the standby. The client waits 20 seconds for an answer.

## Result

- `REPRODUCED`: the command for the standby has an answer from the active manager.
- `NOT_REPRODUCED`: the command has no answer, because it waits for the standby to become
  active.

An answer from another daemon, an error, or a change of the active manager fails the run.

## Not covered

The `ceph tell` command with the name of a standby.
