# Human review dashboard

The review team signs in at `/review/` on the Runloom Studio host. This independent Angular application uses the configured identity provider. Reviewers see approval questions assigned to their team and group. A review manager can also import and remove reviewers in that team. An existing Studio editor keeps their separate Studio permissions.

## Set up a review team

1. In Runloom Studio, open **Teams & members**, select the team, and open **Review groups**. The table lists reviewer, manager and workflow counts for each group, including archived groups. Team totals count each person once even if they belong to several groups. Viewers can inspect groups, membership and Studio access. Team editors and admins can manage groups and review roles.
2. Choose **New group**. Enter 1–16 characters using English letters, digits, spaces and hyphens. Include at least one letter or digit. The form previews the permanent ID. For example, `Invoice Review` becomes `invoice-review`. Leading digits receive a `g-` prefix. Creating a group enrolls you as a reviewer when your email meets the organization’s domain rule. If you already manage reviews, you keep that role.
3. Select a group name to open **Review members** filtered to that group. Choose **All groups** for the entire team. Select **Add member**. Enter the verified sign-in email and choose **Reviewer** or **Review manager**. Select one or more groups. A review manager can manage reviewers across the team, but can review tasks only for assigned groups. To give someone review access only, add them here and leave them out of **Studio members**. They need an account with the configured identity provider. Review membership grants no Studio access and never changes an existing Studio role.
4. In the Review dashboard, open **Team members**. Review managers and team admins can filter **Members** by group or email, change reviewer assignments and remove reviewers. The read-only **Groups** tab shows active groups with counts of reviewers, managers and workflows. Select a group name to see its members. If workflow counts are unavailable, choose **Refresh**. Create groups and appoint or remove managers in Studio.
5. Under **Add members**, use **Add a reviewer** to enter one email and select existing groups. The current group filter preselects that group. For a CSV, use **Bulk import** on the same page or choose **Import CSV** under **Review members** in Studio. Use the header `email,role,group` with one row per email and an active group ID. Both accept `reviewer`. Only Studio accepts `review_manager`. Choose **Preview import**, check each change, then **Apply import**. The limit is 1,000 distinct emails and 256 KiB. A different primary group replaces the person’s assignments. Edit the member individually to assign multiple groups.
6. To revoke review access, remove the person from the roster. Removal applies to all groups in the selected team. To remove a single assignment, edit the person and keep the groups they still need.

Use the controls in each **Review groups** row to copy the group ID, rename the group, or archive and restore it. Usage counts each workflow once across drafts and published versions, including deadline handoffs. Renaming preserves the ID. Archiving hides the group from new assignments and group discovery. Existing memberships and workflows continue to use the ID. Check that someone remains assigned before removing reviewers from a group used by workflows.

Individual adds, CSV previews and CSV imports use the email domains assigned to the team’s organization in Keycloak. A domain must match exactly (case-insensitive). A disallowed address rejects the entire batch. Organizations without assigned domains accept any valid email address.

Open **Tasks** to see your review queue. **Available** opens by default. Select **Workflow runs** on the same page to follow a run across reviews. If you belong to several groups, use **Review group** to switch between them.

Select your name or initials at the bottom of the sidebar to open **My account**. It shows your email, selected team and review access. **Manage sign-in settings** opens your identity provider’s account page. Theme and sign-out controls are available in the sidebar.

## Request and complete a review

1. In an **Approval** node, enter a question and a **Review group** using the permanent group ID. Optionally enter **Evidence shown to reviewers** as text or a workflow expression resolving to text. Only put information intended for the group in these fields. Leaving the group empty uses the existing Studio approval flow.
2. Publish and start the workflow. The dashboard lists open approvals from the team's run records as the run history refreshes. Use **Refresh** to fetch changes.
3. A reviewer selects a task and chooses **Claim review**. The claim lasts 15 minutes. When it expires, another group member can claim the task. A configured approval timeout can end the wait sooner.
4. Enter a decision reason and choose **Approve** or **Reject**. The worker verifies the claim and the precise approval occurrence before accepting the decision. The node returns the decision, reason in `comment`, and authenticated subject in `actor`. A concurrent or late decision returns a conflict. On **Tasks**, select **Refresh** to see the current state.

## Follow a run and act at a node

