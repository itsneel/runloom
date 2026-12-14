# Workflow samples

Start with [Deployment approval](#deployment-approval) to try a human decision without connecting an external service. For a first artificial intelligence (AI) task, try [Document summary](#document-summary).

## Import and test a sample

1. As a team administrator, download a release below. The JSON files ship with this documentation and work offline. Each online guide includes a canvas preview and example output.
2. In Runloom Studio, open the target project and choose **Import release**. Under **Release file**, select the downloaded JSON. Alternatively, expand **Public workflow templates**, choose **Browse templates**, select a template and choose **Load release**. This option contacts GitHub and can show newer versions.
3. Choose **Import as new workflow**, check the project and name, then choose **Preview changes**. Resolve any reported problems before selecting **Save draft**. For [parallel child workflows](#parallel-child-workflows), import the child first.
4. Open the draft, choose **Test workflow** and paste the sample input. For approval steps, open the pending request and record a decision. If the test fails, inspect the failed step, correct its configuration and start a new test.

Testing starts a real run. Review the draft before testing. [Publishing](/guides/versioning) creates a separate version for production starts.

## Approvals and operations

### Deployment approval

Record a release decision against a specific build and environment.

Approve the request to return `"approved": true` alongside the build and environment. Rejection or a 24-hour timeout returns `false`. The example records the decision without deploying software.

[Download Deployment approval JSON](/generated/workflow-samples/deployment-approval.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/devops/deployment-approval)

```json
{
  "build": "web-42",
  "environment": "staging"
}
```

### Two-stage expense approval

Collect manager and finance decisions in order. A rejection ends the request.

Approve both steps. Retry with a rejection to see the blocking stage. Each gate expires after 24 hours. No payment is made.

[Download Two-stage expense approval JSON](/generated/workflow-samples/expense-approval.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/business/expense-approval)

```json
{
  "expense": "Travel receipt A42, USD 84"
}
```

### Employee onboarding checklist

Prepare IT and mentoring tasks in parallel after manager approval.

Approve within 24 hours to generate both tasks. The example creates no accounts.

[Download Employee onboarding checklist JSON](/generated/workflow-samples/employee-onboarding.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/business/employee-onboarding)

```json
{
  "employee": "Alex"
}
```

## Callbacks and child workflows

### Webhook and asynchronous callback

Accept a job ID and wait up to one hour for its external result.

While waiting, deliver a callback to this run at step `result` with key `job.ready` and payload `{"status":"ready"}`. A timeout fails the run. The published trigger uses POST on the configured webhook path.

[Download Webhook and asynchronous callback JSON](/generated/workflow-samples/webhook-callback.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/integrations/webhook-callback)

```json
{
  "job": "job-12"
}
```

### Parallel child workflows

Run two instances of one pinned greeting workflow and join their replies.

Under **Packaged workflow**, select **Greeting worker**. Save and publish the child, then copy its generated ID and version. Import the same file again and select **Parallel child workflows**. Choose **Preview changes**, then **Map references in JSON**. Replace both `definition_id` values with the generated ID and set both child step versions to the published version. Preview again and save the parent draft. The test returns greetings for Mira and Dev.

[Download Parallel child workflows JSON](/generated/workflow-samples/parallel-children.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/advanced/parallel-children)

```json
{
  "customer": "Mira",
  "reviewer": "Dev"
}
```

## AI tasks

For all AI tasks and patterns, configure the worker’s model endpoint, default model and API key file. Tests send the supplied text to the configured provider and can incur charges. Use synthetic inputs and check the [cost and budget guide](/management/costs). Model responses can vary.

### Content drafting and review

Prepare a short announcement and collect editorial approval before use.

Inspect the model output and approve the review to reproduce the example. Rejection or a 24-hour timeout returns approved=false. This workflow only records the decision.

[Download Content drafting and review JSON](/generated/workflow-samples/content-review.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/ai/content-review)

```json
{
  "text": "Maintenance on Sunday from 01:00 to 02:00 UTC."
}
```

### Document summary

Condense a document into a brief and key points.

[Download Document summary JSON](/generated/workflow-samples/document-summary.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/ai/document-summary)

```json
{
  "text": "The library opens at 9 on Saturday. Sunday hours stay the same."
}
```

### Email classification

Categorize a message and explain the label.

[Download Email classification JSON](/generated/workflow-samples/email-classification.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/ai/email-classification)

```json
{
  "text": "Please send a copy of my receipt."
}
```

### Invoice extraction and approval

Extract the invoice number, total and currency from text for a reviewer.

Inspect the model output and approve the review to reproduce the example. Rejection or a 24-hour timeout returns approved=false. This workflow only records the decision.

[Download Invoice extraction and approval JSON](/generated/workflow-samples/invoice-review.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/ai/invoice-review)

```json
{
  "text": "Invoice NV-204. Total due USD 142.50."
}
```

### Meeting action items

Identify action owners and deadlines in meeting notes.

[Download Meeting action items JSON](/generated/workflow-samples/meeting-actions.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/ai/meeting-actions)

```json
{
  "text": "Mira will prepare the demo by Friday. Dev will book a room."
}
```

### Structured order extraction

Turn a purchase request into typed order fields.

[Download Structured order extraction JSON](/generated/workflow-samples/order-extraction.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/ai/order-extraction)

```json
{
  "text": "Ship 12 of SKU HG-8 to Pune."
}
```

### Support ticket routing

Route outages to incident triage and other requests to the service desk. Uncertain results go to review.

The result names a queue. No ticket is created.

[Download Support ticket routing JSON](/generated/workflow-samples/support-routing.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/ai/support-routing)

```json
{
  "text": "All customers see a blank checkout page."
}
```

## AI patterns

### Generator and evaluator

Check a generated answer against its original source with a second model call.

[Download Generator and evaluator JSON](/generated/workflow-samples/generator-evaluator.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/ai-patterns/generator-evaluator)

```json
{
  "text": "Returns are accepted for 14 days with a receipt."
}
```

### Human review of an AI reply

Draft a response to a customer and record an explicit human decision.

Inspect the model output and approve the review to reproduce the example. Rejection or a 24-hour timeout returns approved=false. This workflow only records the decision.

[Download Human review of an AI reply JSON](/generated/workflow-samples/human-review.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/ai-patterns/human-review)

```json
{
  "text": "Can I change the delivery address after dispatch?"
}
```

### Parallel text analysis

Combine an independent summary and sentiment assessment of the same feedback.

[Download Parallel text analysis JSON](/generated/workflow-samples/parallel-analysis.runloom.json) · [Guide and expected output](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0/ai-patterns/parallel-analysis)

```json
{
  "text": "Delivery was quick but the box was damaged."
}
```

## Source and contributions

These sample releases come from the [Runloom workflow library snapshot](https://github.com/itsneel/runloom-workflows/tree/a7613be7bc39ff1c25de1c05eecf9d7a91cb63f0). To share an example, follow the [contribution guide](https://github.com/itsneel/runloom-workflows/blob/master/CONTRIBUTING.md).
