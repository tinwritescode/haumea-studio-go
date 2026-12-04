# Haumea Studio RS

A Rust + Tauri v2 + WebGL2 rewrite of [Haumea Studio](https://github.com/Haumea-Team/Haumea-Studio) for GTA San Andreas / SA-MP / open.mp map editing — built with **drop-in Namaka MCP protocol compatibility** (`HAUMEA_IPC/1` over Unix socket & authenticated loopback TCP).

## Highlights

- **Pure-Rust GTA SA Asset & World Core (`haumea-core`)**
  - Parses `IMG` v1/v2 archives, `IDE`, text & binary `IPL`, `COL` v1–v4 (with name-first collision resolution, `LOD*` filtering, non-collidable alpha-overlay handling, and exact raycasting), `enex` interiors, and RenderWare `DFF` / `TXD` (DXT1/DXT3/DXT5/PAL8/BGRA).
  - Exact SA-MP Euler (`R = Rz * Rx * Ry`) ↔ RenderWare conjugated quaternion math + GTA SA IPL heading-only quaternion quirk.
  - Full Pawn import/export (Native & Streamer, `CreateDynamicObjectEx`, `SetDynamicObjectMaterial`, `SetDynamicObjectMaterialText` with proper `\n` escaping, vehicles, actors, pickups, 3D labels, checkpoints, gangzones, map icons, NPCs, `RemoveBuildingForPlayer`) plus MTA `.map` and `.ipl` import and `MapCheck` validation.
  - Multi-material `HM3M` binary mesh packing and `HMTX` RGBA8 texture streaming.
- **Full Namaka MCP IPC Compatibility (`haumea-ipc`)**
  - Drop-in backend for unmodified Namaka MCP servers (`105` tools verified E2E).
  - Supports both GUI mode and `--background` / `haumea-headless` worker mode.
  - Hardened Unix domain socket (`0o600` socket, `0o700` newly created parent dir) and constant-time authenticated loopback TCP (`HAUMEA_AUTH/1`, 32–256 byte tokens), bounded worker concurrency with RAII slot guards, single-active-session exclusivity, and Z-buffered 3D perspective software PNG captures.
- **Tauri v2 + Three.js WebGL2 Desktop Editor (`apps/desktop`)**
  - Native Z-up GTA San Andreas viewport with Orbit + WASD/QE fly camera and Move/Rotate `TransformControls` gizmo.
  - **Multi-material DFF rendering** (`HM3M` groups + per-slot TXD textures) for both GTA SA world buildings and placed map objects.
  - Live `SetDynamicObjectMaterial` per-slot texture/color overrides, live `SetDynamicObjectMaterialText` HTML5 Canvas rendering onto signboards, and real `THREE.PointLight` fixtures for SA-MP lights (`19281`–`19284`, `19295`–`19298`) and street lamps.
  - Auto-mounts GTA SA & workspace paths from `workspace.cfg` or `--game` / `HAUMEA_GAME_DIR`.

## Architecture

```text
haumea-studio-rs/
├── crates/
│   ├── haumea-core/      # IMG, IDE, IPL, COL, RW DFF/TXD, HM3M, Pawn/MTA parser & exporter, MapCheck
│   └── haumea-ipc/       # HAUMEA_IPC/1 protocol, Namaka dispatcher, 3D software capture, haumea-headless CLI
├── apps/
│   └── desktop/          # Tauri v2 shell (src-tauri/) + React 19 / TypeScript / Three.js WebGL2 UI (src/)
├── tests/
│   ├── fixtures/         # Synthetic GTA SA generator & golden Pawn roundtrip maps
│   └── verify_namaka_mcp.py
└── docs/
    └── RUST_TAURI_PORT.md
```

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
./target/release/haumea-headless --game "/path/to/GTA San Andreas" --agent-socket ~/.cache/haumea-agent.sock
```

### Run Tests & Checks

```bash
# Frontend
pnpm --dir apps/desktop typecheck
pnpm --dir apps/desktop test
pnpm --dir apps/desktop build

# Rust workspace
cargo clippy --workspace --all-targets -- -D warnings
cargo test --workspace
```

## Credits & License

Haumea Studio RS is a clean-room Rust + Tauri v2 port inspired by and compatible with [Haumea Studio](https://github.com/Haumea-Team/Haumea-Studio) (Copyright © `itsneufox` and contributors, built on `librw` and `librwgta` by `aap`).

Licensed under the **GNU General Public License v2.0 or later (`GPL-2.0-or-later`)** — see [LICENSE](LICENSE).
