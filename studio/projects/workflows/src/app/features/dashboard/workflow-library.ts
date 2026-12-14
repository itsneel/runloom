export interface LibraryItem {
  path: string;
  name: string;
  description: string;
  sha256: string;
  modelCalls: number;
}
const source = 'https://raw.githubusercontent.com/itsneel/runloom-workflows/master/';

async function download(path: string) {
  const response = await fetch(source + path, {
    credentials: 'omit',
    referrerPolicy: 'no-referrer',
    redirect: 'error',
    signal: AbortSignal.timeout(15000),
  });
  if (!response.ok)
    throw new Error('Cannot load the public library. Retry or import a local release file.');
  return response;
}

export async function loadCatalog(): Promise<LibraryItem[]> {
  const items = await (await download('catalog.json')).json();
  if (
    !Array.isArray(items) ||
    !items.every(
      (item) =>
        typeof item?.path === 'string' &&
        /^[a-z0-9-]+\/[a-z0-9-]+$/.test(item.path) &&
        typeof item.name === 'string' &&
        /^[a-f0-9]{64}$/.test(item.sha256),
    )
  )
    throw new Error('Unexpected workflow catalogue format.');
  return items;
}

export async function downloadTemplate(item: LibraryItem): Promise<File> {
  const file = await (await download(item.path + '/workflow.json')).blob();
  if (file.size > 3 * 1024 * 1024) throw new Error('Release file exceeds 3 MiB.');
  if (!crypto.subtle) throw new Error('Use HTTPS or import a downloaded release file.');
  const hash = await crypto.subtle.digest('SHA-256', await file.arrayBuffer());
  const digest = Array.from(new Uint8Array(hash), (byte) =>
    byte.toString(16).padStart(2, '0'),
  ).join('');
  if (digest !== item.sha256)
    throw new Error('This release differs from the catalogue. Reload the library and try again.');
  return new File([file], 'workflow.json', { type: 'application/json' });
}
