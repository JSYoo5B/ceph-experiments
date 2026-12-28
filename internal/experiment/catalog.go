package experiment

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// ManifestName is the manifest's file name in an experiment's directory.
const ManifestName = "experiment.json"

// OfficialImage returns the official image of a Ceph version.
func OfficialImage(version string) string { return "quay.io/ceph/ceph:v" + version }

// Case is one experiment.
type Case struct {
	// ID is the directory, <service>/<case>.
	ID string
	Manifest
}

// Row relates one defect or observation of one experiment to one version. Together the rows of
// all experiments are the index: every field can be selected with a Filter.
type Row struct {
	Case    string
	Kind    Kind
	Defect  string
	Refs    []Ref
	Version string
	// Status is empty for an observation.
	Status Status
}

// Name is the experiment followed by the defect, if that has a name.
func (r Row) Name() string { return join(r.Case, r.Defect) }

// Filter selects rows. An empty field selects everything.
type Filter struct {
	// Names are experiments, as <service>/<case>.
	Names   []string
	Kind    Kind
	Service string
	Tracker int
	Version string
	Status  Status
}

func (f Filter) match(r Row) bool {
	return (len(f.Names) == 0 || slices.Contains(f.Names, r.Case)) &&
		(f.Kind == "" || r.Kind == f.Kind) &&
		(f.Service == "" || strings.HasPrefix(r.Case, f.Service+"/")) &&
		(f.Tracker == 0 || slices.ContainsFunc(r.Refs, func(ref Ref) bool { return ref.Tracker == f.Tracker })) &&
		(f.Version == "" || r.Version == f.Version) &&
		(f.Status == "" || r.Status == f.Status)
}

// Open loads every experiment under the repository root, in the order of their
// IDs.
func Open(root string) ([]Case, error) {
	paths, err := filepath.Glob(filepath.Join(root, "*", "*", ManifestName))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, errors.New("no experiments here; run from the repository root")
	}
	var cases []Case
	for _, path := range paths {
		m, err := Load(path)
		if err != nil {
			return nil, err
		}
		id, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return nil, err
		}
		cases = append(cases, Case{filepath.ToSlash(id), m})
	}
	return cases, nil
}

// Rows returns the selected rows of the experiment by defect and version.
func (c Case) Rows(f Filter) []Row {
	var rows []Row
	add := func(r Row) {
		if f.match(r) {
			rows = append(rows, r)
		}
	}
	for _, d := range c.Defects {
		for _, version := range slices.SortedFunc(maps.Keys(d.Versions), CompareVersions) {
			add(Row{c.ID, KindDefect, d.Name, d.Refs, version, d.Versions[version]})
		}
	}
	for _, version := range slices.SortedFunc(slices.Values(c.Observe), CompareVersions) {
		add(Row{c.ID, KindObservation, "", c.Refs, version, ""})
	}
	return rows
}

// CompareVersions orders versions by their numbers.
func CompareVersions(a, b string) int {
	return slices.CompareFunc(strings.Split(a, "."), strings.Split(b, "."), func(x, y string) int {
		m, _ := strconv.Atoi(x)
		n, _ := strconv.Atoi(y)
		return cmp.Compare(m, n)
	})
}

// Check returns why findings are not what version must give. A defect whose
// status on version is unknown is not judged, but every finding must belong to
// a defect and variant of the manifest.
func (c Case) Check(version string, findings []Finding) []string {
	variants := c.Variants
	if len(variants) == 0 {
		variants = []string{""}
	}
	got := map[string]Result{}
	for _, f := range findings {
		got[f.key()] = f.Result
	}
	var reasons []string
	for _, d := range c.Defects {
		status := d.Versions[version]
		want := NotReproduced
		if status == Affected {
			want = Reproduced
		}
		for _, variant := range variants {
			key := Finding{Defect: d.Name, Variant: variant}.key()
			result, ok := got[key]
			delete(got, key)
			switch {
			case status == "" || !ok && d.Optional != "":
			case !ok:
				reasons = append(reasons, fmt.Sprintf("%s: no result, want %s", join(c.ID, key), want))
			case result != want:
				reasons = append(reasons, fmt.Sprintf("%s: %s, want %s", join(c.ID, key), result, want))
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(got)) {
		reasons = append(reasons, fmt.Sprintf("%s: not in %s", join(c.ID, key), ManifestName))
	}
	return reasons
}
