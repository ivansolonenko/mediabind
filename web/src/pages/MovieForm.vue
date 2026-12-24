<script lang="ts">
import type { Meta, Movie } from '../lib/types';
import { defineComponent, ref, computed, type PropType } from 'vue';
import { movieStatus } from '../lib/library';
import ExternalId from '../components/ExternalId.vue';

export default defineComponent({
  components: { ExternalId },
  props: {
    movie: { type: Object as PropType<Movie>, required: true },
    isNew: Boolean,
    meta: { type: Object as PropType<Meta>, required: true },
  },
  emits: ['delete'],
  setup(props, { emit }) {
    const open = ref(true);
    const status = computed(() => movieStatus(props.movie));
    function del() {
      if (confirm(`Delete "${props.movie.title || 'Untitled movie'}"? Its symlink is dropped when you apply.`)) emit('delete');
    }
    return { open, status, del };
  },
});
</script>

<template>
  <div>
    <a href="#/movies" class="btn btn-link px-0 mb-2">&larr; All movies</a>
    <h1 class="h4 mb-3">{{ isNew ? 'New movie' : 'Edit movie' }}</h1>
    <div class="row g-3 mb-4">
      <div class="col-md-6">
        <label class="form-label" for="title">Title *</label>
        <input id="title" class="form-control" v-model="movie.title" autofocus>
      </div>
      <div class="col-md-3">
        <label class="form-label" for="year">Year *</label>
        <input id="year" type="number" min="1800" max="2200" step="1" class="form-control" v-model.number="movie.year">
      </div>
      <div class="col-md-3">
        <label class="form-label" for="quality">Quality *</label>
        <select id="quality" class="form-select" v-model="movie.quality">
          <option value="" disabled>Select</option>
          <option v-for="q in meta.qualities" :key="q" :value="q">{{ q }}</option>
        </select>
      </div>
      <div class="col-12">
        <label class="form-label" for="path">Path *</label>
        <input id="path" class="form-control mono" v-model="movie.path" list="dirs" spellcheck="false">
      </div>
      <div class="col-12">
        <ExternalId :ids="movie.movieId" :prefixes="meta.idPrefixes.movie" label="Movie id" input-id="movieId" />
      </div>
    </div>
    <div class="accordion mb-4">
      <div class="accordion-item">
        <h2 class="accordion-header">
          <button class="accordion-button" :class="{ collapsed: !open }" type="button" :aria-expanded="open" @click="open = !open">
            <span class="me-3">Link</span>
            <span class="badge" :class="status.cls">{{ status.label }}</span>
          </button>
        </h2>
        <div v-show="open" class="accordion-collapse">
          <div class="accordion-body">
            <div class="mb-3">
              <label class="form-label" for="movieLink">Link path</label>
              <input id="movieLink" class="form-control mono" v-model="movie.link" spellcheck="false">
            </div>
            <div class="form-check">
              <input id="movieEnabled" class="form-check-input" type="checkbox" v-model="movie.enabled">
              <label class="form-check-label" for="movieEnabled">Enabled</label>
            </div>
          </div>
        </div>
      </div>
    </div>
    <div class="d-flex justify-content-end mb-5">
      <button class="btn btn-danger" @click="del">Delete movie</button>
    </div>
  </div>
</template>
