export interface Group {
  id: string;
  name: string;
  archived: boolean;
}
export interface Assignment {
  email: string;
  role: 'reviewer' | 'review_manager';
  group: string;
  additional_groups?: string[];
}
export interface Roster {
  groups: Group[];
  members: Assignment[];
  studio_roles: Record<string, string>;
}

export function assignments(member: Assignment) {
  return [member.group, ...(member.additional_groups ?? [])];
}

export function validName(value: string) {
  return /^[a-zA-Z0-9 -]{1,16}$/.test(value) && /[a-zA-Z0-9]/.test(value);
}

export function groupKey(value: string) {
  return value
    .toLowerCase()
    .replace(/[ -]+/g, '-')
    .replace(/^-|-$/g, '')
    .replace(/^([0-9])/, 'g-$1');
}

// Membership is keyed by email. A person can appear in many groups but holds
// one team-wide review role. Include existing assignments in archived groups.
export function reviewStats(roster: Roster) {
  const groups = roster.groups.map((group) => ({ ...group, reviewers: 0, managers: 0 }));
  const byId = new Map(groups.map((group) => [group.id, group]));
  const totals = { reviewers: 0, managers: 0 };
  for (const member of roster.members) {
    const role = member.role === 'review_manager' ? 'managers' : 'reviewers';
    totals[role]++;
    for (const id of new Set(assignments(member))) {
      const group = byId.get(id);
      if (group) group[role]++;
    }
  }
  return { ...totals, groups };
}
