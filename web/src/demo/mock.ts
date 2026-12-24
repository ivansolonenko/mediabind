// Stands in for the server in the demo build: every /api call is answered here, and
// nothing is stored. mock-data.json is checked against the server by server/demo_test.go.
import type { Library, Meta, Movie, PreviewPart, Show } from '../lib/types';
import mockData from './mock-data.json';

export const APPLY_MESSAGE = 'Applying changes is disabled in the demo.';
const USER = 'demo'; // the password is the same

const episodes = (files: [string, string][]) =>
  files.map(([title, link]) => ({ enabled: true, title, link, source: 0, quality: '' }));

const shows: Show[] = [{
  id: 'lantern', title: 'The Lantern Coast', year: 2019, path: 'shows', quality: 'WEBDL-1080p', seriesId: ['TvdbId', ''],
  seasons: [{
    id: 1, quality: '', linkPaths: ['downloads/lantern-s01'],
    episodes: episodes([['Low Tide', 'e1.mkv'], ['The Keeper', 'e2.mkv'], ['Fog Signal', 'e3.mkv']]),
  }],
}, {
  id: 'orbit', title: 'Small Orbit', year: 2023, path: 'shows', quality: 'WEBDL-2160p', seriesId: ['ImdbId', ''],
  seasons: [{
    id: 1, quality: '', linkPaths: ['downloads/orbit'],
    episodes: episodes([['Launch', 'orbit.101.mkv'], ['Drift', 'orbit.102.mkv']]),
  }],
}];

const movie = (id: string, title: string, year: number, quality: string, link: string): Movie =>
  ({ id, title, year, path: 'movies', quality, movieId: ['TmdbId', ''], enabled: true, link });
const movies: Movie[] = [
  movie('harbor', 'Paper Harbor', 2021, 'Bluray-1080p', 'downloads/films/paper-harbor.mkv'),
  movie('orchard', 'The Glass Orchard', 2017, 'WEBDL-1080p', 'downloads/films/glass-orchard.mkv'),
];

const files: Record<string, string[]> = {
  'downloads/lantern-s01': ['e1.mkv', 'e2.mkv', 'e3.mkv'],
  'downloads/orbit': ['orbit.101.mkv', 'orbit.102.mkv'],
  'downloads/films': ['glass-orchard.mkv', 'paper-harbor.mkv'],
};
const dirs = ['downloads', ...Object.keys(files), 'movies', 'shows'].sort();

const part = (value: string): PreviewPart => ({ value, bytes: new TextEncoder().encode(value).length, limit: 255 });
const parts = (names: Record<string, string>) =>
  Object.fromEntries(Object.entries(names).map(([key, value]) => [key, part(value)]));

let signedIn = false; // a reload signs out again

function answer(path: string, query: URLSearchParams, body: unknown): [number, unknown] {
  switch (path) {
    case '/api/auth/status':
      return [200, { setup: false, authenticated: signedIn, username: signedIn ? USER : '' }];
    case '/api/auth/login': {
      const { username, password } = body as { username?: string; password?: string };
      if (username !== USER || password !== USER) return [401, { error: 'Invalid username or password.' }];
      signedIn = true;
      return [200, { username: USER }];
    }
    case '/api/auth/logout':
      signedIn = false;
      return [200, {}];
  }
  if (!signedIn) return [401, { error: 'Sign in to continue.' }];
  switch (path) {
    case '/api/data': {
      const data: Library & Meta = {
        shows, movies, formats: mockData.formats, revision: 'demo',
        qualities: mockData.qualities, idPrefixes: mockData.idPrefixes,
      };
      return [200, data];
    }
    case '/api/preview':
      return [200, { movie: parts(mockData.preview.movie), show: parts(mockData.preview.show) }];
    case '/api/dirs':
      return [200, { dirs }];
    case '/api/ls': {
      const found = files[query.get('path') ?? ''];
      return found ? [200, { files: found }] : [404, { error: 'No such folder in the demo.' }];
    }
    case '/api/apply':
      return [403, { error: APPLY_MESSAGE }];
    default:
      return [403, { error: 'This is disabled in the demo.' }];
  }
}

/** Replaces window.fetch for /api calls; everything else goes through. */
export function installMock(): void {
  const real = window.fetch.bind(window);
  window.fetch = async (input, init) => {
    const url = new URL(input instanceof Request ? input.url : String(input), location.href);
    if (!url.pathname.startsWith('/api/')) return real(input, init);
    const body: unknown = init?.body ? JSON.parse(String(init.body)) : undefined;
    const [status, data] = answer(url.pathname, url.searchParams, body);
    // A fresh copy each time, so that edits on the page never reach the mock's data.
    return new Response(JSON.stringify(data), { status, headers: { 'Content-Type': 'application/json' } });
  };
}
