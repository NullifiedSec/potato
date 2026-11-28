# Asset optimization

Milestones 28–30 add opt-in responsive article media and a separate local
asset staging tool. No default website assets or runtime dependencies were
changed. The current content package contract still supports PNG/JPEG only.

## Responsive article images

Add "responsiveImages": true to an article's metadata.json. The Go compiler
re-encodes the original as before, then attempts 480px and 960px wide
derivatives when smaller than the original width and encoded byte count.
The deterministic downscaler averages premultiplied samples, preserving
alpha and avoiding upscaling. Output remains PNG or JPEG; no external
image program is needed for this path. The original is the img src fallback;
graphical variants use width-descriptor srcset and sizes. Terminal output
remains escaped alt text. All URLs are privacy-scoped, fingerprinted and
subject to the existing article publication and ownership checks. No runtime
transformation. Identical encoded bytes of the same type/dimensions may
reuse a key within one translation. No cross-entry public URL deduplication
or packed payload deduplication is implemented.

The existing 32-asset and 32 MiB total-per-entry caps include derivatives.
A candidate that would exceed a cap is skipped; the full original remains
required, so many originals can still fail the build. Output quality of
the simple box-average filter is not equivalent to a high-end resampler.
The sizes attribute assumes the current 48rem article layout. Metadata,
source fingerprints and checkpoint keys cover this opt-in. Existing
articles without the setting render exactly as before.

## Optional local staging

Install the pinned build-only Sass dependency with make asset-tools
(npm ci, no scripts). Run from the project root, choosing a NEW destination
directory under an existing parent, e.g.:

    python3 tools/assets/build.py css path/to/style.scss .build/new-css
    python3 tools/assets/build.py image path/to/photo.jpg .build/new-image
    python3 tools/assets/build.py svg path/to/icon.svg .build/new-svg
    python3 tools/assets/build.py font path/to/font.ttf .build/new-font
    python3 tools/assets/build.py font path/to/font.ttf .build/new-subset --unicodes U+0020-007E,U+0980-09FF,U+200C-200D

Inputs are trusted local developer files, not arbitrary uploads. Outputs
are SHA-256-named artifacts plus manifest.json (completion marker), which
contains source and artifact digests, sizes, and applicable dimensions and
coverage details. Identical name/hash pairs within a staging operation
are emitted only once. Existing destinations are rejected; sources never
overwritten. Failed output creation may leave incomplete staging without
a completion manifest. The manifest is not a dependency lock or signature.
Sass imports and native encoder versions are not automatically incorporated
into the main generation graph. Review outputs before incorporating them
into source assets. In particular, do not copy arbitrary SVG, modern
image formats or fonts into the existing article media directories:
they are intentionally not accepted by the production media contract.

CSS: Dart Sass 1.77.4, exact npm lock, compressed output. Supports SCSS
variables/nesting and local trusted imports. No automatic JS minification,
CSS sanitizer, default stylesheet rewrite or automatic asset graph integration.
This version was available in the local npm cache; no fresh npm audit was run.

Raster: ImageMagick 7.1.2-36, libavif/avifdec 1.4.2 on this workstation.
Explicit PNG/JPEG input coder, bounded input/frame/dimensions/pixels,
encoder memory/map/thread/time limits, orientation correction, metadata
strip, 480/960/original oriented width, no enlargement. Produce
PNG/JPEG fallback plus WebP/AVIF, verify dimensions, format/AVIF brand,
decode and nonopaque output for transparent input. These are trusted local
tools, not an OS sandbox or a hard RSS guarantee. Encoder versions and
quality settings affect results. Modern formats are staged, not automatically
served by the engine; no picture/source runtime integration yet.

SVG: strict UTF-8 XML subset, no declarations/entities/processing
instructions, script, event handlers, foreign namespaces, style,
links/references or animation. Only simple shapes/group/title/desc and
limited geometry/paint attributes, with size/depth/node/geometry caps.
Reject unsupported input instead of trying to sanitize arbitrary SVG.
Not a general SVG optimizer or production SVG admission policy.

Fonts: full WOFF2 conversion via woff2_compress; explicit Unicode subsetting
uses a small build-only C helper compiled against system HarfBuzz subset
(pkg-config, cc, development headers), with script/feature closure,
verification that all requested codepoints present in the original cmap
remain, WOFF2 compression and decompression check. No automatic language
coverage inference: choose ranges for actual content, keep fallback fonts,
and verify licenses before redistribution. No fonts are bundled into the
server by this tool. Font shaping is not proven for all strings.

## Qualification

- SCSS 69 -> 43 bytes; existing 2020-byte base CSS -> 2011 bytes staged.
- Synthetic 1440x960 JPEG (544627 bytes): nine staged derivatives.
  At widths 480/960/1440, JPEG 34976/128725/279206 bytes; WebP
  12584/46066/127052; AVIF 10839/38220/88932. Different encoder quality
  settings; not a perceptual quality comparison. Repeat output hashes
  identical on this toolchain. Separate transparent PNG fixture yielded
  nine nonopaque derivatives across the three formats.
- Local Noto Sans Bengali TTF 143072 bytes -> full WOFF2 56996;
  explicit Bengali/ASCII/joiner subset 50016 bytes, 105 requested source
  codepoints retained, 418 -> 387 glyphs. Local Noto Sans Arabic TTF
  234892 bytes -> subset WOFF2 39052 bytes, 418 requested source codepoints,
  1399 -> 646 glyphs. HarfBuzz 15.2.0; after decompressing WOFF2, two Bengali
  and two Arabic sample strings had matching glyph counts, clusters and
  positions, with no missing glyphs. Not universal shaping coverage.
- SVG allowlist unit tests reject 12 unsafe examples. Valid icon round-trip
  deterministic. Manifest hashes verified; no-overwrite and invalid input
  checks passed.
- Responsive compiler tests cover 480/960/original candidates, duplicate
  images with separate alt text, alpha rounding, all privacy variants and
  terminal fallback. Actual packed package load and HTTP GET/HEAD tests
  verify every derivative's bytes and type, no-store, cross-entry isolation
  and expiration. Original generated 36 files, route inventory, OpenAPI,
  and production executable SHA-256 unchanged. Full Go race/vet/mod verify,
  38 live rejection checks, socket saturation/recovery and shutdown passed.

Evidence: .build/assets-001/ (manifests, staged assets, test.log and
generate.log). No external font redistribution, automatic publication,
browser regression, throughput benchmark or deployment. Remaining asset
work: integrate staged CSS/modern raster/font/SVG assets into the declared
build graph and safe serving contract if the actual application needs them,
and qualify responsive selection, visual quality and accessibility on
real clients.
