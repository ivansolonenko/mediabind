<script lang="ts">
import type { Episode, PastedLink, Season } from '../lib/types';
import { defineComponent, ref, computed, type PropType, nextTick } from 'vue';
import AdjustModal from './AdjustModal.vue';
import PasteModal from './PasteModal.vue';

type Column = 'title' | 'link';
const COLUMNS: Column[] = ['title', 'link'];
let drag: { season: number; col: Column; i: number } | null = null;

export default defineComponent({
  components: { AdjustModal, PasteModal },
  props: {
    season: { type: Object as PropType<Season>, required: true },
    open: Boolean,
    index: { type: Number, required: true },
    error: { type: String, default: '' },
    qualities: { type: Array as PropType<string[]>, required: true },
    defaultQuality: { type: String, default: '' },
  },
  emits: ['toggle', 'remove'],
  setup(props) {
    const pasteSide = ref<Column | null>(null);
    const over = ref<string | null>(null);

    const eps = computed(() => props.season.episodes);
    // The quality an episode gets when it has none of its own.
    const inherited = computed(() => props.season.quality || props.defaultQuality);
    const hasNull = (e: Episode) => e.title === null || e.link === null;
    const active = computed(() => eps.value.filter((e) => e.enabled && !hasNull(e)).length);
    const selectable = computed(() => eps.value.filter((e) => !hasNull(e)));
    const allOn = computed(() => selectable.value.length > 0 && selectable.value.every((e) => e.enabled));
    const someOn = computed(() => selectable.value.some((e) => e.enabled));

    // success: every episode linked, secondary: none, accent: some.
    const badgeClass = computed(() => {
      if (active.value === 0) return 'text-bg-secondary';
      return active.value === eps.value.length ? 'text-bg-success' : 'text-bg-accent';
    });

    function toggleAll(on: boolean) { selectable.value.forEach((e) => { e.enabled = on; }); }

    // Full outer join of the pasted column with the other one, paired by position. Pasted titles
    // are strings; pasted links are { source, link } and may extend the season's link paths.
    function applyPaste({ lines, paths }: { lines: (string | PastedLink)[]; paths: string[] | null }) {
      const side = pasteSide.value;
      if (paths) props.season.linkPaths = paths;
      const old = eps.value.slice();
      const n = Math.max(lines.length, old.length);
      const next: Episode[] = [];
      for (let i = 0; i < n; i++) {
        const o = i < old.length ? old[i] : null;
        const p = i < lines.length ? lines[i] : null;
        const ep: Episode = { enabled: true, title: null, link: null, source: 0, quality: '' };
        if (side === 'title') {
          ep.title = p as string | null;
          if (o) { ep.link = o.link; ep.source = o.source; ep.quality = o.quality; }
        } else {
          if (p) { const f = p as PastedLink; ep.link = f.link; ep.source = f.source; }
          if (o) ep.title = o.title;
        }
        ep.enabled = !hasNull(ep) && (o ? o.enabled || hasNull(o) : true);
        next.push(ep);
      }
      props.season.episodes = next;
      pasteSide.value = null;
    }

    // Link paths: rows pick one by index, so removing a path re-indexes the rows after it.
    function addPath() { props.season.linkPaths.push(''); }
    function removePath(i: number) {
      const used = eps.value.filter((e) => e.link !== null && e.source === i).length;
      if (used && !confirm(`${used} episode${used === 1 ? ' uses' : 's use'} this link path; their links will be cleared.`)) return;
      eps.value.forEach((e) => {
        if (e.source === i) { e.link = null; e.source = 0; e.quality = ''; e.enabled = false; }
        else if (e.source > i) e.source -= 1;
      });
      props.season.linkPaths.splice(i, 1);
      trimTrailing();
    }

    // Adjacent rows with the same file (same folder and name) are one file covering several episodes.
    const sameFile = (a: Episode, b: Episode) => a.link !== null && a.link === b.link && a.source === b.source;
    const isCont = (i: number) => i > 0 && sameFile(eps.value[i], eps.value[i - 1]);
    const inGroup = (i: number) => isCont(i) || (i < eps.value.length - 1 && sameFile(eps.value[i], eps.value[i + 1]));

    function trimTrailing() {
      while (eps.value.length) {
        const last = eps.value[eps.value.length - 1];
        if (last.title !== null || last.link !== null) break;
        eps.value.pop();
      }
    }
    // A link is a file: its name, its folder and its quality move together. Titles stay put.
    type FileCell = Pick<Episode, 'link' | 'source' | 'quality'>;
    const linkPairs = (): FileCell[] => eps.value.map((r) => ({ link: r.link, source: r.source, quality: r.quality }));
    function setLinks(pairs: FileCell[]) {
      while (eps.value.length < pairs.length) eps.value.push({ enabled: false, title: null, link: null, source: 0, quality: '' });
      eps.value.forEach((r, k) => {
        const p = k < pairs.length ? pairs[k] : { link: null, source: 0, quality: '' };
        r.link = p.link;
        r.source = p.link === null ? 0 : p.source;
        r.quality = p.link === null ? '' : p.quality;
        if (hasNull(r)) r.enabled = false;
      });
      trimTrailing();
    }
    // The file in row i also covers the next episode; later links move down one row.
    function extend(i: number) {
      const pairs = linkPairs();
      pairs.splice(i + 1, 0, { ...pairs[i] });
      setLinks(pairs);
    }
    // Row i stops sharing the previous row's file; later links move up one row.
    function unextend(i: number) {
      const pairs = linkPairs();
      pairs.splice(i, 1);
      setLinks(pairs);
    }

    function onDragStart(e: DragEvent, col: Column, i: number) {
      drag = { season: props.index, col, i };
      e.dataTransfer!.effectAllowed = 'move';
      e.dataTransfer!.setData('text/plain', '');
    }
    function accepts(col: Column) { return drag !== null && drag.season === props.index && drag.col === col; }
    function onDragOver(e: DragEvent, col: Column, i: number) {
      if (!accepts(col)) return;
      e.preventDefault();
      over.value = col + ':' + i;
    }
    function onDrop(e: DragEvent, col: Column, i: number) {
      if (!accepts(col)) return;
      e.preventDefault();
      const from = drag!.i;
      drag = null; over.value = null;
      moveRow(col, from, i);
    }
    function moveRow(col: Column, from: number, to: number) {
      if (from === to || to < 0 || to >= eps.value.length) return;
      // The Link column moves as whole files (name, folder and quality).
      const move = <T,>(values: T[]) => {
        const [v] = values.splice(from, 1);
        values.splice(to, 0, v!);
        return values;
      };
      if (col === 'link') {
        const files = move(linkPairs());
        eps.value.forEach((r, k) => { Object.assign(r, files[k]); });
      } else {
        const titles = move(eps.value.map((r) => r.title));
        eps.value.forEach((r, k) => { r.title = titles[k]!; });
      }
      eps.value.forEach((r) => { if (hasNull(r)) r.enabled = false; });
    }
    const adjusting = ref<number | null>(null); // row whose Adjust dialog is open
    let opener: HTMLElement | null = null;
    function openAdjust(e: Event, i: number) {
      opener = e.currentTarget as HTMLElement;
      adjusting.value = i;
    }
    function closeAdjust() {
      adjusting.value = null;
      opener?.focus();
    }
    function saveAdjust(quality: string) {
      eps.value[adjusting.value!]!.quality = quality;
      closeAdjust();
    }
    // The up and down buttons. Focus follows what was moved, so it can be moved again.
    async function step(e: Event, col: Column, i: number, by: number) {
      const body = (e.currentTarget as HTMLElement).closest('tbody')!;
      moveRow(col, i, i + by);
      await nextTick();
      // children, not rows and cells: the test environment has neither.
      const cell = body.children[i + by]?.children[COLUMNS.indexOf(col) + 1];
      const button = cell?.querySelector<HTMLButtonElement>(`[data-by="${by}"]:not(:disabled)`)
        ?? cell?.querySelector<HTMLButtonElement>('[data-by]:not(:disabled)');
      button?.focus();
    }
    function onDragEnd() { drag = null; over.value = null; }

    return { COLUMNS, pasteSide, over, eps, inherited, hasNull, active, badgeClass, allOn, someOn, toggleAll, applyPaste,
             addPath, removePath, isCont, inGroup, extend, unextend, moveRow, step, adjusting, openAdjust, closeAdjust, saveAdjust, onDragStart, onDragOver, onDrop, onDragEnd };
  },
});
</script>

