import { useState } from "react";
import type {
  AnimSummary,
  ElementKind,
  GameSummary,
  ModelCategory,
  ModelDef,
  PlacedObject,
  RemovedBuilding,
  SceneArchitecture,
} from "../domain";
import type { AnimPlaybackState } from "../viewport/SceneViewport";
import { ArchitecturePanel } from "./ArchitecturePanel";

type LeftTab = "scene" | "arch" | "assets" | "anims";

interface LeftSidebarProps {
  tauri: boolean;
  game: GameSummary | null;
  objects: readonly PlacedObject[];
  removals: readonly RemovedBuilding[];
  groundWarnings: ReadonlyMap<number, string>;
  architecture: SceneArchitecture | null;
  activeStageId: string | null;
  selectedId: number | null;
  selectedObj: PlacedObject | null;
  modelQuery: string;
  modelCategory: ModelCategory;
  models: readonly ModelDef[];
  animLibraries: readonly string[];
  selectedAnimLib: string;
  anims: readonly AnimSummary[];
  animPlayback: AnimPlaybackState | null;
  onSelectObject: (id: number) => void;
  onQuickCreate: (kind: ElementKind, modelId?: number) => void;
  onRestoreRemoval: (removalId: number) => void;
  onModelQueryChange: (q: string) => void;
  onModelCategoryChange: (cat: ModelCategory) => void;
  onSelectAnimLib: (lib: string) => void;
  onAnimPlaybackChange: (next: AnimPlaybackState | null) => void;
  onApplyAnimToSelected: (lib: string, name: string) => void;
  onRefreshArchitecture: () => void;
  onFocusPosition: (pos: [number, number, number]) => void;
  onOpenMissionStudio: () => void;
}

const KIND_BADGE: Record<ElementKind, string> = {
  object: "OBJ",
  label: "3DT",
  actor: "ACT",
  npc: "NPC",
  vehicle: "VEH",
  pickup: "PKP",
  checkpoint: "CP",
  gangzone: "GZ",
  mapicon: "ICN",
  class: "CLS",
  pathpoint: "PTH",
  sound: "SND",
  area: "ARE",
};

const CATEGORIES: { id: ModelCategory; label: string }[] = [
  { id: "all", label: "All" },
  { id: "object", label: "Objects" },
  { id: "ped", label: "Peds" },
  { id: "vehicle", label: "Vehicles" },
  { id: "samp", label: "SA-MP" },
  { id: "custom", label: "0.3.DL" },
];

