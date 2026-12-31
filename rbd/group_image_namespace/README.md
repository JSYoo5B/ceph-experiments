# Namespace selection in RBD group membership commands

## Defect

In Reef 18.2.4 and Squid 19.2.0, the CLI declares `--group-namespace` and
`--image-namespace` but the shared parser looks for the unprefixed namespace
key. A successful command can change a same-named group and image in the
default namespace. Reef 18.2.5 and Squid 19.2.1 pass each option's own key to
the parser (Ceph Tracker 69324). Compare `src/tools/rbd/action/Group.cc` and
`src/tools/rbd/Utils.cc` at those tags. The mismatch is already present in
v14.2.0. The v13.2.0 CLI lacks these options, so it cannot serve as a
pre-defect control.

## Procedure

Run `./experiment run rbd/group_image_namespace` from the repository
root with Docker. The selected image supplies one OSD, an administrative client
and the Ceph CLI. The cluster and all its storage are disposable.

Each case creates a group and an image of the same names in the default and the
selected namespace of one pool. An add starts with two empty groups. A remove starts
with the image of its own namespace in each group, which the test adds positionally.
The add and the remove do not depend on each other, and the cases share the cluster.

As the controls, a positional add and a positional remove must change only the group
in the selected namespace. The triggers are the same commands with explicit options
for the pool, the namespace, the group and the image.

## Result

For each operation the test checks the pool, namespace and image in both
JSON listings. Changing only the default group means `REPRODUCED`. Changing
only the selected group means `NOT_REPRODUCED`. Command failures, failed
controls and all other memberships fail the test.

## Not covered

The test does not cover mixed positional and explicit arguments or groups spanning
multiple pools.