<template>
  <div class="accordion-item">
    <h2 class="accordion-header">
      <button class="accordion-button" :class="{ collapsed: !open }" type="button" :aria-expanded="open" @click="$emit('toggle')">
        <span class="me-3">Season {{ season.id }}</span>
        <span class="badge" :class="badgeClass">{{ active }} of {{ eps.length }} linked</span>
        <span v-if="error" class="badge text-bg-danger ms-2">Invalid</span>
      </button>
    </h2>
    <div v-show="open" class="accordion-collapse">
      <div class="accordion-body">
        <div class="mb-3">
          <label class="form-label">Season</label>
          <input type="number" min="0" step="1" class="form-control" :class="{ 'is-invalid': error }" v-model.number="season.id">
          <div class="invalid-feedback">{{ error }}</div>
        </div>
        <div class="mb-3">
          <label class="form-label">Quality</label>
          <select class="form-select" v-model="season.quality">
            <option value="">{{ defaultQuality ? 'Series default (' + defaultQuality + ')' : 'Series default' }}</option>
            <option v-for="q in qualities" :key="q" :value="q">{{ q }}</option>
          </select>
        </div>
        <div class="mb-3">
          <label class="form-label">Link paths</label>
          <div v-for="(p, i) in season.linkPaths" :key="i" class="input-group mb-2">
            <span v-if="season.linkPaths.length > 1" class="input-group-text">#{{ i + 1 }}</span>
            <input class="form-control mono" v-model="season.linkPaths[i]" list="dirs" spellcheck="false" :aria-label="'Link path ' + (i + 1)">
            <button type="button" class="btn btn-outline-danger" :disabled="season.linkPaths.length === 1"
                    :aria-label="'Remove link path ' + (i + 1)" @click="removePath(i)">Remove</button>
          </div>
          <button type="button" class="btn btn-sm btn-outline-secondary" @click="addPath">Add link path</button>
        </div>
        <div class="table-responsive mb-3">
          <table class="table table-sm table-hover grid mb-0">
            <thead>
              <tr>
                <th style="width:5rem">
                  <input type="checkbox" class="form-check-input" aria-label="Enable all episodes"
                         :checked="allOn" :indeterminate.prop="someOn && !allOn"
                         @change="toggleAll(($event.target as HTMLInputElement).checked)">
                </th>
                <th>Title <button class="btn btn-sm btn-outline-secondary ms-2" @click="pasteSide = 'title'">Paste</button></th>
                <th>Link <button class="btn btn-sm btn-outline-secondary ms-2" @click="pasteSide = 'link'">Paste</button></th>
                <th>Adjust</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!eps.length"><td colspan="4" class="text-body-secondary py-3">No episodes</td></tr>
              <tr v-for="(r, i) in eps" :key="i" :class="{ 'row-off': !r.enabled }">
                <td>
                  <input type="checkbox" class="form-check-input" v-model="r.enabled" :disabled="hasNull(r)" aria-label="Enable episode">
                  <span class="text-body-secondary small ms-2">{{ i + 1 }}</span>
                </td>
                <td v-for="col in COLUMNS" :key="col" class="cell" :class="{ over: over === col + ':' + i, grouped: col === 'link' && inGroup(i) }"
                    draggable="true"
                    @dragstart="onDragStart($event, col, i)" @dragover="onDragOver($event, col, i)"
                    @dragleave="over = null" @drop="onDrop($event, col, i)" @dragend="onDragEnd">
                  <span class="grip" aria-hidden="true">&#8942;&#8942;</span>
                  <em v-if="col === 'link' && isCont(i)" class="text-body-secondary" :title="r.link ?? undefined">same file</em>
                  <span v-else-if="r[col] !== null" :class="{ mono: col === 'link' }">{{ r[col] }}</span>
                  <em v-else class="text-body-secondary">null</em>
                  <span v-if="col === 'link' && r.link !== null && !isCont(i) && season.linkPaths.length > 1"
                        class="badge bg-secondary-subtle text-secondary-emphasis ms-2" :title="season.linkPaths[r.source]">#{{ r.source + 1 }}</span>
                  <span class="cell-actions ms-2">
                    <button type="button" class="btn btn-sm btn-link p-0 text-decoration-none" data-by="-1" title="Move up" :disabled="i === 0"
                            :aria-label="'Move ' + (col === 'link' ? 'file' : 'title') + ' of episode ' + (i + 1) + ' up'" @click.stop="step($event, col, i, -1)">&uarr;</button>
                    <button type="button" class="btn btn-sm btn-link p-0 ms-1 text-decoration-none" data-by="1" title="Move down" :disabled="i === eps.length - 1"
                            :aria-label="'Move ' + (col === 'link' ? 'file' : 'title') + ' of episode ' + (i + 1) + ' down'" @click.stop="step($event, col, i, 1)">&darr;</button>
                    <template v-if="col === 'link' && r.link !== null">
                      <button type="button" class="btn btn-sm btn-link p-0 ms-1 text-decoration-none" title="This file also covers the next episode"
                              aria-label="Extend to next episode" @click.stop="extend(i)">+</button>
                      <button v-if="isCont(i)" type="button" class="btn btn-sm btn-link p-0 ms-1 text-decoration-none" title="Remove from this file"
                              aria-label="Remove from this file" @click.stop="unextend(i)">&minus;</button>
                    </template>
                  </span>
                </td>
                <td>
                  <button type="button" class="btn btn-sm" :class="r.quality ? 'btn-secondary' : 'btn-outline-secondary'"
                          :disabled="r.link === null || isCont(i)" :title="r.quality || undefined"
                          :aria-label="'Adjust episode ' + (i + 1)" @click="openAdjust($event, i)">Adjust</button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <button class="btn btn-sm btn-outline-danger" @click="$emit('remove')">Remove season</button>
      </div>
    </div>
    <AdjustModal v-if="adjusting !== null" :episode="adjusting + 1" :quality="eps[adjusting]!.quality"
                 :qualities="qualities" :inherited="inherited" @close="closeAdjust" @save="saveAdjust" />
    <PasteModal v-if="pasteSide" :side="pasteSide" :paths="season.linkPaths"
                @close="pasteSide = null" @parse="applyPaste" />
  </div>
</template>
