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

type WailsAppBindings = Record<string, (...args: unknown[]) => Promise<unknown>>;

interface WailsWindow extends Window {
  go?: { desktop?: { App?: WailsAppBindings } };
  runtime?: {
    EventsOn: (eventName: string, callback: (...data: unknown[]) => void) => () => void;
  };
}

function getWailsApp(): WailsAppBindings {
  const w = window as WailsWindow;
  const app = w.go?.desktop?.App;
  if (!app) {
    throw new Error("Wails desktop runtime not available");
  }
  return app;
}

export function isTauriRuntime(): boolean {
  if (typeof window === "undefined") return false;
  return Boolean((window as WailsWindow).go?.desktop?.App);
}

export async function subscribeSceneChanges(onChange: () => void): Promise<() => void> {
  const rt = (window as WailsWindow).runtime;
  if (!rt) return () => {};
  return rt.EventsOn("haumea://scene-changed", () => onChange());
}

async function callParsed<T>(
  method: string,
  args: unknown[],
  schema: z.ZodType<T, z.ZodTypeDef, unknown>,
): Promise<T> {
  const app = getWailsApp();
  const fn = app[method];
  if (typeof fn !== "function") {
    throw new Error(`Wails method ${method} not bound`);
  }
  const raw = await fn(...args);
  return schema.parse(raw);
}

async function fetchBinary(url: string): Promise<ArrayBuffer | null> {
  const resp = await fetch(url);
  if (!resp.ok) return null;
  const buf = await resp.arrayBuffer();
  return buf.byteLength > 0 ? buf : null;
}

export async function checkMap(): Promise<MapCheckReport> {
  return callParsed("CheckMap", [], MapCheckReportSchema);
}

export async function getScene(): Promise<SceneSnapshot> {
  return callParsed("GetScene", [], SceneSnapshotSchema);
}

export async function getGameSummary(): Promise<GameSummary | null> {
  return callParsed("GetGameSummary", [], GameSummarySchema.nullable());
}

export async function getCamera(): Promise<CameraState> {
  return callParsed("GetCamera", [], CameraStateSchema);
}

export async function setCamera(params: {
  position: [number, number, number];
  target: [number, number, number];
  fov?: number;
  viewport?: [number, number];
  bumpRevision?: boolean;
}): Promise<CameraState> {
  return callParsed(
    "SetCamera",
    [
      params.position,
      params.target,
      params.fov ?? null,
      params.viewport ?? null,
      params.bumpRevision ?? false,
    ],
    CameraStateSchema,
  );
}

export async function getEnvironment(): Promise<EnvironmentState> {
  return callParsed("GetEnvironment", [], EnvironmentStateSchema);
}

export async function setEnvironment(params: {
  hour: number;
  minute?: number;
  weatherA?: number;
}): Promise<EnvironmentState> {
  return callParsed(
    "SetEnvironment",
    [params.hour, params.minute ?? 0, params.weatherA ?? null],
    EnvironmentStateSchema,
  );
}

export async function getViewSettings(): Promise<ViewSettings> {
  return callParsed("GetViewSettings", [], ViewSettingsSchema);
}

export async function setViewSettings(params: {
  interior?: number;
  allInteriors?: boolean;
  collision?: boolean;
}): Promise<ViewSettings> {
  return callParsed(
    "SetViewSettings",
    [params.interior ?? null, params.allInteriors ?? null, params.collision ?? null],
    ViewSettingsSchema,
  );
}

export async function pickAndMountGameDir(): Promise<GameSummary | null> {
  return callParsed("PickAndMountGameDir", [], GameSummarySchema.nullable());
}

export async function searchModels(
  query: string,
  limit = 80,
  category?: ModelCategory,
): Promise<ModelDef[]> {
  return callParsed(
    "SearchModels",
    [query, category && category !== "all" ? category : "", limit],
    z.array(ModelDefSchema),
  );
}

export async function searchTextures(query: string, limit = 60): Promise<TextureCatalogEntry[]> {
  return callParsed("SearchTextures", [query, limit], z.array(TextureCatalogEntrySchema));
}

export async function listInteriors(filter = "", limit = 120): Promise<InteriorEntry[]> {
  return callParsed("ListInteriors", [filter, limit], z.array(InteriorEntrySchema));
}

export async function listAnimLibraries(): Promise<string[]> {
  return callParsed("ListAnimLibraries", [], z.array(z.string()));
}

