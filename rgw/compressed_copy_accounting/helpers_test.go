package compressed_copy_accounting

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func TestCopyError(t *testing.T) {
	const ns = `xmlns="http://s3.amazonaws.com/doc/2006-03-01/"`
	for body, ok := range map[string]bool{
		`<?xml version="1.0" encoding="UTF-8"?><CopyObjectResult ` + ns + `><ETag>"e"</ETag></CopyObjectResult>`: true,
		`<CopyObjectResult><ETag>"e"</ETag></CopyObjectResult>`:                                                  true,
		`<CopyObjectResult/>`:                         false,
		`<CopyObjectResult><ETag>"e"</ETag>`:          false,
		`<Error><Code>InternalError</Code></Error>`:   false,
		`<Error ` + ns + `><Code>Slow</Code></Error>`: false,
		"": false,
	} {
		if err := copyError([]byte(body)); (err == nil) != ok {
			t.Errorf("%q: %v", body, err)
		}
	}
}

func TestCheckStored(t *testing.T) {
	data := []byte("test")
	cold := observation{Class: "COLD", Raw: 4, RawStatistics: 4, Data: data}
	attribute := harness.Decode[*compression](t, `{"compression_type": "zlib", "orig_size": 4, "blocks": [{"len": 1}, {"len": 1}]}`)
	compressed := observation{Compression: attribute, Class: "STANDARD", Raw: 2, RawStatistics: 2, Data: data}
	defaultClass := compressed
	defaultClass.Class = ""
	with := func(o observation, change func(*observation)) observation {
		change(&o)
		return o
	}
	for name, c := range map[string]struct {
		observation observation
		class       string
		ok          bool
	}{
		"uncompressed in COLD":     {cold, "COLD", true},
		"compressed in STANDARD":   {compressed, "STANDARD", true},
		"no class for the default": {defaultClass, "STANDARD", true},
		"compressed in COLD":       {with(compressed, func(o *observation) { o.Class = "COLD" }), "COLD", false},
		"in the other class":       {compressed, "COLD", false},
		"uncompressed in STANDARD": {with(cold, func(o *observation) { o.Class = "STANDARD" }), "STANDARD", false},
		"other data":               {with(cold, func(o *observation) { o.Data = []byte("xxxx") }), "COLD", false},
		"different raw sizes":      {with(cold, func(o *observation) { o.RawStatistics = 2 }), "COLD", false},
		"blocks of another size":   {with(compressed, func(o *observation) { o.Raw, o.RawStatistics = 3, 3 }), "STANDARD", false},
	} {
		if err := checkStored(c.observation, c.class, data); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
