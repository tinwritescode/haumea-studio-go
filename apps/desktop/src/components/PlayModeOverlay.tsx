import { useEffect, useRef, useState } from "react";
import type { PlayInput, PlaySession } from "../domain";

interface PlayModeOverlayProps {
  session: PlaySession;
  onStep: (input: PlayInput) => void;
  onStop: () => void;
  onRecordReplay: () => void;
}

export function PlayModeOverlay({
  session,
  onStep,
  onStop,
  onRecordReplay,
}: PlayModeOverlayProps) {
  const [cmdText, setCmdText] = useState("");
  const [dialogInput, setDialogInput] = useState("");
  const [selectedListItem, setSelectedListItem] = useState(0);
  const keysRef = useRef<Set<string>>(new Set());
  const onStepRef = useRef(onStep);
  onStepRef.current = onStep;
  const dialogOpenRef = useRef(false);
  dialogOpenRef.current = session.active_dialog !== null;

  useEffect(() => {
    setSelectedListItem(0);
    setDialogInput("");
    if (session.active_dialog !== null) {
      keysRef.current.clear();
    }
  }, [session.active_dialog?.dialog_id]);

  // Real-time WASD + Shift movement and F/E interaction loop
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      if (target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA")) {
        return;
      }
      const k = e.key.toLowerCase();
      if (k === "f" || k === "e") {
        if (e.repeat) return;
        e.preventDefault();
        onStepRef.current({ action: "interact" });
        return;
      }
      if (["w", "a", "s", "d", "shift"].includes(k)) {
        keysRef.current.add(k);
      }
    };
    const onKeyUp = (e: KeyboardEvent) => {
      keysRef.current.delete(e.key.toLowerCase());
    };
    const onBlur = () => {
      keysRef.current.clear();
    };
    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("keyup", onKeyUp);
    window.addEventListener("blur", onBlur);

    const timer = window.setInterval(() => {
      if (dialogOpenRef.current) return;
      const ks = keysRef.current;
      let dx = 0;
      let dy = 0;
      if (ks.has("w")) dy += 1;
      if (ks.has("s")) dy -= 1;
      if (ks.has("d")) dx += 1;
      if (ks.has("a")) dx -= 1;
      if (dx !== 0 || dy !== 0) {
        onStepRef.current({
          action: "move_vector",
          dx,
          dy,
          sprint: ks.has("shift"),
          dt: 0.12,
        });
      }
    }, 120);

    return () => {
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("keyup", onKeyUp);
      window.removeEventListener("blur", onBlur);
      window.clearInterval(timer);
    };
  }, []);

  const submitCommand = () => {
    const trimmed = cmdText.trim();
    if (!trimmed) return;
    onStep({ action: "command", text: trimmed.startsWith("/") ? trimmed : `/${trimmed}` });
    setCmdText("");
  };

  const dlg = session.active_dialog;
  const listLines = dlg && dlg.style === "list" ? dlg.body.split(/\r?\n/).filter(Boolean) : [];

  return (
    <div className="play-overlay">
      {/* Top Mission HUD */}
      <div className="play-hud-top">
        <div className="play-objective">
          <span className="play-badge">PLAY MODE</span>
          <strong>{session.objective}</strong>
          {session.completed && <span className="play-pass">MISSION PASSED</span>}
        </div>
        <div className="play-stats">
          <span>${session.money.toLocaleString()}</span>
          <span>Score: {session.score}</span>
          <span>HP: {Math.round(session.health)}</span>
          {session.in_vehicle_model !== null && <span>VEH #{session.in_vehicle_model}</span>}
          <span>{session.elapsed_sec.toFixed(1)}s</span>
          <button type="button" onClick={onRecordReplay}>
            Save Replay MP4
          </button>
          <button type="button" className="danger-btn" onClick={onStop}>
            Exit Play
          </button>
        </div>
      </div>

      {/* Center GameText */}
      {session.game_text && (
        <div className="play-gametext">{session.game_text.replace(/~[a-zA-Z]~/g, "")}</div>
      )}

      {/* Interactive SA-MP Dialog */}
      {dlg && (
        <div className="play-dialog">
          <div className="play-dialog-title">{dlg.title}</div>
          {dlg.style === "list" ? (
            <div className="play-dialog-list">
              {listLines.map((line, idx) => (
                <button
                  key={`${idx}-${line}`}
                  type="button"
                  className={selectedListItem === idx ? "active" : ""}
                  onClick={() => setSelectedListItem(idx)}
                >
                  {line}
                </button>
              ))}
            </div>
          ) : (
            <pre className="play-dialog-body">{dlg.body}</pre>
          )}
          {(dlg.style === "input" || dlg.style === "password") && (
            <input
              type={dlg.style === "password" ? "password" : "text"}
              value={dialogInput}
              onChange={(e) => setDialogInput(e.target.value)}
              placeholder="Enter response…"
            />
          )}
          <div className="action-row">
            <button
              type="button"
              onClick={() =>
                onStep({
                  action: "dialog_respond",
                  button: 1,
                  listitem: selectedListItem,
                  input_text: dialogInput,
                })
              }
            >
              {dlg.button1 || "OK"}
            </button>
            {dlg.button2 && (
              <button
                type="button"
                onClick={() =>
                  onStep({
                    action: "dialog_respond",
                    button: 0,
                    listitem: selectedListItem,
                    input_text: dialogInput,
                  })
                }
              >
                {dlg.button2}
              </button>
            )}
          </div>
        </div>
      )}

      {/* Bottom Chat + Controls */}
      <div className="play-chat-box">
        <div className="play-chat-log">
          {session.chat_log.slice(-6).map((c, idx) => (
            <div key={`${c.time_sec}-${idx}`} className="play-chat-line">
              {c.text}
            </div>
          ))}
        </div>
        <div className="play-cmd-row">
          <input
            type="text"
            value={cmdText}
            onChange={(e) => setCmdText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") submitCommand();
            }}
            placeholder="Command (e.g. /groveexpress, /stopmission) — WASD move, Shift sprint, F/E interact"
          />
          <button type="button" onClick={submitCommand}>
            Send
          </button>
          <button type="button" onClick={() => onStep({ action: "interact" })}>
            Interact (F/E)
          </button>
        </div>
      </div>
    </div>
  );
}
