<script lang="ts">
import type { PreviewPart } from '../lib/types';
import { defineComponent, type PropType } from 'vue';
// One resolved name: the value (or the error), its size against the filesystem's name limit,
// and a note when titles had to be shortened to fit.
export default defineComponent({
  props: { part: { type: Object as PropType<PreviewPart>, default: undefined } },
});
</script>

<template>
  <div v-if="part" class="d-flex justify-content-between align-items-baseline gap-3 small mt-1">
    <span v-if="part.error" class="text-danger">{{ part.error }}</span>
    <template v-else>
      <span class="text-body-secondary mono text-break">{{ part.value }}</span>
      <span class="ms-auto text-nowrap">
        <span :class="part.bytes > part.limit ? 'text-danger' : 'text-body-secondary'">{{ part.bytes }} / {{ part.limit }} bytes</span>
        <span v-if="part.shortened" class="badge text-bg-warning ms-2">shortened</span>
      </span>
    </template>
  </div>
</template>
