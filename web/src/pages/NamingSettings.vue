<script lang="ts">
import type { Formats, PreviewPart, Sample } from '../lib/types';
import { defineComponent, ref, watch, onMounted, onBeforeUnmount, type PropType } from 'vue';
import { post } from '../lib/api';
import FormatPreview from '../components/FormatPreview.vue';

const MOVIE_FIELDS: { key: keyof Formats['movie']; label: string }[] = [
  { key: 'folder', label: 'Movie folder' },
  { key: 'file', label: 'Movie file' },
];
const SHOW_FIELDS: { key: 'folder' | 'season' | 'singleEpisode'; label: string }[] = [
  { key: 'folder', label: 'Show folder' },
  { key: 'season', label: 'Season folder' },
  { key: 'singleEpisode', label: 'Single episode file' },
];


// The name formats. They edit the working copy directly, like everything else on the
// other pages: the navbar shows "Unsaved changes", and Reset and Apply cover them.
export default defineComponent({
  components: { FormatPreview },
  props: {
    formats: { type: Object as PropType<Formats>, required: true },
    sample: { type: Function as PropType<() => Sample>, required: true },
  },
  setup(props) {
    type Preview = Partial<Record<'movie' | 'show', Record<string, PreviewPart>>>;
    const preview = ref<Preview>({});
    let timer: ReturnType<typeof setTimeout> | undefined;
    let seq = 0;

    async function refresh() {
      const mine = ++seq;
      let res: Preview = {};
      try { res = await post<Preview>('/api/preview', { formats: props.formats, ...props.sample() }); } catch { /* ignore */ }
      if (mine === seq) preview.value = res;
    }
    watch(() => props.formats, () => { clearTimeout(timer); timer = setTimeout(refresh, 250); }, { deep: true });
    onMounted(refresh);
    onBeforeUnmount(() => clearTimeout(timer));

    const pv = (group: 'movie' | 'show', key: string) => preview.value[group]?.[key];
    return { pv, MOVIE_FIELDS, SHOW_FIELDS };
  },
});
</script>

<template>
  <div>
    <h2 class="h4 mb-4">Naming</h2>

    <section class="mb-5">
      <h3 class="h5 mb-3">Movies</h3>
      <div v-for="f in MOVIE_FIELDS" :key="f.key" class="mb-3">
        <label class="form-label" :for="'movie-' + f.key">{{ f.label }}</label>
        <input :id="'movie-' + f.key" class="form-control mono" v-model="formats.movie[f.key]" spellcheck="false">
        <FormatPreview :part="pv('movie', f.key)" />
      </div>
    </section>

    <section>
      <h3 class="h5 mb-3">Shows</h3>
      <div v-for="f in SHOW_FIELDS" :key="f.key" class="mb-3">
        <label class="form-label" :for="'show-' + f.key">{{ f.label }}</label>
        <input :id="'show-' + f.key" class="form-control mono" v-model="formats.show[f.key]" spellcheck="false">
        <FormatPreview :part="pv('show', f.key)" />
      </div>
      <div class="mb-3">
        <label class="form-label" for="show-multi">Multi-episode part</label>
        <input id="show-multi" class="form-control mono" v-model="formats.show.multiEpisode.part" spellcheck="false">
        <div class="form-check mt-2">
          <input id="multiRange" class="form-check-input" type="checkbox" v-model="formats.show.multiEpisode.range">
          <label class="form-check-label" for="multiRange">Range only</label>
        </div>
        <FormatPreview :part="pv('show', 'multiEpisode')" />
      </div>
    </section>
  </div>
</template>
