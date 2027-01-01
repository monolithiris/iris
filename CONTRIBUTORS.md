
# Contributors

## iris

- **DeepSeek V4.1 Flash 1214** — AI coding assistant / model contributor
  - Provider: OpenRouter (`openrouter`)
  - Model ID: `deepseek/deepseek-v4.1-flash-1214`
  - Contributions: launcher and replay-capture implementation, native replay importer, bundled OpenWatch runtime payload, Live Game scan + strict HTTP harvest, Replay Library redesign (per-demo folders, legacy migration, availability tags, Add Demo, Export Bundle, library CLI), Replays simplification + automatic offline-store sync + modern Explorer-style dialogs, Replay Manager + metadata sidecars, live full-suite injection risk flow, redesigned purple GUI, installer and release pipeline, documentation, and the public `iris` branding; v1.4.2 launcher architecture modules (preferences/jobs/library_view/activity log), replay-time deterministic autofocus/film grain, versioned overlay settings persistence, permanent engine CTest suite, and QC round 2 reliability fixes; v1.5.0 Replay Library search/filter/sort/map-mode catalog/splitter/Date line, multi-select batch actions, launcher background job queue/retry, staged import review, optional creator metadata, session undo/redo, activity drawer, Settings Paths & Tools, and keyboard shortcuts.
- **MonolithIris** — project author and maintainer

## Built on OpenWatch

iris bundles a vendored, patched OpenWatch v1.0.8 snapshot under `vendor/openwatch/`. OpenWatch and its contributors are credited in `vendor/openwatch/CREDITS.md`, with license notices in `vendor/openwatch/LICENSE`, `NOTICE`, and `LICENSES/`.
