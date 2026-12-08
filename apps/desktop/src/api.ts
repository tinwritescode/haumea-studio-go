import { invoke } from "@tauri-apps/api/core";
import { listen } from "@tauri-apps/api/event";
import { open, save } from "@tauri-apps/plugin-dialog";
import { z } from "zod";
import {
  type AnimSummary,
  AnimSummarySchema,
  type CameraState,
  CameraStateSchema,
  type DecodedHm3dMesh,
  type DecodedHm3mMesh,
  type DecodedHmtxTexture,
  type ElementKind,
  type EnvironmentState,
  EnvironmentStateSchema,
  type GameSummary,
  GameSummarySchema,
  type ImportPawnResponse,
  ImportPawnResponseSchema,
  type InteriorEntry,
  InteriorEntrySchema,
  type MapCheckReport,
  MapCheckReportSchema,
  type MaterialOverride,
  type MissionStateResponse,
  MissionStateResponseSchema,
  type ModelCategory,
  type ModelDef,
  ModelDefSchema,
  type PawnFormat,
  type PlayInput,
  type PlaySession,
  PlaySessionSchema,
  type RecordResult,
  RecordResultSchema,
  type RotationDegrees,
  type SceneArchitecture,
  SceneArchitectureSchema,
  type SceneSnapshot,
  SceneSnapshotSchema,
  type TextureCatalogEntry,
  TextureCatalogEntrySchema,
  type Vec3,
  type ViewSettings,
  ViewSettingsSchema,
  type WorldInstance,
  WorldInstanceSchema,
  decodeHm3dMesh,
  decodeHm3mMesh,
  decodeHmtxTexture,
} from "./domain";

export type { WorldInstance };

export async function subscribeSceneChanges(onChange: () => void): Promise<() => void> {
  return listen("haumea://scene-changed", () => onChange());
}

export async function checkMap(): Promise<MapCheckReport> {
  return invokeParsed("check_map", {}, MapCheckReportSchema);
}

export function isTauriRuntime(): boolean {
  return typeof window !== "undefined" && "__TAURI_INTERNALS__" in window;
}

async function invokeParsed<T>(
  cmd: string,
  args: Record<string, unknown>,
  schema: z.ZodType<T, z.ZodTypeDef, unknown>,
): Promise<T> {
  const raw: unknown = await invoke(cmd, args);
  return schema.parse(raw);
}

export async function getScene(): Promise<SceneSnapshot> {
  return invokeParsed("get_scene", {}, SceneSnapshotSchema);
}

export async function getGameSummary(): Promise<GameSummary | null> {
  return invokeParsed("get_game_summary", {}, GameSummarySchema.nullable());
}

export async function getCamera(): Promise<CameraState> {
  return invokeParsed("get_camera", {}, CameraStateSchema);
}

export async function setCamera(params: {
  position: [number, number, number];
  target: [number, number, number];
  fov?: number;
  viewport?: [number, number];
  bumpRevision?: boolean;
}): Promise<CameraState> {
  return invokeParsed("set_camera", params, CameraStateSchema);
}

export async function getEnvironment(): Promise<EnvironmentState> {
  return invokeParsed("get_environment", {}, EnvironmentStateSchema);
}

export async function setEnvironment(params: {
  hour: number;
  minute?: number;
  weatherA?: number;
}): Promise<EnvironmentState> {
  return invokeParsed(
    "set_environment",
    { hour: params.hour, minute: params.minute ?? 0, weatherA: params.weatherA },
    EnvironmentStateSchema,
  );
}

export async function getViewSettings(): Promise<ViewSettings> {
  return invokeParsed("get_view_settings", {}, ViewSettingsSchema);
}

export async function setViewSettings(params: {
  interior?: number;
  allInteriors?: boolean;
  collision?: boolean;
}): Promise<ViewSettings> {
  return invokeParsed("set_view_settings", params, ViewSettingsSchema);
}

export async function pickAndMountGameDir(): Promise<GameSummary | null> {
  const selected = await open({
    directory: true,
    multiple: false,
    title: "Select GTA San Andreas Directory",
  });
  if (typeof selected !== "string") return null;
  return invokeParsed("mount_game", { path: selected }, GameSummarySchema);
}

export async function searchModels(
  query: string,
  limit = 80,
  category?: ModelCategory,
): Promise<ModelDef[]> {
  return invokeParsed(
    "search_models",
    { query, category: category && category !== "all" ? category : null, limit },
    z.array(ModelDefSchema),
  );
}

export async function searchTextures(query: string, limit = 60): Promise<TextureCatalogEntry[]> {
  return invokeParsed("search_textures", { query, limit }, z.array(TextureCatalogEntrySchema));
}

export async function listInteriors(filter = "", limit = 120): Promise<InteriorEntry[]> {
  return invokeParsed("list_interiors", { filter, limit }, z.array(InteriorEntrySchema));
}

export async function listAnimLibraries(): Promise<string[]> {
  return invokeParsed("list_anim_libraries", {}, z.array(z.string()));
}

