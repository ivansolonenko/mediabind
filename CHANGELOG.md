# Changelog

Each release's notes are its section here. Add the section before tagging.

## [1.0.0]

MediaBind is a self-hosted web app that binds movies and shows into a library layout with relative symlinks, for when Sonarr or Radarr get the metadata wrong.

- Go server with a SQLite ledger that tracks the links it creates
- Vue 3 and TypeScript front-end, built with Vite and embedded in the binary
- Configurable name formats, fitted to filesystem length limits
- Single account with argon2id password hashing
- Read-only distroless container with Podman Quadlet units
- CI and release workflows, and a demo published to GitHub Pages

---

**Full Changelog**: https://github.com/ivansolonenko/mediabind/commits/v1.0.0
