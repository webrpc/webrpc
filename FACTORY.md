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
| 5. Review | reviewer and reviewer-2 | A verdict from each on the same exact commit, codegenie and Codex review respectively. After two rounds on one item the operator decides. |
| 6. Pull request | The operator | Pushes the approved ticket branch, opens its PR against master, and merges it once CI is green and both reviewers approved its head. The owner does releases. |
| 7. Next | The operator | Takes the next Todo item without asking. |

- The operator assigns each step with acceptance criteria and writes the tracker. Record owner, criteria, branch or commit, verdict and next step.
- Choose the review level for each item when assigning it. **Low** gets a quick review of the exact change and a relevant check. **Normal** gets a full review, with fixes checked on the revised commit before approval. Either way, both reviewers review (see Review). Keep the project's required checks, including exact-head approval for pull requests. The review tool has its own rules.
- Work that could lose data or touch security gets two separate reviews of the same exact commit. Open the PR only after both approve and the required checks pass. If only one reviewer is available, ask the owner how to staff the second.
- Items may run in parallel when each writer has its own worktree and the items touch different code; otherwise one at a time.
- For a developer using `worktree = true`, the operator assigns a ticket branch name and full base commit (current `origin/master`). The developer confirms a clean tree and no Git operation in progress, then runs `git switch --no-track --no-overwrite-ignore -c <branch> <base-sha>` in their worktree and verifies the branch and HEAD. Developers commit on their ticket branch and never push.
- Every member reports to whoever assigned its work when it finishes, is blocked, or needs a decision. A member that is rate-limited or stuck says so; the operator reassigns.

## Notes

Disabled.

## Review

Every ticket gets two reviews of the same exact commit, one per tool, at every review level. The PR is opened only after both approve.

Each reviewer decides how to aim its tool: the whole branch, only the commits since its last review, a range of commits, commits plus uncommitted work, or uncommitted work alone. Whole-branch is one option, not the default. Choose the scope that covers what needs reviewing, and say which scope you used in the verdict. The approval still names the exact head commit.

### reviewer: codegenie

- Run `codegenie skill` once to learn it, and `codegenie review --help` for the flags.
- **What it can review:**
  - a commit range, using `--base <ref> --head <ref>` or a positional `<base>...<head>`;
  - a single commit or a branch, positionally or with `--branch <branch>` (optionally `--base`);
  - only the newest commits, e.g. `--base <last reviewed sha> --head <head sha>` on a re-review;
  - staged changes (`--staged`) or uncommitted tracked changes (`--uncommitted`);
  - a GitHub PR, with `--pr <n>`.
- **Useful options:**
  - `--max-time <minutes>` (default 30) and `--budget-boost <factor>` for large changes;
  - `--lens <lens>`, `--model` and `--reasoning`;
  - `--format json`;
  - always `--no-progress`.
- **Typical runs:**
  - `codegenie review --no-progress --base <base sha> --head <head sha>` for a ticket;
  - `codegenie review --no-progress --base <previous head> --head <new head>` for a re-review.
- In a sandbox that reports `ENETUNREACH`, prefix it with `NODE_USE_ENV_PROXY=1`.
- A run can take 30 minutes or more.
- Read the report's coverage and health sections: excluded or unreviewed hunks, budget stops and open questions.
- Never pass `--post-github-comments` or anything else that publishes.
- **Run it in the background, and cancel stale runs.**
  - Start it as a background process with its output in a file, named after the head it reviews, and record its PID. For example: `codegenie review --no-progress --base <base> --head <head> > <scratch>/cg-<head>.md 2>&1 & echo $! > <scratch>/cg-<head>.pid`.
  - Then wait in short steps, e.g. `sleep 60`, until the process exits, and read the file.
  - At each step, check whether the review is stale: run `git rev-parse <ticket branch>`. If the branch has moved past the head you're reviewing, the run is stale. Kill it (`kill <pid>`) and start a new one on the new head. Usually that means a delta from the head you already reviewed.
  - Never let a stale run finish, and never base a verdict on a stale run.
  - One run per reviewer at a time: kill the old one before starting another.

### reviewer-2: Codex review (the engine behind `/review`)

- Run `codex review --help` for the flags.
- **What it can review:**
  - the current checkout against a base, with `--base <ref>`;
  - a single commit, with `--commit <sha>`;
  - uncommitted changes, with `--uncommitted`.
- An optional prompt argument adds review instructions.
- To review a ticket head without touching shared checkouts, make a throwaway detached worktree: `git worktree add --detach <scratch path> <head sha>`. Run `codex review --base <base or previous head>` in it, then remove the worktree.

### Both reviewers

The tool's report is input, not the verdict:
- Read the exact diff yourself.
- Verify every finding by reproducing or tracing it, and drop or label what you can't confirm.
- Cover anything the tool skipped, and run the relevant checks.
- Name the tool, the scope it reviewed and the head commit in the verdict.
- If the tool fails or is unusable, review without it and say so.

## Pull requests

Each item reaches master as its own pull request on GitHub, repository webrpc/webrpc, one PR per issue so each is easy to review.

- Tickets are built on branches `<user>/<issue>-<slug>` in the developers' worktrees, from the `origin/master` commit the operator gives them. Developers commit on their ticket branch and never push.
- After review approval and passing local checks, the operator pushes the ticket branch and opens its PR (`gh pr create --base master --head <branch>`), with `Closes #<issue>` in the body. Fixes after review go on the same branch and are re-reviewed by both reviewers. The operator merges (squash, delete branch) once both approve the exact head and CI is green; the owner does releases. Never force-push.
- Local checks before opening the PR: `make build`, `make generate && make diff`, `make test`, and `tests/interop-rust` and the Rust example when a change can affect wire behaviour.
- Wait for CI: `timeout 900 gh pr checks <branch> --watch --interval 60`. Read state: `gh pr view <branch> --json state,headRefOid,mergeable,mergeStateStatus,reviewDecision,statusCheckRollup`.
