# The ghwatch TUI

Run `ghwatch` to open it. It opens on the list of the PRs you watch;
`enter` opens the selected PR's view and `esc` goes back to the list.
Its colors are a
[Catppuccin](https://catppuccin.com) flavor: Frappé by default, or the one
set by `theme` in config.toml (`latte`, `frappe`, `macchiato` or `mocha`).
ghwatch keeps the terminal's background, so pick the flavor that matches
it.

## The PR list

One row per PR, grouped by the PR's status: **Open**, **Queued** (in
GitHub's merge queue), **Merged**, **Closed**, each group in the order the
PRs were added. The grouping leaves CI out on purpose: each row shows it,
so a PR does not jump between groups as its jobs run. The columns:

| Column | What it shows |
| --- | --- |
| (marks) | `›` on the selected row; an orange `•` when the PR changed since you last opened it; the PR's state icon (its required checks, `Q` in the merge queue, `M` merged, `C` closed) |
| PR | `repo#N`, with the owner only when two watched repositories share a name; a bell when alerts are on (grey while muted) |
| Title | the PR's title, cut to fit |
| Author | who opened the PR (cut after 16 characters) |
| CI | an icon and a count per state of the jobs: `✗2 ●1 ✓10` is 2 failing, 1 running, 10 passed; `Q2` is 2nd in the merge queue; empty once merged or closed |
| Rev | your review: `?` requested from you, `✓` approved, `✗` changes requested, the comment mark for commented, `◌` a draft not submitted, `–` dismissed; `?✓` is requested again after your approval |
| comment mark | how many new comments the PR has |
| Last | the PR's latest activity, its last push or comment: `12m`, `5h`, `2d` |

On a narrow screen Last gives way first, then Rev, then Author, then new
comments.
Under the list, `PR 3 of 12` says where the selection is.

The keys that act on a PR as a whole work on the selected row: `o`, `y`,
`n`, `m`, `c`, `d`, `R` (re-run failed CI), and `a`, `p`, `N`. `J`/`K`
jump between groups, `/` finds a PR by name, title, author or branch.
Moving over a PR on the list does not mark it seen: opening it does.

`s` on the list sorts it, like jira-tabbed-tui's: a picker offers
watchlist order (the default), name (`repo#N`, numbers by value), title
and author, ignoring case. Choosing the current order again flips its
direction. The groups stay where they are; only the PRs inside each are
reordered, and `h`/`l` in a PR's view follow the same order. The footer
says how the list is sorted (`s sort (title ↑)`). The order lasts until
you quit. Inside a PR's view, `s` submits a review instead.

## A PR's view

From top to bottom:

- **Title bar:** the app name, then in words how many PRs are in each
  state (`4 PRs: 1 failing · 1 running · 1 passed · 1 merged`), then, when
  there are some, how many changed since you last looked and how many
  new comments there are in all. In a PR's view all of it is about the
  other PRs (`3 other PRs: 1 failing · 2 passed  │  1 changed`): the PR
  shown has its own header, and the summary says whether the list needs
  a look. On the list it counts every PR. It says `muted` while notifications are
  muted, and when GitHub was last polled; the poll time turns yellow
  ("last poll … ago") while polling fails. On a narrow screen the
  tagline gives way first.
- **Breadcrumb:** `PRs › org/repo#123`, with the PR's place in the list
  (`2 of 5`) and `esc list` on the right. `h`/`l` step to the previous or
  next PR in list order without going back. The PR's `•` mark (it
  changed since you last looked: its state changed, say running to
  failed, it got a new push, or it was merged or closed) clears when you
  press a key in its view, in every open TUI; its new comments are marked
  read the same way.
- **PR header:** the first line is like the top of GitHub's PR page: the
  state chip (`OPEN` green, `MERGED` mauve, `CLOSED` red), the title, the
  reference (`org/repo#123`), and the author at the right; a long title
  is cut before the reference. Labelled rows follow, each only when it
  has something to say:
  - `CI:` the head's checks: progress, failures (saying how many are
    required: `2 failing (1 required)`, `1 failing, none required`),
    jobs still running, and the commit they run on with its push time.
    While the PR is in a merge queue, the queue comes first.
  - `comments:` new comments and unresolved review threads.
  - `alerts:` the notifications set on the PR, its jobs and threads.
  - `review:` where you stand as a reviewer, from GitHub's own record:
    whether your review is requested (`requested from you`, or from one
    of your teams, `requested from infra-reviewers`; `again` when you had
    reviewed), then your latest review (`you approved · 2h ago`, `you
    requested changes`, `you commented`, `your review was dismissed`,
    `your review is a draft, not submitted`), or `not reviewed yet`.
    Shown only when you have a part in the review.
  - `added:` that ghwatch added the PR on its own, and why
    (`automatically: your review was requested, assigned to you`); see
    `[autoadd]` in the README.
  - `labels:` each label in bold in its GitHub color, lightened just
    enough to read on the background when GitHub's color is too dark
    (darkened with the light flavor).

  On a short screen the last rows give way, so the list keeps its room.
