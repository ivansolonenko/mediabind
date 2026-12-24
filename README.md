# MediaBind

A small web app for manually binding movies and shows into a library layout with
relative symlinks. It exists for the cases where automated metadata (Sonarr and
friends) gets titles, numbering or release names wrong: you say which file is which,
and MediaBind builds the library from that.

- Backend: Go, a single static binary. Its one dependency is the pure Go SQLite driver `modernc.org/sqlite` (no cgo)
- Frontend: Vue 3 (TypeScript) + Bootstrap 5, built with Vite, embedded in the binary
- State: your configuration in one JSON file, `mediabind.json`, in the root of the media directory, and a SQLite database (the *ledger* of the symlinks it created, and the account) on a volume of its own
- Deployment: read-only distroless container with two mounts, `/data` (the media) and `/var/lib/mediabind` (the database), plus Podman Quadlet units for both

## The page

A transparent **sidebar** on the left has the brand and the links to **Movies**, **Shows** and **Settings**. The pages sit on a raised panel that fills the height of the window; its **navbar** is transparent.
At its left is a button (the `layout-sidebar` icon) that hides and shows the sidebar; at its right are the unsaved-changes status and **Reset** and **Apply**, which work on everything at once. The navbar stays at the top while you scroll. The **theme button** is at the bottom of the sidebar (on the sign-in screen, which has none, it floats at the bottom right),
and cycles light (sun), dark (moon and stars) and system (half circle); the choice is remembered in the browser. In the light theme the page is `#fafafa` with a white panel, in the dark theme `#171717` with a black panel.
On a narrow screen (below 768 pixels) the sidebar waits off screen, the same button slides it in over the page (with a dimmed backdrop, and a background of the page's colour, since the page shows behind it), and a click on the backdrop, a followed link or the Escape key closes it again.
On a wide screen the choice to hide the sidebar is remembered in the browser; on a narrow screen the sidebar always starts out of the way.

The **start page** follows Bootstrap's "Features with title" layout: a welcome on the left, and on the right the number of movies and the number of shows. The lists of movies and shows are sortable by title, year and path.
Everything except the page itself needs an account: see *Authentication*.

## Demo mode

The demo is the front-end on its own, published to GitHub Pages at `https://ivansolonenko.github.io/mediabind/`. It has no server: the browser answers the API calls with made-up data (`web/src/demo/`).

- Sign in with username `demo` and password `demo`.
- Nothing is saved, and a reload signs you out. Theme and sidebar choices are still remembered by the browser.
- **Apply** only reports that applying changes is disabled.
- The fields on the Security page are disabled. The Naming fields can be edited, but the preview always shows the default rules applied to fixed examples.

To run it locally: `cd web && npm run dev:demo`.

It is published by `.github/workflows/pages.yml` on every `v*` tag. Set this up once in the repository: under **Settings → Pages**, choose **GitHub Actions** as the source, and under **Settings → Environments → github-pages**, allow the tag pattern `v*` to deploy.

`web/src/demo/mock-data.json` copies the server's default rules. `server/demo_test.go` fails when they differ.

## How it works

### Movies

A **movie** has a title, year, quality, a path (the library folder, relative to `/data`), an optional movie id, and a link: the source file's path
relative to `/data`, plus an *enabled* checkbox. **Apply** creates, for each enabled movie with a link,

```
/data/<movie path>/<movie folder>/<movie file><ext>  ->  /data/<link path>
```

as a relative symlink. The movie editor shows the link in an accordion whose header displays the link status (Linked, Disabled or Not linked).

### Shows

A **show** has a title, year, quality, a series id, and a path (the library folder it is stored in, relative to `/data`).
A show has **seasons**, and a season has a number (0 = specials), one or more **link paths** (the folders holding the real files)
and a grid of **episodes**:

| Column | Meaning |
|--------|---------|
| checkbox | enable or disable the episode |
| Title | the episode title (used by `{Episode Title}`) |
| Link | the file name to link, found in one of the season's link paths |

Rows are paired by position, and the row position is the episode number (the first row is episode 1, whether or not it is enabled).
Title and Link can each be dragged to reorder independently, so you can slide one column against the other. A fourth column, Adjust, has a button for each file that opens a dialog with its optional quality (see *Quality*).

**Paste** opens a modal for a column. After parsing, the pasted column is paired with the other one by position
(a full outer join), and rows left without a partner are disabled. "Load from link paths" fills the Link column with the files in the season's link paths, naturally sorted.

**Apply** saves everything and syncs symlinks. For each enabled episode (or file, see below) it creates

```
/data/<show path>/<show folder>/<season folder>/<episode file><ext>  ->  /data/<season link path>/<link>
```

as a *relative* symlink, so it stays valid wherever `/data` is mounted. Folder and file names come from the name formats (below).

**Reset** discards all unsaved changes, including format changes. Changes are held in the browser until Apply.

### Several link paths

A season can be assembled from files in several folders, for example `Show.S01.part1` and `Show.S01.part2`, or a folder holding replacement episodes.

- The season form lists its **link paths** (one input each, with **Add link path** and **Remove**). Each episode remembers which one holds its file (`source`, the index
  into that list), so a folder is renamed in one place. With more than one path the paths are numbered `#1`, `#2`, ... and each link cell shows a small `#n` badge
  (hover for the folder).
- The same file name in two folders is two different files. Rows only form a multi-episode file when the name *and* the folder match.
- **Load from link paths** lists every folder in path order (each naturally sorted). With several paths the lines are full paths (`folder/name`), and names that exist in more than one folder are flagged.
- **Pasting** a Link column accepts full paths and bare names. A full path picks its folder; a folder the season does not have yet is added to the link paths
  (a blank path slot is reused first). A bare name is looked up in the folders and assigned to the first one that has it (folder #1 if none does). The modal shows which folders will be added.
- Removing a link path that rows use asks first and clears those rows' links (they become disabled). Rows pointing at later paths are re-indexed.
- Dragging, **+** and **-** move a link together with its folder.

### Multi-episode files

One file can cover several episodes. Give adjacent rows the same Link and they become one file: the symlink is created once, with a combined name.

- On a link cell, hover (or focus) to get **+**, which makes the file also cover the next episode (later links move down one row, and a row is added if needed),
  and **-** on a repeated cell, which removes it from the file again (later links move up). Repeated cells read "same file" and have a bar on the left.
  Pasting a Link column that repeats names in adjacent rows does the same.
- Adjacent means directly next to each other, with the same file (same folder and name). A disabled row inside a group keeps the group together but does not take part in the name, and a row without a link ends the group.
  The same file in non-adjacent rows stays two separate links.
- The episode format is resolved for the first episode, then the **multi-episode part** is appended directly after the first `{Episode}` token for each further episode.
  With the default part `-E{episode:00}`, `S{season:00}E{episode:00}` becomes `S01E01-E02`. Other styles are just other parts:
  `E{episode:00}` gives `S01E01E02` and `-{episode:00}` gives `S01E01-02`. The part may use any episode token and is not trimmed, so ` & E{episode:00}` works.
- **Range only** appends just the last episode when the episodes are consecutive (`S01E01-E03` for three), and lists them all otherwise.
- `{Episode Title}` joins the titles with ` + `, and `{Episode CleanTitle}` cleans the joined text. Only the first `{Episode}` token is extended.

### Safety

- Apply only removes or replaces symlinks that MediaBind itself created (tracked in its ledger), and only if they are still symlinks. Any other symlink in the way is reported and left alone, unless it is broken (its target does not exist), in which case it is replaced.
- New links are created before old ones are removed. While an entry's replacement cannot be created, its old link stays. Another entry does not take over its path until then either. (If both its source and its name changed, a show's old link is still removed.)
- A page that is out of date cannot apply: reload it and make the changes again.
- It never deletes or overwrites regular files. A destination that already exists as a real file is reported and skipped.
- Source files are never modified.
- When a link is dropped, the folders left empty by it are removed: the season and show folders for an episode, the movie folder for a movie.
  The library path is never removed. (A dropped show link is recognised by its show's path, so if that show was deleted too, an empty show folder can remain.)
- Links whose source file is missing, or that would collide with another link, are skipped and reported.
- A link whose name or path is too long for the filesystem is fitted or reported before anything is created (see *Filesystem limits*), and if creating it
  fails after its folders were made, those folders are removed again. Folders that were already there are never touched.

## Name formats

**Settings** (in the sidebar) has a **Naming** page that holds the name formats, in a Movies section and a Shows section. The final path is assembled from them:

| Group | Format | Default |
|-------|--------|---------|
| Movies | Movie folder | `{Movie Title} ({Release Year})` |
| Movies | Movie file | `{Movie Title} ({Release Year}) {Quality Full}` |
| Shows | Show folder | `{Series TitleYear}` |
| Shows | Season folder | `Season {season:00}` |
| Shows | Single episode file | `{Series Title} - S{season:00}E{episode:00} - {Episode Title}` |
| Shows | Multi-episode part | `-E{episode:00}`, plus the *Range only* option (see above) |

The file extension is taken from the linked file. Changes on the Naming page edit the working copy like everything else (the navbar shows "Unsaved changes", Reset reverts them and Apply saves them). The page previews each format using the movie or show being edited (or the first one) and shows errors as you type.
The multi-episode preview uses a three-episode file so the effect of *Range only* is visible.

Tokens are a subset of Sonarr's and Radarr's file name tokens:

| Token | Available in | Result |
|-------|--------------|--------|
| `{Series Title}` | show formats | show title |
| `{Series TitleYear}` | show formats | `Title (Year)`; a trailing `(YYYY)` in the title is not duplicated |
| `{Series TitleWithoutYear}` | show formats | title without a trailing `(YYYY)` |
| `{Series TitleThe}` | show formats | `The Office` becomes `Office, The` |
| `{Series CleanTitle}` | show formats | title with punctuation removed |
| `{Series CleanTitleYear}` | show formats | clean title followed by the year |
| `{Series Year}` | show formats | year |
| `{Movie Title}`, `{Movie TitleThe}`, `{Movie CleanTitle}` | movie formats | the same, for movies (Radarr's tokens) |
| `{Release Year}` | movie formats | the movie's year |
| `{ExternalId}` | all | the show's or movie's id with its prefix, for example `TvdbId-12345`; empty when no id is set |
| `{Quality Full}` | all | quality, for example `WEBDL-1080p` |
| `{Season}` / `{Season:00}` | season folder, episode | season number, optionally zero-padded |
| `{Episode}` / `{Episode:00}` | episode | episode number (row position), optionally zero-padded |
| `{Episode Title}` | episode | episode title |
| `{Episode CleanTitle}` | episode | episode title with punctuation removed |
| `{Original Filename}` | episode, movie | linked file name without extension |

Token names are case sensitive and have exactly three accepted spellings: Title Case as listed above, lowercase and UPPERCASE.
The spelling also selects the case of the value, as in Sonarr: `{Series Title}` keeps the title as entered, `{series title}` lowercases it and
`{SERIES TITLE}` uppercases it. Any other mix, such as `{Series title}` or `{ExternalID}`, is rejected. Numeric tokens accept the same three spellings
(`{Season:00}`, `{season:00}`, `{SEASON:00}`), which all give the same number.
A separator inside the name replaces spaces in the value (`{Series.Title}`, `{Series_Title}`, `{Series-Title}`).
Characters that are not safe in file names are replaced or removed (`:` becomes `-`, and `/ \ * ? " < > |` are dropped or replaced). Tabs and line breaks become spaces, other control characters are dropped, and leading dots are removed so nothing is hidden.
Text around tokens is literal, so Jellyfin style names work: `{Series TitleYear} [{externalid}]` gives `Show (2010) [tvdbid-12345]`.
When there is no external id, groups left empty by it (`[]`, `()`, `{}`) are dropped together with the space before them, so the same format gives `Show (2010)`.

Title tokens (`{Series Title}`, `{Movie Title}`, `{Episode Title}`, `{Original Filename}` and their variants) take a length in characters, as in Sonarr:
`{Episode Title:40}` keeps at most 40 characters, the last one being `…` when the title was cut. The year in `TitleYear` tokens is never part of the cut.
Other tokens do not take a length. The Naming page shows the size of every resolved name in bytes, at the right end of its preview line, next to the filesystem's limit.

## Filesystem limits

Filesystems limit a single name to **255 bytes** (bytes, not characters: a CJK character is 3 bytes, an emoji 4) and Linux limits a whole path to **4095 bytes**.
Some filesystems are stricter (eCryptfs allows about 143 bytes per name). MediaBind asks the filesystem of `/data` for its name limit at startup and logs both limits.

Before touching the disk, Apply works out every link's path and makes it fit:

1. **Names are fitted.** A folder or file name that is too long is shortened by cutting titles, in this order: episode titles (all joined titles of a multi-episode file count as one),
   then the series or movie title, then `{Original Filename}`. The longest title in a group is cut first, no title is cut below 12 bytes before the next group is touched, and a cut never splits a character.
   Cut titles end with `…`. The extension, season and episode numbers, year, quality and external id are never cut.
   The Apply report says how many names were shortened, and the Naming page marks previews that are.
2. **What cannot be fitted is reported**, with sizes, before anything is created: for example `"Library name…" is 300 bytes, limit 255 (45 over)` for a library path component that is too long,
   `path is 4100 bytes, limit 4095 (5 over); shorten the library path or the folder formats`, or `episode file is 290 bytes, limit 255 (35 over) even after shortening titles`.
3. **If the disk still refuses** (for example a symlink target longer than the filesystem allows), the error is short and does not repeat the path, and the folders created for that link are removed again.

The Apply banner shows the first 10 problems; the server log has all of them.

`MAX_NAME_BYTES` and `MAX_PATH_BYTES` can lower the limits, for example to 260 if the library is read from Windows over SMB. They cannot raise them.
The path limit counts the data directory as the container sees it (`/data/...`); a reader on the host sees a different prefix.

## Fields

**Shows**
- **Title**, **Year**, **Path**, **Quality**: required. Quality is chosen from Sonarr's quality names (`SDTV` through `Bluray-2160p Remux`, plus `Raw-HD`).
- **Series id**: optional. A prefix dropdown (`ImdbId`, `TvdbId`, `TmdbId`, `TvMazeId`, or *Custom*) followed by the id.
- **Season quality** and **episode quality**: optional, chosen from the same list. See *Quality* below.

**Movies**
- **Title**, **Year**, **Quality**, **Path**: required.
- **Movie id**: optional, with a prefix dropdown (`ImdbId`, `TmdbId`, `TvdbId`, or *Custom*).
- **Link path**: required while the movie is enabled.

For both ids: `ImdbId` ids must look like `tt1234567`, and `TvdbId`, `TmdbId` and `TvMazeId` ids must be digits. A custom prefix may contain letters, digits and underscores.
The id is stored as a `[prefix, id]` pair. A prefix that is not in the dropdown, an empty one included, shows as *Custom*.

**Quality.** The show's quality is the default, a season can override it for its episodes, and an episode can override both. `{Quality Full}` uses the most specific one.
In the Adjust dialog the quality starts at "Default (…)", which shows what the episode would inherit. The Adjust button is filled when an episode has its own quality. Quality belongs to the file, not to the row: it moves with the Link when you drag it,
is copied by **+**, is cleared when the link is cleared or pasted over, and is only editable on the first row of a multi-episode file.
If rows that share one file disagree, the first override among them wins.

Season numbers must be whole numbers, 0 or greater, and unique within a show; a duplicate is flagged in the form as you type, and rejected on Apply.
Link paths must be unique within a season. A blank path is fine until an enabled episode uses it, and every episode's `source` must point at an existing path.

## Data file

`/data/mediabind.json`:

```json
{
  "shows": [
    {
      "id": "lq3x8k2a1b9c",
      "title": "The Show",
      "year": 2010,
      "path": "tv",
      "quality": "WEBDL-1080p",
      "seriesId": ["TvdbId", "12345"],
      "seasons": [
        {
          "id": 1,
          "quality": "",
          "linkPaths": ["downloads/The.Show.S01", "downloads/The.Show.S01.fixes"],
          "episodes": [
            { "enabled": true, "title": "Pilot", "link": "the.show.s01e01.mkv", "source": 0, "quality": "" },
            { "enabled": true, "title": "Second", "link": "the.show.s01e02.mkv", "source": 1, "quality": "Bluray-1080p" }
          ]
        }
      ]
    }
  ],
  "movies": [
    {
      "id": "lq3x9d0f4e7a",
      "title": "The Movie",
      "year": 1999,
      "path": "movies",
      "quality": "Bluray-1080p",
      "movieId": ["TmdbId", "603"],
      "enabled": true,
      "link": "downloads/The.Movie.1999/the.movie.mkv"
    }
  ],
  "formats": {
    "movie": {
      "folder": "{Movie Title} ({Release Year})",
      "file": "{Movie Title} ({Release Year}) {Quality Full}"
    },
    "show": {
      "folder": "{Series TitleYear}",
      "season": "Season {season:00}",
      "singleEpisode": "{Series Title} - S{season:00}E{episode:00} - {Episode Title}",
      "multiEpisode": { "part": "-E{episode:00}", "range": false }
    }
  }
}
```

The file holds only what you configure, so all of it can be edited by hand; it is validated on Apply. An older file may still contain a `links` key; it is ignored and dropped on the next save.

## Authentication

The whole API needs a signed-in session. Only the page itself (it holds no secrets) and `/api/health` (the container's health check has no cookie, and it reveals nothing) are open.

- **First run.** While there is no account, the page shows a sign-up form (username and password); after that it shows a sign-in form. There is **one account**, and the database itself refuses a second row.
  Whoever opens the page first creates the account, so keep a new installation on localhost (the Quadlet publishes on `127.0.0.1`) until you have signed up. The server logs a message while there is no account.
- **Passwords** are stored only as argon2id hashes (19 MiB of memory, 2 passes, 1 thread, a random 16-byte salt per password), computed by `golang.org/x/crypto/argon2`.
  The hash string carries its parameters (`$argon2id$v=19$m=19456,t=2,p=1$salt$hash`), and each one is checked with its own. At most two hashes run at once.
  A password is at least 8 and at most 128 characters, with no composition rules, and must differ from the username. The username is 3 to 64 characters and is matched without regard to case.
- **Sessions.** A sign-in creates a random 256-bit session id; only its SHA-256 is stored, so a copy of the database yields no live sessions. The cookie is `HttpOnly` and `SameSite=Lax`, gets `Secure`
  (and the `__Host-` prefix) over HTTPS, and the id changes at every sign-in and password change. A session ends after 7 days without use and after 30 days in any case; changing the password signs every other session out.
  When a session ends while you are working, the sign-in page appears again and what you have in the page, unsaved changes included, is kept.
- **Guessing is slowed down.** Sign-in, sign-up and the current-password checks allow a burst of 5 per client and then one every 30 seconds, with a cap over all clients. It delays and never locks, so nobody can lock you out.
  A wrong username and a wrong password give the same answer and take the same time. The log records the client address and the outcome, never a username or password.
- **Cross-site requests.** Every state-changing request must be JSON, and is refused when the browser says it comes from another site (`Sec-Fetch-Site`, `Origin`).
- **Headers.** Every response carries a Content-Security-Policy (`default-src 'self'`, no framing, no inline scripts, no `eval`: templates are compiled ahead of time), `X-Content-Type-Options: nosniff`,
  `X-Frame-Options: DENY` and `Referrer-Policy: no-referrer`. API responses are never cached.
- **HTTPS.** MediaBind does not terminate TLS. Over plain HTTP the password travels in clear text, so use it on localhost or put a reverse proxy with HTTPS in front. Set `TRUST_PROXY=1` only when such a proxy sets
  `X-Forwarded-Proto`, `X-Forwarded-Host` and `X-Forwarded-For` (the last address, the one the proxy appended, is the client).
- **Lost password.** `podman exec mediabind /app/mediabind -reset-auth` removes the account and all sessions; the page then asks for a new account. Whoever can run that already controls the container.
- **Change username or password** under Settings, Security. Both ask for the current password. They save at once and are not part of Reset and Apply.

## Settings

Settings (in the sidebar) has **Bootstrap nav pills** along the top to switch between its pages:

- **Naming**: the movie and show name formats (see *Name formats*).
- **Security**: the signed-in username with a Sign out button, and forms to change the username and the password.

## The database

MediaBind keeps what is not configuration in one SQLite database, `mediabind.db`, in `DB_DIR` (`/var/lib/mediabind` in the container): the account (see above) and a *ledger* of the symlinks it created, so that it knows
exactly what it may remove later. It is on its own volume and not in the media directory, which may be a network mount. SQLite does not belong on one. The file is created readable by its owner only (mode 0600), since it holds a password hash.

- **Crash safe.** Apply writes its intent to the ledger first: links to remove are marked `removing`, links to create are recorded as `pending`. Only then does it touch the disk,
  and afterwards it marks links `present` (or forgets them) in groups of 200. If the process dies at any point, the next Apply finishes or undoes what was left,
  because every step can safely be repeated. If the database cannot be written, Apply stops before it changes anything.
- **Each ledger row** has the destination (`dest`) and source (`src`) relative to `/data`, a state, and the movie or show (and season) it belongs to.
- **No migrations.** The tables are created when they are missing, so a database from an earlier build of the same schema version simply gains the account tables and keeps its links.
  A database with a higher schema version is refused with a message; delete the file to start over. The old `links` in `mediabind.json` are not imported.
- **If the volume is lost**, the configuration is still in the JSON, so Apply works out every wanted link again and takes over the existing links that match. What cannot be recovered
  is the record of links belonging to shows or movies that were removed from the configuration earlier; those are left on disk. Apply shows a notice when the ledger is empty although the saved configuration should have links.
  The account is lost too, so the page asks for a new one.
- **Backup.** Stop the service, then `podman volume export mediabind -o mediabind.tar`. MediaBind checkpoints the database when it stops, so the stopped volume is one complete file.
  The backup contains the password hash and session hashes: treat it as a secret.
- **Inspecting it.** The image has no shell or `sqlite3`; copy `mediabind.db` out of the volume and open it with any SQLite tool.

## Running

### Podman Quadlet

1. Get the image, either `podman pull ghcr.io/ivansolonenko/mediabind:latest` or `make image` to build `localhost/mediabind:latest`.
2. Copy **both** `mediabind.container` and `mediabind.volume` to `~/.config/containers/systemd/` (rootless).
3. Edit `mediabind.container`: set the host media directory in the `/data` `Volume=`, the uid/gid to match the owner of that directory, and `Image=` if you use the registry image.
4. `systemctl --user daemon-reload && systemctl --user start mediabind`
5. Open <http://127.0.0.1:8080> and create the account.

The container runs with a read-only root filesystem, no capabilities and no-new-privileges, and writes only to its two mounts: `/data` (the media) and
`/var/lib/mediabind` (the database, from the `mediabind` volume that `mediabind.volume` creates). The volume unit sets no user or group: a rootless Podman volume belongs to the user who runs it,
and `UserNS=keep-id` in the container unit maps that user to the container's uid. The service stops with an error that names the mount if the ledger folder is missing or not writable.
It has a built-in health check (`/app/mediabind -healthcheck`), because the distroless image has no shell; it also fails when the database does not answer.
Symlinks are relative, so the source and destination folders must both be under the `/data` mount.

### Docker / Podman directly

```sh
podman run -d --name mediabind --read-only --cap-drop=ALL \
  --user 1000:1000 -p 127.0.0.1:8080:8080 \
  -v /srv/media:/data -v mediabind:/var/lib/mediabind \
  ghcr.io/ivansolonenko/mediabind:latest
```

### Configuration

| Variable | Default | Meaning |
|----------|---------|---------|
| `DATA_DIR` | `/data` | media directory; `mediabind.json` is stored here |
| `DB_DIR` | `/var/lib/mediabind` | folder of the database, `mediabind.db` (ledger and account); must be writable and on local storage |
| `LISTEN` | `:8080` | listen address |
| `MAX_NAME_BYTES` | filesystem's, at most 255 | lowers the limit for one file or folder name, in bytes (at least 32) |
| `MAX_PATH_BYTES` | 4095 | lowers the limit for a whole path including `/data`, in bytes (at least 32) |
| `TRUST_PROXY` | off | `1` to believe `X-Forwarded-Proto`, `-Host` and `-For` from a reverse proxy you control |

There are no secrets in the environment or in `mediabind.json`; the only credential is the account in the database.

## API

| Method | Path | Purpose |
|--------|------|---------|
| GET | `/api/auth/status` | `{ setup, authenticated, username }`; open |
| POST | `/api/auth/signup` | create the account; only while there is none |
| POST | `/api/auth/login` | sign in |
| POST | `/api/auth/logout` | end the session |
| POST | `/api/auth/username` | change the username (needs the current password) |
| POST | `/api/auth/password` | change the password (needs the current password) |
| GET | `/api/data` | shows, movies, formats, quality list, id prefixes and the name and path limits |
| POST | `/api/apply` | validate, save and sync symlinks; returns the saved data and a report |
| POST | `/api/preview` | resolve all formats against a sample show and movie, fitted like Apply, with sizes |
| GET | `/api/ls?path=` | list files in a directory, naturally sorted |
| GET | `/api/dirs` | directories up to three levels deep, for path suggestions |
| GET | `/api/health` | health check; open; fails when the database does not answer |

## Project layout

```
server/   Go backend (package main): API, validation, naming templates, symlink sync, the SQLite database (db.go, ledger.go),
          authentication (auth.go, password.go, users.go), tests
web/      front-end (Vue + Bootstrap in TypeScript, built with Vite): src/, tests/, and embed.go, which embeds dist/ into the binary
```

## Development

```sh
make deps     # one-time, needs network: fetch the Go dependencies, write go.sum (commit go.mod and go.sum)
make web      # install the front-end packages and build web/dist (needs Node 24 and npm)
make run      # serve ./sample on :8080, with the database in ./sample-db
make test     # go vet, go test the type check (vue-tsc) and the front-end tests (Vitest)
make image    # build the container image
```

For front-end work, `cd web && npm run dev` serves the page with hot reload and passes `/api` to a server started with `make run`.

Requires Go 1.26 or newer: `go.mod` says `go 1.26.0`, which `make deps` raised to what the SQLite driver needs, and CI and the container build follow it. Build the binary with `go build -o mediabind ./server`. Run `make web` before `go build`. `web/dist` is git-ignored; the container build makes its own. `web/package-lock.json` is committed.

## CI and releases

GitHub Actions workflows in `.github/workflows`:

- **CI** (`ci.yml`) runs on pull requests and pushes to `main`: a check that `go.mod` and `go.sum` are complete, vet, Go and front-end tests, and a build. On `main` it also publishes a multi-arch
  (amd64, arm64) image to `ghcr.io/ivansolonenko/mediabind` tagged `edge` and with the commit SHA.
- **Release** (`release.yml`) runs when a tag matching `v*` is pushed:

  ```sh
  git tag v1.0.0 && git push origin v1.0.0
  ```

  It runs the tests, pushes the image tagged `1.0.0`, `1.0`, `1` and `latest` (the major tag is skipped for `v0.x`, and pre-release tags such as `v1.0.0-rc.1`
  do not get `latest`), then creates a GitHub release with notes taken from [CHANGELOG.md](CHANGELOG.md) (the run stops early if it has no section for the version) and these assets: Linux binaries for amd64 and arm64, a
  Quadlet unit pinned to that release's image plus the `mediabind.volume` unit, and `SHA256SUMS`.

Workflows use the built-in `GITHUB_TOKEN`; no extra secrets are needed. After the first image push, set the package's visibility in the
GitHub package settings if you want it public.

## License

[MIT](LICENSE)

The container image (in `/app`) and the release archives include `THIRD_PARTY_NOTICES.txt`, generated from the dependencies by `web/notices.mjs` and `scripts/notices.sh`. `make notices` writes it locally.