export async function listAnimsInLibrary(library: string): Promise<AnimSummary[]> {
  return invokeParsed("list_anims_in_library", { library }, z.array(AnimSummarySchema));
}

export async function getWorldInstancesNear(params: {
  x: number;
  y: number;
  radius?: number;
  limit?: number;
  interior?: number;
  allInteriors?: boolean;
}): Promise<WorldInstance[]> {
  return invokeParsed(
    "get_world_instances_near",
    {
      x: params.x,
      y: params.y,
      radius: params.radius ?? 165,
      limit: params.limit ?? 220,
      interior: params.interior ?? null,
      allInteriors: params.allInteriors ?? null,
    },
    z.array(WorldInstanceSchema),
  );
}

export async function setMapFormat(format: PawnFormat): Promise<SceneSnapshot> {
  return invokeParsed("set_map_format", { format }, SceneSnapshotSchema);
}

export async function newMap(mapName: string, format: PawnFormat): Promise<SceneSnapshot> {
  return invokeParsed("new_map", { mapName, format }, SceneSnapshotSchema);
}

export async function pickAndImportPawnFile(): Promise<ImportPawnResponse | null> {
  const selected = await open({
    directory: false,
    multiple: false,
    title: "Open Pawn / MTA / IPL Map",
    filters: [{ name: "Map Files", extensions: ["pwn", "inc", "map", "ipl"] }],
  });
  if (typeof selected !== "string") return null;
  return invokeParsed("import_pawn_file", { path: selected }, ImportPawnResponseSchema);
}

export async function importPawnSource(
  mapName: string,
  source: string,
): Promise<ImportPawnResponse> {
  return invokeParsed("import_pawn", { mapName, source }, ImportPawnResponseSchema);
}

export async function exportPawnCode(): Promise<string> {
  return invokeParsed("export_pawn_code", {}, z.string());
}

export async function pickAndSavePawnFile(defaultName: string): Promise<SceneSnapshot | null> {
  const target = await save({
    title: "Save Pawn Map",
    defaultPath: `${defaultName}.pwn`,
    filters: [{ name: "Pawn Maps", extensions: ["pwn", "inc"] }],
  });
  if (typeof target !== "string") return null;
  return invokeParsed("save_pawn_file", { path: target }, SceneSnapshotSchema);
}

export async function addObject(params: {
  modelId: number;
  position: Vec3;
  rotation: RotationDegrees;
}): Promise<SceneSnapshot> {
  return invokeParsed("add_object", params, SceneSnapshotSchema);
}

export async function addElement(params: {
  kind: ElementKind;
  modelId: number;
  position: Vec3;
  rotation: RotationDegrees;
  extra?: Record<string, string>;
  snap?: boolean;
}): Promise<SceneSnapshot> {
  return invokeParsed(
    "add_element",
    {
      kind: params.kind,
      modelId: params.modelId,
      position: params.position,
      rotation: params.rotation,
      extra: params.extra ?? {},
      snap: params.snap ?? true,
    },
    SceneSnapshotSchema,
  );
}

export async function updateElementProperties(params: {
  id: number;
  props: Record<string, string>;
}): Promise<SceneSnapshot> {
  return invokeParsed("update_element_properties", params, SceneSnapshotSchema);
}

export async function snapElementToGround(id: number): Promise<SceneSnapshot> {
  return invokeParsed("snap_element_to_ground", { id }, SceneSnapshotSchema);
}

export async function removeWorldBuilding(params: {
  modelId: number;
  position: Vec3;
  radius: number;
}): Promise<SceneSnapshot> {
  return invokeParsed("remove_world_building", params, SceneSnapshotSchema);
}

export async function restoreWorldBuilding(id: number): Promise<SceneSnapshot> {
  return invokeParsed("restore_world_building", { id }, SceneSnapshotSchema);
}

export async function updateObjectTransform(params: {
  id: number;
  position: Vec3;
  rotation: RotationDegrees;
}): Promise<SceneSnapshot> {
  return invokeParsed("update_object_transform", params, SceneSnapshotSchema);
}

export async function setObjectMaterial(params: {
  id: number;
  material: MaterialOverride;
}): Promise<SceneSnapshot> {
  return invokeParsed("set_object_material", params, SceneSnapshotSchema);
}

export async function clearObjectMaterial(id: number, slot: number): Promise<SceneSnapshot> {
  return invokeParsed("clear_object_material", { id, slot }, SceneSnapshotSchema);
}

export async function duplicateObject(id: number, offset: Vec3): Promise<SceneSnapshot> {
  return invokeParsed("duplicate_object", { id, offset }, SceneSnapshotSchema);
}

export async function deleteObject(id: number): Promise<SceneSnapshot> {
  return invokeParsed("delete_object", { id }, SceneSnapshotSchema);
}

export async function undoScene(): Promise<SceneSnapshot> {
  return invokeParsed("undo_scene", {}, SceneSnapshotSchema);
}

export async function redoScene(): Promise<SceneSnapshot> {
  return invokeParsed("redo_scene", {}, SceneSnapshotSchema);
}