- **List:** each PR has two lists, its comments and its jobs, and `v`
  switches between them. A row of tabs above the list names both,
  comments first, with the one shown highlighted; each tab carries its
  own count: new comments, and failing jobs (or running ones while none
  has failed), e.g. `Comments 3 new   Checks 2 failing`. The list sits
  in a box that ends after its last row. ghwatch opens on the comments.
- **Job list:** a Check / Time / Source header and the selected job
  highlighted. Jobs are split into groups, each under a
  header with its count: **Failed**, then **Running** (including
  pending), then **Passed** (including skipped), then **Cancelled** at
  the bottom. Within a group, jobs with a bell (`b`) come first; the
  others stay in the order they were first seen. Ringing or silencing a
  bell does not move the job: the order catches up the next time you
  open the PR. When a job changes group, the selection follows it.
  A job's name is followed by its bell, if any, and by `opt` when
  branch protection does not require it; when a PR has required checks,
  a failing optional one does not turn the PR red. Only the state icon
  is colored: times and sources stay neutral, and long source names are
  shortened (`GitHub Advanced Security` is `GH Security`).
- **Comment list:** a Thread / Author / Last header. One row is the
  **conversation**: the PR's comments and review summaries (approvals,
  change requests). Every other row is a **review thread** on code,
  named by file and line (`prd.md:42`), with as many parent directories
  as it takes to tell apart files of the same name; an expanded thread
  starts with the full path. A row shows its comments (`· 3`), how many
  are new (`· 1 new`), an `outdated` tag when the code changed since,
  the start of the latest comment, and who wrote it and how long ago. Groups, top to bottom: **New**
  (threads with new comments, marked `•`), **Open**, and **Resolved**.
  Within a group, threads with a bell come first, then the conversation,
  then the most recently commented. `e` expands the selected thread:
  each of its comments shows below it in full, oldest first, with its
  author, age and review state, and new ones marked `•`. A thread on
  code first shows the code it is about, as the diff it was written on:
  the commented line (or lines, for a comment on a range) in bold, with
  three lines before it, `+` lines green and `-` lines red. `j`/`k` move
  one line at a time, through the comments' text too; `J`/`K` jump to
  the next or previous comment's header (from inside a comment, `K` goes
  to its own header first), and to the next thread once past the last
  comment. The footer shows `J/K` while the cursor is in an expanded
  thread. The cursor line is highlighted, and the comment it belongs to
  has an accent bar in the gutter: `enter` and `Y` open or copy that
  comment, `r`, `R` and `b` act on its thread. `e`, from any line of the
  thread, folds it.
- **Footer:** the main keys of the list shown (`h/l PR · j/k job · enter
  open · b bell · v comments · ? help`; in the comments list also
  `e expand · r reply`), and the connection to the daemon. On narrow
  terminals the less important hints give way, and `? help` always
  stays; every other key is in the `?` panel. Messages replace the hints
  for a few seconds.

`?` opens the full list of keys in a panel, grouped by what they act
on: moving around, this PR, the comments list, the checks list,
notifications, and the panel itself. Keys that act in one list only sit
in that list's group, which is marked `· shown` while that list is on
screen; a key that means something in each list, like `R`, is in both.
Each column is as wide as its content, and the panel uses up to three
columns on a short screen. `tab`
switches it to the legend, which shows every state icon and mark and
what it means (a PR's icon is the state of its required checks,
or of all checks when none is required). `N`
opens the notification settings the same way.

Links open where GitHub's PR page points: a GitHub Actions job opens its
job page, a check from another app (such as Konflux) opens its page on
GitHub, and a commit status (such as Prow) opens its target URL.

## Keys

