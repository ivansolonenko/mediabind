<script lang="ts">
import type { SortKey, SortState } from '../lib/sort';
import { defineComponent, computed, type PropType } from 'vue';

// Sortable table header; state is { key, dir } shared by the whole table.
export default defineComponent({
  props: {
    state: { type: Object as PropType<SortState>, required: true },
    col: { type: String as PropType<SortKey>, required: true },
    label: { type: String, required: true },
  },
  setup(props) {
    const arrow = computed(() => (props.state.key === props.col ? (props.state.dir === 1 ? '\u25B2' : '\u25BC') : ''));
    const aria = computed(() => (props.state.key === props.col ? (props.state.dir === 1 ? 'ascending' : 'descending') : 'none'));
    function toggle() {
      if (props.state.key === props.col) props.state.dir = -props.state.dir;
      else { props.state.key = props.col; props.state.dir = 1; }
    }
    return { arrow, aria, toggle };
  },
});
</script>

<template>
  <th class="sortable" role="button" tabindex="0" :aria-sort="aria" @click="toggle" @keydown.enter="toggle">
    {{ label }} <span class="sort-arrow">{{ arrow }}</span>
  </th>
</template>
