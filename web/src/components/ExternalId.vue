<script lang="ts">
import type { ExternalIdPair } from '../lib/types';
import { defineComponent, ref, computed, watch, type PropType } from 'vue';

// An optional [prefix, id] pair: a prefix dropdown (or a custom prefix) and the id.
export default defineComponent({
  props: {
    ids: { type: Array as unknown as PropType<ExternalIdPair>, required: true },
    prefixes: { type: Array as PropType<string[]>, required: true },
    label: { type: String, required: true },
    inputId: { type: String, required: true },
  },
  setup(props) {
    const forced = ref(false);
    watch(() => props.ids, () => { forced.value = false; });
    // "Custom" is selected for any prefix that is not in the list, an empty one included.
    const custom = computed(() => forced.value || !props.prefixes.includes(props.ids[0]));
    const choice = computed({
      get: () => (custom.value ? '__custom' : props.ids[0]),
      set: (v: string) => {
        if (v === '__custom') { forced.value = true; props.ids[0] = ''; }
        else { forced.value = false; props.ids[0] = v; }
      },
    });
    return { custom, choice };
  },
});
</script>

<template>
  <div>
    <label class="form-label" :for="inputId">{{ label }}</label>
    <div class="input-group">
      <select class="form-select flex-grow-0" style="width:auto" v-model="choice" :aria-label="label + ' prefix'">
        <option v-for="p in prefixes" :key="p" :value="p">{{ p }}</option>
        <option value="__custom">Custom</option>
      </select>
      <input v-if="custom" class="form-control mono flex-grow-0" style="width:12rem" v-model="ids[0]"
             aria-label="Custom prefix" placeholder="Prefix" spellcheck="false">
      <input :id="inputId" class="form-control mono" v-model="ids[1]" spellcheck="false">
    </div>
  </div>
</template>
