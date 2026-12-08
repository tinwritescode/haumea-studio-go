import { useState } from "react";
import type { SceneArchitecture } from "../domain";

interface ArchitecturePanelProps {
  architecture: SceneArchitecture | null;
  activeStageId: string | null;
  onRefresh: () => void;
  onFocusPosition: (pos: [number, number, number]) => void;
  onSelectObject: (id: number) => void;
  onOpenMissionStudio: () => void;
}

export function ArchitecturePanel({
  architecture,
  activeStageId,
  onRefresh,
  onFocusPosition,
  onSelectObject,
  onOpenMissionStudio,
}: ArchitecturePanelProps) {
  const [copied, setCopied] = useState(false);

  if (!architecture) {
    return (
      <div className="arch-panel">
        <p className="muted small">No scene architecture snapshot yet.</p>
        <button type="button" onClick={onRefresh}>
          Analyze Scene
        </button>
      </div>
    );
  }

  const { summary, zones, flow_nodes, flow_edges, issues, mermaid } = architecture;
  const nodePos = new Map<string, { x: number; y: number }>();
  const rowH = 54;
  const svgW = 246;
  const maxLayer = flow_nodes.reduce((m, n) => Math.max(m, n.layer), 0);
  const svgH = Math.max(120, (maxLayer + 1) * rowH + 24);

  for (const n of flow_nodes) {
    const x = n.lane === 0 ? 12 : 142;
    const y = 12 + n.layer * rowH;
    nodePos.set(n.id, { x, y });
  }

  const copyMermaid = () => {
    void navigator.clipboard?.writeText(mermaid).then(() => {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    });
  };

  return (
    <div className="arch-panel">
      <div className="arch-header">
        <strong>{summary.mission_title ?? summary.map_name}</strong>
        <div className="chip-row">
          <button type="button" onClick={onRefresh}>
            Refresh
          </button>
          <button type="button" onClick={copyMermaid}>
            {copied ? "Copied!" : "Mermaid"}
          </button>
        </div>
      </div>

      {/* Resource budgets */}
      <div className="arch-budgets">
        {summary.budgets
          .filter((b) => b.count > 0 || b.kind === "object" || b.kind === "vehicle")
          .map((b) => (
            <span key={b.kind} className="arch-pill">
              {b.kind}: <b>{b.count}</b>
              {b.limit !== null ? `/${b.limit}` : ""}
            </span>
          ))}
        <span className="arch-pill">
          ground ok: <b>{summary.grounding.grounded}</b>
        </span>
        {summary.grounding.floating + summary.grounding.buried > 0 && (
          <span className="arch-pill arch-pill-warn">
            warn: <b>{summary.grounding.floating + summary.grounding.buried}</b>
          </span>
        )}
      </div>

      {/* Issues */}
      {issues.length > 0 && (
        <div className="arch-issues">
          {issues.map((iss, idx) => (
            <div
              key={`${iss.code}-${idx}`}
              className={`arch-issue ${iss.severity === "error" ? "err" : "warn"}`}
            >
              [{iss.severity.toUpperCase()}] {iss.message}
            </div>
          ))}
        </div>
      )}

      {/* Mission Flow Graph */}
      <div className="arch-section">
        <div className="arch-section-title">
          <span>Mission Flow ({summary.stage_count} stages)</span>
          <button type="button" onClick={onOpenMissionStudio}>
            Mission / MCP
          </button>
        </div>
        {flow_nodes.length === 0 ? (
          <p className="muted small">
            No mission published yet. Connect T3 Code / Claude / Codex / Gemini via MCP or load the
            demo mission.
          </p>
        ) : (
          <svg
            className="arch-svg"
            viewBox={`0 0 ${svgW} ${svgH}`}
            width="100%"
            height={Math.min(340, svgH)}
          >
            {flow_edges.map((e, i) => {
              const a = nodePos.get(e.from);
              const b = nodePos.get(e.to);
              if (!a || !b) return null;
              const x1 = a.x + 56;
              const y1 = a.y + 34;
              const x2 = b.x + 48;
              const y2 = b.y;
              return (
                <line
                  key={`${e.from}-${e.to}-${i}`}
                  x1={x1}
                  y1={y1}
                  x2={x2}
                  y2={y2}
                  stroke={e.kind === "uses_entity" ? "#64748b" : "#38bdf8"}
                  strokeDasharray={e.kind === "uses_entity" ? "3 3" : undefined}
                  strokeWidth={1.4}
                />
              );
            })}
            {flow_nodes.map((n) => {
              const p = nodePos.get(n.id);
              if (!p) return null;
              const isStageActive =
                activeStageId !== null && n.id === `stage:${activeStageId}`;
              const w = n.lane === 0 ? 118 : 94;
              const fill = isStageActive
                ? "#065f46"
                : n.kind === "start"
                  ? "#1d4ed8"
                  : n.kind === "complete"
                    ? "#15803d"
                    : n.kind === "entity"
                      ? "#334155"
                      : "#1e293b";
              const stroke = isStageActive ? "#34d399" : "#475569";
              return (
                <g
                  key={n.id}
                  transform={`translate(${p.x}, ${p.y})`}
                  style={{ cursor: n.position ? "pointer" : "default" }}
                  onClick={() => {
                    if (n.position) onFocusPosition(n.position);
                  }}
                >
                  <rect width={w} height={34} rx={5} fill={fill} stroke={stroke} strokeWidth={1.3} />
                  <text x={6} y={14} fill="#f8fafc" fontSize={10} fontWeight={600}>
                    {n.label.slice(0, 17)}
                  </text>
                  <text x={6} y={27} fill="#94a3b8" fontSize={8.5}>
                    {n.subtitle.slice(0, 20)}
                  </text>
                </g>
              );
            })}
          </svg>
        )}
      </div>

      {/* Zones -> Groups -> Elements */}
      <div className="arch-section">
        <div className="arch-section-title">
          <span>Spatial Zones ({zones.length})</span>
        </div>
        <div className="arch-zone-list">
          {zones.map((z) => (
            <div key={z.id} className="arch-zone-card">
              <div className="arch-zone-head">
                <button
                  type="button"
                  className="arch-zone-link"
                  onClick={() => onFocusPosition(z.center)}
                  title="Fly camera to zone"
                >
                  {z.name} ({z.element_ids.length})
                </button>
                <span className="muted small">{z.role}</span>
              </div>
              {z.groups.map((g) => (
                <div key={g.name} className="arch-group-row">
                  <span className="small">{g.name}</span>
                  <div className="chip-row">
                    {g.element_ids.slice(0, 6).map((eid) => (
                      <button
                        key={eid}
                        type="button"
                        className="tiny-chip"
                        onClick={() => onSelectObject(eid)}
                      >
                        #{eid}
                      </button>
                    ))}
                    {g.element_ids.length > 6 && (
                      <span className="muted small">+{g.element_ids.length - 6}</span>
                    )}
                  </div>
                </div>
              ))}
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
