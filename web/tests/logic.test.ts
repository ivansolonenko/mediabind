// @vitest-environment happy-dom
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { reactive } from 'vue';
import ExternalId from '../src/components/ExternalId.vue';
import PasteModal from '../src/components/PasteModal.vue';
import SeasonPanel from '../src/components/SeasonPanel.vue';
import { api, setUnauthorizedHandler } from '../src/lib/api';
import { checkPassword, checkUsername } from '../src/lib/credentials';
import { normPath } from '../src/lib/library';
import { parseRoute } from '../src/lib/route';
import { useSidebar } from '../src/lib/sidebar';
import type { Episode, ExternalIdPair, PastedLink, Season } from '../src/lib/types';
import AuthPage from '../src/pages/AuthPage.vue';
import SecuritySettings from '../src/pages/SecuritySettings.vue';

type Fetch = (url: string, opts?: RequestInit) => Promise<unknown>;
const lists: Record<string, string[]> = {}; // folder -> files, used by the default fetch stub
const listFiles: Fetch = async (url) => {
  const p = decodeURIComponent(url.split('path=')[1]!);
  return { ok: true, json: async () => ({ files: lists[p] || [] }) };
};
let fetchImpl = listFiles;
let sent: { url: string; body?: unknown; headers?: unknown }[] = [];
let ended = 0; // how often the app was told that the session is over

const reply = (status: number, body: unknown): Fetch => async (url, opts) => {
  sent.push({ url, body: opts?.body ? JSON.parse(String(opts.body)) : undefined, headers: opts?.headers });
  return { ok: status < 400, status, json: async () => body };
};

beforeEach(() => {
  fetchImpl = listFiles;
  sent = [];
  ended = 0;
  setUnauthorizedHandler(() => { ended++; });
  vi.stubGlobal('fetch', (url: string, opts?: RequestInit) => fetchImpl(url, opts));
  vi.stubGlobal('confirm', () => true);
});
afterEach(() => vi.unstubAllGlobals());
enableAutoUnmount(afterEach);

test('paths are normalised', () => {
  expect(normPath(' /a//b/./c/ ')).toBe('a/b/c');
});

describe('paste', () => {
  async function paste(side: 'title' | 'link', paths: string[], text: string) {
    const w = mount(PasteModal, { props: { side, paths } });
    w.vm.text = text;
    w.vm.submit();
    await flushPromises();
    const out = w.emitted('parse')![0]![0] as { lines: PastedLink[]; paths: string[] };
    return { out, vm: w.vm };
  }

  test('full paths: known folders are matched, unknown ones are added', async () => {
    const r = await paste('link', ['downloads/p1', 'downloads/p2'],
      'downloads/p1/e1.mkv\n./downloads/p2/e2.mkv\ndownloads/p3/e3.mkv');
    expect(r.out.lines.map((e) => [e.source, e.link])).toEqual([[0, 'e1.mkv'], [1, 'e2.mkv'], [2, 'e3.mkv']]);
    expect(r.out.paths).toEqual(['downloads/p1', 'downloads/p2', 'downloads/p3']);
    expect(r.vm.newDirs).toEqual(['downloads/p3']);
  });

  test('bare names', async () => {
    // with several folders they are looked up
    lists['downloads/p1'] = ['a.mkv']; lists['downloads/p2'] = ['b.mkv'];
    let r = await paste('link', ['downloads/p1', 'downloads/p2'], 'b.mkv\na.mkv\nmissing.mkv');
    expect(r.out.lines.map((e) => e.source)).toEqual([1, 0, 0]);
    expect(r.out.paths).toEqual(['downloads/p1', 'downloads/p2']);

    // with one configured folder they belong to it, even when it is not the first slot
    r = await paste('link', ['', 'x'], 'a.mkv');
    expect(r.out.lines.map((e) => e.source)).toEqual([1]);
  });

  test('a blank slot is reused instead of adding a path', async () => {
    const r = await paste('link', [''], 'dir/a.mkv');
    expect(r.out.paths).toEqual(['dir']);
    expect(r.out.lines.map((e) => e.source)).toEqual([0]);
  });

  test('nothing to parse and absolute paths are refused', async () => {
    for (const [side, text] of [['link', ''], ['title', '  \n '], ['link', '/data/p1/a.mkv']] as const) {
      const w = mount(PasteModal, { props: { side, paths: ['p1'] } });
      w.vm.text = text;
      w.vm.submit();
      await flushPromises();
      expect(w.emitted('parse')).toBeUndefined();
    }
  });

  test('titles stay plain strings', async () => {
    const r = await paste('title', ['x'], 'One\n\n Two ');
    expect(r.out).toEqual({ lines: ['One', 'Two'], paths: null });
  });

  test('load joins the folders in path order and flags duplicate names', async () => {
    lists['downloads/p1'] = ['e1.mkv', 'same.mkv']; lists['downloads/p2'] = ['e2.mkv', 'same.mkv'];
    let w = mount(PasteModal, { props: { side: 'link', paths: ['downloads/p1', 'downloads/p2'] } });
    await w.vm.load();
    expect(w.vm.text).toBe('downloads/p1/e1.mkv\ndownloads/p1/same.mkv\ndownloads/p2/e2.mkv\ndownloads/p2/same.mkv');
    expect(w.vm.notice.startsWith('1 file name exists')).toBe(true);
    w = mount(PasteModal, { props: { side: 'link', paths: ['downloads/p1'] } });
    await w.vm.load();
    expect(w.vm.text).toBe('e1.mkv\nsame.mkv');
  });
});

