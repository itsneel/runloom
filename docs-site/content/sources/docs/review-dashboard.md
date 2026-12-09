# Human review dashboard

The review team signs in at `/review/` on the Runloom Studio host. This independent Angular application uses the configured identity provider. Reviewers see approval questions assigned to their team and group. A review manager can also import and remove reviewers in that team. An existing Studio editor keeps their separate Studio permissions.

## Set up a review team

1. As a Studio team admin, open `/review/`, select the team, and open **Team members**. The admin can manage this roster without being assigned review work.
2. Drop a CSV into **Import members** or select **choose a file**. The file must have the header `email,role,group`. Use the verified sign-in email, either `reviewer` or `review_manager`, and a group such as `claims`. Only Studio team admins can grant or remove the review manager role.
3. Select **Preview import**, check each addition or change, and select **Apply import**. An import accepts up to 1,000 distinct emails and 256 KiB. Reimporting the same rows preserves membership. The roster grants access when a person signs in through the identity provider. Arrange identity-provider access for anyone who cannot already sign in.
4. To revoke review access, select **Remove** on the team roster. Independent Studio permissions are managed in Studio.

## Request and complete a review

1. In an **Approval** node, enter a question and a **Review group** matching the roster. Optionally enter **Evidence shown to reviewers** as text or a workflow expression resolving to text. Only put information intended for the group in these fields. Leaving the group empty uses the existing Studio approval flow.
2. Publish and start the workflow. The dashboard lists open approvals from the team's run records as the run history refreshes. Use **Refresh** to fetch changes.
3. A reviewer selects a task and chooses **Claim review**. The claim lasts 15 minutes. When it expires, another group member can claim the task. A configured approval timeout can end the wait sooner.
4. Enter a decision reason and choose **Approve** or **Reject**. The worker verifies the claim and the precise approval occurrence before accepting the decision. The node returns the decision, reason in `comment`, and authenticated subject in `actor`. A concurrent or late decision returns a conflict. Refresh the inbox to see the current state.

## Deployment

The Helm chart enables the dashboard by default. Set `reviewDashboard.enabled: false` in your values file to omit the review UI workload and return HTTP 404 for `/review` and `/review/` on the Studio host. Set it to `true` and upgrade to restore the dashboard with the existing roster. The switch controls the web application. Existing approval waits, their timeouts and the authenticated review API continue to operate. Coordinate any outstanding decisions before disabling reviewer access to the UI.

Upgrade Auth, Workflows, all workers, the Studio host, and the review UI image together before assigning review groups. The chart and Compose serve the new application under the existing Studio origin. The review API uses the same configured human sign-in and a separate review roster. An application upgrade adds the roster fields as people are enrolled. Finish outstanding group reviews before rolling workers back to a release that does not recognize review tasks.
