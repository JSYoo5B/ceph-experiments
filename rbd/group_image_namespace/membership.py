import json
import subprocess
import sys

# The pool and the namespace that the namespace options select.
pool, namespace = sys.argv[1:]
selected = pool + "/" + namespace


def run(*args):
    result = subprocess.run(args, text=True, capture_output=True, timeout=30)
    if result.returncode:
        sys.stderr.write(result.stderr)
        result.check_returncode()
    return result.stdout.strip()


def members(prefix, group):
    rows = json.loads(
        run("rbd", "group", "image", "list", prefix + "/" + group, "--format", "json")
    )
    return sorted((row["pool"], row["namespace"], row["image"]) for row in rows)


def both(group):
    return members(selected, group), members(pool, group)


def require_members(group, expected):
    observed = both(group)
    if observed != expected:
        raise ValueError(("unexpected group membership", group, expected, observed))


def spec(prefix, group, operation):
    run("rbd", "group", "image", operation, prefix + "/" + group, prefix + "/" + group + "-img")


def options(operation):
    run(
        "rbd",
        "group",
        "image",
        operation,
        "--group-pool",
        pool,
        "--group-namespace",
        namespace,
        "--group",
        "flags",
        "--image-pool",
        pool,
        "--image-namespace",
        namespace,
        "--image",
        "flags-img",
    )


run("rbd", "pool", "init", pool)
run("rbd", "namespace", "create", selected)
for group in ("spec", "flags"):
    for prefix in (pool, selected):
        run("rbd", "group", "create", prefix + "/" + group)
        run("rbd", "create", prefix + "/" + group + "-img", "--size", "1M")
    require_members(group, ([], []))

spec(selected, "spec", "add")
require_members("spec", ([(pool, namespace, "spec-img")], []))
spec(selected, "spec", "remove")
require_members("spec", ([], []))

named_member = [(pool, namespace, "flags-img")]
default_member = [(pool, "", "flags-img")]
options("add")
after_add = both("flags")
# Seed both memberships, independently of the add outcome.
for prefix, existing in zip((selected, pool), after_add):
    if not existing:
        spec(prefix, "flags", "add")
require_members("flags", (named_member, default_member))
options("remove")
after_remove = both("flags")
print(json.dumps({"add": after_add, "remove": after_remove}))