describe('season panel', () => {
  const ep = (title: string, link: string | null, source = 0, enabled = true, quality = ''): Episode =>
    ({ enabled, title, link, source, quality });
  const season = (linkPaths: string[], episodes: Episode[]): Season => ({ id: 1, quality: '', linkPaths, episodes });
  const three = () => season(['a', 'b', 'c'], [ep('A', 'e1.mkv', 0), ep('B', 'e2.mkv', 1), ep('C', 'e3.mkv', 2)]);
  const rated = () => season(['a'], [
    ep('A', 'e1.mkv', 0, true, 'DVD'), ep('B', 'e2.mkv'), ep('C', 'e3.mkv', 0, true, 'HDTV-720p'),
  ]);
  const rows = (s: Season) => s.episodes.map((e) => [e.title, e.link, e.source, e.enabled]);
  const qualities = (s: Season) => s.episodes.map((e) => [e.title, e.link, e.quality, e.enabled]);
  function panel(data: Season, defaultQuality = '') {
    const s = reactive(data);
    const { vm } = mount(SeasonPanel, { props: { season: s, index: 0, qualities: ['DVD'], defaultQuality } });
    return { s, vm };
  }
  const drag = { dataTransfer: { setData() {} } } as unknown as DragEvent;
  const drop = { preventDefault() {} } as unknown as DragEvent;

  test('a file can cover several episodes', () => {
    const { s, vm } = panel(three());
    vm.extend(0); // e1 also covers B; links shift down; a new row appears for the last link
    expect(rows(s)).toEqual([
      ['A', 'e1.mkv', 0, true], ['B', 'e1.mkv', 0, true], ['C', 'e2.mkv', 1, true], [null, 'e3.mkv', 2, false]]);
    expect(vm.isCont(1)).toBe(true);
    expect(vm.isCont(2)).toBe(false);
    vm.unextend(1);
    expect(rows(s)).toEqual([['A', 'e1.mkv', 0, true], ['B', 'e2.mkv', 1, true], ['C', 'e3.mkv', 2, true]]);
  });

  test('the same name in two folders is not the same file', () => {
    const { vm } = panel(season(['a', 'b'], [ep('A', 'e.mkv', 0), ep('B', 'e.mkv', 1)]));
    expect(vm.isCont(1)).toBe(false);
  });

  test('removing a link path clears its rows and re-indexes the rest', () => {
    const { s, vm } = panel(three());
    vm.removePath(1);
    expect(s.linkPaths).toEqual(['a', 'c']);
    expect(rows(s)).toEqual([['A', 'e1.mkv', 0, true], ['B', null, 0, false], ['C', 'e3.mkv', 1, true]]);
  });

  test('dragging the Link column moves files with their folders', () => {
    const { s, vm } = panel(three());
    vm.onDragStart(drag, 'link', 0);
    vm.onDrop(drop, 'link', 2);
    expect(rows(s)).toEqual([['A', 'e2.mkv', 1, true], ['B', 'e3.mkv', 2, true], ['C', 'e1.mkv', 0, true]]);
  });

  test('rows can be moved without dragging', () => {
    const { s, vm } = panel(three());
    vm.moveRow('title', 0, 1);
    expect(rows(s).map((r) => r[0])).toEqual(['B', 'A', 'C']);
    vm.moveRow('link', 2, 1); // the file takes its folder along
    expect(rows(s).map((r) => [r[1], r[2]])).toEqual([['e1.mkv', 0], ['e3.mkv', 2], ['e2.mkv', 1]]);
    vm.moveRow('title', 0, -1); // past the ends nothing happens
    vm.moveRow('title', 2, 3);
    expect(rows(s).map((r) => r[0])).toEqual(['B', 'A', 'C']);
  });

  test('pasting a link column onto existing titles', () => {
    const { s, vm } = panel(season(['a'], [ep('A', null, 0, false), ep('B', null, 0, false)]));
    vm.pasteSide = 'link';
    vm.applyPaste({
      lines: [{ source: 0, link: 'x.mkv' }, { source: 0, link: 'y.mkv' }, { source: 0, link: 'z.mkv' }], paths: ['a'],
    });
    expect(rows(s)).toEqual([['A', 'x.mkv', 0, true], ['B', 'y.mkv', 0, true], [null, 'z.mkv', 0, false]]);
  });

  test('quality moves with the file', () => {
    let { s, vm } = panel(rated());
    vm.onDragStart(drag, 'link', 0);
    vm.onDrop(drop, 'link', 2);
    expect(qualities(s)).toEqual([
      ['A', 'e2.mkv', '', true], ['B', 'e3.mkv', 'HDTV-720p', true], ['C', 'e1.mkv', 'DVD', true]]);

    ({ s, vm } = panel(rated()));
    vm.onDragStart(drag, 'title', 0); // dragging titles leaves qualities alone
    vm.onDrop(drop, 'title', 2);
    expect(qualities(s)).toEqual([
      ['B', 'e1.mkv', 'DVD', true], ['C', 'e2.mkv', '', true], ['A', 'e3.mkv', 'HDTV-720p', true]]);
  });

  test('quality extends and clears with the file', () => {
    let { s, vm } = panel(rated());
    vm.extend(0);
    expect(qualities(s)).toEqual([
      ['A', 'e1.mkv', 'DVD', true], ['B', 'e1.mkv', 'DVD', true], ['C', 'e2.mkv', '', true],
      [null, 'e3.mkv', 'HDTV-720p', false]]);
    vm.unextend(1);
    expect(qualities(s)).toEqual([
      ['A', 'e1.mkv', 'DVD', true], ['B', 'e2.mkv', '', true], ['C', 'e3.mkv', 'HDTV-720p', true]]);

    ({ s, vm } = panel(season(['a', 'b'], [ep('A', 'e1.mkv', 0, true, 'DVD'), ep('B', 'e2.mkv', 1, true, 'DVD')])));
    vm.removePath(1); // the cleared row loses its link and its quality
    expect(qualities(s)).toEqual([['A', 'e1.mkv', 'DVD', true], ['B', null, '', false]]);
  });

  test('pasting titles keeps qualities; new files start without one', () => {
    const { s, vm } = panel(rated());
    vm.pasteSide = 'title';
    vm.applyPaste({ lines: ['X', 'Y', 'Z'], paths: null });
    expect(qualities(s)).toEqual([
      ['X', 'e1.mkv', 'DVD', true], ['Y', 'e2.mkv', '', true], ['Z', 'e3.mkv', 'HDTV-720p', true]]);
    vm.pasteSide = 'link';
    vm.applyPaste({ lines: [{ source: 0, link: 'n1.mkv' }, { source: 0, link: 'n2.mkv' }], paths: ['a'] });
    expect(qualities(s)).toEqual([['X', 'n1.mkv', '', true], ['Y', 'n2.mkv', '', true], ['Z', null, '', false]]);
  });

  test("the default quality shown is the season's, else the show's", () => {
    const { s, vm } = panel(season([''], []), 'WEBDL-1080p');
    expect(vm.inherited).toBe('WEBDL-1080p');
    s.quality = 'Bluray-2160p';
    expect(vm.inherited).toBe('Bluray-2160p');
  });
});

