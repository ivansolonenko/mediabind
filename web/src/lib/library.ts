import type { Formats, Movie, Season, Show } from './types';

export const uid = (): string => Date.now().toString(36) + Math.random().toString(36).slice(2, 8);
export const clone = <T>(o: T): T => JSON.parse(JSON.stringify(o));
// Folder paths are compared without surrounding or repeated slashes and "." segments.
export const normPath = (p: string): string => p.trim().replace(/\\/g, '/').split('/').filter((x) => x && x !== '.').join('/');

// Key order must match the Go structs so dirty-checking by JSON string works.
const DEFAULT_SHOW_PREFIX = 'TvdbId';
const DEFAULT_MOVIE_PREFIX = 'TmdbId';
export const newSeason = (id: number): Season => ({ id, quality: '', linkPaths: [''], episodes: [] });
export const newShow = (): Show => ({
  id: uid(), title: '', year: '', path: '',
  quality: '', seriesId: [DEFAULT_SHOW_PREFIX, ''],
  seasons: [newSeason(1)],
});
export const newMovie = (): Movie => ({
  id: uid(), title: '', year: '', path: '',
  quality: '', movieId: [DEFAULT_MOVIE_PREFIX, ''],
  enabled: true, link: '',
});
export const isBlankShow = (s: Show) =>
  !s.title.trim() && !String(s.year).trim() && !s.path.trim() &&
  !s.quality && !s.seriesId[1].trim() &&
  s.seasons.every((se) => !se.episodes.length && se.linkPaths.every((p) => !p.trim()));
export const isBlankMovie = (m: Movie) =>
  !m.title.trim() && !String(m.year).trim() && !m.path.trim() &&
  !m.quality && !m.movieId[1].trim() && !m.link.trim();

export const linkedCount = (s: Show) => s.seasons.reduce((n, se) =>
  n + se.episodes.filter((e) => e.enabled && e.title !== null && e.link !== null).length, 0);
export const movieStatus = (m: Movie) => {
  const hasLink = m.link.trim() !== '';
  if (m.enabled && hasLink) return { label: 'Linked', cls: 'text-bg-success' };
  return { label: hasLink ? 'Disabled' : 'Not linked', cls: 'text-bg-secondary' };
};


export const emptyFormats = (): Formats => ({
  movie: { folder: '', file: '' },
  show: { folder: '', season: '', singleEpisode: '', multiEpisode: { part: '', range: false } },
});
