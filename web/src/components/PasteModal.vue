<script lang="ts">
import type { PastedLink } from '../lib/types';
import { defineComponent, ref, computed, onMounted, type PropType } from 'vue';
import { normPath } from '../lib/library';
import { api, messageOf } from '../lib/api';

export default defineComponent({
  // For the link side, `paths` are the season's link paths; the parsed result carries the
  // (possibly extended) list back, so pasting full paths can add folders to the season.
  props: {
    side: { type: String as PropType<'title' | 'link'>, required: true },
    paths: { type: Array as PropType<string[]>, required: true },
  },
  emits: ['parse', 'close'],
  setup(props, { emit }) {
    const text = ref('');
    const error = ref('');
    const notice = ref('');
    const ta = ref<HTMLTextAreaElement | null>(null);
    onMounted(() => ta.value && ta.value.focus());

    const known = computed(() => props.paths.map(normPath));
    const configured = computed(() => known.value.filter(Boolean));
    const rawLines = () => text.value.split(/\r?\n/).map((l) => l.trim()).filter((l) => l.length > 0);
    // "folder/name" gives the folder; a bare name has none.
    const splitLine = (l: string) => {
      const cut = l.lastIndexOf('/');
      return { dir: cut > 0 ? normPath(l.slice(0, cut)) : '', name: l.slice(cut + 1).trim() };
    };
    const empty = computed(() => rawLines().length === 0); // parsing nothing would clear the column
    const listings = () => Promise.all(configured.value.map((p) => api<{ files: string[] }>('/api/ls?path=' + encodeURIComponent(p))));

    // Folders named in the text that the season does not have yet.
    const newDirs = computed(() => {
      if (props.side !== 'link') return [];
      const out: string[] = [];
      for (const l of rawLines()) {
        const { dir } = splitLine(l);
        if (dir && !known.value.includes(dir) && !out.includes(dir)) out.push(dir);
      }
      return out;
    });

    // Lists the files of every link path, in path order. With several paths each line is a full
    // path, so the folder is unambiguous.
    async function load() {
      error.value = ''; notice.value = '';
      try {
        const lists = await listings();
        if (configured.value.length === 1) { text.value = lists[0].files.join('\n'); return; }
        text.value = lists.flatMap((r, i) => r.files.map((f) => configured.value[i] + '/' + f)).join('\n');
        const seen = new Map<string, number>();
        lists.forEach((r) => r.files.forEach((f) => seen.set(f, (seen.get(f) || 0) + 1)));
        const dup = [...seen.values()].filter((c) => c > 1).length;
        if (dup) notice.value = `${dup} file name${dup === 1 ? ' exists' : 's exist'} in more than one folder`;
      } catch (e) { error.value = messageOf(e); }
    }

    async function submitLink() {
      error.value = '';
      const paths = props.paths.slice();
      const norm = known.value.slice();
      const resolveDir = (dir: string) => {
        let idx = norm.indexOf(dir);
        if (idx >= 0) return idx;
        idx = norm.indexOf(''); // reuse an empty slot before adding a new one
        if (idx >= 0) { paths[idx] = dir; norm[idx] = dir; return idx; }
        paths.push(dir); norm.push(dir);
        return paths.length - 1;
      };
      const lines = rawLines();
      if (lines.some((l) => l.startsWith('/'))) {
        error.value = 'Paths must be relative to the media folder.';
        return;
      }
      // Bare names need a lookup only when there is more than one folder to choose from.
      let lists: { files: string[] }[] | null = null;
      if (configured.value.length > 1 && lines.some((l) => !splitLine(l).dir)) {
        try { lists = await listings(); } catch (e) { error.value = messageOf(e); return; }
      }
      const entries: PastedLink[] = [];
      for (const l of lines) {
        const { dir, name } = splitLine(l);
        if (!name) continue;
        let source = 0;
        if (dir) source = resolveDir(dir);
        else if (configured.value.length === 1) source = norm.indexOf(configured.value[0]);
        else if (lists) {
          const k = lists.findIndex((r) => r.files.includes(name));
          if (k >= 0) source = norm.indexOf(configured.value[k]);
        }
        entries.push({ source, link: name });
      }
      emit('parse', { lines: entries, paths });
    }
    function submit() {
      if (empty.value) return;
      if (props.side === 'link') { submitLink(); return; }
      emit('parse', { lines: rawLines(), paths: null });
    }
    return { text, error, notice, ta, configured, newDirs, empty, load, submit };
  },
});
</script>

<template>
  <div>
    <div class="modal-backdrop fade show"></div>
    <div class="modal d-block" tabindex="-1" @mousedown.self="$emit('close')" @keydown.esc="$emit('close')">
      <div class="modal-dialog modal-lg modal-dialog-scrollable">
        <div class="modal-content">
          <div class="modal-header">
            <h5 class="modal-title">Paste {{ side }} column</h5>
            <button type="button" class="btn-close" aria-label="Close" @click="$emit('close')"></button>
          </div>
          <div class="modal-body">
            <textarea ref="ta" v-model="text" class="form-control mono" rows="14" spellcheck="false"></textarea>
            <div v-if="error" class="text-danger small mt-2">{{ error }}</div>
            <div v-if="notice" class="text-warning-emphasis small mt-2">{{ notice }}</div>
            <div v-if="newDirs.length" class="text-body-secondary small mt-2">
              Adds {{ newDirs.length }} link path{{ newDirs.length === 1 ? '' : 's' }}: {{ newDirs.join(', ') }}
            </div>
          </div>
          <div class="modal-footer">
            <button v-if="side === 'link'" class="btn btn-outline-secondary me-auto" :disabled="!configured.length" @click="load">Load from link paths</button>
            <button class="btn btn-secondary" @click="$emit('close')">Cancel</button>
            <button class="btn btn-primary" :disabled="empty" @click="submit">Parse</button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
