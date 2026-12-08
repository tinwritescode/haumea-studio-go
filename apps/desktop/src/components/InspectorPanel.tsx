import { useEffect, useState } from "react";
import { type WorldInstance, searchTextures } from "../api";
import {
  type MaterialOverride,
  type PlacedObject,
  type RotationDegrees,
  type TextureCatalogEntry,
  type Vec3,
  argbToHexColor,
  cssHexToSampRgba,
  hexToArgb,
  isElementExplicitlyFloating,
  rgbaHexToCssHex,
} from "../domain";

interface InspectorPanelProps {
  tauri: boolean;
  gameMounted: boolean;
  selectedObj: PlacedObject | null;
  groundWarning: string | null;
  pickedWorld: WorldInstance | null;
  onCommitTransform: (id: number, position: Vec3, rotation: RotationDegrees) => void;
  onUpdateProperties: (id: number, props: Record<string, string>) => void;
  onSetMaterial: (id: number, material: MaterialOverride) => void;
  onClearMaterial: (id: number, slot: number) => void;
  onSnapToGround: (id: number) => void;
  onDuplicate: (id: number) => void;
  onDelete: (id: number) => void;
  onRemoveWorldBuilding: (inst: WorldInstance, radius: number) => void;
  onClearPickedWorld: () => void;
  onPreviewActorAnim: (actorId: number, lib: string, name: string) => void;
}

