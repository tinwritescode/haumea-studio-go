# Haumea Studio Go

A fast, reliable **Go + Wails v2 + WebGL2** implementation of [Haumea Studio](https://github.com/Haumea-Team/Haumea-Studio) for **GTA San Andreas / SA-MP / open.mp** map and mission authoring — featuring a **pure-Go textured 3D offscreen renderer**, **native MCP mission platform**, **drop-in Namaka IPC compatibility** (`HAUMEA_IPC/1` over Unix socket & authenticated loopback TCP), and **100.0% Go statement test coverage**.

![Haumea Studio — Grove Street 3D preview](docs/images/grove-preview-after.png)

---

## Architecture

| Package / Binary | Purpose |
| --- | --- |
| `pkg/math3d` | Exact SA-MP Euler (`R = Rz * Rx * Ry`) ↔ RenderWare conjugated quaternion math & IPL heading-only quaternion quirk |
| `pkg/gta` | GTA SA & SA-MP asset parsers (`IMG` v1/v2, `IDE`, text/binary `IPL`, `enex`, `COL` v1–v4 + embedded `COL3`, RenderWare `DFF`/`TXD` with DXT1/3/5/PAL8/BGRA, `IFP` `ANP3`/`ANPK` + CPU skinning & vehicle wheel instancing, 0.3.DL `artconfig.txt` custom models, `HM3D`/`HM3M`/`HMTX` binary encoders) |
| `pkg/scene` | `MapDocument`, `PlacedObject`, `RemovedBuilding`, material overrides (slots 0–15), undo/redo (128 steps), and per-agent scratch sessions |
| `pkg/pawn` | Lossless Native & Streamer Pawn import/export + MTA `.map` / `.ipl` import with idempotent golden roundtrips |
| `pkg/mapcheck` | SA-MP/open.mp entity limits, finite bounds, model verification, and COL-backed ground support evaluation |
| `pkg/mission` | `MissionSpec` validation & entity sync, `.pwn` Filterscript generator & static analyzer + `pawncc` runner, Scene Architecture DAG + Mermaid export, autonomous collision-grounded Playtest engine |
| `pkg/render` | Pure-Go 5×7 SA-MP colored bitmap font, PNG writer, textured DFF+TXD 3D software rasterizer, studio turntable previewer, and `ffmpeg` MP4/GIF + 2×2 storyboard recorder |
| `pkg/ipc` | `HAUMEA_IPC/1` framed Unix/TCP server & client + all 99 Namaka & mission commands |
| `pkg/mcp` | Native MCP JSON-RPC 2.0 stdio server exposing 14 `haumea_*` tools, 4 resources, and 2 prompts (auto live-IPC or embedded fallback) |
| `pkg/desktop` | Wails-bound desktop backend (`App`) + `/api/binary/*` HTTP asset middleware for raw `HM3D`/`HM3M`/`HMTX` streaming |
| `cmd/haumea-desktop` | Native Wails v2 desktop shell embedding `apps/desktop/dist` |
| `cmd/haumea-headless` | Headless Namaka IPC worker & `--pawn-roundtrip` CLI |
| `cmd/haumea-mcp` | Standalone / live-bridge MCP stdio server binary |

---

## Quick Start

### Prerequisites

- Go 1.26+
- Node.js 22+ & `pnpm` 12+
- Python 3.10+ (for synthetic GTA SA test fixtures)
- Optional: `ffmpeg` (for MP4/GIF video recording), `wails` CLI v2 (for packaged `.app` bundles)
- **Linux**: `libwebkit2gtk-4.1-dev libgtk-3-dev pkg-config`

### Build & Run Desktop App (Wails v2)

```bash
# 1. Install & build the WebGL2 frontend
pnpm --dir apps/desktop install
pnpm --dir apps/desktop build

# 2. Build the standalone Wails v2 desktop binary (macOS)
go build -tags desktop,production -o bin/haumea-desktop ./cmd/haumea-desktop
# (On Linux with webkit2gtk-4.1, add webkit2_41: -tags desktop,production,webkit2_41)

# 3. Launch with your GTA San Andreas folder (or auto-load from workspace.cfg)
./bin/haumea-desktop --game "/path/to/GTA San Andreas" --open "/path/to/map.pwn"
```

### Run Headless / Namaka Background Worker

```bash
go build -o bin/haumea-headless ./cmd/haumea-headless
./bin/haumea-headless \
  --game "/path/to/GTA San Andreas" \
  --workspace "/path/to/openmp/Server" \
  --agent-socket ~/.cache/haumea-agent.sock
```

### Run Native MCP Server

```bash
go build -o bin/haumea-mcp ./cmd/haumea-mcp
./bin/haumea-mcp --game "/path/to/GTA San Andreas"
```

### Run Tests (100% Go Statement Coverage) & Golden Pawn Roundtrips

```bash
# Frontend
pnpm --dir apps/desktop typecheck
pnpm --dir apps/desktop test
pnpm --dir apps/desktop build

# Go workspace (100.0% statement coverage across all packages)
go vet ./...
go test -coverprofile=coverage.out ./...
go tool cover -func=coverage.out | tail -n 1

# Golden Pawn roundtrips
go build -o bin/haumea-headless ./cmd/haumea-headless
mkdir -p /tmp/rt_v1 /tmp/rt_v2
for f in hv_rotation.pwn hv_native.pwn hv_streamer.pwn hv_removals.pwn; do
  ./bin/haumea-headless --pawn-roundtrip "tests/fixtures/pawn/maps/$f" "/tmp/rt_v1/$f"
  ./bin/haumea-headless --pawn-roundtrip "/tmp/rt_v1/$f" "/tmp/rt_v2/$f"
  diff -u "/tmp/rt_v1/$f" "/tmp/rt_v2/$f"
done
```

---

## Credits & License

Haumea Studio Go is a clean-room Go + Wails v2 port inspired by and compatible with [Haumea Studio](https://github.com/Haumea-Team/Haumea-Studio) (Copyright © `itsneufox` and contributors, built on `librw` and `librwgta` by `aap`).

Licensed under the **GNU General Public License v2.0 or later (`GPL-2.0-or-later`)** — see [LICENSE](LICENSE).
