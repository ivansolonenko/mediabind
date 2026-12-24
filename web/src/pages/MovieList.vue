<script lang="ts">
import type { Movie } from '../lib/types';
import { defineComponent, computed, type PropType } from 'vue';
import { movieStatus } from '../lib/library';
import { sortedBy, movieSort } from '../lib/sort';
import SortTh from '../components/SortTh.vue';

export default defineComponent({
  components: { SortTh },
  props: {
    movies: { type: Array as PropType<Movie[]>, required: true },
    pending: { type: Array as PropType<string[]>, required: true },
  },
  setup(props) {
    const go = (id: string) => { location.hash = '#/movies/' + id; };
    const sorted = computed(() => sortedBy(props.movies, movieSort));
    return { go, sorted, movieSort, movieStatus };
  },
});
</script>

<template>
  <div>
    <div class="d-flex justify-content-between align-items-center mb-3">
      <h1 class="h4 mb-0">Movies</h1>
      <a class="btn btn-primary" href="#/movies/new">New movie</a>
    </div>
    <div v-if="!movies.length" class="text-body-secondary py-5 text-center">No movies</div>
    <table v-else class="table table-hover align-middle">
      <thead>
        <tr>
          <SortTh :state="movieSort" col="title" label="Title" />
          <SortTh :state="movieSort" col="year" label="Year" />
          <SortTh :state="movieSort" col="path" label="Path" />
          <th>Linked</th><th></th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="m in sorted" :key="m.id" class="clickable" @click="go(m.id)">
          <td><a class="link-body-emphasis text-decoration-none" :href="'#/movies/' + m.id" @click.stop>{{ m.title || 'Untitled movie' }}</a></td>
          <td>{{ m.year }}</td>
          <td class="mono">{{ m.path }}</td>
          <td><span class="badge" :class="movieStatus(m).cls">{{ movieStatus(m).label }}</span></td>
          <td class="text-end"><span v-if="pending.includes(m.id)" class="badge text-bg-warning">Not applied</span></td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
