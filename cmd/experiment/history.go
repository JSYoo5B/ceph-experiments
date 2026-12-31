package main

import (
	"encoding/json"
	"path"
	"slices"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

// notCode are the files of an experiment that do not change what a run does.
var notCode = []string{"README.md", experiment.ManifestName, experiment.RecordsName}

// history tells what the code of the experiments was at a commit.
type history struct {
	// tree lists the files of a commit like "git ls-tree -r".
	tree func(commit string) (string, error)
	// file returns a file of a commit.
	file func(commit, name string) (string, error)
	// codes has the code by commit and experiment.
	codes map[string]map[string]string
	// cases has the listed versions by commit and experiment.
	cases map[string]experiment.Case
}

func gitHistory() *history {
	return &history{
		tree:  func(commit string) (string, error) { return output("git", "ls-tree", "-r", "--full-tree", commit) },
		file:  func(commit, name string) (string, error) { return output("git", "show", commit+":"+name) },
		codes: map[string]map[string]string{},
		cases: map[string]experiment.Case{},
	}
}

// code identifies the content of the code that the experiment had at the
// commit. It is empty if the experiment was not there.
func (h *history) code(commit, id string) (string, error) {
	if _, ok := h.codes[commit]; !ok {
		tree, err := h.tree(commit)
		if err != nil {
			return "", err
		}
		codes := map[string]string{}
		for line := range strings.Lines(tree) {
			// <mode> <type> <object>	<path>
			object, file, _ := strings.Cut(strings.TrimSpace(line), "\t")
			parts := strings.SplitN(file, "/", 3)
			if len(parts) == 3 && !slices.Contains(notCode, parts[2]) {
				codes[path.Join(parts[0], parts[1])] += object + " " + parts[2] + "\n"
			}
		}
		h.codes[commit] = codes
	}
	return h.codes[commit][id], nil
}

// changed reports whether the code of the experiment differs from the one at
// the commit.
func (h *history) changed(commit, id string) (bool, error) {
	before, err := h.code(commit, id)
	if err != nil {
		return false, err
	}
	now, err := h.code("HEAD", id)
	return before != now, err
}

// listed reports whether experiment.json had the version at the commit. The
// experiment must have been there.
func (h *history) listed(commit, id, version string) (bool, error) {
	key := commit + ":" + id
	if _, ok := h.cases[key]; !ok {
		data, err := h.file(commit, path.Join(id, experiment.ManifestName))
		if err != nil {
			return false, err
		}
		c := experiment.Case{ID: id}
		if err := json.Unmarshal([]byte(data), &c.Manifest); err != nil {
			return false, err
		}
		h.cases[key] = c
	}
	return len(h.cases[key].Rows(experiment.Filter{Version: version})) > 0, nil
}

// current returns the last of the records of the version that the present code
// of the experiment gave. A commit that this repository does not have counts
// as other code.
func (h *history) current(records []experiment.Record, id, version string) *experiment.Record {
	for i, r := range slices.Backward(records) {
		if r.Version != version || r.Commit == "" {
			continue
		}
		if changed, err := h.changed(r.Commit, id); err == nil && !changed {
			return &records[i]
		}
	}
	return nil
}
