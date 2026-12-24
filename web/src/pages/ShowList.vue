<script lang="ts">
import type { Show } from '../lib/types';
import { defineComponent, computed, type PropType } from 'vue';
import { linkedCount } from '../lib/library';
import { sortedBy, showSort } from '../lib/sort';
import SortTh from '../components/SortTh.vue';

export default defineComponent({
  components: { SortTh },
  props: {
    shows: { type: Array as PropType<Show[]>, required: true },
    pending: { type: Array as PropType<string[]>, required: true },
  },
  setup(props) {
    const go = (id: string) => { location.hash = '#/shows/' + id; };
    const sorted = computed(() => sortedBy(props.shows, showSort));
    return { linkedCount, go, sorted, showSort };
  },
});
</script>

<template>
  <div>
    <div class="d-flex justify-content-between align-items-center mb-3">
      <h1 class="h4 mb-0">Shows</h1>
      <a class="btn btn-primary" href="#/shows/new">New show</a>
    </div>
    <div v-if="!shows.length" class="text-body-secondary py-5 text-center">No shows</div>
    <table v-else class="table table-hover align-middle">
      <thead>
        <tr>
          <SortTh :state="showSort" col="title" label="Title" />
          <SortTh :state="showSort" col="year" label="Year" />
          <SortTh :state="showSort" col="path" label="Path" />
          <th class="text-end">Seasons</th><th class="text-end">Linked</th><th></th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="s in sorted" :key="s.id" class="clickable" @click="go(s.id)">
          <td><a class="link-body-emphasis text-decoration-none" :href="'#/shows/' + s.id" @click.stop>{{ s.title || 'Untitled show' }}</a></td>
          <td>{{ s.year }}</td>
          <td class="mono">{{ s.path }}</td>
          <td class="text-end">{{ s.seasons.length }}</td>
          <td class="text-end">{{ linkedCount(s) }}</td>
          <td class="text-end"><span v-if="pending.includes(s.id)" class="badge text-bg-warning">Not applied</span></td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
