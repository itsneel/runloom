import { Component, signal } from '@angular/core';
import { Icon } from './icon';

const groups = [
  {
    name: 'Design',
    items: [
      [
        'flow',
        'Visual editor',
        'Connect steps on a canvas, set their inputs and inspect the underlying JSON.',
      ],
      [
        'layers',
        'Reusable workflows',
        'Call a child workflow from multiple parents and pin each call to a published version.',
      ],
      [
        'code',
        'JavaScript',
        'Transform data between steps with custom JavaScript. For example, calculate an order total before routing it for approval.',
      ],
      [
        'flag',
        'Versions and drafts',
        'Save draft revisions, publish immutable versions and restore an earlier definition as a new draft.',
      ],
    ],
  },
  {
    name: 'Execution',
    items: [
      [
        'clock',
        'Durable execution',
        'Temporal records workflow progress so a run can pick up after a worker restarts.',
      ],
      [
        'flow',
        'Branches and parallel steps',
        'Choose a path based on a condition or start independent tasks together and join their results.',
      ],
      [
        'person',
        'Human approvals',
        'Route a decision to a review group. Reviewers can open their inbox and respond without entering the workflow editor.',
      ],
      [
        'return',
        'Callbacks and signals',
        'Wait for an external response or send a named signal to a running workflow.',
      ],
      [
        'clock',
        'Schedules and timers',
        'Start a workflow once or on a recurring schedule. Use a timer to wait inside a run.',
      ],
    ],
  },
  {
    name: 'Integrations',
    items: [
      [
        'external',
        'HTTP APIs',
        'Call external services using stored secrets and pass the response to the next step.',
      ],
      [
        'layers',
        'Database connections',
        'Run queries through saved connections and use the results in a workflow.',
      ],
      [
        'text',
        'Email',
        'Send a notification using data from earlier steps, such as an order number or review decision.',
      ],
      [
        'layers',
        'File storage',
        'Work with files on Amazon S3, Azure Blob Storage, Google Cloud Storage or a mounted volume.',
      ],
      [
        'code',
        'Execution API',
        'Give a service account permission to start published workflows and track its own runs.',
      ],
    ],
  },
  {
    name: 'AI',
    items: [
      [
        'spark',
        'Lumi assistant',
        'Describe a workflow or ask Lumi to change an existing draft. Review the result before publishing.',
      ],
      [
        'bolt',
        'AI steps',
        'Use a configured model to classify a request or draft a reply, then send the result to a human reviewer.',
      ],
      [
        'text',
        'Model usage and cost',
        'Inspect reported token usage and estimated costs based on configured pricing.',
      ],
      [
        'code',
        'MCP connections',
        'Connect a Model Context Protocol client to discover node types, test drafts or run workflows within its permissions.',
      ],
    ],
  },
  {
    name: 'Operations',
    items: [
      [
        'play',
        'Run history',
        'Inspect a run to see which steps finished, where it stopped and which child workflows it started.',
      ],
      [
        'shield',
        'Teams and permissions',
        'Organize workflows by team and project. Give builders, reviewers and service accounts access to the work they need.',
      ],
      [
        'layers',
        'Self-hosting',
        'Deploy Runloom on your own Kubernetes cluster with Helm and connect your database and Temporal service.',
      ],
    ],
  },
] as const;

@Component({
  selector: 'site-features',
  imports: [Icon],
  templateUrl: './features.html',
  styleUrl: './features.scss',
})
export class Features {
  public readonly groups = groups;
  public readonly filters = ['All features', ...groups.map((group) => group.name)];
  public readonly selected = signal('All features');
}