export function InspectorPanel({
  tauri,
  gameMounted,
  selectedObj,
  groundWarning,
  pickedWorld,
  onCommitTransform,
  onUpdateProperties,
  onSetMaterial,
  onClearMaterial,
  onSnapToGround,
  onDuplicate,
  onDelete,
  onRemoveWorldBuilding,
  onClearPickedWorld,
  onPreviewActorAnim,
}: InspectorPanelProps) {
  const [matSlot, setMatSlot] = useState(0);
  const [matTab, setMatTab] = useState<"texture" | "text">("texture");
  const [texQuery, setTexQuery] = useState("");
  const [texResults, setTexResults] = useState<TextureCatalogEntry[]>([]);
  const [matText, setMatText] = useState("SIGN TEXT");
  const [matFont, setMatFont] = useState("Arial");
  const [matFontSize, setMatFontSize] = useState(28);
  const [matFontColor, setMatFontColor] = useState("#ffffff");
  const [matBgColor, setMatBgColor] = useState("#102030");
  const [removeRadius, setRemoveRadius] = useState("2.0");

  const isObjectSelected = selectedObj?.kind === "object";
  const selectedObjId = selectedObj?.id ?? null;
  const activeTextSlot =
    selectedObj?.kind === "object"
      ? selectedObj.materials.find((m) => m.slot === matSlot && m.kind === "text")
      : undefined;
  const slotText = activeTextSlot?.kind === "text" ? activeTextSlot.text : undefined;
  const slotFont = activeTextSlot?.kind === "text" ? activeTextSlot.font_face : undefined;
  const slotFontSize = activeTextSlot?.kind === "text" ? activeTextSlot.font_size : undefined;
  const slotFontColor =
    activeTextSlot?.kind === "text" ? activeTextSlot.font_color_argb : undefined;
  const slotBackColor =
    activeTextSlot?.kind === "text" ? activeTextSlot.back_color_argb : undefined;

  useEffect(() => {
    if (
      slotText === undefined ||
      slotFont === undefined ||
      slotFontSize === undefined ||
      slotFontColor === undefined ||
      slotBackColor === undefined
    ) {
      return;
    }
    setMatText(slotText);
    setMatFont(slotFont);
    setMatFontSize(slotFontSize);
    setMatFontColor(argbToHexColor(slotFontColor) ?? "#ffffff");
    setMatBgColor(argbToHexColor(slotBackColor) ?? "#102030");
  }, [selectedObjId, matSlot, slotText, slotFont, slotFontSize, slotFontColor, slotBackColor]);

  useEffect(() => {
    if (!tauri || !gameMounted || !isObjectSelected || matTab !== "texture") {
      return;
    }
    let cancelled = false;
    const handle = window.setTimeout(() => {
      void searchTextures(texQuery, 24)
        .then((res) => {
          if (!cancelled) setTexResults(res);
        })
        .catch(() => {});
    }, 180);
    return () => {
      cancelled = true;
      window.clearTimeout(handle);
    };
  }, [tauri, gameMounted, isObjectSelected, matTab, texQuery]);

  if (pickedWorld) {
    return (
      <aside className="panel panel-right">
        <div className="section-header">
          <h2>GTA World Building</h2>
          <button type="button" className="small-btn" onClick={onClearPickedWorld}>
            Close
          </button>
        </div>
        <div className="inspector-body">
          <div className="kv">
            <span>Model ID</span>
            <strong>#{pickedWorld.model_id}</strong>
          </div>
          <div className="kv">
            <span>Name</span>
            <span className="truncate">{pickedWorld.model_name || "(binary IPL)"}</span>
          </div>
          <div className="kv">
            <span>Interior</span>
            <span>{pickedWorld.interior}</span>
          </div>
          <div className="kv small muted">
            <span>Position</span>
            <span>
              {pickedWorld.position.x.toFixed(2)}, {pickedWorld.position.y.toFixed(2)},{" "}
              {pickedWorld.position.z.toFixed(2)}
            </span>
          </div>
          <label className="field-stack">
            <span className="muted small">Remove Radius (m)</span>
            <input
              type="number"
              step="0.5"
              value={removeRadius}
              onChange={(e) => setRemoveRadius(e.target.value)}
            />
          </label>
          <button
            type="button"
            className="danger"
            disabled={!tauri}
            onClick={() =>
              onRemoveWorldBuilding(pickedWorld, Number.parseFloat(removeRadius) || 2.0)
            }
          >
            RemoveBuildingForPlayer
          </button>
        </div>
      </aside>
    );
  }

  if (!selectedObj) {
    return (
      <aside className="panel panel-right">
        <div className="section-header">
          <h2>Inspector</h2>
        </div>
        <p className="muted small">
          Click an element in the 3D viewport or Scene list, or Alt+Click any GTA building to
          inspect & remove it.
        </p>
      </aside>
    );
  }

  const slotOverride = selectedObj.materials.find((m) => m.slot === matSlot) ?? null;
  const slotTintHex =
    slotOverride && slotOverride.kind === "texture"
      ? (argbToHexColor(slotOverride.color_argb) ?? "#ffffff")
      : "#ffffff";

  return (
    <aside className="panel panel-right">
      <div className="section-header">
        <h2>Inspector · {selectedObj.kind.toUpperCase()}</h2>
      </div>

      <div className="inspector-body">
        {groundWarning && (
          <div className="warn-banner">
            <div className="small">{groundWarning}</div>
            <div className="action-row">
              <button
                type="button"
                className="small-btn"
                disabled={!tauri || !gameMounted}
                onClick={() => onSnapToGround(selectedObj.id)}
              >
                Snap Ground
              </button>
              <button
                type="button"
                className="small-btn"
                disabled={!tauri}
                onClick={() => onUpdateProperties(selectedObj.id, { allow_floating: "1" })}
              >
                Allow Floating
              </button>
            </div>
          </div>
        )}

        <div className="kv">
          <span>Instance #{selectedObj.id}</span>
          <label className="inline-num">
            {selectedObj.kind === "actor" || selectedObj.kind === "npc" ? "Skin" : "Model"}
            <input
              type="number"
              value={selectedObj.model_id}
              onChange={(e) => {
                const n = Number.parseInt(e.target.value, 10);
                if (!Number.isNaN(n)) onUpdateProperties(selectedObj.id, { model: String(n) });
              }}
            />
          </label>
        </div>

        <label className="field-stack">
          <span className="muted small">Name / Tag</span>
          <input
            type="text"
            value={selectedObj.label ?? ""}
            placeholder="optional_name"
            onChange={(e) => onUpdateProperties(selectedObj.id, { name: e.target.value })}
          />
        </label>

        <div className="section-header">
          <h3>Position (GTA Z-Up)</h3>
          <button
            type="button"
            className="small-btn"
            disabled={!tauri || !gameMounted}
            onClick={() => onSnapToGround(selectedObj.id)}
          >
            Snap Ground
          </button>
        </div>
        <div className="vec3-grid">
          {(["x", "y", "z"] as const).map((axis) => (
            <label key={`pos-${axis}`}>
              {axis.toUpperCase()}
              <input
                type="number"
                step="0.25"
                value={Number(selectedObj.position[axis].toFixed(3))}
                onChange={(e) => {
                  const val = Number.parseFloat(e.target.value);
                  if (Number.isNaN(val)) return;
                  onCommitTransform(
                    selectedObj.id,
                    { ...selectedObj.position, [axis]: val },
                    selectedObj.rotation,
                  );
                }}
              />
            </label>
          ))}
        </div>

        <h3>Rotation (SA-MP Rz·Rx·Ry °)</h3>
        <div className="vec3-grid">
          {(["x", "y", "z"] as const).map((axis) => (
            <label key={`rot-${axis}`}>
              R{axis.toUpperCase()}
              <input
                type="number"
                step="1"
                value={Number(selectedObj.rotation[axis].toFixed(2))}
                onChange={(e) => {
                  const val = Number.parseFloat(e.target.value);
                  if (Number.isNaN(val)) return;
                  onCommitTransform(selectedObj.id, selectedObj.position, {
                    ...selectedObj.rotation,
                    [axis]: val,
                  });
                }}
              />
            </label>
          ))}
        </div>

        <div className="vec2-grid">
          <label className="field-stack">
            <span className="muted small">World</span>
            <input
              type="number"
              value={selectedObj.world_id}
              onChange={(e) => onUpdateProperties(selectedObj.id, { world: e.target.value })}
            />
          </label>
          <label className="field-stack">
            <span className="muted small">Interior</span>
            <input
              type="number"
              value={selectedObj.interior_id}
              onChange={(e) => onUpdateProperties(selectedObj.id, { interior: e.target.value })}
            />
          </label>
        </div>

        {(selectedObj.kind === "object" ||
          selectedObj.kind === "actor" ||
          selectedObj.kind === "npc" ||
          selectedObj.kind === "vehicle" ||
          selectedObj.kind === "pickup" ||
          selectedObj.kind === "checkpoint" ||
          selectedObj.kind === "class") && (
          <label className="check-row">
            <input
              type="checkbox"
              checked={isElementExplicitlyFloating(selectedObj)}
              disabled={!tauri}
              onChange={(e) =>
                onUpdateProperties(selectedObj.id, {
                  allow_floating: e.target.checked ? "1" : "",
                  grounded: e.target.checked ? "" : "1",
                })
              }
            />
            <span className="small">Allow floating (không cần chạm đất)</span>
          </label>
        )}

        {/* 3D Text Label Properties */}
        {selectedObj.kind === "label" && (
          <div className="subpanel">
            <h3>3D Text Label</h3>
            <textarea
              rows={3}
              value={selectedObj.extra.text ?? selectedObj.label ?? ""}
              placeholder="{FFD700}Title\n{FFFFFF}Subtitle"
              onChange={(e) => onUpdateProperties(selectedObj.id, { text: e.target.value })}
            />
            <div className="kv">
              <span>Base Color</span>
              <input
                type="color"
                value={rgbaHexToCssHex(selectedObj.extra.color, "#ffe866")}
                onChange={(e) =>
                  onUpdateProperties(selectedObj.id, {
                    color: cssHexToSampRgba({
                      hex: e.target.value,
                      defaultAlphaHex: "FF",
                      existing: selectedObj.extra.color,
                    }),
                  })
                }
              />
            </div>
            <label className="field-stack">
              <span className="muted small">Draw Distance</span>
              <input
                type="number"
                value={selectedObj.draw_distance}
                onChange={(e) =>
                  onUpdateProperties(selectedObj.id, { draw_distance: e.target.value })
                }
              />
            </label>
          </div>
        )}

        {/* Actor / NPC Properties */}
        {(selectedObj.kind === "actor" || selectedObj.kind === "npc") && (
          <div className="subpanel">
            <h3>{selectedObj.kind === "npc" ? "NPC" : "Actor"} Animation & State</h3>
            <div className="vec2-grid">
              <label className="field-stack">
                <span className="muted small">Anim Lib</span>
                <input
                  type="text"
                  value={selectedObj.extra.anim_lib ?? ""}
                  placeholder="DANCING"
                  onChange={(e) =>
                    onUpdateProperties(selectedObj.id, { anim_lib: e.target.value })
                  }
                />
              </label>
              <label className="field-stack">
                <span className="muted small">Anim Name</span>
                <input
                  type="text"
                  value={selectedObj.extra.anim_name ?? ""}
                  placeholder="dnce_M_a"
                  onChange={(e) =>
                    onUpdateProperties(selectedObj.id, { anim_name: e.target.value })
                  }
                />
              </label>
            </div>
            {selectedObj.extra.anim_lib && selectedObj.extra.anim_name && (
              <div className="action-row">
                <button
                  type="button"
                  onClick={() =>
                    onPreviewActorAnim(
                      selectedObj.id,
                      selectedObj.extra.anim_lib ?? "",
                      selectedObj.extra.anim_name ?? "",
                    )
                  }
                >
                  Play Anim
                </button>
                <button
                  type="button"
                  onClick={() =>
                    onUpdateProperties(selectedObj.id, { anim_lib: "", anim_name: "" })
                  }
                >
                  Clear Anim
                </button>
              </div>
            )}
          </div>
        )}

        {/* Vehicle Properties */}
        {selectedObj.kind === "vehicle" && (
          <div className="subpanel">
            <h3>Vehicle</h3>
            <div className="vec2-grid">
              <label className="field-stack">
                <span className="muted small">Color 1</span>
                <input
                  type="number"
                  value={selectedObj.extra.color1 ?? "-1"}
                  onChange={(e) => onUpdateProperties(selectedObj.id, { color1: e.target.value })}
                />
              </label>
              <label className="field-stack">
                <span className="muted small">Color 2</span>
                <input
                  type="number"
                  value={selectedObj.extra.color2 ?? "-1"}
                  onChange={(e) => onUpdateProperties(selectedObj.id, { color2: e.target.value })}
                />
              </label>
            </div>
            <label className="field-stack">
              <span className="muted small">License Plate</span>
              <input
                type="text"
                value={selectedObj.extra.plate ?? ""}
                placeholder="GTAVLC"
                onChange={(e) => onUpdateProperties(selectedObj.id, { plate: e.target.value })}
              />
            </label>
          </div>
        )}

        {/* Pickup / MapIcon / Checkpoint / GangZone */}
        {selectedObj.kind === "pickup" && (
          <label className="field-stack">
            <span className="muted small">Pickup Type (SA-MP)</span>
            <input
              type="number"
              value={selectedObj.extra.pickup_type ?? "1"}
              onChange={(e) =>
                onUpdateProperties(selectedObj.id, { pickup_type: e.target.value })
              }
            />
          </label>
        )}

        {selectedObj.kind === "mapicon" && (
          <div className="subpanel">
            <h3>Map Icon</h3>
            <label className="field-stack">
              <span className="muted small">Icon Type (0–63)</span>
              <input
                type="number"
                value={selectedObj.extra.icon_type ?? String(selectedObj.model_id)}
                onChange={(e) =>
                  onUpdateProperties(selectedObj.id, {
                    icon_type: e.target.value,
                    model: e.target.value,
                  })
                }
              />
            </label>
            <div className="kv">
              <span>Icon Color</span>
              <input
                type="color"
                value={rgbaHexToCssHex(selectedObj.extra.color, "#facc15")}
                onChange={(e) =>
                  onUpdateProperties(selectedObj.id, {
                    color: cssHexToSampRgba({
                      hex: e.target.value,
                      defaultAlphaHex: "FF",
                      existing: selectedObj.extra.color,
                    }),
                  })
                }
              />
            </div>
          </div>
        )}

        {selectedObj.kind === "checkpoint" && (
          <label className="field-stack">
            <span className="muted small">Checkpoint Radius</span>
            <input
              type="number"
              step="0.25"
              value={selectedObj.extra.size ?? "2.0"}
              onChange={(e) => onUpdateProperties(selectedObj.id, { size: e.target.value })}
            />
          </label>
        )}

        {selectedObj.kind === "gangzone" && (
          <div className="subpanel">
            <h3>GangZone Bounds & Color</h3>
            <div className="vec2-grid">
              {(["min_x", "min_y", "max_x", "max_y"] as const).map((k) => (
                <label key={k} className="field-stack">
                  <span className="muted small">{k}</span>
                  <input
                    type="number"
                    value={selectedObj.extra[k] ?? "0"}
                    onChange={(e) => onUpdateProperties(selectedObj.id, { [k]: e.target.value })}
                  />
                </label>
              ))}
            </div>
            <div className="kv">
              <span>Zone Color</span>
              <input
                type="color"
                value={rgbaHexToCssHex(selectedObj.extra.color, "#34d399")}
                onChange={(e) =>
                  onUpdateProperties(selectedObj.id, {
                    color: cssHexToSampRgba({
                      hex: e.target.value,
                      defaultAlphaHex: "80",
                      existing: selectedObj.extra.color,
                    }),
                  })
                }
              />
            </div>
          </div>
        )}

        {/* Object Multi-Slot Material & MaterialText Editor */}
        {selectedObj.kind === "object" && (
          <div className="subpanel">
            <div className="section-header">
              <h3>Materials (Slots 0–15)</h3>
              <select
                value={matSlot}
                onChange={(e) => setMatSlot(Number.parseInt(e.target.value, 10) || 0)}
              >
                {Array.from({ length: 16 }, (_, i) => (
                  <option key={i} value={i}>
                    Slot {i}
                  </option>
                ))}
              </select>
            </div>
            <div className="tab-bar">
              <button
                type="button"
                className={matTab === "texture" ? "active" : ""}
                onClick={() => setMatTab("texture")}
              >
                Texture / Tint
              </button>
              <button
                type="button"
                className={matTab === "text" ? "active" : ""}
                onClick={() => setMatTab("text")}
              >
                MaterialText
              </button>
            </div>

            {matTab === "texture" ? (
              <>
                <div className="kv">
                  <span>Slot {matSlot} Tint</span>
                  <input
                    type="color"
                    value={slotTintHex}
                    disabled={!tauri}
                    onChange={(e) =>
                      onSetMaterial(selectedObj.id, {
                        kind: "texture",
                        slot: matSlot,
                        source_model:
                          slotOverride && slotOverride.kind === "texture"
                            ? slotOverride.source_model
                            : -1,
                        txd_name:
                          slotOverride && slotOverride.kind === "texture"
                            ? slotOverride.txd_name
                            : "none",
                        texture_name:
                          slotOverride && slotOverride.kind === "texture"
                            ? slotOverride.texture_name
                            : "none",
                        color_argb: hexToArgb(e.target.value),
                      })
                    }
                  />
                </div>
                <input
                  type="search"
                  placeholder="Search GTA texture (brick, wood, grass…)"
                  value={texQuery}
                  onChange={(e) => setTexQuery(e.target.value)}
                />
                {texResults.length > 0 && (
                  <ul className="item-list compact">
                    {texResults.map((t) => (
                      <li key={`${t.model}:${t.txd}:${t.texture}`}>
                        <button
                          type="button"
                          className="row"
                          onClick={() =>
                            onSetMaterial(selectedObj.id, {
                              kind: "texture",
                              slot: matSlot,
                              source_model: t.model,
                              txd_name: t.txd,
                              texture_name: t.texture,
                              color_argb: 0,
                            })
                          }
                        >
                          <span className="truncate">{t.texture}</span>
                          <span className="muted small">{t.txd}</span>
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </>
            ) : (
              <>
                <textarea
                  rows={2}
                  value={matText}
                  onChange={(e) => setMatText(e.target.value)}
                  placeholder="Sign text ({RRGGBB} supported)"
                />
                <div className="vec2-grid">
                  <input
                    type="text"
                    value={matFont}
                    onChange={(e) => setMatFont(e.target.value)}
                    placeholder="Font"
                  />
                  <input
                    type="number"
                    value={matFontSize}
                    onChange={(e) => setMatFontSize(Number.parseInt(e.target.value, 10) || 24)}
                  />
                </div>
                <div className="kv">
                  <span>Text / BG</span>
                  <div className="toolbar-group">
                    <input
                      type="color"
                      value={matFontColor}
                      onChange={(e) => setMatFontColor(e.target.value)}
                    />
                    <input
                      type="color"
                      value={matBgColor}
                      onChange={(e) => setMatBgColor(e.target.value)}
                    />
                  </div>
                </div>
                <button
                  type="button"
                  disabled={!tauri}
                  onClick={() =>
                    onSetMaterial(selectedObj.id, {
                      kind: "text",
                      slot: matSlot,
                      text: matText,
                      material_size: 130,
                      font_face: matFont,
                      font_size: matFontSize,
                      bold: true,
                      font_color_argb: hexToArgb(matFontColor),
                      back_color_argb: hexToArgb(matBgColor),
                      alignment: 1,
                    })
                  }
                >
                  Apply MaterialText
                </button>
              </>
            )}

            {selectedObj.materials.length > 0 && (
              <button
                type="button"
                className="small-btn"
                onClick={() => onClearMaterial(selectedObj.id, matSlot)}
              >
                Clear Slot {matSlot}
              </button>
            )}
          </div>
        )}

        <div className="action-row">
          <button type="button" onClick={() => onDuplicate(selectedObj.id)} disabled={!tauri}>
            Duplicate
          </button>
          <button
            type="button"
            className="danger"
            onClick={() => onDelete(selectedObj.id)}
            disabled={!tauri}
          >
            Delete
          </button>
        </div>
      </div>
    </aside>
  );
}
