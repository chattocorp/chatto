import { beforeEach, afterEach, describe, it, expect, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { testSnippet } from '$lib/test-utils';
import DataTable from './DataTable.svelte';

let originalIntersectionObserver: typeof IntersectionObserver;
let observers: MockIntersectionObserver[] = [];

class MockIntersectionObserver implements IntersectionObserver {
  readonly root: Element | Document | null;
  readonly rootMargin: string;
  readonly scrollMargin: string;
  readonly thresholds: ReadonlyArray<number> = [];
  private elements: Element[] = [];

  constructor(
    private readonly callback: IntersectionObserverCallback,
    options?: IntersectionObserverInit
  ) {
    this.root = options?.root ?? null;
    this.rootMargin = options?.rootMargin ?? '0px';
    this.scrollMargin = options?.scrollMargin ?? '0px';
    observers.push(this);
  }

  observe = (target: Element) => {
    this.elements.push(target);
  };

  unobserve = (target: Element) => {
    this.elements = this.elements.filter((element) => element !== target);
  };

  disconnect = () => {
    this.elements = [];
  };

  takeRecords = () => [];

  trigger(isIntersecting: boolean) {
    const target = this.elements[0] ?? document.createElement('tr');
    this.callback(
      [
        {
          boundingClientRect: target.getBoundingClientRect(),
          intersectionRatio: isIntersecting ? 1 : 0,
          intersectionRect: target.getBoundingClientRect(),
          isIntersecting,
          rootBounds: null,
          target,
          time: performance.now()
        }
      ],
      this
    );
  }
}

function renderTable(
  props: {
    fitContent?: boolean;
    stickyHeader?: boolean;
    fillHeight?: boolean;
    hoverable?: boolean;
    hasMore?: boolean;
    loadingMore?: boolean;
    onLoadMore?: () => void | Promise<void>;
    loadMoreRoot?: HTMLElement;
    empty?: ReturnType<typeof testSnippet>;
  } = {}
) {
  return render(DataTable, {
    props: {
      items: [{ id: '1', name: 'Alice' }],
      columns: 1,
      header: testSnippet('<th>Name</th>'),
      // The row snippet receives the item as `params`. We inline a
      // self-contained row that ignores it — `testSnippet` builds a
      // generic Snippet from the HTML string.
      row: testSnippet('<td data-testid="row-cell">cell</td>'),
      ...props
    }
  });
}

describe('DataTable.hoverable', () => {
  beforeEach(() => {
    originalIntersectionObserver = globalThis.IntersectionObserver;
    observers = [];
    globalThis.IntersectionObserver =
      MockIntersectionObserver as unknown as typeof IntersectionObserver;
  });

  afterEach(() => {
    globalThis.IntersectionObserver = originalIntersectionObserver;
  });

  it('applies hover bg by default', async () => {
    const { container } = await renderTable();
    const tr = container.querySelector('tbody tr') as HTMLElement;
    expect(tr.className).toContain('hover:bg-surface-hover/70');
  });

  it('omits hover bg when hoverable=false', async () => {
    const { container } = await renderTable({ hoverable: false });
    const tr = container.querySelector('tbody tr') as HTMLElement;
    expect(tr.className).not.toContain('hover:bg-surface-hover/70');
  });

  it('renders rich empty content instead of the fallback message', async () => {
    const { container } = await render(DataTable, {
      props: {
        items: [],
        columns: 1,
        emptyMessage: 'No records',
        empty: testSnippet('<div data-testid="rich-empty">Create a record</div>'),
        header: testSnippet('<th>Name</th>'),
        row: testSnippet('<td>row</td>')
      }
    });

    expect(container.querySelector('[data-testid="rich-empty"]')?.textContent).toBe(
      'Create a record'
    );
    expect(container.textContent).not.toContain('No records');
  });

  it('shows a sized fog block while the first page loads', async () => {
    const { container } = await render(DataTable, {
      props: {
        items: [],
        columns: 1,
        loading: true,
        emptyMessage: 'No records',
        header: testSnippet('<th>Name</th>'),
        row: testSnippet('<td>row</td>')
      }
    });

    const fog = container.querySelector('[data-loading-dots]');
    expect(fog).not.toBeNull();
    expect(fog?.getAttribute('aria-busy')).toBe('true');
    expect(container.textContent).not.toContain('No records');
  });

  it('uses the shared table viewport beneath the surface header', async () => {
    const { container } = await renderTable();
    const table = container.querySelector('table') as HTMLTableElement;
    const viewport = table.parentElement as HTMLElement;
    const header = container.querySelector('thead tr') as HTMLElement;
    const body = container.querySelector('tbody') as HTMLElement;

    expect(viewport.className).toContain('data-table-viewport');
    expect(viewport.className).toContain('overflow-x-auto');
    expect(header.className).toContain('panel-header');
    expect(body.className).toContain('bg-background');
  });

  it('keeps matrix-style tables at their intrinsic width', async () => {
    const { container } = await renderTable({ fitContent: true });
    const table = container.querySelector('table') as HTMLTableElement;

    expect(table.className).toContain('w-max');
    expect(table.className).not.toContain('w-full');
  });

  it('configures a bounded matrix viewport with a sticky header', async () => {
    const { container } = await render(DataTable, {
      props: {
        items: Array.from({ length: 40 }, (_, index) => ({ id: String(index) })),
        columns: 1,
        stickyHeader: true,
        header: testSnippet('<th>Permission</th>'),
        row: testSnippet('<td class="h-12">Permission</td>')
      }
    });
    const table = container.querySelector('table') as HTMLTableElement;
    const viewport = table.closest('.data-table-viewport') as HTMLElement;
    const header = container.querySelector('thead') as HTMLElement;

    expect(viewport.className).toContain('data-table-viewport');
    expect(viewport.className).toContain('max-h-[70dvh]');
    expect((table.parentElement?.parentElement as HTMLElement).className).toContain(
      'overflow-y-auto'
    );
    expect((table.parentElement?.parentElement as HTMLElement).className).toContain(
      'overflow-x-auto'
    );
    expect(header.className).toContain('sticky');
  });

  it('fills a flex parent instead of using the sticky-header viewport cap when requested', async () => {
    const { container } = await renderTable({ stickyHeader: true, fillHeight: true });
    const viewport = container.querySelector<HTMLElement>('.data-table-viewport')!;

    expect(viewport.className).toContain('flex-1');
    expect(viewport.className).not.toContain('max-h-[70dvh]');
  });

  it('does not render an auto-load sentinel by default', async () => {
    const { container } = await renderTable();
    expect(container.querySelectorAll('tbody tr')).toHaveLength(1);
    expect(observers).toHaveLength(0);
  });

  it('calls onLoadMore when the trailing sentinel intersects the scroll root', async () => {
    const root = document.createElement('div');
    const onLoadMore = vi.fn();
    await renderTable({ hasMore: true, loadMoreRoot: root, onLoadMore });

    expect(observers).toHaveLength(1);
    expect(observers[0].root).toBe(root);
    expect(observers[0].rootMargin).toBe('0px 0px 160px 0px');

    observers[0].trigger(true);

    expect(onLoadMore).toHaveBeenCalledTimes(1);
  });

  it('does not call onLoadMore when already loading more', async () => {
    const root = document.createElement('div');
    const onLoadMore = vi.fn();
    await renderTable({ hasMore: true, loadingMore: true, loadMoreRoot: root, onLoadMore });

    expect(observers).toHaveLength(0);
    expect(onLoadMore).not.toHaveBeenCalled();
  });

  it('does not call onLoadMore when no more rows are available', async () => {
    const root = document.createElement('div');
    const onLoadMore = vi.fn();
    await renderTable({ hasMore: false, loadMoreRoot: root, onLoadMore });

    expect(observers).toHaveLength(0);
    expect(onLoadMore).not.toHaveBeenCalled();
  });
});

describe('DataTable keyboard scrolling', () => {
  it('adds a keyboard stop only while the table overflows horizontally', async () => {
    const host = document.createElement('div');
    host.style.width = '200px';
    document.body.append(host);
    const wide = await render(DataTable, {
      target: host,
      props: {
        items: [{ id: '1' }],
        columns: 1,
        label: 'Records',
        header: testSnippet('<th><div style="width: 800px">Wide</div></th>'),
        row: testSnippet('<td>cell</td>')
      }
    });
    const viewport = () => wide.container.querySelector('.data-table-viewport') as HTMLElement;
    await vi.waitFor(() => expect(viewport().getAttribute('tabindex')).toBe('0'));
    expect(viewport().getAttribute('role')).toBe('region');
    expect(viewport().getAttribute('aria-label')).toBe('Records');

    host.style.width = '1200px';
    await vi.waitFor(() => expect(viewport().hasAttribute('tabindex')).toBe(false));
    host.remove();
  });
});