test('external id: "Custom" is selected for any prefix that is not in the list, empty included', () => {
  const open = (pair: ExternalIdPair) => {
    const ids = reactive(pair);
    const props = { ids, prefixes: ['ImdbId', 'TvdbId'], label: 'Id', inputId: 'id' };
    return { ids, vm: mount(ExternalId, { props }).vm };
  };
  let id = open(['', '']);
  expect(id.vm.custom).toBe(true);
  expect(id.vm.choice).toBe('__custom');
  id = open(['TvdbId', '']);
  expect(id.vm.custom).toBe(false);
  expect(id.vm.choice).toBe('TvdbId');
  id = open(['anidb', '1']);
  expect(id.vm.custom).toBe(true);
  expect(id.vm.choice).toBe('__custom');

  id = open(['TvdbId', '1']);
  id.vm.choice = '__custom'; // picking Custom empties the prefix and keeps Custom selected
  expect(id.ids).toEqual(['', '1']);
  expect(id.vm.choice).toBe('__custom');
  id.ids[0] = 'TvdbId'; // typing a listed name does not flip the dropdown away mid-typing
  expect(id.vm.choice).toBe('__custom');
  id.vm.choice = 'ImdbId';
  expect(id.ids).toEqual(['ImdbId', '1']);
  expect(id.vm.custom).toBe(false);
});

