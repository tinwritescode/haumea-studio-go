# Haumea Studio RS — AI Mission & Filterscript MCP Platform

Haumea Studio RS ships a native **Model Context Protocol (MCP)** JSON-RPC 2.0 stdio server (`haumea-mcp`) so AI agents in **T3 Code**, **Claude Code**, **Codex**, and **Gemini CLI** can author, publish, playtest, film, and inspect SA-MP / open.mp Filterscripts end-to-end.

## Architecture

```mermaid
flowchart LR
    AI["T3 Code / Claude / Codex / Gemini"] <-->|"MCP JSON-RPC 2.0 (stdio)"| MCP["haumea-mcp"]
    MCP <-->|"HAUMEA_IPC/1 (Live Desktop Sync)"| Desktop["haumea-desktop (Tauri v2 + WebGL2)"]
    MCP -.->|"Auto-fallback when Desktop closed"| Core["haumea-core + wgpu + ffmpeg"]
    Desktop --> Play["Live Play Mode (WASD + Dialogs + Vehicles)"]
    Desktop --> Arch["Scene Architecture Visualizer (Zones + Flow DAG)"]
    Desktop --> Film["Machinima & Gameplay Film Studio (.webm / .mp4)"]
    Core --> PWN["Leak-free SA-MP / open.mp Filterscript (.pwn)"]
```

## Quick Setup

### 1. Build `haumea-mcp`

```bash
cargo build --release -p haumea-mcp
```

Binary location: `./target/release/haumea-mcp`.

### 2. Connect to T3 Code / Claude Code / Codex / Gemini

```json
{
  "mcpServers": {
    "haumea-studio": {
      "command": "/path/to/haumea-studio-rs/target/release/haumea-mcp",
      "args": []
    }
  }
}
```

- **Live Desktop Mode (default)**: When `haumea-desktop` is open, every MCP tool call syncs live into the 3D viewport over `~/.cache/haumea-agent.sock` — click **Play** to play immediately, open **Arch** to inspect Scene Architecture, or click **REC** to capture gameplay.
- **Standalone / Headless Mode**: Pass `--standalone --game "/path/to/GTA San Andreas"` (or let `haumea-mcp` auto-fallback when Desktop is closed using `workspace.cfg`).

## Available MCP Tools (14)

| Tool | Purpose |
| :--- | :--- |
| `haumea_status` | Connection mode (`live_ipc` / `embedded`), mounted GTA SA game, map, active mission & play state |
| `haumea_survey_area` | Real GTA SA elevation grid + native IPL buildings + placed objects + optional `wgpu` overview PNG |
| `haumea_search_assets` | Search GTA SA / SA-MP / 0.3.DL models, textures, and interiors |
| `haumea_scene_batch` | Atomic scene edits (place, move, delete, clear) with automatic scratch-session handling |
| `haumea_scene_architecture` | Full Scene Architecture: Zones -> Groups -> Entities, Mission Flow DAG, SA-MP limits, grounding, Mermaid |
| `haumea_publish_mission` | Publish a `MissionSpec` live to the 3D scene, validate links, generate `.pwn` Filterscript (+ optional `pawncc`) |
| `haumea_get_mission` | Read current `MissionSpec`, generated `.pwn` source, and diagnostics |
| `haumea_export_filterscript` | Export & statically analyze `.pwn` Filterscript (optionally write to disk & run `pawncc`) |
| `haumea_import_filterscript` | Import & statically audit an existing `.pwn` Filterscript (commands, dialogs, cleanup warnings) |
| `haumea_playtest_run` | Autonomous GTA-COL playtest runner with assertions + optional `.mp4`/`.gif` replay & 2x2 storyboard |
| `haumea_play_step` | Interactive step-by-step Play Mode control (`start`, `command`, `move_to`, `interact`, `dialog_respond`, `enter_vehicle`, `tick`) |
| `haumea_record_video` | `wgpu` + `ffmpeg` video renderer (`orbit`, `shot`, or `replay`) with HUD burn-in & 2x2 storyboard |
| `haumea_capture_view` | Single high-res `wgpu` 3D PNG screenshot from any pose or active player POV |
| `haumea_environment` | Set GTA SA time of day, weather, and live editor camera focus |

## MCP Resources & Prompts

- **Resources**: `haumea://scene/architecture`, `haumea://mission/current`, `haumea://mission/filterscript.pwn`, `haumea://playtest/state`
- **Prompts**: `create_mission_filterscript`, `audit_filterscript`
