# Self-hosted Dubarr UI fonts — sources and licences

These 18 WOFF2 files are the six typefaces used by the three Dubarr UI theme families. They are
served locally from `/fonts/*.woff2` and declared in `frontend/src/themes.css`; no runtime request
leaves the app.

- **Upstream source folder:** `/tmp/opencode/wt-proto-foundation/prototypes/_shared/fonts/`
  (prototype foundation bundle, fetched 2026-12-22 from the Google Fonts CSS2 API with a modern
  Chrome User-Agent, `latin` + `latin-ext` subsets only, files copied byte-identically).
- **Subsets:** `latin` and `latin-ext` (Polish diacritics) only; other upstream subsets were
  discarded.
- **License:** every family is distributed under the **SIL Open Font License, Version 1.1**
  (OFL-1.1). Font files are redistributed unmodified from Google Fonts; this repository only
  renames the downloaded files and declares local `@font-face` rules.

## Families

| Family | Theme role | Files / weights | Upstream | License | Copyright / upstream note |
|---|---|---|---|---|---|
| `Bricolage Grotesque` | Hi-Fi UI + headings | `BricolageGrotesque-normal-{latin,latin-ext}.woff2` (2), normal variable 200–800 | [CSS2 request](https://fonts.googleapis.com/css2?family=Bricolage+Grotesque:wght@200..800&display=swap) · [family page](https://fonts.google.com/specimen/Bricolage+Grotesque) | SIL Open Font License 1.1 | Copyright 2022 The Bricolage Grotesque Project Authors (https://github.com/ateliertriay/bricolage) |
| `DM Mono` | Hi-Fi readouts / mono | `DMMono-normal-{400,500}-{latin,latin-ext}.woff2` (4), normal 400 and 500 | [CSS2 request](https://fonts.googleapis.com/css2?family=DM+Mono:wght@400;500&display=swap) · [family page](https://fonts.google.com/specimen/DM+Mono) | SIL Open Font License 1.1 | Copyright 2020 The DM Mono Project Authors (https://www.github.com/googlefonts/dm-mono) |
| `Cormorant Garamond` | Nocturne display | `CormorantGaramond-{normal,italic}-{latin,latin-ext}.woff2` (4), 500 and 600 normal + italic (upstream variable file) | [CSS2 request](https://fonts.googleapis.com/css2?family=Cormorant+Garamond:ital,wght@0,500;0,600;1,500;1,600&display=swap) · [family page](https://fonts.google.com/specimen/Cormorant+Garamond) | SIL Open Font License 1.1 | Copyright 2015 the Cormorant Project Authors (github.com/CatharsisFonts/Cormorant) |
| `Manrope` | Nocturne UI / body | `Manrope-normal-{latin,latin-ext}.woff2` (2), normal variable 200–800 | [CSS2 request](https://fonts.googleapis.com/css2?family=Manrope:wght@200..800&display=swap) · [family page](https://fonts.google.com/specimen/Manrope) | SIL Open Font License 1.1 | Copyright 2018 The Manrope Project Authors (https://github.com/googlefonts/manrope) |
| `Newsreader` | The Ledger display | `Newsreader-{normal,italic}-{latin,latin-ext}.woff2` (4), normal + italic variable 200–800 | [CSS2 request](https://fonts.googleapis.com/css2?family=Newsreader:ital,wght@0,200..800;1,200..800&display=swap) · [family page](https://fonts.google.com/specimen/Newsreader) | SIL Open Font License 1.1 | Copyright 2020 The Newsreader Project Authors (http://github.com/productiontype/Newsreader) |
| `Instrument Sans` | The Ledger UI / body | `InstrumentSans-normal-{latin,latin-ext}.woff2` (2), normal variable 400–700 | [CSS2 request](https://fonts.googleapis.com/css2?family=Instrument+Sans:wght@400..700&display=swap) · [family page](https://fonts.google.com/specimen/Instrument+Sans) | SIL Open Font License 1.1 | Copyright 2022 The Instrument Sans Project Authors (https://github.com/Instrument/instrument-sans) |