test('routes', () => {
  expect(parseRoute('')).toEqual({ page: 'home' });
  expect(parseRoute('#/')).toEqual({ page: 'home' });
  expect(parseRoute('#/shows')).toEqual({ page: 'shows' });
  expect(parseRoute('#/shows/new')).toEqual({ page: 'shows', mode: 'new' });
  expect(parseRoute('#/shows/abc')).toEqual({ page: 'shows', mode: 'edit', id: 'abc' });
  expect(parseRoute('#/movies/x%20y')).toEqual({ page: 'movies', mode: 'edit', id: 'x y' });
  expect(parseRoute('#/settings')).toEqual({ page: 'settings', section: 'naming' });
  expect(parseRoute('#/settings/naming')).toEqual({ page: 'settings', section: 'naming' });
  expect(parseRoute('#/settings/security')).toEqual({ page: 'settings', section: 'security' });
  expect(parseRoute('#/settings/other')).toEqual({ page: 'home' });
  expect(parseRoute('#/nowhere')).toEqual({ page: 'home' });
});

test('credential checks', () => {
  expect(checkUsername('alice')).toBe('');
  expect(checkUsername('  bob  ')).toBe('');
  expect(checkUsername('ab')).toContain('The username must be');
  expect(checkUsername('x'.repeat(65))).toContain('The username must be');
  expect(checkUsername('bo\u0000b')).toContain('control');
  expect(checkPassword('12345678')).toBe('');
  expect(checkPassword('\u00e4'.repeat(8))).toBe(''); // characters, not bytes
  expect(checkPassword('1234567')).toContain('at least 8');
  expect(checkPassword('x'.repeat(129))).toContain('at most 128');
  expect(checkPassword('Alice123', ' alice123 ')).toContain('differ');
  expect(checkPassword('Alice123', 'someone')).toBe('');
});