export async function listAnimsInLibrary(library: string): Promise<AnimSummary[]> {
  return callParsed("ListAnimsInLibrary", [library], z.array(AnimSummarySchema));
}

export async function getWorldInstancesNear(params: {
  x: number;
  y: number;
  radius?: number;
  limit?: number;
  interior?: number;
  allInteriors?: boolean;
}): Promise<WorldInstance[]> {
  return callParsed(
    "GetWorldInstancesNear",
    [
      params.x,
      params.y,
      params.radius ?? 165,
      params.limit ?? 220,
      params.interior ?? null,
      params.allInteriors ?? null,
    ],
    z.array(WorldInstanceSchema),
  );
}

export async function setMapFormat(format: PawnFormat): Promise<SceneSnapshot> {
  return callParsed("SetMapFormat", [format], SceneSnapshotSchema);
}

export async function newMap(mapName: string, format: PawnFormat): Promise<SceneSnapshot> {
  return callParsed("NewMap", [mapName, format], SceneSnapshotSchema);
}

export async function pickAndImportPawnFile(): Promise<ImportPawnResponse | null> {
  return callParsed("PickAndImportPawnFile", [], ImportPawnResponseSchema.nullable());
}

export async function importPawnSource(
  mapName: string,
  source: string,
): Promise<ImportPawnResponse> {
  return callParsed("ImportPawn", [mapName, source], ImportPawnResponseSchema);
}

export async function exportPawnCode(): Promise<string> {
  return callParsed("ExportPawnCode", [], z.string());
}

export async function pickAndSavePawnFile(defaultName: string): Promise<SceneSnapshot | null> {
  return callParsed("PickAndSavePawnFile", [defaultName], SceneSnapshotSchema.nullable());
}

export async function addObject(params: {
  modelId: number;
  position: Vec3;
  rotation: RotationDegrees;
}): Promise<SceneSnapshot> {
  return callParsed("AddObject", [params.modelId, params.position, params.rotation], SceneSnapshotSchema);
}

export async function addElement(params: {
  kind: ElementKind;
  modelId: number;
  position: Vec3;
  rotation: RotationDegrees;
  extra?: Record<string, string>;
  snap?: boolean;
}): Promise<SceneSnapshot> {
  return callParsed(
    "AddElement",
    [
      params.kind,
      params.modelId,
      params.position,
      params.rotation,
      params.extra ?? {},
      params.snap ?? true,
    ],
    SceneSnapshotSchema,
  );
}

export async function updateElementProperties(params: {
  id: number;
  props: Record<string, string>;
}): Promise<SceneSnapshot> {
  return callParsed("UpdateElementProperties", [params.id, params.props], SceneSnapshotSchema);
}

export async function snapElementToGround(id: number): Promise<SceneSnapshot> {
  return callParsed("SnapElementToGround", [id], SceneSnapshotSchema);
}

export async function removeWorldBuilding(params: {
  modelId: number;
  position: Vec3;
  radius: number;
}): Promise<SceneSnapshot> {
  return callParsed(
    "RemoveWorldBuilding",
    [params.modelId, params.position, params.radius],
    SceneSnapshotSchema,
  );
}

export async function restoreWorldBuilding(id: number): Promise<SceneSnapshot> {
  return callParsed("RestoreWorldBuilding", [id], SceneSnapshotSchema);
}

export async function updateObjectTransform(params: {
  id: number;
  position: Vec3;
  rotation: RotationDegrees;
}): Promise<SceneSnapshot> {
  return callParsed(
    "UpdateObjectTransform",
    [params.id, params.position, params.rotation],
    SceneSnapshotSchema,
  );
}

export async function setObjectMaterial(params: {
  id: number;
  material: MaterialOverride;
}): Promise<SceneSnapshot> {
  return callParsed("SetObjectMaterial", [params.id, params.material], SceneSnapshotSchema);
}

export async function clearObjectMaterial(id: number, slot: number): Promise<SceneSnapshot> {
  return callParsed("ClearObjectMaterial", [id, slot], SceneSnapshotSchema);
}

export async function duplicateObject(id: number, offset: Vec3): Promise<SceneSnapshot> {
  return callParsed("DuplicateObject", [id, offset], SceneSnapshotSchema);
}

export async function deleteObject(id: number): Promise<SceneSnapshot> {
  return callParsed("DeleteObject", [id], SceneSnapshotSchema);
}

export async function undoScene(): Promise<SceneSnapshot> {
  return callParsed("UndoScene", [], SceneSnapshotSchema);
}

