# Outgoing webhooks

1. Add one shared HTTPS destination under **Webhooks** and configure the receiver with its signing key.
2. Choose events in the workflow editor. Use **node.scheduled** to track which node will execute next.
3. Publish the draft to activate delivery. Draft tests skip outgoing webhooks.
4. Open a run in **Run history** and select **Webhooks**. Editors and administrators can replay selected failures for that run.
