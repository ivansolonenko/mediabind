<script lang="ts">
import type { Meta, Show } from '../lib/types';
import { defineComponent, ref, computed, type PropType } from 'vue';
import { newSeason } from '../lib/library';
import SeasonPanel from '../components/SeasonPanel.vue';
import ExternalId from '../components/ExternalId.vue';

export default defineComponent({
  components: { SeasonPanel, ExternalId },
  props: {
    show: { type: Object as PropType<Show>, required: true },
    isNew: Boolean,
    meta: { type: Object as PropType<Meta>, required: true },
  },
  emits: ['delete'],
  setup(props, { emit }) {
    // Open state is tracked by position so it survives re-saves.
    const openIdx = ref(new Set(props.show.seasons.length === 1 ? [0] : []));
    function toggle(i: number) {
      const s = new Set(openIdx.value);
      s.has(i) ? s.delete(i) : s.add(i);
      openIdx.value = s;
    }
    const allOpen = computed(() => props.show.seasons.length > 0 &&
      props.show.seasons.every((_, i) => openIdx.value.has(i)));
    function toggleAll() {
      openIdx.value = allOpen.value ? new Set() : new Set(props.show.seasons.map((_, i) => i));
    }
    function addSeason() {
      const ids = props.show.seasons.map((s) => Number(s.id)).filter(Number.isInteger);
      const next = ids.length ? Math.max(...ids) + 1 : 1;
      props.show.seasons.push(newSeason(next));
      const s = new Set(openIdx.value);
      s.add(props.show.seasons.length - 1);
      openIdx.value = s;
    }
    function removeSeason(i: number) {
      const s = props.show.seasons[i]!;
      if (s.episodes.length && !confirm(`Remove season ${s.id} and its ${s.episodes.length} episodes?`)) return;
      props.show.seasons.splice(i, 1);
      openIdx.value = new Set([...openIdx.value].filter((k) => k !== i).map((k) => (k > i ? k - 1 : k)));
    }
    function del() {
      if (confirm(`Delete "${props.show.title || 'Untitled show'}"? Its symlinks are dropped when you apply.`)) emit('delete');
    }

    // Season numbers must be unique whole numbers >= 0.
    const seasonErrors = computed(() => {
      const counts: Record<number, number> = {};
      props.show.seasons.forEach((s) => { counts[s.id] = (counts[s.id] || 0) + 1; });
      return props.show.seasons.map((s) => {
        if (!Number.isInteger(s.id) || s.id < 0) return 'Enter a whole number, 0 or greater';
        return counts[s.id]! > 1 ? 'Season number must be unique' : '';
      });
    });
    return { openIdx, allOpen, toggleAll, toggle, addSeason, removeSeason, del, seasonErrors };
  },
});
</script>

<template>
  <div>
    <a href="#/shows" class="btn btn-link px-0 mb-2">&larr; All shows</a>
    <h1 class="h4 mb-3">{{ isNew ? 'New show' : 'Edit show' }}</h1>
    <div class="row g-3 mb-4">
      <div class="col-md-6">
        <label class="form-label" for="title">Title *</label>
        <input id="title" class="form-control" v-model="show.title" autofocus>
      </div>
      <div class="col-md-3">
        <label class="form-label" for="year">Year *</label>
        <input id="year" type="number" min="1800" max="2200" step="1" class="form-control" v-model.number="show.year">
      </div>
      <div class="col-md-3">
        <label class="form-label" for="quality">Quality *</label>
        <select id="quality" class="form-select" v-model="show.quality">
          <option value="" disabled>Select</option>
          <option v-for="q in meta.qualities" :key="q" :value="q">{{ q }}</option>
        </select>
      </div>
      <div class="col-12">
        <label class="form-label" for="path">Path *</label>
        <input id="path" class="form-control mono" v-model="show.path" list="dirs" spellcheck="false">
      </div>
      <div class="col-12">
        <ExternalId :ids="show.seriesId" :prefixes="meta.idPrefixes.show" label="Series id" input-id="seriesId" />
      </div>
    </div>
    <div v-if="show.seasons.length" class="d-flex justify-content-end mb-2">
      <button class="btn btn-sm btn-outline-secondary" @click="toggleAll">{{ allOpen ? 'Collapse all' : 'Expand all' }}</button>
    </div>
    <div class="accordion mb-3">
      <SeasonPanel v-for="(s, i) in show.seasons" :key="i" :index="i" :season="s" :open="openIdx.has(i)" :error="seasonErrors[i]"
                   :qualities="meta.qualities" :default-quality="show.quality"
                   @toggle="toggle(i)" @remove="removeSeason(i)" />
    </div>
    <div class="d-flex justify-content-between mb-5">
      <button class="btn btn-outline-primary" @click="addSeason">Add season</button>
      <button class="btn btn-danger" @click="del">Delete show</button>
    </div>
  </div>
</template>
