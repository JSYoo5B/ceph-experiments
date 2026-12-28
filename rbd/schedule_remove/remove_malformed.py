import json
import subprocess


def check_handler(handler):
    base = ["rbd"] + handler.split() + ["schedule"]

    def run(*args, check=True):
        return subprocess.run(base + list(args), capture_output=True, text=True,
                              timeout=30, check=check)

    def listing():
        return json.loads(run("ls", "-R", "--format", "json").stdout)

    codes = []

    def malformed(expected):
        for args in (["dummy"], ["1d", "dummy"]):
            result = run("remove", *args, check=False)
            codes.append(result.returncode)
            if listing() != expected:
                raise RuntimeError((handler, args, "policy changed", result))

    if listing() != []:
        raise RuntimeError((handler, "expected empty policy"))
    malformed([])
    run("add", "2d")
    try:
        present = listing()
        if not isinstance(present, list) or len(present) != 1:
            raise RuntimeError((handler, present))
        malformed(present)
    finally:
        run("remove", "2d")
    if listing() != []:
        raise RuntimeError((handler, "policy not restored"))
    return codes


print(json.dumps({h: check_handler(h) for h in ("trash purge", "mirror snapshot")}))