test('a 401 asks to sign in again, other errors do not', async () => {
  fetchImpl = reply(401, { error: 'Sign in to continue.' });
  await expect(api('/api/data')).rejects.toMatchObject({ status: 401, message: 'Sign in to continue.' });
  expect(ended).toBe(1);
  await expect(api('/api/auth/login', undefined, false)).rejects.toMatchObject({ status: 401 }); // handled by the caller
  expect(ended).toBe(1);
  fetchImpl = reply(403, { error: 'The current password is wrong.' });
  await expect(api('/api/auth/password')).rejects.toMatchObject({ status: 403 });
  expect(ended).toBe(1); // a 403 is not an ended session
  fetchImpl = reply(400, { error: 'Fix these.', errors: ['a', 'b'] });
  await expect(api('/api/apply')).rejects.toMatchObject({ status: 400, errors: ['a', 'b'] });
  expect(ended).toBe(1);
});

describe('sign-in page', () => {
  const authPage = (mode: 'login' | 'setup') => mount(AuthPage, { props: { mode } });

  test('signing in', async () => {
    fetchImpl = reply(200, { username: 'alice' });
    const w = authPage('login');
    w.vm.username = 'alice'; w.vm.password = 'secret123';
    await w.vm.submit();
    expect(w.emitted('authenticated')).toEqual([['alice']]);
    expect(sent[0]!.url).toBe('/api/auth/login');
    expect(sent[0]!.body).toEqual({ username: 'alice', password: 'secret123' });
    expect(sent[0]!.headers).toMatchObject({ 'Content-Type': 'application/json' });
    expect(w.vm.password).toBe('secret123'); // left for the password manager; the form is removed next
    expect(w.vm.busy).toBe(false);
  });

  test('a wrong password, and nothing typed', async () => {
    fetchImpl = reply(401, { error: 'Invalid username or password.' });
    let w = authPage('login');
    w.vm.username = 'alice'; w.vm.password = 'wrong';
    await w.vm.submit();
    expect(w.emitted('authenticated')).toBeUndefined();
    expect(w.vm.error).toBe('Invalid username or password.');
    expect(w.vm.password).toBe('');
    expect(ended).toBe(0); // a failed sign-in is not an ended session

    sent = [];
    w = authPage('login');
    await w.vm.submit();
    expect(w.vm.error).toBe('Enter your username and password.');
    expect(sent).toHaveLength(0);
  });

  test('creating the account', async () => {
    fetchImpl = reply(201, { username: 'alice' });
    const w = authPage('setup');
    w.vm.username = 'alice'; w.vm.password = 'short'; w.vm.confirm = 'short';
    await w.vm.submit(); // a weak password never leaves the browser
    expect(w.vm.problem).toContain('at least 8');
    expect(w.vm.touched).toBe(true);
    expect(sent).toHaveLength(0);
    w.vm.password = 'long enough'; w.vm.confirm = 'long enough!';
    await w.vm.submit();
    expect(w.vm.problem).toBe('The passwords do not match.');
    expect(sent).toHaveLength(0);
    w.vm.confirm = 'long enough';
    await w.vm.submit();
    expect(w.emitted('authenticated')).toEqual([['alice']]);
    expect(sent[0]!.url).toBe('/api/auth/signup');
    expect(sent[0]!.body).toEqual({ username: 'alice', password: 'long enough' }); // the confirmation is not sent
  });
});

describe('security page', () => {
  const security = () => mount(SecuritySettings, { props: { username: 'alice' } });

  test('changing the username', async () => {
    const w = security();
    const form = w.vm.nameForm;
    form.username = 'al'; form.currentPassword = 'x';
    await w.vm.changeUsername();
    expect(form.error).toContain('The username must be');
    form.username = 'alicia'; form.currentPassword = '';
    await w.vm.changeUsername();
    expect(form.error).toBe('Enter your current password.');
    expect(sent).toHaveLength(0);

    fetchImpl = reply(403, { error: 'The current password is wrong.' });
    form.currentPassword = 'nope';
    await w.vm.changeUsername();
    expect(form.error).toBe('The current password is wrong.');
    expect(form.currentPassword).toBe('');
    expect(ended).toBe(0);

    fetchImpl = reply(200, { username: 'alicia' });
    sent = [];
    form.username = 'alicia'; form.currentPassword = 'correct horse';
    await w.vm.changeUsername();
    expect(w.emitted('username')).toEqual([['alicia']]);
    expect(form.done).toBe('Username changed.');
    expect(form.error).toBe('');
    expect(sent[0]!.body).toEqual({ username: 'alicia', currentPassword: 'correct horse' });
  });

  test('changing the password', async () => {
    fetchImpl = reply(200, { username: 'alice' });
    const w = security();
    const pw = w.vm.passwordForm;
    await w.vm.changePassword();
    expect(pw.error).toBe('Enter your current password.');
    pw.currentPassword = 'correct horse'; pw.password = 'short'; pw.confirm = 'short';
    await w.vm.changePassword();
    expect(pw.error).toContain('at least 8');
    pw.password = 'a new password'; pw.confirm = 'a new passwore';
    await w.vm.changePassword();
    expect(pw.error).toBe('The passwords do not match.');
    expect(sent).toHaveLength(0);
    pw.confirm = 'a new password';
    await w.vm.changePassword();
    expect(sent[0]!.url).toBe('/api/auth/password');
    expect(sent[0]!.body).toEqual({ currentPassword: 'correct horse', newPassword: 'a new password' });
    expect(pw.done).toContain('Password changed');
    expect([pw.currentPassword, pw.password, pw.confirm]).toEqual(['', '', '']); // cleared after use
  });
});

