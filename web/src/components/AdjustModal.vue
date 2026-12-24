<script lang="ts">
import { defineComponent, ref, onMounted, type PropType } from 'vue';

// Settings of one episode's file. Nothing changes until OK.
export default defineComponent({
  props: {
    episode: { type: Number, required: true },
    quality: { type: String, required: true },
    qualities: { type: Array as PropType<string[]>, required: true },
    inherited: { type: String, default: '' },
  },
  emits: ['close', 'save'],
  setup(props) {
    const draft = ref(props.quality);
    // Focus goes to the dialog, so that Escape works. Not to the dropdown: iOS would open it at once.
    const dialog = ref<HTMLElement | null>(null);
    onMounted(() => dialog.value && dialog.value.focus());
    return { draft, dialog };
  },
});
</script>

<template>
  <div>
    <div class="modal-backdrop fade show"></div>
    <div ref="dialog" class="modal d-block" tabindex="-1" role="dialog" aria-modal="true" @mousedown.self="$emit('close')" @keydown.esc="$emit('close')">
      <div class="modal-dialog">
        <div class="modal-content">
          <div class="modal-header">
            <h5 class="modal-title">Adjust episode {{ episode }}</h5>
            <button type="button" class="btn-close" aria-label="Close" @click="$emit('close')"></button>
          </div>
          <div class="modal-body">
            <label class="form-label" for="adjust-quality">Quality</label>
            <select id="adjust-quality" class="form-select" v-model="draft">
              <option value="">{{ inherited ? 'Default (' + inherited + ')' : 'Default' }}</option>
              <option v-for="q in qualities" :key="q" :value="q">{{ q }}</option>
            </select>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn btn-secondary" @click="$emit('close')">Cancel</button>
            <button type="button" class="btn btn-primary" @click="$emit('save', draft)">OK</button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
