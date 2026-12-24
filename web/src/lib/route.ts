// Routes: #/  #/shows  #/shows/new  #/shows/<id>  the same for movies, and
// #/settings  #/settings/naming  #/settings/security.
export type Page = 'home' | 'shows' | 'movies' | 'settings';
export type Section = 'naming' | 'security';
export interface Route { page: Page; section?: Section; mode?: 'new' | 'edit'; id?: string }

export function parseRoute(hash: string): Route {
  let m = hash.match(/^#\/settings(?:\/(naming|security))?$/);
  if (m) return { page: 'settings', section: (m[1] || 'naming') as Section };
  m = hash.match(/^#\/(shows|movies)(?:\/(.+))?$/);
  if (!m) return { page: 'home' };
  const page = m[1] as Page;
  if (!m[2]) return { page };
  if (m[2] === 'new') return { page, mode: 'new' };
  return { page, mode: 'edit', id: decodeURIComponent(m[2]) };
}