1. In **Tasks**, select **Workflow runs** to see runs that have reached a review for your group. Open a run to see the pinned workflow version, timestamps and node executions, including repeated steps and parallel branches. The open timeline refreshes every five seconds. **Nodes not observed in this run** includes conditional paths that might never execute. The timeline retains up to 1,000 node occurrences. Runs from before the upgrade can have an incomplete timeline. Reviewers see the consumer labels assigned at start.
2. Choose **Review** on a waiting node. Claim the task to enter data. An author adds fields under **Reviewer inputs** in a grouped Approval node in Runloom Studio. Each field has an output key, a label, and a text, number, or yes/no type. An optional initial expression, such as `${steps.extract.output.invoice_total}`, shows the reviewer a value to verify or correct. Only place information intended for that review group in a field. The timeline exposes node labels and status. Raw node payloads are restricted to Studio.
3. If the author selects **Require a file to approve**, they must specify allowed extensions and may set a lower size limit. Select the file, enter a decision reason, then confirm. **Reject** accepts the reason alone. One immutable file can be attached per claim. Retrying the same file is safe. If a different file was staged, let the lease expire and claim the task again.
4. Downstream steps can use `${steps.verify.output.values.invoice_total}` after a node named `verify`. A completed file review also returns `file.path`, `file.name`, `file.size_bytes`, and `file.sha256` within the node output. For a storage connection, the receipt also includes `file.connection_id`. Its `file.path` is relative to the run folder and can be passed to a File node using the same connection. For **Team review volume**, the path is relative to the team’s upload volume. New uploads are stored under the run ID with a server-generated UUID and the allowed extension. The receipt preserves the original display name. Team members can download these uploads from **Workflow run history → Run details → Download all files**. The decision also records the authenticated reviewer and comment. A rejection follows the existing approval contract, so the author can branch on `approved`.

## Configure review uploads

In the Approval node, choose **Upload destination**. Studio preselects the team’s effective default if it is writable. You can choose another writable connection and set **Folder within the run (optional)**. The published node stores the selected connection ID, so changing the default later affects newly configured nodes. An unavailable or read-only destination blocks the upload and keeps the approval waiting. Reviewers choose the file. The node supplies its destination, permitted extensions and size limit. Connection-backed uploads also respect the deployment’s File node size limit.

For **Team review volume**, including existing nodes without a destination, mount a dedicated writable persistent volume claim (PVC) per team on the Workflows API. Use shared storage supporting atomic directory renames across replicas. For Helm, supply the following values, substituting the team ID and an existing claim in the release namespace.

```yaml
reviewDashboard:
  enabled: true
  uploads:
    maxSizeMB: 100
    mounts:
      - team: "00000000-0000-0000-0000-000000000001"
        claim: finance-review-files
```

The installation limit defaults to 100 MB (100,000,000 bytes). The smaller of the installation and node limits applies. Configure the external ingress or load balancer to accept the same request size. For Compose, mount the team's volume at `/var/run/runloom-review/<team-id>` in Workflows. The Workflows service account inside the container must be able to write to the mount. In this mode, file bytes stay on the review volume. Protect, back up and expire files according to your retention policy, including abandoned claims. Keep files for as long as downstream runs need them. A subsequent file-processing worker can consume the reference by mounting the same team volume read-only. Deploy compatible workers and the Workflows API before publishing a definition that requires reviewer fields or a file. Approvals and typed review fields work without upload storage.

## Deployment

The Helm chart enables the dashboard by default. Set `reviewDashboard.enabled: false` in your values file to omit the review UI workload and return HTTP 404 for `/review` and `/review/` on the Studio host. Set it to `true` and upgrade to restore the dashboard with the existing roster. The switch controls the web application. Existing approval waits, their timeouts and the authenticated review API continue to operate. Coordinate any outstanding decisions before disabling reviewer access to the UI.

Upgrade Auth, Workflows, all workers, the Studio host, and the review UI image together before assigning review groups. The chart and Compose serve the new application under the existing Studio origin. The review API uses the same configured human sign-in and a separate review roster. Existing roster groups keep their IDs. The first group or roster change saves them to the team’s group list. Finish outstanding group reviews before rolling workers back to a release that does not recognize review tasks.

### Using the Kanban board

Open **Tasks** and select **Board** to see the selected review group’s tasks. **Available** shows open tasks with no active claim. **Mine** shows your claims and **With others** shows tasks claimed by teammates. Reminders and overdue dates appear on the same cards. When a claim expires, the task returns to **Available** on refresh if the workflow is still waiting for that group.