describe('sidebar', () => {
  const query = (matches: boolean) => ({ matches });
  const storage = (initial: Record<string, string> = {}) => {
    const data: Record<string, string> = { ...initial };
    return { data, getItem: (k: string) => data[k] ?? null, setItem: (k: string, v: string) => { data[k] = v; } };
  };
  const key = (k: string) => ({ key: k }) as KeyboardEvent;

  test('wide screen: the button hides and shows it, and the choice is remembered', () => {
    const store = storage();
    let sb = useSidebar(query(false), store);
    expect(sb.hidden.value).toBe(false);
    sb.toggle();
    expect(sb.hidden.value).toBe(true);
    expect(sb.collapsed.value).toBe(true);
    expect(store.data.sidebar).toBe('collapsed');
    sb.toggle();
    expect(sb.hidden.value).toBe(false);
    expect(store.data.sidebar).toBe('open');
    expect(sb.drawerOpen.value).toBe(false);

    sb = useSidebar(query(false), storage({ sidebar: 'collapsed' })); // it starts out as it was left
    expect(sb.hidden.value).toBe(true);
    sb = useSidebar(query(false), storage({ sidebar: 'open' }));
    expect(sb.hidden.value).toBe(false);
  });

  test('narrow screen: a drawer that remembers nothing', () => {
    const store = storage({ sidebar: 'open' });
    const sb = useSidebar(query(true), store);
    expect(sb.hidden.value).toBe(true);
    sb.toggle();
    expect(sb.drawerOpen.value).toBe(true);
    expect(sb.hidden.value).toBe(false);
    expect(store.data.sidebar).toBe('open'); // untouched
    sb.toggle();
    expect(sb.hidden.value).toBe(true);
    sb.toggle();
    sb.onKeydown(key('a'));
    expect(sb.drawerOpen.value).toBe(true); // only Escape closes it
    sb.onKeydown(key('Escape'));
    expect(sb.drawerOpen.value).toBe(false);
    sb.toggle();
    sb.close(); // a followed link, or a click on the backdrop
    expect(sb.hidden.value).toBe(true);
  });

  test('resizing closes the drawer, and the saved choice applies again', () => {
    const mq = query(true);
    const sb = useSidebar(mq, storage({ sidebar: 'collapsed' }));
    sb.toggle();
    expect(sb.drawerOpen.value).toBe(true);
    mq.matches = false;
    sb.onResize();
    expect(sb.drawerOpen.value).toBe(false);
    expect(sb.hidden.value).toBe(true); // collapsed on a wide screen
    mq.matches = true;
    sb.onResize();
    expect(sb.hidden.value).toBe(true); // narrow again: the drawer is closed
  });

  test('a browser that refuses storage still works', () => {
    const denied = () => { throw new Error('denied'); };
    const sb = useSidebar(query(false), { getItem: denied, setItem: denied });
    expect(sb.hidden.value).toBe(false);
    sb.toggle();
    expect(sb.hidden.value).toBe(true);
  });
});
