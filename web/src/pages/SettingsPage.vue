<script lang="ts">
import type { Formats, Sample } from '../lib/types';
import { defineComponent, type PropType } from 'vue';
import NamingSettings from './NamingSettings.vue';
import SecuritySettings from './SecuritySettings.vue';

export default defineComponent({
  components: { NamingSettings, SecuritySettings },
  props: {
    section: { type: String, default: 'naming' },
    formats: { type: Object as PropType<Formats>, required: true },
    sample: { type: Function as PropType<() => Sample>, required: true },
    username: { type: String, required: true },
  },
  emits: ['username', 'signout'],
});
</script>

<template>
  <div>
    <h1 class="h4 mb-3">Settings</h1>
    <nav class="nav nav-pills mb-4" aria-label="Settings sections">
      <a class="nav-link" :class="{ active: section === 'naming' }" :aria-current="section === 'naming' ? 'page' : undefined"
         href="#/settings/naming">Naming</a>
      <a class="nav-link" :class="{ active: section === 'security' }" :aria-current="section === 'security' ? 'page' : undefined"
         href="#/settings/security">Security</a>
    </nav>
    <NamingSettings v-if="section === 'naming'" :formats="formats" :sample="sample" />
    <SecuritySettings v-else :username="username" @username="$emit('username', $event)" @signout="$emit('signout')" />
  </div>
</template>