Open an available card and choose **Claim review**, or drag it to **Mine**. The form opens after a successful claim. Use the form to save a draft or record a decision. Dragging a card to **Completed** cannot submit a decision. Open a completed card to see its run timeline.

Search filters the loaded cards by workflow, run ID, tag, prompt, reviewer or outcome. Use **Load more** in **Completed** to include older decisions. A plus sign beside the count means another page of run history is available.

### Working through a review form

The tabs on **Tasks** use blue for **Available**, purple for **Mine**, orange for **Reminders**, and green for **Completed**. Yellow **Draft workflow** and **Saved draft** labels distinguish a draft test run from a reviewer’s saved answers.

Choose **Available** to claim a task for your review group or **Mine** to reopen a claim. Expand **View run progress** to see the execution timeline beside the task. The workflow author chooses which sections, questions and evidence the reviewer sees. A correction can reveal a follow-up question or require a file. Read-only values come from the run.

For a grouped form, **Save draft** preserves partial answers and the reason for the current claimant. Re-select local attachments after reopening. The final action depends on the node: approve or reject a decision, submit inputs, confirm verified values, or submit a file. **Completed** shows decisions for the group and links to their run timelines.

### Reporting data for new runs

Deploy the Workflows API and worker before using reports. New executions record when a group receives a task, successful claims and their expiry, draft saves, decisions, deadline handoffs, timeouts and cancellation. A handoff ends one group’s review and starts the next. This metadata follows run retention. Older executions have no reporting backfill. The task queue and run timelines still use their existing data.

Authenticated review users can read `GET /api/v1/review/teams/{team}/reports?scope=mine&offset=0` for their own claims and outcomes in the selected group. Send the same bearer token and `X-Runloom-Review-Group` header as the task queue. Only review managers can request `scope=team` for team-wide operational metadata. The response excludes prompts, reasons, evidence, file contents and answers. A personal report attributes open work to the active claimant and a decision to its author. Claim time cannot establish time spent actively working.

Performance reports use a daily snapshot through yesterday at 23:59:59 India Standard Time (UTC+05:30). The Workflows service checks for missing snapshots at startup and every five minutes. It allows two minutes after midnight for recent decisions to reach run storage. A background job rebuilds the last 30 days of outcomes and all open work as of the cutoff. It saves the result in team storage. Requests only read saved pages. A failed job leaves the previous snapshot available and retries on the next sweep. The task queue and run timelines stay live.

A successful response includes `ready`, `as_of`, `generated_at`, `stale`, `rows`, `partial` and `next`. A first snapshot may still be pending. Follow nonzero offsets for additional pages of 500 rows. Runs exceeding 512 reporting events are excluded and mark the report partial. The report also flags partial coverage if more than 20,000 group visits qualify. A missing sign-in returns 401, denied access returns 403, invalid scope or offset returns 422, and an unavailable store returns 503. Reads can be retried.

### My performance

Open **My performance** to review your current claims and outcomes for the selected group. Choose **Report day**, **Last 7 days** or **Last 30 days** in India Standard Time. The period filters closed tasks by their closing time. Open counts reflect the end of the report day. Choose a workflow to narrow the report. **Include tests** adds test executions, including draft runs.

Resolution measures elapsed time from receipt by the group to the decision. Queue time runs from receipt to the first claim. Both averages use completed decisions. On-time percentage counts decisions at or before the deadline among decisions with a deadline. Timeouts and escalations appear separately. A dash indicates insufficient data.

Select the arrow beside a task to see its timeline. **Export CSV** downloads the filtered activity across all loaded pages. The CSV includes the cutoff and calculation timestamps. Use **Load older runs** to read more saved rows. **Refresh** only reads the latest saved report. Decisions made today first appear after the next daily calculation.

### Team performance

Review managers can open **Team performance** to see the daily snapshot across their team. Filter by workflow, group or reviewer. Use **Group by** to compare reviewers, groups, workflows or approval nodes. The workload table counts group visits. A task handed to another group closes one visit and opens another. **Backlog age** measures time in the receiving group at the cutoff.

The activity table shows operational data for all groups. The timeline arrow opens **Workflow runs** for the selected review group only. To change groups, open **Tasks** and use **Review group**. The team report uses the same previous-day cutoff as **My performance**. For live queues, open **Tasks**.

### Reviewing tasks in a workflow run

In **Tasks**, select **Workflow runs**. Search loaded runs by workflow, run ID or tag. Filter by status or choose **Load more runs** to expand the list. Select a run to see its live progress, open tasks, previous decisions and matching tags. Other loaded runs that share a tag are suggestions. A tag does not grant permission to open a run.