export function LeftSidebar({
  tauri,
  game,
  objects,
  removals,
  groundWarnings,
  architecture,
  activeStageId,
  selectedId,
  selectedObj,
  modelQuery,
  modelCategory,
  models,
  animLibraries,
  selectedAnimLib,
  anims,
  animPlayback,
  onSelectObject,
  onQuickCreate,
  onRestoreRemoval,
  onModelQueryChange,
  onModelCategoryChange,
  onSelectAnimLib,
  onAnimPlaybackChange,
  onApplyAnimToSelected,
  onRefreshArchitecture,
  onFocusPosition,
  onOpenMissionStudio,
}: LeftSidebarProps) {
  const [tab, setTab] = useState<LeftTab>("scene");
  const [quickModelId, setQuickModelId] = useState("19353");
  const [animQuery, setAnimQuery] = useState("");

  const filteredAnims = anims.filter((a) =>
    animQuery.trim().length === 0
      ? true
      : a.name.toLowerCase().includes(animQuery.trim().toLowerCase()),
  );

  const canAnimateSelected =
    selectedObj !== null && (selectedObj.kind === "actor" || selectedObj.kind === "npc");

  const startAnimPreview = (a: AnimSummary) => {
    onAnimPlaybackChange({
      targetId: canAnimateSelected ? selectedObj.id : null,
      library: a.library,
      name: a.name,
      duration: a.duration,
      playing: true,
      looped: true,
      speed: animPlayback?.speed ?? 1,
      timeSec: 0,
    });
  };

  return (
    <aside className="panel panel-left">
      <div className="tab-bar">
        <button
          type="button"
          className={tab === "scene" ? "active" : ""}
          onClick={() => setTab("scene")}
        >
          Scene ({objects.length})
        </button>
        <button
          type="button"
          className={tab === "arch" ? "active" : ""}
          onClick={() => {
            setTab("arch");
            onRefreshArchitecture();
          }}
        >
          Arch
        </button>
        <button
          type="button"
          className={tab === "assets" ? "active" : ""}
          onClick={() => setTab("assets")}
        >
          Assets
        </button>
        <button
          type="button"
          className={tab === "anims" ? "active" : ""}
          onClick={() => setTab("anims")}
        >
          Anims ({animLibraries.length})
        </button>
      </div>

      {tab === "arch" && (
        <section className="panel-section grow">
          <ArchitecturePanel
            architecture={architecture}
            activeStageId={activeStageId}
            onRefresh={onRefreshArchitecture}
            onFocusPosition={onFocusPosition}
            onSelectObject={onSelectObject}
            onOpenMissionStudio={onOpenMissionStudio}
          />
        </section>
      )}

      {tab === "scene" && (
        <section className="panel-section grow">
          <h3>Quick Create (at Camera)</h3>
          <div className="quick-add">
            <input
              type="number"
              value={quickModelId}
              onChange={(e) => setQuickModelId(e.target.value)}
              placeholder="Model ID"
            />
            <button
              type="button"
              disabled={!tauri}
              onClick={() => {
                const id = Number.parseInt(quickModelId, 10);
                if (!Number.isNaN(id)) onQuickCreate("object", id);
              }}
            >
              + Object
            </button>
          </div>
          <div className="create-grid">
            <button type="button" disabled={!tauri} onClick={() => onQuickCreate("label")}>
              + 3D Text
            </button>
            <button type="button" disabled={!tauri} onClick={() => onQuickCreate("actor")}>
              + Actor
            </button>
            <button type="button" disabled={!tauri} onClick={() => onQuickCreate("npc")}>
              + NPC
            </button>
            <button type="button" disabled={!tauri} onClick={() => onQuickCreate("vehicle")}>
              + Vehicle
            </button>
            <button type="button" disabled={!tauri} onClick={() => onQuickCreate("pickup")}>
              + Pickup
            </button>
            <button type="button" disabled={!tauri} onClick={() => onQuickCreate("checkpoint")}>
              + Checkpoint
            </button>
            <button type="button" disabled={!tauri} onClick={() => onQuickCreate("gangzone")}>
              + GangZone
            </button>
            <button type="button" disabled={!tauri} onClick={() => onQuickCreate("mapicon")}>
              + MapIcon
            </button>
          </div>

          <h3>Elements ({objects.length})</h3>
          <ul className="item-list tall">
            {objects.map((obj) => {
              const warn = groundWarnings.get(obj.id);
              return (
                <li key={obj.id}>
                  <button
                    type="button"
                    className={obj.id === selectedId ? "row selected" : "row"}
                    onClick={() => onSelectObject(obj.id)}
                    title={warn}
                  >
                    <span className="row-main">
                      <span className={`badge badge-${obj.kind}`}>{KIND_BADGE[obj.kind]}</span>
                      <span>#{obj.model_id}</span>
                      {warn && <span className="warn-badge">!</span>}
                    </span>
                    <span className="muted truncate">
                      {obj.kind === "label"
                        ? (obj.extra.text ?? obj.label ?? "3D Text")
                        : (obj.label ?? `inst_${obj.id}`)}
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>

          {removals.length > 0 && (
            <div className="sublist">
              <h3>Removed Buildings ({removals.length})</h3>
              <ul className="item-list">
                {removals.map((r) => (
                  <li key={r.id} className="removal-row">
                    <span className="muted small">
                      #{r.model_id} ({r.position.x.toFixed(0)}, {r.position.y.toFixed(0)}) r=
                      {r.radius}
                    </span>
                    <button
                      type="button"
                      className="small-btn"
                      onClick={() => onRestoreRemoval(r.id)}
                    >
                      Restore
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </section>
      )}

      {tab === "assets" && (
        <section className="panel-section grow">
          <div className="chip-row">
            {CATEGORIES.map((c) => (
              <button
                key={c.id}
                type="button"
                className={modelCategory === c.id ? "chip active" : "chip"}
                onClick={() => onModelCategoryChange(c.id)}
              >
                {c.label}
              </button>
            ))}
          </div>
          <input
            type="search"
            placeholder={game ? "Filter ID / DFF / TXD…" : "Mount GTA SA to browse assets"}
            value={modelQuery}
            onChange={(e) => onModelQueryChange(e.target.value)}
            disabled={!game}
          />
          <ul className="item-list tall">
            {models.map((m) => (
              <li key={m.id}>
                <button
                  type="button"
                  className="row"
                  onClick={() => {
                    const kind: ElementKind =
                      m.kind.kind === "ped"
                        ? "actor"
                        : m.kind.kind === "vehicle"
                          ? "vehicle"
                          : "object";
                    onQuickCreate(kind, m.id);
                  }}
                >
                  <span>{m.id}</span>
                  <span className="muted truncate">{m.model_name}</span>
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}

      {tab === "anims" && (
        <section className="panel-section grow">
          {!canAnimateSelected && (
            <div className="hint-box">
              Select or place an <strong>Actor / NPC</strong> to preview animations live in 3D.
            </div>
          )}
          <label className="field-stack">
            <span className="muted small">Library ({animLibraries.length})</span>
            <select
              value={selectedAnimLib}
              onChange={(e) => onSelectAnimLib(e.target.value)}
              disabled={animLibraries.length === 0}
            >
              {animLibraries.map((lib) => (
                <option key={lib} value={lib}>
                  {lib}
                </option>
              ))}
            </select>
          </label>
          <input
            type="search"
            placeholder="Filter animation name…"
            value={animQuery}
            onChange={(e) => setAnimQuery(e.target.value)}
          />

          {animPlayback && (
            <div className="anim-player">
              <div className="kv small">
                <strong>
                  {animPlayback.library}/{animPlayback.name}
                </strong>
                <span className="muted">
                  {animPlayback.timeSec.toFixed(2)}s / {animPlayback.duration.toFixed(2)}s
                </span>
              </div>
              <input
                type="range"
                min={0}
                max={Math.max(0.05, animPlayback.duration)}
                step={0.02}
                value={Math.min(animPlayback.timeSec, Math.max(0.05, animPlayback.duration))}
                onChange={(e) =>
                  onAnimPlaybackChange({
                    ...animPlayback,
                    playing: false,
                    timeSec: Number.parseFloat(e.target.value) || 0,
                  })
                }
              />
              <div className="action-row">
                <button
                  type="button"
                  onClick={() =>
                    onAnimPlaybackChange({ ...animPlayback, playing: !animPlayback.playing })
                  }
                >
                  {animPlayback.playing ? "Pause" : "Play"}
                </button>
                <button
                  type="button"
                  className={animPlayback.looped ? "active" : ""}
                  onClick={() =>
                    onAnimPlaybackChange({ ...animPlayback, looped: !animPlayback.looped })
                  }
                >
                  Loop
                </button>
                <button
                  type="button"
                  disabled={!canAnimateSelected}
                  onClick={() => onApplyAnimToSelected(animPlayback.library, animPlayback.name)}
                >
                  Apply Pawn
                </button>
              </div>
            </div>
          )}

          <ul className="item-list tall">
            {filteredAnims.map((a) => {
              const active =
                animPlayback?.library === a.library && animPlayback?.name === a.name;
              return (
                <li key={`${a.library}:${a.name}`}>
                  <button
                    type="button"
                    className={active ? "row selected" : "row"}
                    onClick={() => startAnimPreview(a)}
                  >
                    <span className="truncate">{a.name}</span>
                    <span className="muted small">{a.duration.toFixed(2)}s</span>
                  </button>
                </li>
              );
            })}
          </ul>
        </section>
      )}
    </aside>
  );
}
