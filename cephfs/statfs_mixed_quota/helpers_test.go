package statfs_mixed_quota

import "testing"

func TestCapacity(t *testing.T) {
	for name, c := range map[string]struct {
		quotas quotas
		want   capacity
	}{
		"own quota":        {quotas{Bytes: byteQuota}, capacity{16, 15, 15}},
		"quota of parent":  {quotas{ParentBytes: byteQuota, Files: fileQuota}, capacity{16, 14, 14}},
		"own before other": {quotas{ParentBytes: 2 * byteQuota, Bytes: byteQuota}, capacity{16, 15, 15}},
	} {
		if got := c.quotas.capacity(); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func TestCheckConditions(t *testing.T) {
	q := quotas{ParentBytes: byteQuota, Files: fileQuota}
	for name, c := range map[string]struct {
		change func(*observation)
		holds  bool
	}{
		"all hold":                           {func(*observation) {}, true},
		"the directory reports the pool":     {func(o *observation) { o.Directory.Capacity = o.Unlimited.Capacity }, true},
		"no client":                          {func(o *observation) { o.Client = 0 }, false},
		"the client that prepared":           {func(o *observation) { o.Client = 1 }, false},
		"client_quota is off":                {func(o *observation) { o.ClientQuota = "false" }, false},
		"client_quota_df is off":             {func(o *observation) { o.QuotaDF = "false" }, false},
		"two paths are one inode":            {func(o *observation) { o.Directory.Inode = o.Parent.Inode }, false},
		"the directory has no file quota":    {func(o *observation) { o.Directory.Files = 0 }, false},
		"the directory has a byte quota":     {func(o *observation) { o.Directory.Bytes = byteQuota }, false},
		"the parent has no byte quota":       {func(o *observation) { o.Parent.Bytes = 0 }, false},
		"a set quota is absent":              {func(o *observation) { o.Parent.BytesPresent = false }, false},
		"a quota is present without a value": {func(o *observation) { o.Unlimited.BytesPresent = true }, false},
		"the files are not counted":          {func(o *observation) { o.Parent.Used = fileBytes }, false},
		"another block size":                 {func(o *observation) { o.Directory.BlockSize = 4096 }, false},
		"the parent reports the pool":        {func(o *observation) { o.Parent.Capacity = o.Unlimited.Capacity }, false},
		"the pool is as small as the quota":  {func(o *observation) { o.Unlimited.Capacity.Blocks = byteQuota / block }, false},
	} {
		pool := capacity{2400, 2391, 2391}
		o := observation{Client: 2, ClientQuota: "true", QuotaDF: "true",
			Unlimited: directory{Inode: 10, Used: 2 * fileBytes, BlockSize: block, Capacity: pool},
			Parent:    directory{Inode: 11, Bytes: byteQuota, BytesPresent: true, FilesPresent: true, Used: 2 * fileBytes, BlockSize: block, Capacity: capacity{16, 14, 14}},
			Directory: directory{Inode: 12, Files: fileQuota, BytesPresent: true, FilesPresent: true, Used: fileBytes, BlockSize: block, Capacity: capacity{16, 14, 14}},
		}
		c.change(&o)
		if err := checkConditions(o, q, 1); (err == nil) != c.holds {
			t.Errorf("%s: %v", name, err)
		}
	}
}
