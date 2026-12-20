import { Component, computed, signal } from '@angular/core';

interface Template {
  path: string;
  sha256: string;
  name: string;
  description: string;
  category: string;
  modelCalls: number;
  author: string;
}

@Component({
  selector: 'site-templates',
  templateUrl: './templates.html',
  styleUrl: './templates.scss',
})
export class Templates {
  public readonly repo = 'https://github.com/itsneel/runloom-workflows';
  public readonly raw = 'https://raw.githubusercontent.com/itsneel/runloom-workflows/master/';
  public readonly items = signal<Template[]>([]);
  public readonly state = signal<'loading' | 'ready' | 'error'>('loading');
  public readonly query = signal('');
  public readonly category = signal('');
  public readonly categories = computed(() =>
    [...new Set(this.items().map((item) => item.category))].sort(),
  );
  public readonly matches = computed(() =>
    this.items().filter(
      (item) =>
        (!this.category() || this.category() === item.category) &&
        [item.name, item.description, item.category, item.author]
          .join(' ')
          .toLowerCase()
          .includes(this.query().trim().toLowerCase()),
    ),
  );

  public constructor() {
    void this.load();
  }
  public readonly downloading = signal('');
  public readonly failed = signal('');

  public async download(item: Template) {
    this.downloading.set(item.path);
    this.failed.set('');
    try {
      const response = await fetch(this.raw + item.path + '/workflow.json', {
        credentials: 'omit',
        referrerPolicy: 'no-referrer',
        signal: AbortSignal.timeout(15000),
      });
      if (!response.ok) throw new Error();
      const file = await response.blob();
      const hash = await crypto.subtle.digest('SHA-256', await file.arrayBuffer());
      const digest = Array.from(new Uint8Array(hash), (byte) =>
        byte.toString(16).padStart(2, '0'),
      ).join('');
      if (digest !== item.sha256) throw new Error();
      const link = document.createElement('a');
      link.href = URL.createObjectURL(file);
      link.download = item.path.split('/')[1] + '.runloom.json';
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 1000);
    } catch {
      this.failed.set(item.path);
    } finally {
      this.downloading.set('');
    }
  }

  public async load() {
    this.state.set('loading');
    try {
      const response = await fetch(this.raw + 'catalog.json', {
        credentials: 'omit',
        referrerPolicy: 'no-referrer',
        signal: AbortSignal.timeout(12000),
      });
      if (!response.ok) throw new Error();
      const items: Template[] = await response.json();
      if (
        !Array.isArray(items) ||
        !items.every(
          (item) =>
            /^[a-z0-9-]+\/[a-z0-9-]+$/.test(item.path) &&
            typeof item.name === 'string' &&
            typeof item.category === 'string',
        )
      )
        throw new Error();
      this.items.set(items);
      this.state.set('ready');
    } catch {
      this.state.set('error');
    }
  }
}
