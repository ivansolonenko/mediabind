<script lang="ts">
import { isDemo } from '../lib/demo';
import { defineComponent, reactive } from 'vue';
import { post, messageOf } from '../lib/api';
import { checkUsername, checkPassword } from '../lib/credentials';

// These save on their own and are not part of the Reset / Apply working copy.
export default defineComponent({
  props: { username: { type: String, required: true } },
  emits: ['username', 'signout'],
  setup(props, { emit }) {
    const nameForm = reactive({ username: '', currentPassword: '', busy: false, error: '', done: '' });
    const passwordForm = reactive({ currentPassword: '', password: '', confirm: '', busy: false, error: '', done: '' });

    async function changeUsername() {
      nameForm.error = ''; nameForm.done = '';
      const problem = checkUsername(nameForm.username);
      if (problem) { nameForm.error = problem; return; }
      if (!nameForm.currentPassword) { nameForm.error = 'Enter your current password.'; return; }
      nameForm.busy = true;
      try {
        const res = await post<{ username: string }>('/api/auth/username', { username: nameForm.username, currentPassword: nameForm.currentPassword });
        emit('username', res.username);
        nameForm.done = 'Username changed.';
        nameForm.username = '';
      } catch (e) {
        nameForm.error = messageOf(e);
      } finally {
        nameForm.currentPassword = '';
        nameForm.busy = false;
      }
    }

    async function changePassword() {
      passwordForm.error = ''; passwordForm.done = '';
      if (!passwordForm.currentPassword) { passwordForm.error = 'Enter your current password.'; return; }
      const problem = checkPassword(passwordForm.password, props.username);
      if (problem) { passwordForm.error = problem; return; }
      if (passwordForm.password !== passwordForm.confirm) { passwordForm.error = 'The passwords do not match.'; return; }
      passwordForm.busy = true;
      try {
        await post('/api/auth/password', { currentPassword: passwordForm.currentPassword, newPassword: passwordForm.password });
        passwordForm.done = 'Password changed. Every other session was signed out.';
      } catch (e) {
        passwordForm.error = messageOf(e);
      } finally {
        passwordForm.currentPassword = ''; passwordForm.password = ''; passwordForm.confirm = '';
        passwordForm.busy = false;
      }
    }
    return { demo: isDemo(), nameForm, passwordForm, changeUsername, changePassword };
  },
});
</script>

<template>
  <div>
    <h2 class="h4 mb-4">Security</h2>

    <section class="mb-5">
      <h3 class="h5 mb-3">Account</h3>
      <p>Signed in as <strong>{{ username }}</strong>.</p>
      <button type="button" class="btn btn-outline-secondary" @click="$emit('signout')">Sign out</button>
    </section>

    <section class="mb-5">
      <h3 class="h5 mb-3">Username</h3>
      <form @submit.prevent="changeUsername" novalidate style="max-width:26rem">
        <fieldset :disabled="demo">
        <div class="mb-3">
          <label class="form-label" for="new-username">New username</label>
          <input id="new-username" class="form-control" v-model="nameForm.username" autocomplete="username"
                 autocapitalize="none" spellcheck="false">
        </div>
        <div class="mb-3">
          <label class="form-label" for="name-current">Current password</label>
          <input id="name-current" type="password" class="form-control" v-model="nameForm.currentPassword" autocomplete="current-password">
        </div>
        <div v-if="nameForm.error" class="alert alert-danger py-2" role="alert">{{ nameForm.error }}</div>
        <div v-if="nameForm.done" class="alert alert-success py-2" role="status">{{ nameForm.done }}</div>
        <button type="submit" class="btn btn-primary" :disabled="nameForm.busy">Change username</button>
        </fieldset>
      </form>
    </section>

    <section>
      <h3 class="h5 mb-3">Password</h3>
      <form @submit.prevent="changePassword" novalidate style="max-width:26rem">
        <fieldset :disabled="demo">
        <input type="text" class="visually-hidden" tabindex="-1" aria-hidden="true" autocomplete="username" :value="username" readonly>
        <div class="mb-3">
          <label class="form-label" for="pw-current">Current password</label>
          <input id="pw-current" type="password" class="form-control" v-model="passwordForm.currentPassword" autocomplete="current-password">
        </div>
        <div class="mb-3">
          <label class="form-label" for="pw-new">New password</label>
          <input id="pw-new" type="password" class="form-control" v-model="passwordForm.password" autocomplete="new-password">
        </div>
        <div class="mb-3">
          <label class="form-label" for="pw-confirm">Confirm new password</label>
          <input id="pw-confirm" type="password" class="form-control" v-model="passwordForm.confirm" autocomplete="new-password">
        </div>
        <div v-if="passwordForm.error" class="alert alert-danger py-2" role="alert">{{ passwordForm.error }}</div>
        <div v-if="passwordForm.done" class="alert alert-success py-2" role="status">{{ passwordForm.done }}</div>
        <button type="submit" class="btn btn-primary" :disabled="passwordForm.busy">Change password</button>
        </fieldset>
      </form>
    </section>
  </div>
</template>
