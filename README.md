# Haumea Studio RS

A fast, reliable **Rust + Tauri v2 + WebGL2 + `wgpu`** rewrite of [Haumea Studio](https://github.com/Haumea-Team/Haumea-Studio) for **GTA San Andreas / SA-MP / open.mp** map authoring — with **hardware-accelerated offscreen 3D previews** and **drop-in Namaka MCP compatibility** (`HAUMEA_IPC/1` over Unix socket & authenticated loopback TCP).

![Haumea Studio RS — Grove Street live wgpu preview](docs/images/grove-preview-after.png)

*Live `wgpu` preview on Grove Street: textured GTA SA world IPL geometry, grounded streetlamp, 4-wheel Infernus (`vehicle.txd`), upright animated Actor (`DANCING/dnce_M_a`) & NPC (`PED/IDLE_stance`), `{RRGGBB}` 3D Text Label, translucent Checkpoint, MapIcon beacon, and an intentionally floating `@float` crate.*

---

## Visual Preview Overhaul (`wgpu` GPU Renderer)

Haumea Studio RS renders offscreen scene captures and studio asset turntables directly on the GPU via `wgpu` (Metal on macOS, Vulkan/DX12 on Linux/Windows) with an automatic textured DFF+TXD software fallback for headless GPU-less CI environments.

| Before (COL Box Rasterizer) | After (`wgpu` Textured DFF + TXD) |
| :---: | :---: |
| ![Before preview on Grove Street](docs/images/grove-preview-before.png) | ![After preview on Grove Street](docs/images/grove-preview-after.png) |

### Studio Asset Turntables (`asset_preview`)

| Object (`1232` Streetlamp) | Skinned Ped (`105` FAM1) | Vehicle (`411` Infernus, 4-Wheel) | Custom 0.3.DL (`farm_scarecrow`) |
| :---: | :---: | :---: | :---: |
| ![Streetlamp turntable](docs/images/asset-streetlamp.png) | ![Ped turntable](docs/images/asset-ped.png) | ![Vehicle turntable](docs/images/asset-vehicle.png) | ![Custom 0.3.DL turntable](docs/images/asset-custom-03dl.png) |

---

## Features

### Pure-Rust GTA SA / SA-MP / open.mp Core (`haumea-core`)
- **Full GTA SA & SA-MP Asset Parsing**: Reads `IMG` v1/v2 archives (`gta3.img`, `SAMP.img`, `SAMPCOL.img`, `custom.img`), `IDE`, text & binary `IPL`, `COL` v1–v4 (including embedded `COL3`), `enex` interiors, and RenderWare `DFF` / `TXD` (DXT1/DXT3/DXT5/PAL8/BGRA), plus header-only TXD texture name scanning for instant Texture Browser search.
- **Custom 0.3.DL Workspace Models**: Automatically mounts `artconfig.txt` and loose `.dff`/`.txd` assets from `models/` or `Server/models/` (including embedded `COL3` collisions) with `mount_epoch` cache invalidation on workspace switches.
- **`.ifp` Animation Parser & CPU Skinning**: Parses `anim/ped.ifp` and `anim/anim.img` (`ANP3`/`ANPK`) together with RenderWare `HAnim` / `Skin` PLG hierarchies for upright bind poses, live animation playback/scrubbing, and Pawn export/import (`Apply(Dynamic)ActorAnimation` and `NPC_ApplyAnimation`).
- **Exact Math & Lossless Pawn Roundtrips**: Exact SA-MP Euler (`R = Rz * Rx * Ry`) ↔ RenderWare conjugated quaternion math + IPL heading-only quaternion quirk, and lossless Native/Streamer Pawn import & export for Objects (Material slots 0–15 + MaterialText `0xAARRGGBB`), Vehicles, Actors, NPCs, Pickups, 3D Text Labels, Checkpoints (normal & race), GangZones, MapIcons (`0xRRGGBBAA`), and `RemoveBuildingForPlayer` — preserving `world_id`, `interior_id`, and Incognito `STREAMER_*_SD` stream distances.

### Grounding Support Validation (`@float`)
- **Automatic Floating / Buried Warnings**: Raycasts against GTA world collisions (respecting `RemoveBuildingForPlayer`) and stacked placed objects within compatible `(world_id, interior_id)` scopes (`SupportScope`) to warn whenever a ground-expected element is floating, buried, or unsupported.
- **Smart Exemptions & Explicit Opt-Out**: Naturally exempts non-grounded elements (3D Text Labels, MapIcons, GangZones, Sounds, Areas, Pathpoints, hanging SA-MP light bulbs). Any component intentionally placed in mid-air can be marked `allow_floating=1` (or `grounded=0`), which persists cleanly in Pawn via `// @float`.
- **Surfaced Everywhere**: Available in `Map Check`, Namaka MCP (`validate`, `validate_zone`, `analyze_placement`), and live Desktop GUI warning badges + Inspector banner with 1-click **Snap Ground** / **Allow Floating** and a persistent checkbox.

### Tauri v2 + Three.js WebGL2 Desktop Editor (`apps/desktop`)
- **Live Camera-Driven GTA World Streaming**: Streams textured GTA SA buildings continuously as you orbit or fly (WASD/QE) — even on an empty map — with Interiors teleport (`enex`), Goto XYZ, Day/Night lighting slider, and click-to-pick `RemoveBuildingForPlayer` with restore.
- **Complete Element Authoring & Gizmos**: Quick-create, Move/Rotate `TransformControls` gizmo, and dedicated Inspector panels for all 9 element types, including Material slots 0–15 + Texture Browser, live Canvas MaterialText previews, `.ifp` Animation Viewer (play/pause/loop/scrub/apply), and an in-app **`wgpu` MCP Preview** modal.
- **Bidirectional IPC Camera & Scene Sync**: Changes from Namaka MCP agents and GUI edits stay synchronized in real time via monotonic `scene_revision` and `camera_revision`.

### Drop-in Namaka MCP Backend (`haumea-ipc`)
- Compatible with unmodified Namaka MCP servers in both GUI mode and `--background` / `haumea-headless` worker mode.
- Real perspective solid-geometry raycasting for `screen_grid`, `wgpu` offscreen `capture_pose` / `asset_preview`, hardened Unix domain socket (`0o600`), constant-time authenticated loopback TCP (`HAUMEA_AUTH/1`), bounded worker concurrency, and single-active-session exclusivity.

### AI Mission & Filterscript MCP Platform (`haumea-mcp`, Play Mode, Scene Architecture & Film Studio)
- **Native MCP JSON-RPC 2.0 Server (`haumea-mcp`)**: Connect **T3 Code**, **Claude Code**, **Codex**, or **Gemini CLI** directly via stdio (14 tools, 4 resources, 2 workflow prompts). Automatically attaches live to an open Desktop instance for real-time 3D viewport updates, or falls back cleanly to embedded mode when headless. See [docs/MCP_PLATFORM.md](docs/MCP_PLATFORM.md).
- **Publish & Generate Playable Filterscripts**: Author multi-stage missions (`interact_actor`, `dialog_choice` with branching, `pickup`, `enter_vehicle`, `enter_checkpoint`, `command`, `timer`) synced with ground-snapped 3D entities and compiled into leak-free SA-MP / open.mp `.pwn` Filterscripts (`OnFilterScriptInit` / `OnFilterScriptExit` cleanup, dialogs, commands, rewards) plus static `.pwn` auditing and optional `pawncc` compilation.
- **Play Mode & Autonomous AI Playtesting**: Play missions directly inside Haumea Studio RS with WASD/Shift movement, F/E interaction, vehicle entry, SA-MP dialogs, live chat/command bar, and GTA SA collision grounding — OR let AI run scripted `haumea_playtest_run` suites with assertions.
- **Scene Architecture Visualizer**: Interactive `Arch` tab and `haumea_scene_architecture` MCP tool exposing Zone → Group → Entity hierarchy, clickable Mission Flow SVG DAG (with live stage highlighting in Play Mode), SA-MP resource budgets, grounding health, and Mermaid export.
- **Machinima & Gameplay Film Studio**: Record live WebGL2 gameplay (`REC` → `.webm`) or render hardware-accelerated `wgpu` + `ffmpeg` `.mp4`/`.gif` videos (`orbit`, keyframed `shot`, or `replay` of any playtest run) with burned-in HUD captions and 2x2 storyboard contact sheets.

---

## Architecture

```text
haumea-studio-rs/
├── crates/
│   ├── haumea-core/          # IMG, IDE, IPL, COL, IFP, RW DFF/TXD/Skin, HM3M, Pawn/MTA, MapCheck & SupportScope
│   └── haumea-ipc/           # HAUMEA_IPC/1 server, Namaka dispatcher, wgpu + software renderer, bitmap_font, haumea-headless
├── apps/
│   └── desktop/              # Tauri v2 shell (src-tauri/) + React 19 / TypeScript / Three.js WebGL2 editor (src/)
├── tests/
│   ├── fixtures/             # Synthetic GTA SA generator & golden Pawn roundtrip maps
│   └── verify_namaka_mcp.py
└── docs/
    ├── RUST_TAURI_PORT.md
    └── images/               # Before/After & asset turntable screenshots
```

---

## Quick Start

### Prerequisites

- Rust stable (`edition = "2024"`, Rust 1.85+)
- Node.js 20+ & `pnpm` 9+
- Python 3.10+ (for synthetic test fixtures)
- **Linux**: `libwebkit2gtk-4.1-dev libgtk-3-dev libayatana-appindicator3-dev librsvg2-dev patchelf`

### Build & Run Desktop App

```bash
# 1. Install & build the WebGL2 frontend
pnpm --dir apps/desktop install
pnpm --dir apps/desktop build

# 2. Build the standalone Tauri v2 release binary (with embedded frontend assets)
cargo build --release -p haumea-desktop --features custom-protocol

# 3. Launch with your GTA San Andreas folder (or auto-load from workspace.cfg)
./target/release/haumea-desktop --game "/path/to/GTA San Andreas" --open "/path/to/map.pwn"
```

### Run Headless / Namaka Background Worker

```bash
cargo build --release -p haumea-ipc --bin haumea-headless
./target/release/haumea-headless \
  --game "/path/to/GTA San Andreas" \
  --workspace "/path/to/openmp/Server" \
  --agent-socket ~/.cache/haumea-agent.sock
```

### Run Tests & Golden Pawn Roundtrips

```bash
# Frontend
pnpm --dir apps/desktop typecheck
pnpm --dir apps/desktop test
pnpm --dir apps/desktop build

# Rust workspace
cargo clippy --workspace --all-targets -- -D warnings
cargo test --workspace

# Golden Pawn roundtrips
cargo build -p haumea-ipc --bin haumea-headless
for f in hv_rotation.pwn hv_native.pwn hv_streamer.pwn hv_removals.pwn; do
  ./target/debug/haumea-headless --pawn-roundtrip "tests/fixtures/pawn/maps/$f" "/tmp/rt1_$f"
  ./target/debug/haumea-headless --pawn-roundtrip "/tmp/rt1_$f" "/tmp/rt2_$f"
  diff -u "/tmp/rt1_$f" "/tmp/rt2_$f"
done
```

---

## Credits & License

Haumea Studio RS is a clean-room Rust + Tauri v2 port inspired by and compatible with [Haumea Studio](https://github.com/Haumea-Team/Haumea-Studio) (Copyright © `itsneufox` and contributors, built on `librw` and `librwgta` by `aap`).

Licensed under the **GNU General Public License v2.0 or later (`GPL-2.0-or-later`)** — see [LICENSE](LICENSE).
