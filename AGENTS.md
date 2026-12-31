# Agent instructions

Read [README.md](README.md) for the layout and
[CONTRIBUTING.md](CONTRIBUTING.md) before changing an experiment.

- Keep the tree to experiments, the code that runs them and the documents that
  explain them. Only the `Experiment` workflow writes `results.jsonl` and
  `INDEX.md`. Put logs, attempts and plans in the pull request.
- Do not claim a result for a version that was not run. Say what was not
  covered.
- Do not weaken a condition or control to obtain a result.
- Write repository content in English. Keep host names, local paths, accounts
  and secrets out of it.
- Stage files by path. Merge the base branch instead of rebasing, and never
  force-push.
