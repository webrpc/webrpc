# Factory

## Project

webrpc is a schema-driven codegen tool: RIDL (or JSON) schemas generate typed servers and clients (Go, TypeScript, JavaScript, Python, Rust, Swift, Kotlin, C#, Dart, OpenAPI) that speak HTTP + JSON. It is written in Go, and the code generators are Go templates under `gen/<target>`, embedded into `webrpc-gen`. Follow `AGENTS.md`: never hand-edit generated files, run `make generate && make diff` after template or parser changes, and run `make test` for the full suite. A fix in one target should keep wire behaviour consistent with the others; `tests/interop-*` checks that.

## Tasks

Tasks and bugs are GitHub Issues on webrpc/webrpc, managed with `todos`; the board is webrpc/1 (https://github.com/orgs/webrpc/projects/1). Run from the checkout. Learn it once with `todos skill`; agent operations always pass `--json`.

The board's columns are Backlog, Triage, Todo, In progress, In review and Done. Only a person moves an issue into Todo. Todo is the schedule: take its items in order, top to bottom. Being in Todo means the operator may assign the item without asking; it is not an assignment to a member. Assigned work moves to In progress, and to In review once its PR is open. The team leaves Backlog and Triage alone; Triage holds items the owner hasn't decided on or has left for someone outside the team. An issue that an outside contributor's open PR addresses stays in In review; the team may review that PR rather than redo the fix.

@pm owns tracker writes, or the operator when there is no @pm. Members report discoveries to that owner, who records them in Backlog. Record owner, criteria, branch or commit, verdict and next step on the issue.

Check the board with `todos board --json --project webrpc/1`. Check failures with `todos doctor --json --project webrpc/1`; reconcile an uncertain write before retrying. Never run `todos rm`. Link the PR on the issue, and close the issue only after its merge is confirmed.

## Workflow

The team works through Todo on its own. The owner sets direction; the team carries each item from plan to pull request, then takes the next, and stops only for the owner's decisions.

| Step | Who | Output |
|---|---|---|
| 1. Direction | The owner, with the operator | Goals and priorities. Only the owner moves items into Todo. |
| 2. Items | The operator (acting as PM) | Issues with acceptance criteria; a current board. |
| 3. Plan | An architect; the second architect critiques larger plans | A plan covering interfaces, edge cases, tests and files. The reviewer may review plans. Small fixes skip this step. |
| 4. Build | Developers | Code, templates, regenerated output and tests, following the plan. |
| 5. Review | The reviewer | A verdict on the exact commit. After two rounds on one item the operator decides. |
| 6. Pull request | The operator | Pushes the approved ticket branch and opens its PR against master. The owner merges. |
| 7. Next | The operator | Takes the next Todo item without asking. |

- The operator assigns each step with acceptance criteria and writes the tracker. Record owner, criteria, branch or commit, verdict and next step.
- Choose the review level for each item when assigning it. **Low** gets a quick review of the exact change and a relevant check. **Normal** gets a full review, with fixes checked on the revised commit before approval. Keep the project's required checks, including exact-head approval for pull requests. The review tool has its own rules.
- Work that could lose data or touch security gets two separate reviews of the same exact commit. Open the PR only after both approve and the required checks pass. If only one reviewer is available, ask the owner how to staff the second.
- Items may run in parallel when each writer has its own worktree and the items touch different code; otherwise one at a time.
- For a developer using `worktree = true`, the operator assigns a ticket branch name and full base commit (current `origin/master`). The developer confirms a clean tree and no Git operation in progress, then runs `git switch --no-track --no-overwrite-ignore -c <branch> <base-sha>` in their worktree and verifies the branch and HEAD. Developers commit on their ticket branch and never push.
- Every member reports to whoever assigned its work when it finishes, is blocked, or needs a decision. A member that is rate-limited or stuck says so; the operator reassigns.

## Notes

Disabled.

## Review

The reviewer reviews each ticket's exact commit. For normal-level items, reviewer-2 also runs codegenie on the ticket head against its base before the PR is opened.
Learn it with `codegenie review --help`; check it with `codegenie --help`.
Run `codegenie review --no-progress --base <base sha> --head <head sha>`. In a sandbox that reports `ENETUNREACH`, prefix it with `NODE_USE_ENV_PROXY=1`.
Its report is input, not the verdict: verify findings, cover anything skipped, and name the lane and tool coverage in the verdict. A run can take up to 30 minutes. Never pass `--post-github-comments` or anything else that publishes.

## Pull requests

Each item reaches master as its own pull request on GitHub, repository webrpc/webrpc, one PR per issue so each is easy to review.

- Tickets are built on branches `<user>/<issue>-<slug>` in the developers' worktrees, from the `origin/master` commit the operator gives them. Developers commit on their ticket branch and never push.
- After review approval and passing local checks, the operator pushes the ticket branch and opens its PR (`gh pr create --base master --head <branch>`), with `Closes #<issue>` in the body. Fixes after review go on the same branch. Only the owner merges. Never force-push.
- Local checks before opening the PR: `make build`, `make generate && make diff`, `make test`, and `tests/interop-rust` and the Rust example when a change can affect wire behaviour.
- Wait for CI: `timeout 900 gh pr checks <branch> --watch --interval 60`. Read state: `gh pr view <branch> --json state,headRefOid,mergeable,mergeStateStatus,reviewDecision,statusCheckRollup`.
