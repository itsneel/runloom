export const kinds = {
  workflow: ['Workflows', 'workflow'],
  node: ['Nodes', 'target'],
  run: ['Runs', 'runs'],
  project: ['Projects', 'folder'],
  connection: ['Connections', 'plug'],
  variable: ['Variables', 'schema'],
  secret: ['Secrets', 'key'],
  schedule: ['Schedules', 'calendar'],
  'service-account': ['Service accounts', 'shield'],
  webhook: ['Webhooks', 'arrow'],
  prompt: ['Prompts', 'edit'],
} as const;

export interface Item {
  type: keyof typeof kinds;
  id: string;
  name: string;
  detail?: string;
  workflow?: string;
  project?: string;
  status?: string;
  date?: string;
  tags?: string[];
  storage?: boolean;
}

export interface Page {
  items: Item[];
  unavailable?: string[];
  next?: string;
}
export interface Query {
  text: string;
  type?: string;
  tag?: string;
  project?: string;
  status?: string;
  from?: string;
  to?: string;
  error?: string;
}

export function parseQuery(input: string): Query {
  const q: Query = { text: '' };
  q.text = input
    .replace(
      /(?:^|\s)(type|status|tag|project|from|to|date):(?:"([^"]*)"|(\S+))/gi,
      (_, field: string, quoted: string, word: string) => {
        const value = quoted ?? word;
        switch (field.toLowerCase()) {
          case 'date': {
            const [from, to = from] = value.split('..');
            q.from = from;
            q.to = to;
            break;
          }
          case 'from':
            q.from = value;
            break;
          case 'to':
            q.to = value;
            break;
          case 'type':
            q.type = value.toLowerCase().replace(/s$/, '');
            break;
          case 'project':
            q.project = value;
            break;
          case 'tag':
            q.tag = value;
            break;
          case 'status':
            q.status = value.toLowerCase();
            break;
        }
        return ' ';
      },
    )
    .trim()
    .replace(/\s+/g, ' ');
  for (const day of [q.from, q.to]) {
    if (
      day &&
      (!/^\d{4}-\d{2}-\d{2}$/.test(day) ||
        !Number.isFinite(Date.parse(day)) ||
        new Date(day).toISOString().slice(0, 10) !== day)
    )
      q.error = 'Use dates like from:2026-01-01 to:2026-01-31.';
  }
  if (q.from && q.to && q.from > q.to) q.error = 'The start date must come before the end date.';
  if (
    q.tag !== undefined &&
    (!q.tag.trim() || q.tag.trim() !== q.tag || Array.from(q.tag).length > 64)
  )
    q.error = 'Use one tag of up to 64 characters.';
  if (q.type && !Object.hasOwn(kinds, q.type))
    q.error = 'Choose a type such as workflow, node, run or connection.';
  return q;
}

export function projectId(items: Item[], project?: string) {
  if (!project) return '';
  const projects = items.filter((i) => i.type === 'project');
  return (
    projects.find((i) => i.id === project) ??
    projects.find((i) => i.name.toLowerCase() === project.toLowerCase())
  )?.id;
}

export function runParams(q: Query, project: string, cursor = '') {
  const params: Record<string, string> = { scope: 'runs' };
  for (const [key, value] of Object.entries({
    search: q.text,
    custom_tag: q.tag,
    project_id: project,
    status: q.status,
    from: q.from,
    to: q.to,
    cursor,
  })) {
    if (value) params[key] = value;
  }
  return params;
}

export function resourceKey(item: Item) {
  return JSON.stringify([
    item.storage ? 'storage' : item.type,
    item.type === 'node' ? item.workflow : '',
    item.id,
  ]);
}

export function link(item: Item, team: string): string {
  const id = encodeURIComponent(item.id);
  switch (item.type) {
    case 'workflow':
      return '/workflows/definitions/' + id;
    case 'node':
      return '/workflows/definitions/' + encodeURIComponent(item.workflow!) + '?node=' + id;
    case 'project':
      return '/workflows/projects/' + id;
    case 'run':
      return '/management/runs/' + id + '?history_team=' + encodeURIComponent(team);
    default: {
      const path = item.type === 'variable' ? 'secrets' : item.type + 's';
      return (
        '/management/' + path + '?kind=' + (item.storage ? 'storage' : item.type) + '&focus=' + id
      );
    }
  }
}

