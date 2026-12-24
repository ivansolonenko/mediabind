<script lang="ts">
import type { Library, Meta, Movie, Report, Sample, Show } from './lib/types';
import { defineComponent, ref, computed, watch, onMounted, onBeforeUnmount, nextTick } from 'vue';
import { clone, newShow, newMovie, isBlankShow, isBlankMovie, emptyFormats } from './lib/library';
import { setUnauthorizedHandler, api, post, ApiError, messageOf } from './lib/api';
import { parseRoute, type Page, type Route } from './lib/route';
import { useSidebar } from './lib/sidebar';
import AuthPage from './pages/AuthPage.vue';
import Home from './pages/Home.vue';
import ShowList from './pages/ShowList.vue';
import ShowForm from './pages/ShowForm.vue';
import MovieList from './pages/MovieList.vue';
import MovieForm from './pages/MovieForm.vue';
import SettingsPage from './pages/SettingsPage.vue';

export default defineComponent({
  components: { AuthPage, Home, ShowList, ShowForm, MovieList, MovieForm, SettingsPage },
  setup() {
    // loading -> setup (no account yet) | login | ready
    const authState = ref<'loading' | 'setup' | 'login' | 'ready'>('loading');
    const username = ref('');

    const shows = ref<Show[]>([]);
    const movies = ref<Movie[]>([]);
    const formats = ref(emptyFormats());
    const saved = ref(JSON.stringify({ shows: [], movies: [], formats: emptyFormats(), revision: '' }));
    const loaded = ref(false);
    const busy = ref(false);
    const error = ref('');
    const errorList = ref<string[]>([]);
    const report = ref<Report | null>(null);
    const newIds = ref<string[]>([]);
    const revision = ref(''); // of the saved configuration this page is based on
    const dirs = ref<string[]>([]);
    const meta = ref<Meta>({ qualities: [], idPrefixes: { show: [], movie: [] } });

    const narrowMq = matchMedia('(max-width: 767.98px)');
    const storage = (() => { try { return localStorage; } catch { return { getItem: () => null, setItem() {} }; } })();
    const { collapsed, drawerOpen, hidden: sidebarHidden, toggle: toggleSidebar, close: closeSidebar, onResize, onKeydown } =
      useSidebar(narrowMq, storage);

    // An ended session shows the sign-in page again without discarding what is in memory.
    setUnauthorizedHandler(() => { if (authState.value === 'ready') authState.value = 'login'; });

    // Long problem lists are cut; the server log has all of them.
    const MAX_SHOWN = 10;
    const firstFew = (list: string[]) => list.slice(0, MAX_SHOWN);
    const hiddenCount = (list: string[]) => Math.max(0, list.length - MAX_SHOWN);

    // Theme: light, dark, or follow the system.
    // icon: a Bootstrap Icons name, drawn by the .bi-icon / .icon-<name> classes in app.css.
    const themes = [
      { key: 'light', label: 'Light', icon: 'sun-fill' },
      { key: 'dark', label: 'Dark', icon: 'moon-stars-fill' },
      { key: 'system', label: 'System', icon: 'circle-half' },
    ];
    const stored = (() => { try { return localStorage.getItem('theme'); } catch { return null; } })();
    const theme = ref(themes.some((t) => t.key === stored) ? stored! : 'system');
    const media = matchMedia('(prefers-color-scheme: dark)');
    const applyTheme = () => {
      const dark = theme.value === 'dark' || (theme.value === 'system' && media.matches);
      document.documentElement.setAttribute('data-bs-theme', dark ? 'dark' : 'light');
    };
    const themeNow = computed(() => themes.find((t) => t.key === theme.value)!);
    const themeNext = computed(() => themes[(themes.indexOf(themeNow.value) + 1) % themes.length]!);
    watch(theme, () => {
      try { localStorage.setItem('theme', theme.value); } catch { /* ignore */ }
      applyTheme();
    });

    const route = ref(parseRoute(location.hash));
    watch(route, () => closeSidebar()); // following a link closes the sidebar on a narrow screen
    const snapshot = () => JSON.stringify({ shows: shows.value, movies: movies.value, formats: formats.value, revision: revision.value });
    const dirty = computed(() => snapshot() !== saved.value);
    const currentShow = computed(() =>
      route.value.page === 'shows' && route.value.mode === 'edit' ? shows.value.find((s) => s.id === route.value.id) : null);
    const currentMovie = computed(() =>
      route.value.page === 'movies' && route.value.mode === 'edit' ? movies.value.find((m) => m.id === route.value.id) : null);

    // Entries that differ from (or are missing in) the saved copy.
    const pendingIds = (list: (Show | Movie)[], key: 'shows' | 'movies') => {
      const base: (Show | Movie)[] = (JSON.parse(saved.value) as Library)[key] || [];
      return list.filter((e) => {
        const b = base.find((x) => x.id === e.id);
        return !b || JSON.stringify(b) !== JSON.stringify(e);
      }).map((e) => e.id);
    };
    const pendingShows = computed(() => pendingIds(shows.value, 'shows'));
    const pendingMovies = computed(() => pendingIds(movies.value, 'movies'));

    // Samples for the naming preview: the entry being edited, else the first one.
    function sample(): Sample {
      const sh: Partial<Show> = currentShow.value || shows.value[0] || {};
      const show = {
        title: sh.title || '', year: Number(sh.year) || 0, quality: sh.quality || '',
        seriesId: sh.seriesId || (['', ''] as [string, string]),
        season: 1, episode: 1, episodeTitle: '', file: '',
      };
      for (const se of sh.seasons || []) {
        const i = se.episodes.findIndex((e) => e.title !== null && e.link !== null);
        if (i >= 0) {
          show.season = Number.isInteger(se.id) && se.id >= 0 ? se.id : 1;
          show.episode = i + 1;
          const ep = se.episodes[i]!;
          show.episodeTitle = ep.title!;
          show.file = ep.link!;
          show.quality = ep.quality || se.quality || show.quality;
          break;
        }
      }
      const mv: Partial<Movie> = currentMovie.value || movies.value[0] || {};
      const movie = {
        title: mv.title || '', year: Number(mv.year) || 0, quality: mv.quality || '',
        movieId: mv.movieId || (['', ''] as [string, string]), file: (mv.link || '').split('/').pop()!,
      };
      return { show, movie };
    }

    function startNew(page: Page) {
      let id: string;
      if (page === 'shows') { const entry = newShow(); shows.value.push(entry); id = entry.id; }
      else { const entry = newMovie(); movies.value.push(entry); id = entry.id; }
      newIds.value.push(id);
      location.replace('#/' + page + '/' + id);
    }
    // Drops a freshly created entry that was left completely empty.
    function dropIfBlank({ page, id }: Route) {
      if (!id || !newIds.value.includes(id)) return;
      const show = page === 'shows' ? shows.value.find((x) => x.id === id) : undefined;
      const movie = page === 'movies' ? movies.value.find((x) => x.id === id) : undefined;
      if (!(show && isBlankShow(show)) && !(movie && isBlankMovie(movie))) return;
      shows.value = shows.value.filter((x) => x.id !== id);
      movies.value = movies.value.filter((x) => x.id !== id);
      newIds.value = newIds.value.filter((x) => x !== id);
    }
    function onHash() {
      const prev = route.value;
      route.value = parseRoute(location.hash);
      if (authState.value !== 'ready' || !loaded.value) return;
      if (prev.mode === 'edit') dropIfBlank(prev);
      if (route.value.mode === 'new') startNew(route.value.page);
    }

    function setSaved(data: Library) {
      shows.value = clone(data.shows);
      movies.value = clone(data.movies);
      formats.value = clone(data.formats);
      revision.value = data.revision;
      saved.value = JSON.stringify({ shows: data.shows, movies: data.movies, formats: data.formats, revision: data.revision });
      newIds.value = [];
    }
    function leaveIfMissing() {
      if (route.value.mode === 'edit' && !currentShow.value && !currentMovie.value) location.hash = '#/' + route.value.page;
    }
    function clearMessages() { error.value = ''; errorList.value = []; report.value = null; }
    function reset() {
      clearMessages();
      setSaved(JSON.parse(saved.value));
      leaveIfMissing();
    }
    function payload() {
      return {
        revision: revision.value,
        formats: formats.value,
        shows: shows.value.map((s) => ({
          ...s,
          year: Number(s.year) || 0,
          seasons: s.seasons.map((se) => ({ ...se, id: Number.isInteger(se.id) && se.id >= 0 ? se.id : -1 })),
        })),
        movies: movies.value.map((m) => ({ ...m, year: Number(m.year) || 0 })),
      };
    }
    async function apply() {
      busy.value = true; clearMessages();
      try {
        const res = await post<Library & { report: Report }>('/api/apply', payload());
        setSaved(res);
        report.value = res.report;
        leaveIfMissing();
      } catch (e) {
        if (!(e instanceof ApiError) || e.status !== 401) {
          error.value = messageOf(e);
          errorList.value = e instanceof ApiError ? e.errors : [];
        }
      } finally { busy.value = false; }
    }
    function removeCurrent() {
      const { page, id } = route.value;
      if (page === 'shows') shows.value = shows.value.filter((e) => e.id !== id);
      else movies.value = movies.value.filter((e) => e.id !== id);
      location.hash = '#/' + page;
    }

    async function loadData() {
      const data = await api<Library & Meta>('/api/data');
      meta.value = { qualities: data.qualities, idPrefixes: data.idPrefixes };
      setSaved(data);
      api<{ dirs: string[] }>('/api/dirs').then((r) => { dirs.value = r.dirs; }).catch(() => {});
      loaded.value = true;
      if (route.value.mode === 'new') startNew(route.value.page);
    }
    async function boot() {
      try {
        const st = await api<{ setup?: boolean; authenticated?: boolean; username: string }>('/api/auth/status', undefined, false);
        if (st.setup) { authState.value = 'setup'; return; }
        if (!st.authenticated) { authState.value = 'login'; return; }
        username.value = st.username;
        authState.value = 'ready';
        await loadData();
      } catch (e) { error.value = messageOf(e); }
    }
    // After signing in again following an ended session the working copy is still there.
    async function onAuthenticated(name: string) {
      username.value = name;
      clearMessages();
      authState.value = 'ready';
      // Nothing navigates after a fetch; a history entry tells Safari the sign-in went through.
      await nextTick(); // the form has to be gone first
      history.replaceState(history.state, '', location.href);
      if (!loaded.value) {
        try { await loadData(); } catch (e) { if (!(e instanceof ApiError) || e.status !== 401) error.value = messageOf(e); }
      }
    }
    async function signOut() {
      if (dirty.value && !confirm('You have unsaved changes. Sign out and lose them?')) return;
      try { await post('/api/auth/logout', {}, false); } catch { /* the session is gone either way */ }
      // Nothing of the library stays in the page.
      shows.value = []; movies.value = []; formats.value = emptyFormats(); revision.value = '';
      saved.value = JSON.stringify({ shows: [], movies: [], formats: emptyFormats(), revision: '' });
      loaded.value = false; newIds.value = []; dirs.value = [];
      clearMessages();
      username.value = '';
      location.hash = '#/';
      authState.value = 'login';
    }
    const beforeUnload = (e: BeforeUnloadEvent) => { if (dirty.value) { e.preventDefault(); e.returnValue = ''; } };

    onMounted(() => {
      window.addEventListener('hashchange', onHash);
      window.addEventListener('beforeunload', beforeUnload);
      media.addEventListener('change', applyTheme);
      narrowMq.addEventListener('change', onResize);
      window.addEventListener('keydown', onKeydown);
      applyTheme();
      boot();
    });
    onBeforeUnmount(() => {
      window.removeEventListener('hashchange', onHash);
      window.removeEventListener('beforeunload', beforeUnload);
      media.removeEventListener('change', applyTheme);
      narrowMq.removeEventListener('change', onResize);
      window.removeEventListener('keydown', onKeydown);
    });

    return { authState, username, shows, movies, formats, loaded, busy, error, errorList, report, dirs, route, dirty,
             currentShow, currentMovie, pendingShows, pendingMovies, newIds, meta,
             collapsed, drawerOpen, sidebarHidden, toggleSidebar, closeSidebar,
             theme, themeNow, themeNext, firstFew, hiddenCount, sample, reset, apply, removeCurrent,
             onAuthenticated, signOut };
  },
});
</script>

