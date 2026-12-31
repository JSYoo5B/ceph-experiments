# Lowers the number of file descriptors that the radosgw of this container may have to
# argv[1] more than it has open. Prints the new limit.
import glob
import os
import resource
import sys

for path in glob.glob("/proc/[0-9]*/comm"):
    with open(path) as file:
        if file.read().strip() == "radosgw":
            gateway = int(path.split("/")[2])
            break
else:
    sys.exit("radosgw does not run")

limit = len(os.listdir("/proc/%d/fd" % gateway)) + int(sys.argv[1])
hard = resource.prlimit(gateway, resource.RLIMIT_NOFILE)[1]
resource.prlimit(gateway, resource.RLIMIT_NOFILE, (limit, hard))
print(limit)
