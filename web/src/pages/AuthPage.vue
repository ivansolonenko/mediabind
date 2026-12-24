<script lang="ts">
import { defineComponent, ref, computed, type PropType } from 'vue';
import { post, messageOf } from '../lib/api';
import { checkUsername, checkPassword } from '../lib/credentials';

// Laid out like Bootstrap's sign-in example: one centred column of floating-label fields.
export default defineComponent({
  // 'setup' (first run: create the account) or 'login'
  props: { mode: { type: String as PropType<'setup' | 'login'>, required: true } },
  emits: ['authenticated'],
  setup(props, { emit }) {
    const username = ref('');
    const password = ref('');
    const confirm = ref('');
    const error = ref('');
    const busy = ref(false);
    const touched = ref(false);
    const isSetup = computed(() => props.mode === 'setup');

    // Only a new account is checked here; when signing in, the server decides.
    const problem = computed(() => {
      if (!isSetup.value) return '';
      return checkUsername(username.value) || checkPassword(password.value, username.value) ||
        (password.value !== confirm.value ? 'The passwords do not match.' : '');
    });

    async function submit() {
      touched.value = true;
      error.value = '';
      if (problem.value) return;
      if (!username.value.trim() || !password.value) { error.value = 'Enter your username and password.'; return; }
      busy.value = true;
      try {
        const res = await post<{ username: string }>(isSetup.value ? '/api/auth/signup' : '/api/auth/login',
          { username: username.value, password: password.value }, false);
        // The fields stay filled: Safari offers to save what it finds in them as the form goes away.
        emit('authenticated', res.username);
      } catch (e) {
        error.value = messageOf(e);
        password.value = ''; confirm.value = '';
      } finally {
        busy.value = false;
      }
    }
    return { username, password, confirm, error, busy, touched, isSetup, problem, submit };
  },
});
</script>

<template>
  <div class="auth-page">
    <main class="form-signin w-100 m-auto">
      <form @submit.prevent="submit" novalidate>
        <div class="text-center mb-4"><span class="hero-icon auth-icon" role="img" aria-label="MediaBind"></span></div>
        <h1 class="h3 mb-3 fw-normal text-center">{{ isSetup ? 'Create your account' : 'Please sign in' }}</h1>
        <div v-if="error" class="alert alert-danger py-2" role="alert">{{ error }}</div>

        <div class="form-floating">
          <input id="username" name="username" type="text" class="form-control stack-first" placeholder="Username"
                 autocomplete="username" autocapitalize="none" spellcheck="false" autofocus v-model="username">
          <label for="username">Username</label>
        </div>
        <div class="form-floating">
          <input id="password" name="password" type="password" class="form-control" :class="isSetup ? 'stack-middle' : 'stack-last'"
                 placeholder="Password" :autocomplete="isSetup ? 'new-password' : 'current-password'" v-model="password">
          <label for="password">Password</label>
        </div>
        <div v-if="isSetup" class="form-floating">
          <input id="confirm" name="confirm" type="password" class="form-control stack-last" placeholder="Confirm password"
                 autocomplete="new-password" v-model="confirm">
          <label for="confirm">Confirm password</label>
        </div>

        <div v-if="touched && problem" class="text-danger small mt-2" role="alert">{{ problem }}</div>
        <button class="btn btn-primary w-100 py-2 mt-3" type="submit" :disabled="busy">
          <span v-if="busy" class="spinner-border spinner-border-sm me-1"></span>{{ isSetup ? 'Create account' : 'Sign in' }}
        </button>
        <p class="mt-5 mb-3 text-body-secondary text-center">MediaBind</p>
      </form>
    </main>
  </div>
</template>