Choose **Review** on a group task to see its evidence, fields, file requirements and available actions. Claim the task before submitting. Closing the form returns to the same run. A saved draft belongs to its claimant. The timeline updates while the run is selected. **Review activity** shows the selected group’s recorded events for new runs. It excludes answers and file contents. Run updates are independent of the previous-day performance reports.

### Try the invoice review sample

1. In Runloom Studio, open a project, choose **Invoice discrepancy review** under **Example**, and select an existing review group. If the group list is empty, create a group under **Teams & members → Review groups**, then choose **Refresh groups**.
2. Select **Discrepant totals** and click **Try a new workflow**. Studio creates a draft in the selected project. Open **Test workflow** to run it. The supplied invoice totals 120 against a purchase order of 100.
3. In the Review application, open **Tasks**, select **Available** and claim **Reconcile invoice INV-1042**. Set **Verified total** to 100, explain the correction, select a category and approve. The run returns the approved amount and category. On another fresh run, choose **Reject** and enter a reason to see the rejection path.
4. To exercise automatic completion, test with matching totals. The result is `matched` and the run finishes without creating a review task.

If the sample is running at **Review invoice discrepancy** and **Available** is empty, open the same run in Studio **Run history** and expand **Execution state & pause reasons**. Look in `waiting_approvals` for the entry with `step_id` equal to `invoice-review`. Its `group` and `task_id` identify the review for this execution. In the Review application, select the same team and open **My account** to compare your review group. A Studio editor or admin can assign your verified email under **Teams & members → Review groups**. Refresh **Available** for unclaimed tasks or **Mine** for your active claims. If the saved state has a matching group and task ID but the task is absent in both views, check whether another reviewer has claimed it. An approval entry without a group uses the Studio approval flow.

## Review deadlines and escalation

1. In an Approval node with a **Review group**, select **Set a deadline**. **Due after** starts when that particular task opens. If the node has an approval timeout, the business deadline must come first. Reaching the business deadline keeps the task open.
2. Optionally set **Remind before due** and choose the recipient. A reminder appears under **Tasks** in **Reminders** until the task is due or completed. The claimant option falls back to the group when the claim expires. Delivery is in-app.
3. Set **Hand off at deadline to review group** to a different group within the team. Ensure someone belongs to that group. An open task moves once, including when it has an active claim. The new group claims it and supplies its own answers and attachment. The previous claimant’s draft and file receipt cannot be submitted after handoff.
4. A review manager can open **Unassigned**, **Due soon** (the next 24 hours) or **Overdue** on **Tasks** to see task IDs, responsible groups, claim status and due times across the team. These queues expose operational metadata. Evidence and decisions still require membership in the responsible group. Approval timeout and cancellation follow the node’s existing rules.

## Automatic assignment

A review manager can select **Available for automatic assignment** when adding or editing a reviewer. Set a preferred number of concurrent tasks (1–100, initially 5) and optionally enter up to 20 comma-separated skills. Use lowercase letters, digits and hyphens, starting with a letter. A skill matches an exact run tag. The reviewer needs to have signed in so the assignment can identify their account.

Every 30 seconds, the workflow service checks for waiting tasks without an active claim. It considers only available reviewers in the task’s review group. The diagram shows how it chooses a reviewer and when it can exceed preferred capacity.

```mermaid
flowchart TD
    A[Unclaimed group task] --> B{Anyone available?}
    B -->|No| C[Leave open for manual claim]
    B -->|Yes| D{Anyone below capacity?}
    D -->|No| E[Consider all available reviewers for overflow]
    D -->|Yes| F[Consider only reviewers below capacity]
    F --> G{Any skill matches?}
    G -->|Yes| H[Matching reviewers]
    G -->|No| I{Any generalists?}
    I -->|Yes| J[Generalists]
    I -->|No| K[Other reviewers below capacity]
    E --> L[Pick the reviewer with the fewest active claims]
    H --> L
    J --> L
    K --> L
    L --> M[Assign a 15-minute claim]
```

A generalist has no skills listed. Workload includes active claims across all of the reviewer’s groups in the team. When everyone is at or above capacity, the reviewer with the fewest active claims gets the task regardless of skill match.

Availability is set by the manager, independent of browser activity. Turning it off stops new assignments. Existing claims last until the reviewer finishes or the 15-minute lease expires. A new owner cannot access the previous owner's draft.
