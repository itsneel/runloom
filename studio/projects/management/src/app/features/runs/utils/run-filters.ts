// Only these fields cross the Studio URL boundary. Paging is always restarted.
export function readRunFilters(params: Pick<URLSearchParams, 'get'>) {
  const read = (name: string) => params.get(name) ?? '';
  return {
    search: read('search'),
    customTag: read('custom_tag'),
    tagKey: read('tag_key'),
    tagValue: read('tag_value'),
    workflow: read('definition_id'),
    status: read('status'),
    classification: read('run_type'),
    from: read('from'),
    to: read('to'),
  };
}

export function runFilterQuery(filters: ReturnType<typeof readRunFilters>) {
  if (Boolean(filters.tagKey) !== Boolean(filters.tagValue.trim())) {
    throw new Error('Choose a tag and enter its exact value, or clear both fields.');
  }
  const query = new URLSearchParams();

  const set = (key: string, value: string) => value && query.set(key, value);
  set('search', filters.search.trim());
  set('custom_tag', filters.customTag.trim());
  set('tag_key', filters.tagKey);
  set('tag_value', filters.tagValue.trim());
  set('definition_id', filters.workflow);
  set('status', filters.status);
  set('run_type', filters.classification);
  set('from', filters.from);
  set('to', filters.to);
  return query;
}
