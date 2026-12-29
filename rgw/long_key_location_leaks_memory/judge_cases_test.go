package long_key_location_leaks_memory_test

import (
	"strings"
	"testing"
)

func TestJudge(t *testing.T) {
	short := location{40, 40, 40, true}
	for name, c := range map[string]struct {
		short, long      location
		symptom, failure bool
	}{
		"other bytes in an invalid document": {short, location{1050, 1050, 1023, false}, true, false},
		"other bytes in a valid document":    {short, location{1050, 1060, 1023, true}, true, false},
		"the address is right":               {short, location{1050, 1050, 1050, true}, false, false},
		"the address is only cut off":        {short, location{1050, 1023, 1023, true}, false, true},
		"the address differs before":         {short, location{1050, 1050, 20, true}, false, true},
		"the address is too short":           {short, location{1000, 1000, 1000, true}, false, true},
		"there is no address":                {short, location{1050, 0, 0, true}, false, true},
		"the short address is wrong":         {location{40, 40, 20, true}, location{1050, 1050, 1050, true}, false, true},
	} {
		symptoms, err := judge(c.short, c.long)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}

func TestCompare(t *testing.T) {
	want := strings.Repeat("a", 1050)
	for name, c := range map[string]struct {
		body string
		want location
	}{
		"right":      {"<R><Location>" + want + "</Location></R>", location{1050, 1050, 1050, true}},
		"other data": {"<R><Location>" + want[:1023] + "\x00\xff" + "</Location></R>", location{1050, 1025, 1023, false}},
		"missing":    {"<R></R>", location{1050, 0, 0, true}},
	} {
		if got := compare(c.body, want); got != c.want {
			t.Errorf("%s: got %+v, want %+v", name, got, c.want)
		}
	}
}
