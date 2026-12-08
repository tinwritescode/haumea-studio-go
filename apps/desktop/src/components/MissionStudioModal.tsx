import { useState } from "react";
import {
  DEMO_GROVE_MISSION,
  type MissionStateResponse,
  buildMcpClientConfigJson,
} from "../domain";

interface MissionStudioModalProps {
  tauri: boolean;
  missionState: MissionStateResponse | null;
  isLiveRecording: boolean;
  onClose: () => void;
  onPublishMission: (mission: Record<string, unknown>) => Promise<void>;
  onSaveFilterscript: () => Promise<void>;
  onStartPlay: () => Promise<void>;
  onRecordVideo: (mode: "orbit" | "shot" | "replay") => Promise<void>;
  onToggleLiveWebmRecord: () => void;
}

type StudioTab = "mcp" | "filterscript" | "film" | "json";

export function MissionStudioModal({
  tauri,
  missionState,
  isLiveRecording,
  onClose,
  onPublishMission,
  onSaveFilterscript,
  onStartPlay,
  onRecordVideo,
  onToggleLiveWebmRecord,
}: MissionStudioModalProps) {
  const [tab, setTab] = useState<StudioTab>("mcp");
  const [jsonDraft, setJsonDraft] = useState(() =>
    JSON.stringify(missionState?.mission ?? DEMO_GROVE_MISSION, null, 2),
  );
  const [copied, setCopied] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  const socketPath = missionState?.mcp_socket_path ?? "~/.cache/haumea-agent.sock";
  const mcpConfig = buildMcpClientConfigJson(socketPath);

  const runBusy = async (fn: () => Promise<void>) => {
    setErr(null);
    setBusy(true);
    try {
      await fn();
    } catch (e: unknown) {
      setErr(String(e));
    } finally {
      setBusy(false);
    }
  };

  const handlePublishDraft = async () => {
    await runBusy(async () => {
      const parsed: unknown = JSON.parse(jsonDraft);
      if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
        throw new Error("Mission JSON must be an object");
      }
      await onPublishMission(parsed as Record<string, unknown>);
    });
  };

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal studio-modal" onClick={(e) => e.stopPropagation()}>
        <div className="studio-header">
          <h3>Mission &amp; Filterscript MCP Platform</h3>
          <div className="chip-row">
            <button type="button" className={tab === "mcp" ? "active" : ""} onClick={() => setTab("mcp")}>
              MCP Connect
            </button>
            <button
              type="button"
              className={tab === "filterscript" ? "active" : ""}
              onClick={() => setTab("filterscript")}
            >
              Filterscript (.pwn)
            </button>
            <button type="button" className={tab === "film" ? "active" : ""} onClick={() => setTab("film")}>
              Film Studio
            </button>
            <button type="button" className={tab === "json" ? "active" : ""} onClick={() => setTab("json")}>
              Mission Spec
            </button>
          </div>
        </div>

        {err && <div className="arch-issue err">{err}</div>}

        {tab === "mcp" && (
          <div className="studio-body">
            <p className="small muted">
              Connect T3 Code, Claude Code, Codex, or Gemini CLI directly to this live Haumea Studio
              RS instance via <code>haumea-mcp</code>. Missions published by AI appear live in the 3D
              viewport and can be played or filmed immediately.
            </p>
            <textarea rows={10} readOnly value={mcpConfig} />
            <div className="action-row">
              <button
                type="button"
                onClick={() => {
                  void navigator.clipboard?.writeText(mcpConfig).then(() => {
                    setCopied(true);
                    window.setTimeout(() => setCopied(false), 1800);
                  });
                }}
              >
                {copied ? "Copied MCP Config!" : "Copy MCP JSON"}
              </button>
              <button
                type="button"
                disabled={!tauri || busy}
                onClick={() => {
                  setJsonDraft(JSON.stringify(DEMO_GROVE_MISSION, null, 2));
                  void runBusy(() =>
                    onPublishMission(DEMO_GROVE_MISSION as unknown as Record<string, unknown>),
                  );
                }}
              >
                Load Grove Demo Mission
              </button>
              <button
                type="button"
                disabled={!tauri || busy}
                onClick={() => void runBusy(onStartPlay)}
              >
                Play Now
              </button>
            </div>
          </div>
        )}

        {tab === "filterscript" && (
          <div className="studio-body">
            <textarea
              rows={16}
              readOnly
              value={
                missionState?.filterscript_pwn ??
                "// No mission published yet. Load the Grove Demo Mission or publish via MCP."
              }
            />
            <div className="action-row">
              <button
                type="button"
                disabled={!tauri || busy}
                onClick={() => void runBusy(onSaveFilterscript)}
              >
                Save .pwn Filterscript…
              </button>
              <button
                type="button"
                onClick={() => {
                  if (missionState?.filterscript_pwn) {
                    void navigator.clipboard?.writeText(missionState.filterscript_pwn);
                  }
                }}
              >
                Copy .pwn
              </button>
            </div>
          </div>
        )}

        {tab === "film" && (
          <div className="studio-body">
            <p className="small muted">
              Record live gameplay directly from the WebGL2 viewport (.webm) OR render
              hardware-accelerated <code>wgpu</code> + <code>ffmpeg</code> MP4 videos with burned-in
              mission HUD &amp; 2x2 storyboards.
            </p>
            <div className="action-row">
              <button type="button" onClick={onToggleLiveWebmRecord}>
                {isLiveRecording ? "Stop Live REC (.webm)" : "Start Live REC (.webm)"}
              </button>
              <button
                type="button"
                disabled={!tauri || busy}
                onClick={() => void runBusy(() => onRecordVideo("orbit"))}
              >
                Render 360 Orbit (.mp4)
              </button>
              <button
                type="button"
                disabled={!tauri || busy}
                onClick={() => void runBusy(() => onRecordVideo("shot"))}
              >
                Render Mission Shot (.mp4)
              </button>
              <button
                type="button"
                disabled={!tauri || busy}
                onClick={() => void runBusy(() => onRecordVideo("replay"))}
              >
                Render Playtest Replay (.mp4)
              </button>
            </div>
          </div>
        )}

        {tab === "json" && (
          <div className="studio-body">
            <textarea
              rows={15}
              value={jsonDraft}
              onChange={(e) => setJsonDraft(e.target.value)}
            />
            <div className="action-row">
              <button type="button" disabled={!tauri || busy} onClick={() => void handlePublishDraft()}>
                {busy ? "Publishing…" : "Publish Mission to Live Scene"}
              </button>
            </div>
          </div>
        )}

        <div className="action-row">
          <button type="button" onClick={onClose}>
            Close
          </button>
        </div>
      </div>
    </div>
  );
}