function toArrayBuffer(raw: unknown): ArrayBuffer | null {
  if (raw instanceof ArrayBuffer) return raw;
  if (raw instanceof Uint8Array) {
    const copy = new Uint8Array(raw.byteLength);
    copy.set(raw);
    return copy.buffer;
  }
  return null;
}

export async function fetchModelMeshBinary(modelId: number): Promise<DecodedHm3dMesh | null> {
  const buf = toArrayBuffer(await invoke("get_model_mesh_binary", { modelId }));
  return buf ? decodeHm3dMesh(buf) : null;
}

export async function fetchModelMultimaterialMesh(
  modelId: number,
): Promise<DecodedHm3mMesh | null> {
  const buf = toArrayBuffer(await invoke("get_model_multimaterial_mesh", { modelId }));
  return buf ? decodeHm3mMesh(buf) : null;
}

export async function fetchPosedModelMesh(params: {
  modelId: number;
  animLib?: string;
  animName?: string;
  timeSec: number;
  looped?: boolean;
}): Promise<DecodedHm3mMesh | null> {
  const buf = toArrayBuffer(
    await invoke("get_posed_model_mesh", {
      modelId: params.modelId,
      animLib: params.animLib ?? null,
      animName: params.animName ?? null,
      timeSec: params.timeSec,
      looped: params.looped ?? true,
    }),
  );
  return buf ? decodeHm3mMesh(buf) : null;
}

export async function fetchModelTextureBinary(
  modelId: number,
): Promise<DecodedHmtxTexture | null> {
  const buf = toArrayBuffer(await invoke("get_model_texture_binary", { modelId }));
  return buf ? decodeHmtxTexture(buf) : null;
}

export async function fetchTextureRgba(params: {
  txdName: string;
  textureName: string;
  sourceModelId?: number;
}): Promise<DecodedHmtxTexture | null> {
  const buf = toArrayBuffer(
    await invoke("get_texture_rgba", {
      txdName: params.txdName,
      textureName: params.textureName,
      sourceModelId: params.sourceModelId ?? null,
    }),
  );
  return buf ? decodeHmtxTexture(buf) : null;
}

export async function captureWgpuPreview(
  width = 960,
  height = 540,
): Promise<DecodedHmtxTexture | null> {
  const buf = toArrayBuffer(await invoke("capture_wgpu_preview", { width, height }));
  return buf ? decodeHmtxTexture(buf) : null;
}

export async function getMissionState(): Promise<MissionStateResponse> {
  return invokeParsed("get_mission_state", {}, MissionStateResponseSchema);
}

export async function publishMission(params: {
  mission: Record<string, unknown>;
  syncEntities?: boolean;
  replaceEntities?: boolean;
}): Promise<MissionStateResponse> {
  return invokeParsed(
    "publish_mission",
    {
      mission: params.mission,
      syncEntities: params.syncEntities ?? true,
      replaceEntities: params.replaceEntities ?? true,
    },
    MissionStateResponseSchema,
  );
}

export async function getSceneArchitecture(): Promise<SceneArchitecture> {
  return invokeParsed("get_scene_architecture", {}, SceneArchitectureSchema);
}

export async function exportFilterscriptCode(): Promise<string> {
  return invokeParsed("export_filterscript_code", {}, z.string());
}

export async function pickAndSaveFilterscriptFile(defaultName = "mission.pwn"): Promise<string | null> {
  const target = await save({
    defaultPath: defaultName,
    filters: [{ name: "SA-MP Filterscript", extensions: ["pwn"] }],
  });
  if (typeof target !== "string") return null;
  return invokeParsed("save_filterscript_file", { path: target }, z.string());
}

export async function playStart(autoStartCommand = true): Promise<PlaySession> {
  return invokeParsed("play_start", { autoStartCommand }, PlaySessionSchema);
}

export async function playStop(): Promise<void> {
  await invoke("play_stop", {});
}

export async function playStep(input: PlayInput): Promise<PlaySession> {
  return invokeParsed("play_step", { input }, PlaySessionSchema);
}

export async function pickAndRecordSceneVideo(params: {
  mode: "orbit" | "shot" | "replay";
  shotId?: string;
  width?: number;
  height?: number;
  fps?: number;
  burnHud?: boolean;
}): Promise<RecordResult | null> {
  const target = await save({
    defaultPath: `haumea_${params.mode}.mp4`,
    filters: [
      { name: "MP4 Video", extensions: ["mp4"] },
      { name: "Animated GIF", extensions: ["gif"] },
    ],
  });
  if (typeof target !== "string") return null;
  const storyboardPath = /\.(mp4|gif)$/i.test(target)
    ? target.replace(/\.(mp4|gif)$/i, "_storyboard.png")
    : `${target}_storyboard.png`;
  return invokeParsed(
    "record_scene_video",
    {
      mode: params.mode,
      outputPath: target,
      shotId: params.shotId ?? null,
      width: params.width ?? 640,
      height: params.height ?? 360,
      fps: params.fps ?? 12,
      burnHud: params.burnHud ?? true,
      storyboardPath,
    },
    RecordResultSchema,
  );
}
