// @vitest-environment happy-dom
// Renders each page once, so that a template that breaks is noticed here and not in the browser.
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, expect, test, vi } from 'vitest';
import { reactive } from 'vue';
import App from '../src/App.vue';
import AdjustModal from '../src/components/AdjustModal.vue';
import SeasonPanel from '../src/components/SeasonPanel.vue';
import { emptyFormats, newMovie, newShow } from '../src/lib/library';
import type { Library, Meta } from '../src/lib/types';

const show = { ...newShow(), title: 'A Show' };
show.seasons[0]!.episodes.push({ enabled: true, title: 'Pilot', link: 'e1.mkv', source: 0, quality: '' });
const data: Library & Meta = {
  shows: [show], movies: [{ ...newMovie(), title: 'A Movie' }], formats: emptyFormats(),
  revision: 'r1', qualities: ['DVD'], idPrefixes: { show: ['TvdbId'], movie: ['TmdbId'] },
};
const answer = (body: unknown) => ({ ok: true, status: 200, json: async () => body });

async function open(hash: string, status: object = { authenticated: true, username: 'alice' }) {
  location.hash = hash;
  vi.stubGlobal('fetch', async (url: string) => {
    if (url === '/api/auth/status') return answer(status);
    if (url === '/api/data') return answer(data);
    if (url === '/api/dirs') return answer({ dirs: [] });
    return answer({});
  });
  const page = mount(App);
  await flushPromises();
  return page;
}
afterEach(() => vi.unstubAllGlobals());

test.each([
  ['#/', 'Welcome to MediaBind'],
  ['#/shows', 'A Show'],
  [`#/shows/${show.id}`, 'Season 1'],
  ['#/movies', 'A Movie'],
  [`#/movies/${data.movies[0]!.id}`, 'Edit movie'],
  ['#/settings/naming', 'Movie folder'],
  ['#/settings/security', 'Signed in as'],
])('%s renders', async (hash, text) => {
  const page = await open(hash);
  expect(page.text()).toContain(text);
  page.unmount();
});

test.each([['#/shows', `#/shows/${show.id}`], ['#/movies', `#/movies/${data.movies[0]!.id}`]])(
  '%s can be opened from the keyboard', async (hash, href) => {
    const page = await open(hash);
    expect(page.find(`td a[href="${href}"]`).exists()).toBe(true);
    page.unmount();
  });

test('the theme button is in the menu, and floats only without one', async () => {
  let page = await open('#/');
  expect(page.find('#sidebar button.theme-item').exists()).toBe(true);
  expect(page.find('.theme-switch').exists()).toBe(false);
  page.unmount();
  page = await open('#/', { authenticated: false });
  expect(page.find('.theme-switch').exists()).toBe(true);
  page.unmount();
});

test('the move buttons reorder titles', async () => {
  const two = { ...newShow(), title: 'Two' };
  two.seasons[0]!.episodes.push(
    ...['First', 'Second'].map((title) => ({ enabled: false, title, link: null, source: 0, quality: '' })));
  const s = reactive(two.seasons[0]!);
  const panel = mount(SeasonPanel, { attachTo: document.body, props: { season: s, index: 0, open: true, qualities: [] } });
  await panel.find('button[aria-label="Move title of episode 1 down"]').trigger('click');
  expect(s.episodes.map((e) => e.title)).toEqual(['Second', 'First']);
  await flushPromises(); // focus follows the title; "down" is disabled in the last row, so it goes to "up"
  expect(document.activeElement?.getAttribute('aria-label')).toBe('Move title of episode 2 up');
  panel.unmount();
});

test('signing in removes the form and then records it in the history', async () => {
  const page = await open('#/', { authenticated: false });
  const replace = vi.spyOn(history, 'replaceState').mockImplementation(() => {
    expect(page.find('input[type="password"]').exists()).toBe(false);
  });
  await page.find('#username').setValue('alice');
  await page.find('#password').setValue('secret123');
  await page.find('form').trigger('submit');
  await flushPromises();
  expect(replace).toHaveBeenCalled();
  replace.mockRestore();
  page.unmount();
});

test('quality is set in the Adjust dialog, and only by OK', async () => {
  const one = { ...newShow(), title: 'One' };
  one.seasons[0]!.episodes.push({ enabled: true, title: 'Pilot', link: 'e1.mkv', source: 0, quality: '' });
  const s = reactive(one.seasons[0]!);
  const panel = mount(SeasonPanel, { props: { season: s, index: 0, open: true, qualities: ['DVD'] } });
  const button = (text: string) => panel.findAll('button').find((b) => b.text() === text)!;
  for (const [close, quality] of [['Cancel', ''], ['OK', 'DVD']] as const) {
    await panel.find('button[aria-label="Adjust episode 1"]').trigger('click');
    await panel.find('#adjust-quality').setValue('DVD');
    await button(close).trigger('click');
    expect(s.episodes[0]!.quality).toBe(quality);
    expect(panel.find('#adjust-quality').exists()).toBe(false);
  }
  panel.unmount();
});

test('opening Adjust leaves the dropdown alone', async () => {
  const dialog = mount(AdjustModal, { attachTo: document.body, props: { episode: 1, quality: '', qualities: ['DVD'] } });
  await flushPromises();
  expect(document.activeElement).toBe(dialog.find('[role="dialog"]').element);
  dialog.unmount();
});

test('the sign-in page renders', async () => {
  const page = await open('#/', { authenticated: false });
  expect(page.text()).toContain('Please sign in');
  page.unmount();
});

test('Apply names the loaded revision and locks the form until it is done', async () => {
  location.hash = '#/';
  let sent: { revision?: string } = {};
  let finish = () => {};
  vi.stubGlobal('fetch', async (url: string, opts?: RequestInit) => {
    if (url === '/api/auth/status') return answer({ authenticated: true, username: 'alice' });
    if (url === '/api/data') return answer(data);
    if (url === '/api/dirs') return answer({ dirs: [] });
    sent = JSON.parse(String(opts!.body));
    await new Promise<void>((resolve) => { finish = resolve; });
    return answer({ ...data, revision: 'r2', report: { created: 0, removed: 0, kept: 0, errors: [] } });
  });
  const page = mount(App);
  await flushPromises();
  await page.find('button.btn-success').trigger('click');
  expect(sent.revision).toBe('r1');
  expect((page.find('main').element as HTMLElement).inert).toBe(true);
  finish();
  await flushPromises();
  expect((page.find('main').element as HTMLElement).inert).toBe(false);
  page.unmount();
});
