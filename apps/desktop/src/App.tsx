import { useCallback, useEffect, useRef, useState } from "react";
import {
  type WorldInstance,
  addElement,
  captureWgpuPreview,
  checkMap,
  clearObjectMaterial,
  deleteObject,
  duplicateObject,
  exportPawnCode,
  getCamera,
  getEnvironment,
  getGameSummary,
  getMissionState,
  getScene,
  getSceneArchitecture,
  getViewSettings,
  importPawnSource,
  isTauriRuntime,
  listAnimLibraries,
  listAnimsInLibrary,
  listInteriors,
  pickAndImportPawnFile,
  pickAndMountGameDir,
  pickAndRecordSceneVideo,
  pickAndSaveFilterscriptFile,
  pickAndSavePawnFile,
  playStart,
  playStep,
  playStop,
  publishMission,
  redoScene,
  removeWorldBuilding,
  restoreWorldBuilding,
  searchModels,
  setCamera,
  setEnvironment,
  setMapFormat,
  setObjectMaterial,
  setViewSettings,
  snapElementToGround,
  subscribeSceneChanges,
  undoScene,
  updateElementProperties,
  updateObjectTransform,
} from "./api";
import { InspectorPanel } from "./components/InspectorPanel";
import { LeftSidebar } from "./components/LeftSidebar";
import { MissionStudioModal } from "./components/MissionStudioModal";
import { PlayModeOverlay } from "./components/PlayModeOverlay";
import {
  type AnimSummary,
  type CameraState,
  type ElementKind,
  type GameSummary,
  type GizmoMode,
  type InteriorEntry,
  type MapCheckReport,
  type MaterialOverride,
  type MissionStateResponse,
  type ModelCategory,
  type ModelDef,
  type PlacedObject,
  type PlayInput,
  type PlaySession,
  type RotationDegrees,
  type SceneArchitecture,
  type SceneSnapshot,
  type Vec3,
  defaultModelForKind,
  parseFiniteFloat,
} from "./domain";
import { type AnimPlaybackState, SceneViewport } from "./viewport/SceneViewport";

const BROWSER_PREVIEW_SCENE: SceneSnapshot = {
  scene_revision: 0,
  map_name: "browser_preview",
  path: null,
  format: "streamer",
  objects: [
    {
      id: 1,
      kind: "object",
      model_id: 19353,
      position: { x: 2496, y: -1670, z: 14.5 },
      rotation: { x: 0, y: 0, z: 0 },
      source_degrees: [0, 0, 0],
      draw_distance: 300,
      stream_distance: 300,
      world_id: -1,
      interior_id: -1,
      label: "wall_preview",
      group: "Preview",
      materials: [],
      extra: {},
    },
  ],
  removals: [],
  can_undo: false,
  can_redo: false,
  dirty: false,
};

