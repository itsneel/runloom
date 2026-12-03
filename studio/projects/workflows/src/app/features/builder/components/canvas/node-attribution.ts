import type { NodeAttribution, NodeStamp } from '../../../../core/models/workflow.types';

export function attributionTime(value: string, now = new Date(), locale?: string): string {
  const at = new Date(value);
  if (Number.isNaN(at.getTime())) return 'Unknown time';
  if (at.toDateString() === now.toDateString()) {
    const minutes = Math.max(0, Math.floor((now.getTime() - at.getTime()) / 60000));
    if (minutes === 0) return 'now';
    return minutes < 60 ? `${minutes}m ago` : `${Math.floor(minutes / 60)}h ago`;
  }
  const yesterday = new Date(now);
  yesterday.setDate(yesterday.getDate() - 1);
  if (at.toDateString() === yesterday.toDateString())
    return 'Yesterday, ' + at.toLocaleTimeString(locale, { hour: 'numeric', minute: '2-digit' });
  return at.toLocaleString(locale, {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
  });
}

export function attributionLines(record: NodeAttribution, now: Date): string[] {
  const line = (label: string, stamp: NodeStamp) =>
    `${label} ${stamp.name || stamp.actor}${stamp.source === 'lumi' ? ' via Lumi' : ''} · ${attributionTime(stamp.at, now)}`;
  const origin = record.first_seen
    ? 'First saved by'
    : record.created.source === 'duplicate'
      ? 'Copied by'
      : record.created.source === 'import'
        ? 'Imported by'
        : 'Created by';
  const rows = [record.created.at ? line(origin, record.created) : 'Creation history unavailable'];
  if (record.updated) rows.push(line('Updated by', record.updated));
  const reference = record.created.origin;
  if (reference) {
    const [id, version] = reference.split('@');
    rows.push('Source: ' + id + (version === '0' ? ' · draft' : ' · v' + version));
  }
  return rows;
}