// Store identities only. A deleted item or revoked permission disappears on the next lookup.
export function visitKey(url: string) {
  const { pathname, searchParams } = new URL(url, 'https://studio.invalid');
  const [, area, section, id] = pathname.split('/');
  const node = searchParams.get('node');
  if (area === 'workflows' && section === 'definitions' && id)
    return JSON.stringify(
      node ? ['node', decodeURIComponent(id), node] : ['workflow', '', decodeURIComponent(id)],
    );
  if (area === 'workflows' && section === 'projects' && id)
    return JSON.stringify(['project', '', decodeURIComponent(id)]);
  if (area === 'management' && section === 'runs' && id)
    return JSON.stringify(['run', '', decodeURIComponent(id)]);
  if (area === 'management' && searchParams.has('focus'))
    return JSON.stringify([searchParams.get('kind'), '', searchParams.get('focus')]);
  return '';
}

export function recentRuns(recent: string[]) {
  const ids: string[] = [];
  for (const key of recent) {
    try {
      const [kind, , id] = JSON.parse(key);
      if (kind === 'run' && typeof id === 'string') ids.push(id);
    } catch {
      /* Ignore obsolete storage entries. */
    }
  }
  return ids.slice(0, 8);
}

export interface Row {
  item: Item;
  group: string;
  hint: string;
  score: number;
  more?: number;
}

export function results(
  items: Item[],
  q: Query,
  recent?: string[],
  expanded: Partial<Record<Item['type'], number>> = {},
): Row[] {
  if (q.error) return [];
  const workflows = new Map(items.filter((i) => i.type === 'workflow').map((i) => [i.id, i]));
  const projects = new Map(items.filter((i) => i.type === 'project').map((i) => [i.id, i.name]));
  const project = projectId(items, q.project);
  const term = q.text.toLowerCase();
  const matches: Row[] = [];
  for (const item of items) {
    const { type, id, name, detail, workflow, status, date } = item;
    if ((q.type && type !== q.type) || (q.tag && type !== 'run')) continue;
    const position = recent?.indexOf(resourceKey(item));
    if (position === -1) continue;
    const parent = workflow && (workflows.get(workflow)?.name || workflow);
    const day = date?.slice(0, 10);
    // Run filters (including inherited custom tags) are applied before pagination by the server.
    if (type !== 'run') {
      if (
        (q.status && status?.toLowerCase() !== q.status) ||
        (q.project &&
          (!project ||
            (item.project || (workflow && workflows.get(workflow)?.project)) !== project))
      )
        continue;
      if ((q.from && (!day || day < q.from)) || (q.to && (!day || day > q.to))) continue;
    }
    const primary = [name, id, ...(item.tags || [])].map((s) => s.toLowerCase());
    if (type === 'run' && detail) primary.push(detail.toLowerCase());
    const secondary = [detail, workflow, type === 'schedule' ? parent : '']
      .filter(Boolean)
      .join(' ')
      .toLowerCase();
    const score = !term
      ? 0
      : primary.includes(term)
        ? 5
        : primary.some((t) => t.startsWith(term))
          ? 4
          : primary.some((t) => t.includes(term))
            ? 3
            : secondary.includes(term)
              ? 2
              : 0;
    if (term && !score && type !== 'run') continue;
    const hint =
      type === 'workflow'
        ? projects.get(item.project!) || status
        : type === 'node' || type === 'schedule'
          ? [parent, detail].filter(Boolean).join(' · ')
          : type === 'run'
            ? [status, day].filter(Boolean).join(' · ')
            : type === 'prompt'
              ? status
              : detail || status;
    matches.push({
      item,
      group: '',
      hint: hint || '',
      score: position === undefined ? score : -position,
    });
  }
  const order = Object.keys(kinds);
  matches.sort(
    (a, b) => b.score - a.score || order.indexOf(a.item.type) - order.indexOf(b.item.type),
  );
  if (recent) return matches.map((r, i) => ({ ...r, group: i ? '' : 'Recently visited' }));
  const top = term && matches.length ? [{ ...matches.shift()!, group: 'Top Hit' }] : [];
  for (const kind of order) {
    const group = matches.filter((r) => r.item.type === kind);
    if (!group.length) continue;
    group[0].group = kinds[group[0].item.type][0];
    const limit = expanded[group[0].item.type] ?? (q.type || q.tag ? 40 : 6);
    if (group.length > limit) group[limit - 1].more = group.length - limit;
    top.push(...group.slice(0, limit));
  }
  return top;
}
