// Pages over the filtered, loaded runs. A page keeps the rows it showed, so fetching
// older runs only adds rows after the page being left and never moves or skips one.
export class RunPages {
  readonly size: number;
  page = 0;
  private starts = [0];
  private token = 0;

  constructor(size: number) {
    this.size = size;
  }

  // Back to page 1 for new filters, sort or results; a Next click still fetching is dropped.
  reset(): void {
    this.page = 0;
    this.starts = [0];
    this.token++;
  }

  rows<T>(items: T[]): T[] {
    return items.slice(this.starts[this.page], this.end(items.length));
  }

  count(total: number): number {
    const last = this.starts[this.starts.length - 1];
    return Math.max(1, this.starts.length - 1 + Math.ceil(Math.max(0, total - last) / this.size));
  }

  previous(): void {
    if (this.page === 0) return;
    this.page--;
    this.token++;
  }

  // Filters apply to loaded runs, so fetch until the next page is full or nothing older remains.
  // A failed fetch stops this click; the next click retries the same offset.
  // shortcut: at most 20 fetches (200 runs) per click; move filters to the server if that is too few.
  async next(
    total: () => number,
    more: () => boolean,
    fetch: () => Promise<boolean>,
  ): Promise<void> {
    const token = ++this.token;
    const end = this.end(total());
    const added = this.starts[this.page + 1] === undefined;
    if (added) this.starts.push(end);
    for (let i = 0; i < 20 && total() < end + this.size && more(); i++) {
      const ok = await fetch();
      if (token !== this.token) return;
      if (!ok) break;
    }
    if (total() > end) this.page++;
    else if (added) this.starts.pop();
  }

  private end(total: number): number {
    return Math.min(this.starts[this.page + 1] ?? this.starts[this.page] + this.size, total);
  }
}
