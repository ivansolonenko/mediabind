<script lang="ts">
import { defineComponent } from 'vue';
// After Bootstrap's "Features with title" (examples/features): the title and a welcome text on the
// left, and the features, each with an icon, a title and a text, on the right.
export default defineComponent({
  props: {
    movieCount: { type: Number, required: true },
    showCount: { type: Number, required: true },
  },
});
</script>

<template>
  <div class="row row-cols-1 row-cols-lg-2 align-items-lg-center g-5 py-4">
    <div class="col d-flex flex-column align-items-start gap-2">
      <h1 class="display-6 fw-bold text-body-emphasis">Welcome to MediaBind</h1>
      <p class="fs-5 text-body-secondary">
        Bind your movies and shows into a tidy library with relative symlinks, using names you control.
      </p>
    </div>
    <div class="col">
      <div class="row row-cols-1 row-cols-sm-2 g-4">
        <div class="col d-flex flex-column gap-2">
          <div class="feature-icon d-inline-flex align-items-center justify-content-center text-bg-accent bg-gradient fs-4 rounded-3">
            <span class="bi-icon icon-film" aria-hidden="true"></span>
          </div>
          <h2 class="h4 fw-semibold mb-0 text-body-emphasis">Movies</h2>
          <p class="text-body-secondary">Total count of movies: {{ movieCount }}</p>
        </div>
        <div class="col d-flex flex-column gap-2">
          <div class="feature-icon d-inline-flex align-items-center justify-content-center text-bg-accent bg-gradient fs-4 rounded-3">
            <span class="bi-icon icon-tv" aria-hidden="true"></span>
          </div>
          <h2 class="h4 fw-semibold mb-0 text-body-emphasis">Shows</h2>
          <p class="text-body-secondary">Total count of shows: {{ showCount }}</p>
        </div>
      </div>
    </div>
  </div>
</template>