<template>
  <div>
    <AuthPage v-if="authState === 'setup' || authState === 'login'" :mode="authState" @authenticated="onAuthenticated" />
    <div v-else-if="authState === 'loading'" class="container py-5 text-center">
      <div v-if="error" class="alert alert-danger">{{ error }}</div>
      <div v-else class="spinner-border text-secondary" role="status"><span class="visually-hidden">Loading</span></div>
    </div>
    <div v-else class="app-shell" :class="{ 'sidebar-collapsed': collapsed, 'sidebar-open': drawerOpen }">
      <aside id="sidebar" class="app-sidebar" :inert="sidebarHidden">
        <a class="sidebar-brand" href="#/">MediaBind</a>
        <nav class="nav flex-column" aria-label="Main">
          <a class="nav-link" :class="{ active: route.page === 'movies' }" :aria-current="route.page === 'movies' ? 'page' : undefined" href="#/movies">Movies</a>
          <a class="nav-link" :class="{ active: route.page === 'shows' }" :aria-current="route.page === 'shows' ? 'page' : undefined" href="#/shows">Shows</a>
          <a class="nav-link" :class="{ active: route.page === 'settings' }" :aria-current="route.page === 'settings' ? 'page' : undefined" href="#/settings">Settings</a>
        </nav>
        <button type="button" class="nav-link theme-item"
                :title="'Theme: ' + themeNow.label + ' (click for ' + themeNext.label + ')'"
                :aria-label="'Theme: ' + themeNow.label + '. Switch to ' + themeNext.label" @click="theme = themeNext.key">
          <span class="bi-icon" :class="'icon-' + themeNow.icon" aria-hidden="true"></span>{{ themeNow.label }}
        </button>
      </aside>
      <div v-if="drawerOpen" class="app-backdrop" @click="closeSidebar"></div>
      <div class="app-main">
        <nav class="navbar app-navbar sticky-top bg-transparent">
          <button type="button" class="btn btn-outline-secondary sidebar-toggle" aria-controls="sidebar"
                  :aria-expanded="sidebarHidden ? 'false' : 'true'"
                  :title="sidebarHidden ? 'Show the sidebar' : 'Hide the sidebar'"
                  :aria-label="sidebarHidden ? 'Show the sidebar' : 'Hide the sidebar'" @click="toggleSidebar">
            <span class="bi-icon icon-layout-sidebar" aria-hidden="true"></span>
          </button>
          <div class="d-flex align-items-center gap-2 ms-auto">
            <span class="small me-2" :class="dirty ? 'text-warning-emphasis' : 'text-body-secondary'">
              {{ dirty ? 'Unsaved changes' : 'All changes applied' }}
            </span>
            <button class="btn btn-outline-secondary" :disabled="!dirty || busy" @click="reset">Reset</button>
            <button class="btn btn-success" :disabled="busy || !loaded" @click="apply">
              <span v-if="busy" class="spinner-border spinner-border-sm me-1"></span>Apply
            </button>
          </div>
        </nav>
        <datalist id="dirs"><option v-for="d in dirs" :key="d" :value="d"></option></datalist>
        <main class="app-content" :inert="busy"> <!-- edits made during Apply would be lost -->
          <div v-if="error" class="alert alert-danger alert-dismissible">
            {{ error }}
            <ul v-if="errorList.length" class="mb-0 mt-2">
              <li v-for="(e, i) in firstFew(errorList)" :key="i">{{ e }}</li>
              <li v-if="hiddenCount(errorList)">&hellip;and {{ hiddenCount(errorList) }} more</li>
            </ul>
            <button type="button" class="btn-close" aria-label="Close" @click="error = ''; errorList = []"></button>
          </div>
          <div v-if="report" class="alert alert-dismissible" :class="report.errors.length || report.notice ? 'alert-warning' : 'alert-success'">
            <strong>Applied.</strong> {{ report.created }} created, {{ report.removed }} dropped, {{ report.kept }} unchanged.
            <div v-if="report.notice" class="mt-1">{{ report.notice }}</div>
            <div v-if="report.shortened" class="mt-1">
              {{ report.shortened }} name{{ report.shortened === 1 ? ' was' : 's were' }} shortened to fit the filesystem's name limit.
            </div>
            <ul v-if="report.errors.length" class="mb-0 mt-2">
              <li v-for="(e, i) in firstFew(report.errors)" :key="i">{{ e }}</li>
              <li v-if="hiddenCount(report.errors)">&hellip;and {{ hiddenCount(report.errors) }} more (see the server log)</li>
            </ul>
            <button type="button" class="btn-close" aria-label="Close" @click="report = null"></button>
          </div>
          <template v-if="loaded">
            <Home v-if="route.page === 'home'" :movie-count="movies.length" :show-count="shows.length" />
            <template v-else-if="route.page === 'shows'">
              <ShowList v-if="!route.mode" :shows="shows" :pending="pendingShows" />
              <ShowForm v-else-if="currentShow" :key="currentShow.id" :show="currentShow" :meta="meta"
                        :is-new="newIds.includes(currentShow.id)" @delete="removeCurrent" />
              <div v-else-if="route.mode === 'edit'" class="text-center text-body-secondary py-5">
                This show no longer exists. <a href="#/shows">Back to all shows</a>
              </div>
            </template>
            <template v-else-if="route.page === 'movies'">
              <MovieList v-if="!route.mode" :movies="movies" :pending="pendingMovies" />
              <MovieForm v-else-if="currentMovie" :key="currentMovie.id" :movie="currentMovie" :meta="meta"
                         :is-new="newIds.includes(currentMovie.id)" @delete="removeCurrent" />
              <div v-else-if="route.mode === 'edit'" class="text-center text-body-secondary py-5">
                This movie no longer exists. <a href="#/movies">Back to all movies</a>
              </div>
            </template>
            <SettingsPage v-else :section="route.section" :formats="formats" :sample="sample" :username="username"
                          @username="username = $event" @signout="signOut" />
          </template>
        </main>
      </div>
    </div>
    <button v-if="authState !== 'ready'" class="btn btn-accent theme-switch"
            :title="'Theme: ' + themeNow.label + ' (click for ' + themeNext.label + ')'"
            :aria-label="'Theme: ' + themeNow.label + '. Switch to ' + themeNext.label" @click="theme = themeNext.key">
      <span class="bi-icon" :class="'icon-' + themeNow.icon" aria-hidden="true"></span>
    </button>
  </div>
</template>
