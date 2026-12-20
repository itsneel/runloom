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

export type HostedManagementSection = keyof typeof managementPaths | 'operations';

export function managementUrl(section: HostedManagementSection): string {
  if (section === 'operations') return '/operations';
  return '/management/' + managementPaths[section];
}
