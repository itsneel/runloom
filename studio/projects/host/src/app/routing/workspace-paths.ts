import type { ManagementSection } from '@runloom/studio-platform';

export const managementPaths: Record<ManagementSection | 'webhooks', string> = {
  teams: 'teams',
  organization: 'organization',
  accounts: 'service-accounts',
  secrets: 'secrets',
  webhooks: 'webhooks',
  connections: 'connections',
  analytics: 'analytics',
  budgets: 'budgets',
  prompts: 'prompts',
  runs: 'runs',
  schedules: 'schedules',
};

export function managementUrl(section: ManagementSection | 'webhooks'): string {
  return '/management/' + managementPaths[section];
}
