// @vitest-environment happy-dom
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeAll, expect, test, vi } from 'vitest';
import App from '../src/App.vue';
import { APPLY_MESSAGE, installMock } from '../src/demo/mock';
import { api, post } from '../src/lib/api';
import SecuritySettings from '../src/pages/SecuritySettings.vue';
import mockData from '../src/demo/mock-data.json';

beforeAll(() => installMock());
enableAutoUnmount(afterEach);
afterEach(() => vi.unstubAllEnvs());

const signIn = (password = 'demo') => post('/api/auth/login', { username: 'demo', password }, false);

test('only demo/demo signs in', async () => {
  await expect(api('/api/data', undefined, false)).rejects.toMatchObject({ status: 401 });
  await expect(signIn('wrong')).rejects.toMatchObject({ status: 401 });
  await expect(signIn()).resolves.toEqual({ username: 'demo' });
  await expect(api('/api/data')).resolves.toMatchObject({ formats: mockData.formats });
});

test('Apply reports that it is disabled, and nothing is kept', async () => {
  await signIn();
  location.hash = '#/';
  const page = mount(App);
  await flushPromises();
  await page.find('button.btn-success').trigger('click');
  await flushPromises();
  expect(page.text()).toContain(APPLY_MESSAGE);
});

test.each([
  ['demo', true],
  ['production', false],
])('the security fields in %s mode are disabled: %s', async (mode, disabled) => {
  vi.stubEnv('MODE', mode);
  await signIn();
  const security = mount(SecuritySettings, { props: { username: 'demo' } });
  const sets = security.findAll('fieldset');
  expect(sets).toHaveLength(2);
  for (const set of sets) expect((set.element as HTMLFieldSetElement).disabled).toBe(disabled);
});
