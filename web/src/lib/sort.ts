import { reactive } from 'vue';

export type SortKey = 'title' | 'year' | 'path';
export interface SortState { key: SortKey; dir: number }
type Sortable = Record<SortKey, string | number>;

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });

export function sortedBy<T extends Sortable>(items: T[], { key, dir }: SortState): T[] {
  const cmp = (a: T, b: T) => key === 'year'
    ? (Number(a.year) || 0) - (Number(b.year) || 0)
    : collator.compare(String(a[key] || ''), String(b[key] || ''));
  return [...items].sort((a, b) => cmp(a, b) * dir || collator.compare(String(a.title), String(b.title)));
}

// The lists keep their sort order while you move around.
export const showSort = reactive<SortState>({ key: 'title', dir: 1 });
export const movieSort = reactive<SortState>({ key: 'title', dir: 1 });
