# Static console snapshot

These pages are generated, not hand-edited:

```bash
go run ./scripts/pagesdemo
```

The generator builds `gokata` and `gokata-web`, seeds a fixed run store,
starts both on loopback, captures the console pages and rewrites absolute
links so the snapshot works under a subpath. Every seeded date is fixed and
templ's generated element ids are renumbered, so two runs produce identical
files.

CI regenerates the snapshot before deploying Pages and fails on a diff, so
commit the output whenever a console template changes.
