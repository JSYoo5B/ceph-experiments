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

Run `go run ./cmd/experiment run rbd/group_image_namespace` from the repository
root with Docker. The selected image supplies one OSD, an administrative client,
Python 3 and the Ceph CLI. The cluster and all its storage are disposable.

The test creates matching groups and images in the default and selected
namespaces of one pool. A positional add must populate only the selected
group and a positional remove must restore both groups to empty. A second
pair starts empty for explicit add. The test then fills the missing membership
positionally and verifies both groups are full before explicit remove.
This makes the two results independent.

## Result

For each operation the test checks the pool, namespace and image in both
JSON listings. Changing only the default group means `REPRODUCED`. Changing
only the selected group means `NOT_REPRODUCED`. Command failures, failed
controls and all other memberships fail the test.

## Not covered

The test does not cover mixed positional and explicit arguments or groups spanning
multiple pools.