export function App() {
  const tauri = isTauriRuntime();
  const [scene, setScene] = useState<SceneSnapshot>(BROWSER_PREVIEW_SCENE);
  const [game, setGame] = useState<GameSummary | null>(null);
  const [gameVersion, setGameVersion] = useState(0);
  const [selectedId, setSelectedId] = useState<number | null>(1);
  const [pickedWorld, setPickedWorld] = useState<WorldInstance | null>(null);
  const [gizmoMode, setGizmoMode] = useState<GizmoMode>("translate");
  const [pickWorldMode, setPickWorldMode] = useState(false);

  const [hour, setHour] = useState(12);
  const [interior, setInterior] = useState(0);
  const [allInteriors, setAllInteriors] = useState(false);
  const [showCollision, setShowCollision] = useState(false);
  const [externalCamera, setExternalCamera] = useState<CameraState | null>(null);
  const liveCameraTargetRef = useRef<[number, number, number]>([2496, -1670, 13.8]);

  const [modelQuery, setModelQuery] = useState("");
  const [modelCategory, setModelCategory] = useState<ModelCategory>("all");
  const [models, setModels] = useState<ModelDef[]>([]);
  const [interiors, setInteriors] = useState<InteriorEntry[]>([]);
  const [animLibraries, setAnimLibraries] = useState<string[]>([]);
  const [selectedAnimLib, setSelectedAnimLib] = useState("PED");
  const [anims, setAnims] = useState<AnimSummary[]>([]);
  const [animPlayback, setAnimPlayback] = useState<AnimPlaybackState | null>(null);

  const [pawnModal, setPawnModal] = useState<{ mode: "export" | "import"; code: string } | null>(
    null,
  );
  const [teleportModal, setTeleportModal] = useState<{ x: string; y: string; z: string } | null>(
    null,
  );
  const [wgpuPreviewUrl, setWgpuPreviewUrl] = useState<string | null>(null);
  const [mapCheck, setMapCheck] = useState<MapCheckReport | null>(null);
  const [groundWarnings, setGroundWarnings] = useState<Map<number, string>>(new Map());
  const [missionState, setMissionState] = useState<MissionStateResponse | null>(null);
  const [architecture, setArchitecture] = useState<SceneArchitecture | null>(null);
  const [playSession, setPlaySession] = useState<PlaySession | null>(null);
  const [studioModalOpen, setStudioModalOpen] = useState(false);
  const [isLiveRecording, setIsLiveRecording] = useState(false);
  const viewportCanvasRef = useRef<HTMLCanvasElement | null>(null);
  const mediaRecorderRef = useRef<MediaRecorder | null>(null);
  const recordedChunksRef = useRef<Blob[]>([]);
  const [status, setStatus] = useState<string>(
    tauri
      ? "Ready — Live GTA SA WebGL2 + wgpu MCP Preview active."
      : "Browser preview (run via Tauri for Rust core & Namaka IPC).",
  );

  const lastRevisionRef = useRef(-1);
  const lastMissionRevRef = useRef(-1);
  const lastGameMountKeyRef = useRef<string | null>(null);

  const toggleLiveRecording = useCallback(() => {
    if (isLiveRecording) {
      mediaRecorderRef.current?.stop();
      setIsLiveRecording(false);
      return;
    }
    const canvas = viewportCanvasRef.current;
    if (!canvas || typeof MediaRecorder === "undefined") {
      setStatus("Live canvas recorder unavailable in this WebView.");
      return;
    }
    try {
      const stream = canvas.captureStream(30);
      const mimeCandidates = [
        "video/webm;codecs=vp9",
        "video/webm;codecs=vp8",
        "video/webm",
        "video/mp4",
      ];
      const chosenMime =
        typeof MediaRecorder.isTypeSupported === "function"
          ? mimeCandidates.find((m) => MediaRecorder.isTypeSupported(m))
          : undefined;
      const rec = chosenMime
        ? new MediaRecorder(stream, { mimeType: chosenMime })
        : new MediaRecorder(stream);
      const ext = chosenMime?.includes("mp4") ? "mp4" : "webm";
      recordedChunksRef.current = [];
      rec.ondataavailable = (ev) => {
        if (ev.data.size > 0) recordedChunksRef.current.push(ev.data);
      };
      rec.onstop = () => {
        const blob = new Blob(recordedChunksRef.current, {
          type: chosenMime ?? "video/webm",
        });
        const url = URL.createObjectURL(blob);
        const a = document.createElement("a");
        a.href = url;
        a.download = `haumea_live_${Date.now()}.${ext}`;
        a.click();
        window.setTimeout(() => URL.revokeObjectURL(url), 4000);
        setStatus(`Saved live ${ext.toUpperCase()} recording (${Math.round(blob.size / 1024)} KB).`);
      };
      mediaRecorderRef.current = rec;
      rec.start();
      setIsLiveRecording(true);
      setStatus(`Recording live 3D viewport (.${ext}) — click Stop REC to save.`);
    } catch (err: unknown) {
      setStatus(`Live REC failed: ${String(err)}`);
    }
  }, [isLiveRecording]);

  const applySceneSnapshot = useCallback((next: SceneSnapshot) => {
    if (next.scene_revision <= lastRevisionRef.current) return;
    lastRevisionRef.current = next.scene_revision;
    setScene(next);
  }, []);

  useEffect(() => {
    if (!tauri) return;
    let active = true;
    let unlisten: (() => void) | null = null;
    const refresh = () => {
      void Promise.all([
        getScene(),
        getGameSummary(),
        getCamera(),
        getEnvironment(),
        getViewSettings(),
        getMissionState(),
      ])
        .then(([s, g, cam, env, view, ms]) => {
          if (!active) return;
          applySceneSnapshot(s);
          const nextMountKey = g ? `${g.game_dir}#${g.mount_epoch}` : null;
          if (nextMountKey !== lastGameMountKeyRef.current) {
            lastGameMountKeyRef.current = nextMountKey;
            setGameVersion((v) => v + 1);
          }
          setGame(g);
          setExternalCamera(cam);
          liveCameraTargetRef.current = cam.target;
          setHour(env.hour);
          setInterior(view.interior);
          setAllInteriors(view.all_interiors);
          setShowCollision(view.collision);
          setMissionState(ms);
          setPlaySession(ms.play_session);
          // Skip heavy full-scene architecture raycasts during rapid 8Hz Play Mode ticks
          const missionChanged = ms.mission_revision !== lastMissionRevRef.current;
          if (!ms.play_session?.active || missionChanged) {
            lastMissionRevRef.current = ms.mission_revision;
            void getSceneArchitecture()
              .then((arch) => {
                if (active) setArchitecture(arch);
              })
              .catch(() => {});
          }
        })
        .catch((err: unknown) => {
          if (active) setStatus(`Sync error: ${String(err)}`);
        });
    };
    refresh();
    void subscribeSceneChanges(refresh)
      .then((fn) => {
        if (active) unlisten = fn;
        else fn();
      })
      .catch((err: unknown) => {
        if (active) setStatus(`Event subscription error: ${String(err)}`);
      });
    return () => {
      active = false;
      unlisten?.();
    };
  }, [tauri, applySceneSnapshot]);

  // Load models when query/category changes
  useEffect(() => {
    if (!tauri || !game) return;
    const handle = window.setTimeout(() => {
      void searchModels(modelQuery, 80, modelCategory)
        .then(setModels)
        .catch(() => {});
    }, 120);
    return () => window.clearTimeout(handle);
  }, [tauri, game, modelQuery, modelCategory]);

  // Load interiors & animation library list when GTA SA is mounted
  useEffect(() => {
    if (!tauri || !game) return;
    void listInteriors("", 120)
      .then(setInteriors)
      .catch(() => {});
    void listAnimLibraries()
      .then((libs) => {
        setAnimLibraries(libs);
        if (libs.length > 0 && !libs.includes(selectedAnimLib)) {
          setSelectedAnimLib(libs[0] ?? "PED");
        }
      })
      .catch(() => {});
  }, [tauri, gameVersion]);

  // Load animations inside selected IFP library
  useEffect(() => {
    if (!tauri || !game || !selectedAnimLib) return;
    let cancelled = false;
    void listAnimsInLibrary(selectedAnimLib)
      .then((list) => {
        if (!cancelled) setAnims(list);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [tauri, game, selectedAnimLib]);

  // Live grounding validation whenever scene or GTA mount changes
  useEffect(() => {
    if (!tauri || !game) {
      setGroundWarnings(new Map());
      return;
    }
    const handle = window.setTimeout(() => {
      void checkMap()
        .then((report) => {
          const next = new Map<number, string>();
          for (const item of report.items) {
            if (item.category !== "grounding") continue;
            for (const id of item.instance_ids) {
              next.set(id, item.text);
            }
          }
          setGroundWarnings(next);
        })
        .catch(() => {});
    }, 240);
    return () => window.clearTimeout(handle);
  }, [tauri, game, scene.scene_revision, scene.objects, scene.removals]);

  const selectedObj: PlacedObject | null =
    scene.objects.find((o) => o.id === selectedId) ?? null;

  const handleMountGame = async () => {
    if (!tauri) return;
    try {
      const summary = await pickAndMountGameDir();
      if (!summary) return;
      lastGameMountKeyRef.current = `${summary.game_dir}#${summary.mount_epoch}`;
      setGame(summary);
      setGameVersion((v) => v + 1);
      setStatus(
        `Mounted ${summary.model_count} models (${summary.custom_model_count} custom 0.3.DL, ${summary.anim_library_count} IFP libs).`,
      );
    } catch (err: unknown) {
      setStatus(`Mount failed: ${String(err)}`);
    }
  };

  const handleOpenPawn = async () => {
    if (!tauri) return;
    try {
      const res = await pickAndImportPawnFile();
      if (!res) return;
      applySceneSnapshot(res.scene);
      const first = res.scene.objects[0];
      setSelectedId(first?.id ?? null);
      if (first) {
        const cam = await setCamera({
          position: [first.position.x + 16, first.position.y - 20, first.position.z + 10],
          target: [first.position.x, first.position.y, first.position.z],
          bumpRevision: true,
        });
        setExternalCamera(cam);
      }
      setStatus(
        `Imported ${res.report.objects_imported} elements, ${res.report.materials_imported} materials, ${res.report.removals_imported} removals.`,
      );
    } catch (err: unknown) {
      setStatus(`Open failed: ${String(err)}`);
    }
  };

  const handleSavePawn = async () => {
    if (!tauri) return;
    try {
      const next = await pickAndSavePawnFile(scene.map_name);
      if (!next) return;
      applySceneSnapshot(next);
      setStatus(`Saved ${next.map_name}.pwn`);
    } catch (err: unknown) {
      setStatus(`Save failed: ${String(err)}`);
    }
  };

  const handleQuickCreate = async (kind: ElementKind, modelOverride?: number) => {
    if (!tauri) return;
    try {
      const [tx, ty, tz] = liveCameraTargetRef.current;
      const modelId = modelOverride ?? defaultModelForKind(kind);
      const extra: Record<string, string> = {};
      if (kind === "label") {
        extra.text = "{FFD700}New 3D Text\n{FFFFFF}Edit in Inspector";
        extra.color = "0xFFE866FF";
      } else if (kind === "checkpoint") {
        extra.size = "2.0";
      } else if (kind === "gangzone") {
        extra.min_x = String(Math.round(tx - 15));
        extra.min_y = String(Math.round(ty - 15));
        extra.max_x = String(Math.round(tx + 15));
        extra.max_y = String(Math.round(ty + 15));
        extra.color = "0x34D39980";
      }
      const next = await addElement({
        kind,
        modelId,
        position: { x: tx, y: ty, z: tz },
        rotation: { x: 0, y: 0, z: 0 },
        extra,
        snap: true,
      });
      applySceneSnapshot(next);
      const created = next.objects[next.objects.length - 1];
      setSelectedId(created?.id ?? null);
      setPickedWorld(null);
      setStatus(`Created ${kind} #${modelId} at (${tx.toFixed(1)}, ${ty.toFixed(1)}, ${tz.toFixed(1)})`);
    } catch (err: unknown) {
      setStatus(`Create ${kind} failed: ${String(err)}`);
    }
  };

  const objectsRef = useRef<readonly PlacedObject[]>(scene.objects);
  objectsRef.current = scene.objects;

  const handleCommitTransform = useCallback(
    (id: number, position: Vec3, rotation: RotationDegrees) => {
      if (!tauri) {
        setScene((prev) => ({
          ...prev,
          objects: prev.objects.map((o) =>
            o.id === id ? { ...o, position, rotation, source_degrees: null } : o,
          ),
        }));
        return;
      }
      const existing = objectsRef.current.find((o) => o.id === id);
      if (existing?.kind === "gangzone") {
        const minX = parseFiniteFloat(existing.extra.min_x, existing.position.x - 10);
        const maxX = parseFiniteFloat(existing.extra.max_x, existing.position.x + 10);
        const minY = parseFiniteFloat(existing.extra.min_y, existing.position.y - 10);
        const maxY = parseFiniteFloat(existing.extra.max_y, existing.position.y + 10);
        const dx = position.x - (minX + maxX) * 0.5;
        const dy = position.y - (minY + maxY) * 0.5;
        void updateObjectTransform({ id, position, rotation })
          .then(() =>
            updateElementProperties({
              id,
              props: {
                min_x: (minX + dx).toFixed(2),
                max_x: (maxX + dx).toFixed(2),
                min_y: (minY + dy).toFixed(2),
                max_y: (maxY + dy).toFixed(2),
              },
            }),
          )
          .then(applySceneSnapshot)
          .catch((err: unknown) => setStatus(`GangZone move error: ${String(err)}`));
        return;
      }
      void updateObjectTransform({ id, position, rotation })
        .then(applySceneSnapshot)
        .catch((err: unknown) => setStatus(`Transform error: ${String(err)}`));
    },
    [tauri, applySceneSnapshot],
  );

  const handleCameraChange = useCallback(
    (pos: [number, number, number], target: [number, number, number]) => {
      liveCameraTargetRef.current = target;
      if (!tauri) return;
      void setCamera({ position: pos, target }).catch(() => {});
    },
    [tauri],
  );

  const handleTeleport = async (x: number, y: number, z: number, nextInterior?: number) => {
    if (!tauri) return;
    try {
      if (nextInterior !== undefined) {
        await setViewSettings({ interior: nextInterior, allInteriors: false });
        setInterior(nextInterior);
        setAllInteriors(false);
      }
      const cam = await setCamera({
        position: [x - 12, y - 14, z + 6],
        target: [x, y, z + 1],
        bumpRevision: true,
      });
      liveCameraTargetRef.current = [x, y, z + 1];
      setExternalCamera(cam);
      setStatus(`Teleported to (${x.toFixed(1)}, ${y.toFixed(1)}, ${z.toFixed(1)})`);
    } catch (err: unknown) {
      setStatus(`Teleport failed: ${String(err)}`);
    }
  };

  const handleCaptureWgpuModal = async () => {
    if (!tauri) return;
    try {
      setStatus("Rendering hardware wgpu MCP preview…");
      const frame = await captureWgpuPreview(960, 540);
      if (!frame) {
        setStatus("wgpu preview returned empty frame.");
        return;
      }
      const canvas = document.createElement("canvas");
      canvas.width = frame.width;
      canvas.height = frame.height;
      const ctx = canvas.getContext("2d");
      if (ctx) {
        const imgData = ctx.createImageData(frame.width, frame.height);
        imgData.data.set(frame.rgba);
        ctx.putImageData(imgData, 0, 0);
        setWgpuPreviewUrl(canvas.toDataURL("image/png"));
        setStatus(`Captured ${frame.width}×${frame.height} wgpu MCP preview.`);
      }
    } catch (err: unknown) {
      setStatus(`wgpu preview failed: ${String(err)}`);
    }
  };

  return (
    <div className="studio-root">
      <header className="toolbar">
        <div className="toolbar-group">
          <strong className="brand">Haumea RS</strong>
          <span className="pill">
            {scene.map_name}
            {scene.dirty ? " *" : ""}
          </span>
          <button type="button" onClick={() => void handleMountGame()} disabled={!tauri}>
            {game ? `GTA SA (${game.model_count})` : "Mount GTA SA…"}
          </button>
          <button type="button" onClick={() => void handleOpenPawn()} disabled={!tauri}>
            Open
          </button>
          <button type="button" onClick={() => void handleSavePawn()} disabled={!tauri}>
            Save
          </button>
          <button
            type="button"
            onClick={() => {
              if (!tauri) return;
              void exportPawnCode()
                .then((code) => setPawnModal({ mode: "export", code }))
                .catch((err: unknown) => setStatus(`Export failed: ${String(err)}`));
            }}
            disabled={!tauri}
          >
            Pawn
          </button>
          <button
            type="button"
            onClick={() => setPawnModal({ mode: "import", code: "" })}
            disabled={!tauri}
          >
            Paste
          </button>
          <button
            type="button"
            onClick={() => {
              if (!tauri) return;
              void checkMap()
                .then((report) => {
                  setMapCheck(report);
                  setStatus(
                    `Map Check: ${report.errors} errors, ${report.warnings} warnings (${report.format}).`,
                  );
                })
                .catch((err: unknown) => setStatus(`Map Check failed: ${String(err)}`));
            }}
            disabled={!tauri}
          >
            {groundWarnings.size > 0 ? `Check (!${groundWarnings.size})` : "Check"}
          </button>
          <button type="button" onClick={() => void handleCaptureWgpuModal()} disabled={!tauri}>
            MCP Preview
          </button>
          <button type="button" onClick={() => setStudioModalOpen(true)}>
            Mission / MCP
          </button>
          <button
            type="button"
            className={playSession?.active ? "active" : ""}
            disabled={!tauri}
            onClick={() => {
              if (!tauri) return;
              if (playSession?.active) {
                void playStop()
                  .then(() => {
                    setPlaySession(null);
                    setStatus("Exited Play Mode.");
                  })
                  .catch((err: unknown) => setStatus(`Stop play failed: ${String(err)}`));
              } else {
                void playStart(true)
                  .then((ps) => {
                    setPlaySession(ps);
                    setStatus(`Play Mode active — ${ps.objective}`);
                  })
                  .catch((err: unknown) => setStatus(`Play Mode failed: ${String(err)}`));
              }
            }}
          >
            {playSession?.active ? "Stop Play" : "Play"}
          </button>
          <button
            type="button"
            className={isLiveRecording ? "rec-active" : ""}
            onClick={toggleLiveRecording}
          >
            {isLiveRecording ? "Stop REC" : "REC"}
          </button>
        </div>

        <div className="toolbar-group">
          <button
            type="button"
            className={gizmoMode === "translate" ? "active" : ""}
            onClick={() => setGizmoMode("translate")}
          >
            Move
          </button>
          <button
            type="button"
            className={gizmoMode === "rotate" ? "active" : ""}
            onClick={() => setGizmoMode("rotate")}
          >
            Rotate
          </button>
          <button
            type="button"
            className={pickWorldMode ? "active" : ""}
            onClick={() => setPickWorldMode((v) => !v)}
            title="Click GTA SA world buildings to inspect or RemoveBuildingForPlayer"
          >
            Pick World
          </button>
          <button
            type="button"
            className={showCollision ? "active" : ""}
            onClick={() => {
              const next = !showCollision;
              setShowCollision(next);
              if (tauri) void setViewSettings({ collision: next }).catch(() => {});
            }}
          >
            COL
          </button>
          <label className="hour-slider" title="Time of Day">
            <span>{String(hour).padStart(2, "0")}:00</span>
            <input
              type="range"
              min={0}
              max={23}
              value={hour}
              onChange={(e) => {
                const h = Number.parseInt(e.target.value, 10) || 0;
                setHour(h);
                if (tauri) void setEnvironment({ hour: h }).catch(() => {});
              }}
            />
          </label>
          <select
            aria-label="Teleport Interior"
            value=""
            disabled={!tauri || interiors.length === 0}
            onChange={(e) => {
              const idx = Number.parseInt(e.target.value, 10);
              const entry = interiors.find((i) => i.index === idx);
              if (entry) {
                void handleTeleport(
                  entry.position.x,
                  entry.position.y,
                  entry.position.z,
                  entry.interior,
                );
              }
            }}
          >
            <option value="">Interiors ({interiors.length})…</option>
            {interiors.map((i) => (
              <option key={i.index} value={i.index}>
                [{i.interior}] {i.name || i.key}
              </option>
            ))}
          </select>
          <button
            type="button"
            disabled={!tauri}
            onClick={() =>
              setTeleportModal({
                x: liveCameraTargetRef.current[0].toFixed(1),
                y: liveCameraTargetRef.current[1].toFixed(1),
                z: liveCameraTargetRef.current[2].toFixed(1),
              })
            }
          >
            Goto XYZ
          </button>
          <select
            aria-label="Pawn output format"
            value={scene.format}
            onChange={(e) => {
              const val = e.target.value;
              if (val === "native" || val === "streamer") {
                void setMapFormat(val)
                  .then(applySceneSnapshot)
                  .catch((err: unknown) => setStatus(`Format error: ${String(err)}`));
              }
            }}
          >
            <option value="streamer">Streamer</option>
            <option value="native">Native</option>
          </select>
          <button
            type="button"
            onClick={() => void undoScene().then(applySceneSnapshot).catch(() => {})}
            disabled={!scene.can_undo}
          >
            Undo
          </button>
          <button
            type="button"
            onClick={() => void redoScene().then(applySceneSnapshot).catch(() => {})}
            disabled={!scene.can_redo}
          >
            Redo
          </button>
        </div>
      </header>

      <main className="workspace">
        <LeftSidebar
          tauri={tauri}
          game={game}
          objects={scene.objects}
          removals={scene.removals}
          groundWarnings={groundWarnings}
          architecture={architecture}
          activeStageId={playSession?.current_stage_id ?? null}
          selectedId={selectedId}
          selectedObj={selectedObj}
          modelQuery={modelQuery}
          modelCategory={modelCategory}
          models={models}
          animLibraries={animLibraries}
          selectedAnimLib={selectedAnimLib}
          anims={anims}
          animPlayback={animPlayback}
          onSelectObject={(id) => {
            setSelectedId(id);
            setPickedWorld(null);
          }}
          onQuickCreate={(kind, modelId) => void handleQuickCreate(kind, modelId)}
          onRestoreRemoval={(id) => {
            if (!tauri) return;
            void restoreWorldBuilding(id)
              .then(applySceneSnapshot)
              .catch((err: unknown) => setStatus(`Restore failed: ${String(err)}`));
          }}
          onModelQueryChange={setModelQuery}
          onModelCategoryChange={setModelCategory}
          onSelectAnimLib={setSelectedAnimLib}
          onAnimPlaybackChange={setAnimPlayback}
          onApplyAnimToSelected={(lib, name) => {
            if (!tauri || !selectedObj) return;
            void updateElementProperties({
              id: selectedObj.id,
              props: { anim_lib: lib, anim_name: name },
            })
              .then((next) => {
                applySceneSnapshot(next);
                setStatus(`Applied animation ${lib}/${name} to #${selectedObj.id}.`);
              })
              .catch((err: unknown) => setStatus(`Apply anim failed: ${String(err)}`));
          }}
          onRefreshArchitecture={() => {
            if (!tauri) return;
            void getSceneArchitecture()
              .then(setArchitecture)
              .catch((err: unknown) => setStatus(`Architecture refresh failed: ${String(err)}`));
          }}
          onFocusPosition={(pos) => {
            void handleTeleport(pos[0], pos[1], pos[2], interior);
          }}
          onOpenMissionStudio={() => setStudioModalOpen(true)}
        />

        <section className="viewport-area">
          <SceneViewport
            objects={scene.objects}
            removals={scene.removals}
            selectedId={selectedId}
            gizmoMode={gizmoMode}
            gameMountedVersion={gameVersion}
            hour={hour}
            interior={interior}
            allInteriors={allInteriors}
            pickWorldMode={pickWorldMode}
            externalCamera={externalCamera}
            animPlayback={animPlayback}
            playSession={playSession}
            onSelect={(id) => {
              setSelectedId(id);
              if (id !== null) setPickedWorld(null);
            }}
            onPickWorldInstance={(inst) => {
              setPickedWorld(inst);
              if (inst) setSelectedId(null);
            }}
            onCommitTransform={handleCommitTransform}
            onCameraChange={handleCameraChange}
            onAnimTimeTick={(t) =>
              setAnimPlayback((prev) => (prev ? { ...prev, timeSec: t } : null))
            }
            onCanvasReady={(c) => {
              viewportCanvasRef.current = c;
            }}
          />
          {playSession?.active && (
            <PlayModeOverlay
              session={playSession}
              onStep={(input: PlayInput) => {
                if (!tauri) return;
                void playStep(input)
                  .then((next) => setPlaySession(next))
                  .catch((err: unknown) => setStatus(`Play step error: ${String(err)}`));
              }}
              onStop={() => {
                if (!tauri) return;
                void playStop()
                  .then(() => {
                    setPlaySession(null);
                    setStatus("Exited Play Mode.");
                  })
                  .catch(() => {});
              }}
              onRecordReplay={() => {
                if (!tauri) return;
                setStatus("Rendering Play Mode replay MP4 via wgpu + ffmpeg…");
                void pickAndRecordSceneVideo({ mode: "replay" })
                  .then((res) => {
                    if (res) {
                      setStatus(
                        `Saved replay video (${res.frames_rendered} frames, ${res.encoder}): ${res.output_path}`,
                      );
                    }
                  })
                  .catch((err: unknown) => setStatus(`Replay video failed: ${String(err)}`));
              }}
            />
          )}
        </section>

        <InspectorPanel
          tauri={tauri}
          gameMounted={game !== null}
          selectedObj={selectedObj}
          groundWarning={selectedObj ? (groundWarnings.get(selectedObj.id) ?? null) : null}
          pickedWorld={pickedWorld}
          onCommitTransform={handleCommitTransform}
          onUpdateProperties={(id, props) => {
            if (!tauri) return;
            void updateElementProperties({ id, props })
              .then(applySceneSnapshot)
              .catch((err: unknown) => setStatus(`Update failed: ${String(err)}`));
          }}
          onSetMaterial={(id, material: MaterialOverride) => {
            if (!tauri) return;
            void setObjectMaterial({ id, material })
              .then(applySceneSnapshot)
              .catch((err: unknown) => setStatus(`Material failed: ${String(err)}`));
          }}
          onClearMaterial={(id, slot) => {
            if (!tauri) return;
            void clearObjectMaterial(id, slot)
              .then(applySceneSnapshot)
              .catch((err: unknown) => setStatus(`Clear material failed: ${String(err)}`));
          }}
          onSnapToGround={(id) => {
            if (!tauri) return;
            void snapElementToGround(id)
              .then((next) => {
                applySceneSnapshot(next);
                setStatus(`Snapped #${id} to GTA ground collision.`);
              })
              .catch((err: unknown) => setStatus(`Snap failed: ${String(err)}`));
          }}
          onDuplicate={(id) => {
            if (!tauri) return;
            void duplicateObject(id, { x: 2, y: 0, z: 0 })
              .then((next) => {
                applySceneSnapshot(next);
                setSelectedId(next.objects[next.objects.length - 1]?.id ?? null);
              })
              .catch((err: unknown) => setStatus(`Duplicate failed: ${String(err)}`));
          }}
          onDelete={(id) => {
            if (!tauri) return;
            void deleteObject(id)
              .then((next) => {
                applySceneSnapshot(next);
                setSelectedId(null);
              })
              .catch((err: unknown) => setStatus(`Delete failed: ${String(err)}`));
          }}
          onRemoveWorldBuilding={(inst, radius) => {
            if (!tauri) return;
            void removeWorldBuilding({
              modelId: inst.model_id,
              position: inst.position,
              radius,
            })
              .then((next) => {
                applySceneSnapshot(next);
                setPickedWorld(null);
                setStatus(`Added RemoveBuildingForPlayer for model #${inst.model_id}.`);
              })
              .catch((err: unknown) => setStatus(`Remove building failed: ${String(err)}`));
          }}
          onClearPickedWorld={() => setPickedWorld(null)}
          onPreviewActorAnim={(actorId, lib, name) => {
            setSelectedAnimLib(lib.toUpperCase());
            setAnimPlayback({
              targetId: actorId,
              library: lib,
              name,
              duration: 2.0,
              playing: true,
              looped: true,
              speed: 1,
              timeSec: 0,
            });
          }}
        />
      </main>

      <footer className="statusbar">
        <span>{status}</span>
      </footer>

      {wgpuPreviewUrl && (
        <div className="modal-backdrop" role="dialog" aria-modal="true">
          <div className="modal">
            <div className="section-header">
              <h2>Hardware wgpu MCP Preview (Exact Namaka Capture)</h2>
              <button type="button" onClick={() => setWgpuPreviewUrl(null)}>
                Close
              </button>
            </div>
            <img src={wgpuPreviewUrl} alt="wgpu MCP preview" className="preview-img" />
          </div>
        </div>
      )}

      {teleportModal && (
        <div className="modal-backdrop" role="dialog" aria-modal="true">
          <div className="modal small-modal">
            <div className="section-header">
              <h2>Teleport Camera (GTA Z-Up)</h2>
              <button type="button" onClick={() => setTeleportModal(null)}>
                Close
              </button>
            </div>
            <div className="vec3-grid">
              {(["x", "y", "z"] as const).map((axis) => (
                <label key={axis}>
                  {axis.toUpperCase()}
                  <input
                    type="number"
                    value={teleportModal[axis]}
                    onChange={(e) =>
                      setTeleportModal({ ...teleportModal, [axis]: e.target.value })
                    }
                  />
                </label>
              ))}
            </div>
            <div className="action-row">
              <button
                type="button"
                onClick={() => {
                  const x = parseFiniteFloat(teleportModal.x, 0);
                  const y = parseFiniteFloat(teleportModal.y, 0);
                  const z = parseFiniteFloat(teleportModal.z, 14);
                  setTeleportModal(null);
                  void handleTeleport(x, y, z);
                }}
              >
                Teleport
              </button>
              <button
                type="button"
                onClick={() => {
                  setTeleportModal(null);
                  void handleTeleport(2496, -1670, 13.8, 0);
                }}
              >
                Grove Street
              </button>
              <button
                type="button"
                onClick={() => {
                  setTeleportModal(null);
                  void handleTeleport(1481, -1742, 14.0, 0);
                }}
              >
                Pershing Sq
              </button>
            </div>
          </div>
        </div>
      )}

      {mapCheck && (
        <div className="modal-backdrop" role="dialog" aria-modal="true">
          <div className="modal">
            <div className="section-header">
              <h2>
                Map Check — {mapCheck.errors} errors, {mapCheck.warnings} warnings ({mapCheck.format}
                )
              </h2>
              <button type="button" onClick={() => setMapCheck(null)}>
                Close
              </button>
            </div>
            {mapCheck.items.length === 0 ? (
              <p className="muted">No issues found. Map is ready for open.mp / SA-MP.</p>
            ) : (
              <ul className="item-list">
                {mapCheck.items.map((item, idx) => (
                  <li key={idx} className="row">
                    <span>
                      [{item.severity.toUpperCase()}] ({item.category}) {item.text}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>
      )}

      {studioModalOpen && (
        <MissionStudioModal
          tauri={tauri}
          missionState={missionState}
          isLiveRecording={isLiveRecording}
          onClose={() => setStudioModalOpen(false)}
          onPublishMission={async (mission) => {
            if (!tauri) return;
            const next = await publishMission({ mission });
            setMissionState(next);
            const arch = await getSceneArchitecture();
            setArchitecture(arch);
            setStatus(`Published mission to live scene (${arch.summary.stage_count} stages).`);
          }}
          onSaveFilterscript={async () => {
            if (!tauri) return;
            const saved = await pickAndSaveFilterscriptFile();
            if (saved) setStatus(`Saved Filterscript .pwn to ${saved}`);
          }}
          onStartPlay={async () => {
            if (!tauri) return;
            const ps = await playStart(true);
            setPlaySession(ps);
            setStudioModalOpen(false);
            setStatus(`Play Mode active — ${ps.objective}`);
          }}
          onRecordVideo={async (mode) => {
            if (!tauri) return;
            setStatus(`Rendering ${mode} video via wgpu + ffmpeg…`);
            try {
              const res = await pickAndRecordSceneVideo({ mode });
              if (res) {
                setStatus(
                  `Rendered ${res.frames_rendered} frames (${res.encoder}) -> ${res.output_path}`,
                );
              } else {
                setStatus("Video render canceled.");
              }
            } catch (err: unknown) {
              setStatus(`Video render failed: ${String(err)}`);
              throw err;
            }
          }}
          onToggleLiveWebmRecord={() => {
            setStudioModalOpen(false);
            toggleLiveRecording();
          }}
        />
      )}

      {pawnModal && (
        <div className="modal-backdrop" role="dialog" aria-modal="true">
          <div className="modal">
            <div className="section-header">
              <h2>{pawnModal.mode === "export" ? "Generated Pawn Code" : "Paste Pawn Code"}</h2>
              <button type="button" onClick={() => setPawnModal(null)}>
                Close
              </button>
            </div>
            <textarea
              value={pawnModal.code}
              readOnly={pawnModal.mode === "export"}
              onChange={(e) => setPawnModal({ ...pawnModal, code: e.target.value })}
              rows={18}
              placeholder="Paste CreateObject / CreateDynamicObject / CreateDynamic3DTextLabel / CreateActor / RemoveBuildingForPlayer lines here…"
            />
            <div className="action-row">
              {pawnModal.mode === "export" ? (
                <button
                  type="button"
                  onClick={() => {
                    void navigator.clipboard
                      .writeText(pawnModal.code)
                      .then(() => setStatus("Copied Pawn code to clipboard."))
                      .catch((err: unknown) => setStatus(`Clipboard copy failed: ${String(err)}`));
                  }}
                >
                  Copy
                </button>
              ) : (
                <button
                  type="button"
                  onClick={() => {
                    if (!tauri) return;
                    void importPawnSource(scene.map_name, pawnModal.code)
                      .then((res) => {
                        applySceneSnapshot(res.scene);
                        setSelectedId(res.scene.objects[0]?.id ?? null);
                        setPawnModal(null);
                        setStatus(`Imported ${res.report.objects_imported} elements from Pawn.`);
                      })
                      .catch((err: unknown) => setStatus(`Import failed: ${String(err)}`));
                  }}
                >
                  Import into Scene
                </button>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
