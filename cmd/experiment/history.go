package main

import (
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
	// codes has the code by commit and experiment.
	codes map[string]map[string]string
}

func gitHistory() *history {
	return &history{
		tree:  func(commit string) (string, error) { return output("git", "ls-tree", "-r", "--full-tree", commit) },
		codes: map[string]map[string]string{},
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
