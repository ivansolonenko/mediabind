// The shapes the server sends and accepts. Kept in step with the Go structs by hand.

/** One row of a season: a title and a file, paired by position. */
export interface Episode {
  enabled: boolean;
  title: string | null;
  link: string | null;
  /** Index into the season's linkPaths. */
  source: number;
  quality: string;
}
export interface Season { id: number; quality: string; linkPaths: string[]; episodes: Episode[] }
/** [prefix, id] */
export type ExternalIdPair = [string, string];
interface Entry { id: string; title: string; year: number | string; path: string; quality: string }
export interface Show extends Entry { seriesId: ExternalIdPair; seasons: Season[] }
export interface Movie extends Entry { movieId: ExternalIdPair; enabled: boolean; link: string }

export interface Formats {
  movie: { folder: string; file: string };
  show: { folder: string; season: string; singleEpisode: string; multiEpisode: { part: string; range: boolean } };
}
export interface Library {
  shows: Show[];
  movies: Movie[];
  formats: Formats;
  /** Identifies the saved configuration; Apply must send the one it is based on. */
  revision: string;
}
export interface Meta { qualities: string[]; idPrefixes: { show: string[]; movie: string[] } }
export interface Report {
  created: number;
  removed: number;
  kept: number;
  errors: string[];
  notice?: string;
  shortened?: number;
}
export interface PreviewPart { value: string; error?: string; bytes: number; limit: number; shortened?: boolean }
export interface Sample {
  show: {
    title: string; year: number; quality: string; seriesId: ExternalIdPair;
    season: number; episode: number; episodeTitle: string; file: string;
  };
  movie: { title: string; year: number; quality: string; movieId: ExternalIdPair; file: string };
}

/** A pasted file name and the link path it is in. */
export interface PastedLink { source: number; link: string }