| Key | Action |
| --- | --- |
| `enter` | (PR list) open the selected PR |
| `esc` | (PR view) back to the PR list |
| `h` / `l`, `gT` / `gt` | (PR view) previous / next PR, in list order |
| `v` | switch between the checks and the comments |
| `e` | expand the selected comment thread to all its comments, or fold it |
| `J` / `K` | next / previous comment in an expanded thread (thread when folded); in the checks list, next / previous group |
| `r` | (comments) reply in the selected thread; on the conversation, comment on the PR |
| `R` | (comments) resolve or unresolve the selected thread; (checks) re-run failed CI |
| `s` | (PR list) sort the list: by name, title or author; (PR view) submit a review of the PR: approve, comment or request changes |
| `/` | find a job, or a thread by file, author or text (ignores case); `enter` selects it |
| `j` / `k`, `gg` / `G` | move one line: a job, a thread, or a line of an expanded thread's comments |
| `zz` / `zt` / `zb` | scroll so the cursor line is in the middle, at the top or at the bottom of the list, as in vim |
| `enter` | open the selected job's page, or the selected comment (a thread's latest) |
| `o` | open the PR page |
| `y` | copy the PR's URL |
| `Y` | copy the selected job's or comment's URL |
| `n` | toggle notifications for the current PR |
| `b` | toggle notifications for the selected job or thread |
| `m` | mute all of this PR's notifications, or restore them as they were |
| `c` | clear all of this PR's notifications, after a confirmation |
| `N` | notification settings: event types and global mute |
| `a` | add a PR |
| `d` | unwatch the current PR (in every client) |
| `p` | ask the daemon to poll now |
| `?` | all keys; `tab` there shows the legend of icons and marks (`?` or `esc` closes it) |
| `q` | quit this TUI (the daemon keeps running) |

## Auto-added PRs

With `[autoadd]` on (see the README), ghwatch adds the PRs requesting
your review or assigned to you. Their row gets the `•` mark when they
arrive, and the header an `added:` row saying why. They stay until you
remove them with `d`, which also keeps them from being added again; the
README's "Keeping the PR list short" covers the other ways.

## Comments

A comment is new when it was written after you last looked at the PR:
pressing any key in its view marks its comments read, in every open
TUI. They stay marked as new until you leave the PR, so you can read
them. Your own comments are never new, and neither are those of authors
in `ignore_authors` (see the README's configuration). Comments that were
already there when you started watching a PR are not new.

`b` on a thread rings its bell: each new comment in it notifies, like a
job's bell. On the conversation row it covers every new overview comment
and review. With the PR's alerts on (`n`), every new comment notifies, as
long as "new comment" is enabled in `N`. Several comments found in one
poll make a single notification. `m` and `c` mute and clear thread bells
together with the rest.

## Replying and resolving

`r` on a thread opens your editor (`$VISUAL`, else `$EDITOR`, else `vi`)
on an empty file, like `git commit`. Write the reply in markdown, save and
quit; ghwatch asks before posting it (`Reply on pkg/foo.go:42 (3
lines)?`). An empty file posts nothing. On the conversation row the reply
is a new comment on the PR; on a code thread it is a reply in that
thread, like GitHub's Reply button. If you decline, or posting fails, the
text is kept: `r` again reopens it. The reply shows in the list after the
poll that follows, and, being yours, it is never new.

`R` on a code thread resolves it, or unresolves a resolved one, after a
confirmation. The conversation cannot be resolved. In the checks list,
`R` re-runs failed CI: it comments `/retest` for Prow and re-runs failed
Actions jobs.

## Submitting a review

`s` opens a panel to pick the review: `a` approve, `c` comment or `x`
request changes (or `j`/`k` and `enter`). Your editor opens next, as for
a reply, for the review's text, and ghwatch asks before submitting it
(`Request changes on org/repo#123 (3 lines)?`). Commenting and requesting
changes need text, so an empty file submits nothing; an approval may go
without, after a confirmation (`Approve org/repo#123 without a
comment?`). If you decline, or submitting fails, the text is kept: `s`
again reopens it.

If you started a review on GitHub and left it pending, with draft
comments on the code, the panel says so and `s` submits that review, its
drafts included, with your verdict and text: GitHub allows one pending
review per person. On your own PR, GitHub takes only comments as reviews,
so the panel offers just that. Once submitted, the `review:` row shows it
after the poll that follows. When your review is requested and you have
not reviewed yet, the row ends with `s to review`.

Replies, resolves and reviews post as your `gh` login (or
`$GITHUB_TOKEN`), through the daemon.

ghwatch fetches the last 20 overview comments and reviews, and the last
50 review threads with their last 5 comments each and the code the
thread is about, keeping up to 4,000
characters of each comment. Counts of new comments are within those, and
an expanded thread says how many earlier comments are only on GitHub:
`enter` opens the thread there. A comment taller than the list scrolls
with the cursor, line by line; `J` skips to the next comment. Both lists
keep three rows of context below and above the cursor while they scroll
(fewer on a short screen), so you see what comes next, the rest of the
comment or the next thread, before you get there.

## Merge queue

A PR waiting in GitHub's merge queue shows `Q` on the list, and its place
in line in the CI column (`Q2`). Its header
starts with the queue state, its place in line, how long it has waited
and GitHub's estimate of the time left, e.g. `in merge queue, checks
running, 2nd in line, 12m ago, ~8m left`. The queue is also the first row of
the list, under a "Merge queue" header: select it and press `enter` to
open the queue page on GitHub. That row is not a check: it does not count
in "done", and has no bell of its own (`n` alerts cover the merge).