export async function redoScene(): Promise<SceneSnapshot> {
  return callParsed("RedoScene", [], SceneSnapshotSchema);
}

export async function fetchModelMeshBinary(modelId: number): Promise<DecodedHm3dMesh | null> {
  const buf = await fetchBinary(`/api/binary/model-mesh?modelId=${encodeURIComponent(modelId)}`);
  return buf ? decodeHm3dMesh(buf) : null;
}

export async function fetchModelMultimaterialMesh(
  modelId: number,
): Promise<DecodedHm3mMesh | null> {
  const buf = await fetchBinary(
    `/api/binary/model-multimaterial?modelId=${encodeURIComponent(modelId)}`,
  );
  return buf ? decodeHm3mMesh(buf) : null;
}

export async function fetchPosedModelMesh(params: {
  modelId: number;
  animLib?: string;
  animName?: string;
  timeSec: number;
  looped?: boolean;
}): Promise<DecodedHm3mMesh | null> {
  const qs = new URLSearchParams({
    modelId: String(params.modelId),
    timeSec: String(params.timeSec),
    looped: String(params.looped ?? true),
  });
  if (params.animLib) qs.set("animLib", params.animLib);
  if (params.animName) qs.set("animName", params.animName);
  const buf = await fetchBinary(`/api/binary/posed-mesh?${qs.toString()}`);
  return buf ? decodeHm3mMesh(buf) : null;
}

export async function fetchModelTextureBinary(
  modelId: number,
): Promise<DecodedHmtxTexture | null> {
  const buf = await fetchBinary(`/api/binary/model-texture?modelId=${encodeURIComponent(modelId)}`);
  return buf ? decodeHmtxTexture(buf) : null;
}

export async function fetchTextureRgba(params: {
  txdName: string;
  textureName: string;
  sourceModelId?: number;
}): Promise<DecodedHmtxTexture | null> {
  const qs = new URLSearchParams({
    txdName: params.txdName,
    textureName: params.textureName,
  });
  if (params.sourceModelId !== undefined) qs.set("sourceModelId", String(params.sourceModelId));
  const buf = await fetchBinary(`/api/binary/texture-rgba?${qs.toString()}`);
  return buf ? decodeHmtxTexture(buf) : null;
}

export async function captureWgpuPreview(
  width = 960,
  height = 540,
): Promise<DecodedHmtxTexture | null> {
  const buf = await fetchBinary(`/api/binary/capture-preview?width=${width}&height=${height}`);
  return buf ? decodeHmtxTexture(buf) : null;
}

export async function getMissionState(): Promise<MissionStateResponse> {
  return callParsed("GetMissionState", [], MissionStateResponseSchema);
}

export async function publishMission(params: {
  mission: Record<string, unknown>;
  syncEntities?: boolean;
  replaceEntities?: boolean;
}): Promise<MissionStateResponse> {
  return callParsed(
    "PublishMission",
    [params.mission, params.syncEntities ?? true, params.replaceEntities ?? true],
    MissionStateResponseSchema,
  );
}

export async function getSceneArchitecture(): Promise<SceneArchitecture> {
  return callParsed("GetSceneArchitecture", [], SceneArchitectureSchema);
}

export async function exportFilterscriptCode(): Promise<string> {
  return callParsed("ExportFilterscriptCode", [], z.string());
}

export async function pickAndSaveFilterscriptFile(
  defaultName = "mission.pwn",
): Promise<string | null> {
  return callParsed("PickAndSaveFilterscriptFile", [defaultName], z.string().nullable());
}

export async function playStart(autoStartCommand = true): Promise<PlaySession> {
  return callParsed("PlayStart", [autoStartCommand], PlaySessionSchema);
}

export async function playStop(): Promise<void> {
  const fn = getWailsApp().PlayStop;
  if (typeof fn === "function") {
    await fn();
  }
}

export async function playStep(input: PlayInput): Promise<PlaySession> {
  return callParsed("PlayStep", [input], PlaySessionSchema);
}

export async function pickAndRecordSceneVideo(params: {
  mode: "orbit" | "shot" | "replay";
  shotId?: string;
  width?: number;
  height?: number;
  fps?: number;
  burnHud?: boolean;
}): Promise<RecordResult | null> {
  return callParsed(
    "PickAndRecordSceneVideo",
    [
      params.mode,
      params.shotId ?? "",
      params.width ?? 640,
      params.height ?? 360,
      params.fps ?? 12,
      params.burnHud ?? true,
    ],
    RecordResultSchema.nullable(),
  );
}
