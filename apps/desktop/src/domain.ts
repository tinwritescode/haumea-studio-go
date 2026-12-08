import * as THREE from "three";
import { z } from "zod";

export const Vec3Schema = z.object({
  x: z.number(),
  y: z.number(),
  z: z.number(),
});

export const RotationDegreesSchema = z.object({
  x: z.number(),
  y: z.number(),
  z: z.number(),
});

export const PawnFormatSchema = z.enum(["native", "streamer"]);

export const ElementKindSchema = z.enum([
  "object",
  "vehicle",
  "pickup",
  "label",
  "actor",
  "class",
  "gangzone",
  "mapicon",
  "npc",
  "pathpoint",
  "sound",
  "checkpoint",
  "area",
]);

export const MaterialOverrideSchema = z.discriminatedUnion("kind", [
  z.object({
    kind: z.literal("texture"),
    slot: z.number().int().min(0).max(15),
    source_model: z.number().int(),
    txd_name: z.string(),
    texture_name: z.string(),
    color_argb: z.number().int().nonnegative(),
  }),
  z.object({
    kind: z.literal("text"),
    slot: z.number().int().min(0).max(15),
    text: z.string(),
    material_size: z.number().int(),
    font_face: z.string(),
    font_size: z.number().int(),
    bold: z.boolean(),
    font_color_argb: z.number().int().nonnegative(),
    back_color_argb: z.number().int().nonnegative(),
    alignment: z.number().int(),
  }),
]);

export const PlacedObjectSchema = z.object({
  id: z.number().int().nonnegative(),
  kind: ElementKindSchema.default("object"),
  model_id: z.number().int(),
  position: Vec3Schema,
  rotation: RotationDegreesSchema,
  source_degrees: z.tuple([z.number(), z.number(), z.number()]).nullable(),
  draw_distance: z.number(),
  stream_distance: z.number(),
  world_id: z.number().int(),
  interior_id: z.number().int(),
  label: z.string().nullable(),
  group: z.string().nullable(),
  materials: z.array(MaterialOverrideSchema),
  extra: z.record(z.string(), z.string()).default({}),
});

export const RemovedBuildingSchema = z.object({
  id: z.number().int().nonnegative(),
  model_id: z.number().int(),
  position: Vec3Schema,
  radius: z.number(),
});

export const SceneSnapshotSchema = z.object({
  scene_revision: z.number().int().nonnegative().default(0),
  map_name: z.string(),
  path: z.string().nullable().default(null),
  format: PawnFormatSchema,
  objects: z.array(PlacedObjectSchema),
  removals: z.array(RemovedBuildingSchema),
  can_undo: z.boolean(),
  can_redo: z.boolean(),
  dirty: z.boolean(),
});

export const GameSummarySchema = z.object({
  game_dir: z.string(),
  model_count: z.number().int().nonnegative(),
  world_instance_count: z.number().int().nonnegative(),
  img_archive_count: z.number().int().nonnegative(),
  col_count: z.number().int().nonnegative().default(0),
  interior_count: z.number().int().nonnegative().default(0),
  has_samp_assets: z.boolean(),
  custom_model_count: z.number().int().nonnegative().default(0),
  anim_library_count: z.number().int().nonnegative().default(0),
  mount_epoch: z.number().int().nonnegative().default(0),
});

export const CameraStateSchema = z.object({
  camera_revision: z.number().int().nonnegative().default(0),
  position: z.tuple([z.number(), z.number(), z.number()]),
  target: z.tuple([z.number(), z.number(), z.number()]),
  up: z.tuple([z.number(), z.number(), z.number()]),
  fov: z.number(),
  viewport: z.tuple([z.number(), z.number()]),
});

export const EnvironmentStateSchema = z.object({
  hour: z.number().int().min(0).max(23),
  minute: z.number().int().min(0).max(59),
  weather_a: z.number().int().nonnegative(),
  weather_b: z.number().int().nonnegative(),
  blend: z.number(),
});

export const ViewSettingsSchema = z.object({
  all_hours: z.boolean(),
  all_interiors: z.boolean(),
  interior: z.number().int(),
  collision: z.boolean(),
  radar_art_3d: z.boolean(),
});

export const InteriorEntrySchema = z.object({
  index: z.number().int().nonnegative(),
  key: z.string(),
  name: z.string(),
  interior: z.number().int(),
  position: Vec3Schema,
  angle: z.number(),
});

export const TextureCatalogEntrySchema = z.object({
  model: z.number().int(),
  txd: z.string(),
  texture: z.string(),
  samp: z.boolean(),
  custom: z.boolean(),
  tstudio_index: z.number().int().nonnegative().default(0),
});

export const AnimSummarySchema = z.object({
  library: z.string(),
  name: z.string(),
  duration: z.number(),
  bone_count: z.number().int().nonnegative(),
});

export const WorldInstanceSchema = z.object({
  world_index: z.number().int().nonnegative().default(0),
  model_id: z.number(),
  model_name: z.string(),
  interior: z.number(),
  position: Vec3Schema,
  rotation: z.object({ x: z.number(), y: z.number(), z: z.number(), w: z.number() }),
});

export const MapCheckItemSchema = z.object({
  severity: z.enum(["error", "warning", "note"]),
  category: z.string(),
  text: z.string(),
  instance_ids: z.array(z.number().int().nonnegative()),
});

export const MapCheckReportSchema = z.object({
  format: PawnFormatSchema,
  errors: z.number().int().nonnegative(),
  warnings: z.number().int().nonnegative(),
  items: z.array(MapCheckItemSchema),
});

export const ModelKindSchema = z.discriminatedUnion("kind", [
  z.object({ kind: z.literal("object") }),
  z.object({
    kind: z.literal("timed_object"),
    time_on: z.number().int(),
    time_off: z.number().int(),
  }),
  z.object({ kind: z.literal("animated_object"), anim_name: z.string() }),
  z.object({ kind: z.literal("vehicle") }),
  z.object({ kind: z.literal("ped") }),
]);

export const ModelDefSchema = z.object({
  id: z.number().int(),
  model_name: z.string(),
  txd_name: z.string(),
  draw_distance: z.number(),
  flags: z.number().int().nonnegative(),
  kind: ModelKindSchema,
});

export const PawnImportReportSchema = z.object({
  objects_imported: z.number().int().nonnegative(),
  materials_imported: z.number().int().nonnegative(),
  removals_imported: z.number().int().nonnegative(),
  unreadable_calls: z.number().int().nonnegative().default(0),
  skipped_calls: z.array(z.string()),
});

export const ImportPawnResponseSchema = z.object({
  scene: SceneSnapshotSchema,
  report: PawnImportReportSchema,
});

export type Vec3 = z.infer<typeof Vec3Schema>;
export type RotationDegrees = z.infer<typeof RotationDegreesSchema>;
export type PawnFormat = z.infer<typeof PawnFormatSchema>;
export type ElementKind = z.infer<typeof ElementKindSchema>;
export type MaterialOverride = z.infer<typeof MaterialOverrideSchema>;
export type PlacedObject = z.infer<typeof PlacedObjectSchema>;
export type RemovedBuilding = z.infer<typeof RemovedBuildingSchema>;
export type SceneSnapshot = z.infer<typeof SceneSnapshotSchema>;
export type GameSummary = z.infer<typeof GameSummarySchema>;
export type CameraState = z.infer<typeof CameraStateSchema>;
export type EnvironmentState = z.infer<typeof EnvironmentStateSchema>;
export type ViewSettings = z.infer<typeof ViewSettingsSchema>;
export type InteriorEntry = z.infer<typeof InteriorEntrySchema>;
export type TextureCatalogEntry = z.infer<typeof TextureCatalogEntrySchema>;
export type AnimSummary = z.infer<typeof AnimSummarySchema>;
export type WorldInstance = z.infer<typeof WorldInstanceSchema>;
export type ModelCategory = "all" | "object" | "ped" | "vehicle" | "samp" | "custom";
export type MapCheckReport = z.infer<typeof MapCheckReportSchema>;
export type ModelDef = z.infer<typeof ModelDefSchema>;
export type PawnImportReport = z.infer<typeof PawnImportReportSchema>;
export type ImportPawnResponse = z.infer<typeof ImportPawnResponseSchema>;
export type GizmoMode = "translate" | "rotate";

export interface DecodedHm3dMesh {
  positions: Float32Array;
  normals: Float32Array;
  uvs: Float32Array;
  colors: Uint8Array;
  indices: Uint32Array;
  hasColors: boolean;
  boundingSphere: [number, number, number, number];
}

export interface DecodedHm3mGroup {
  start: number;
  count: number;
  materialIndex: number;
}

export interface DecodedHm3mMaterial {
  rgba: [number, number, number, number];
  textureName: string;
}

export interface DecodedHm3mMesh extends DecodedHm3dMesh {
  groups: DecodedHm3mGroup[];
  materials: DecodedHm3mMaterial[];
}

export interface DecodedHmtxTexture {
  width: number;
  height: number;
  rgba: Uint8Array;
}

const DEG2RAD = Math.PI / 180;
const RAD2DEG = 180 / Math.PI;

/**
 * Converts SA-MP Euler degrees (`R = Rz * Rx * Ry`) to a Three.js world quaternion.
 * Matches `haumea-core/src/math.rs::rotation_degrees_to_basis`.
 */
export function sampEulerToThreeQuaternion(rot: RotationDegrees): THREE.Quaternion {
  const sx = Math.sin(rot.x * DEG2RAD);
  const cx = Math.cos(rot.x * DEG2RAD);
  const sy = Math.sin(rot.y * DEG2RAD);
  const cy = Math.cos(rot.y * DEG2RAD);
  const sz = Math.sin(rot.z * DEG2RAD);
  const cz = Math.cos(rot.z * DEG2RAD);

  const m = new THREE.Matrix4().set(
    cz * cy - sz * sx * sy,
    -sz * cx,
    sz * sx * cy + cz * sy,
    0,
    cz * sx * sy + sz * cy,
    cz * cx,
    sz * sy - cz * sx * cy,
    0,
    -sy * cx,
    sx,
    cy * cx,
    0,
    0,
    0,
    0,
    1,
  );

  return new THREE.Quaternion().setFromRotationMatrix(m);
}

/**
 * Extracts SA-MP Euler degrees (`R = Rz * Rx * Ry`) from a Three.js world quaternion.
 * Matches `haumea-core/src/math.rs::rw_quat_to_rotation_degrees`.
 */
export function threeQuaternionToSampEuler(q: THREE.Quaternion): RotationDegrees {
  const m = new THREE.Matrix4().makeRotationFromQuaternion(q);
  const e = m.elements;
  // Column-major elements: right=(e0,e1,e2), up=(e4,e5,e6), at=(e8,e9,e10)
  const rightX = e[0] ?? 1;
  const rightY = e[1] ?? 0;
  const rightZ = e[2] ?? 0;
  const upX = e[4] ?? 0;
  const upY = e[5] ?? 1;
  const upZ = e[6] ?? 0;
  const atZ = e[10] ?? 1;

  const sinX = Math.max(-1, Math.min(1, upZ));
  const rx = Math.asin(sinX);

  let ry: number;
  let rz: number;
  if (Math.abs(sinX) < 0.99999) {
    ry = Math.atan2(-rightZ, atZ);
    rz = Math.atan2(-upX, upY);
  } else {
    ry = 0;
    rz = Math.atan2(rightY, rightX);
  }

  return {
    x: rx * RAD2DEG,
    y: ry * RAD2DEG,
    z: rz * RAD2DEG,
  };
}

/**
 * Converts a GTA SA IPL conjugated quaternion into a Three.js world quaternion,
 * matching `haumea-core/src/math.rs::ipl_quat_to_world_quat`.
 */
export function iplQuatToThreeQuaternion(q: {
  x: number;
  y: number;
  z: number;
  w: number;
}): THREE.Quaternion {
  if (Math.abs(q.x) <= 0.05 && Math.abs(q.y) <= 0.05) {
    const clampedW = Math.max(-1, Math.min(1, q.w));
    const heading = Math.acos(clampedW) * (q.z < 0 ? 2 : -2);
    return new THREE.Quaternion(0, 0, Math.sin(heading * 0.5), Math.cos(heading * 0.5));
  }
  const len = Math.hypot(q.x, q.y, q.z, q.w);
  if (len <= 1e-12) return new THREE.Quaternion(0, 0, 0, 1);
  return new THREE.Quaternion(-q.x / len, -q.y / len, -q.z / len, q.w / len);
}

/** Decodes an `HM3D` binary mesh buffer produced by `haumea-core::rw::encode_mesh_binary`. */
export function decodeHm3dMesh(buffer: ArrayBuffer): DecodedHm3dMesh | null {
  if (buffer.byteLength < 32) return null;
  const view = new DataView(buffer);
  const magic = String.fromCharCode(
    view.getUint8(0),
    view.getUint8(1),
    view.getUint8(2),
    view.getUint8(3),
  );
  if (magic !== "HM3D") return null;

  const vertCount = view.getUint32(4, true);
  const idxCount = view.getUint32(8, true);
  const flags = view.getUint32(12, true);
  if (vertCount === 0 || idxCount === 0) return null;

  const expectedLen = 32 + vertCount * 36 + idxCount * 4;
  if (buffer.byteLength < expectedLen) return null;

  const boundingSphere: [number, number, number, number] = [
    view.getFloat32(16, true),
    view.getFloat32(20, true),
    view.getFloat32(24, true),
    view.getFloat32(28, true),
  ];

  let offset = 32;
  const positions = new Float32Array(buffer.slice(offset, offset + vertCount * 12));
  offset += vertCount * 12;
  const normals = new Float32Array(buffer.slice(offset, offset + vertCount * 12));
  offset += vertCount * 12;
  const uvs = new Float32Array(buffer.slice(offset, offset + vertCount * 8));
  offset += vertCount * 8;
  const colors = new Uint8Array(buffer.slice(offset, offset + vertCount * 4));
  offset += vertCount * 4;
  const indices = new Uint32Array(buffer.slice(offset, offset + idxCount * 4));

  return {
    positions,
    normals,
    uvs,
    colors,
    indices,
    hasColors: (flags & 1) !== 0,
    boundingSphere,
  };
}

const UTF8_DECODER = new TextDecoder("utf-8");

/** Decodes an `HM3M` multi-material binary mesh buffer produced by `encode_multimaterial_mesh_binary`. */
export function decodeHm3mMesh(buffer: ArrayBuffer): DecodedHm3mMesh | null {
  if (buffer.byteLength < 40) return null;
  const view = new DataView(buffer);
  const magic = String.fromCharCode(
    view.getUint8(0),
    view.getUint8(1),
    view.getUint8(2),
    view.getUint8(3),
  );
  if (magic !== "HM3M") return null;

  const vertCount = view.getUint32(4, true);
  const idxCount = view.getUint32(8, true);
  const flags = view.getUint32(12, true);
  if (vertCount === 0 || idxCount === 0) return null;

  const boundingSphere: [number, number, number, number] = [
    view.getFloat32(16, true),
    view.getFloat32(20, true),
    view.getFloat32(24, true),
    view.getFloat32(28, true),
  ];
  const groupCount = view.getUint32(32, true);
  const materialCount = view.getUint32(36, true);

  const minBytes = 40 + vertCount * 36 + idxCount * 4 + groupCount * 12;
  if (!Number.isSafeInteger(minBytes) || buffer.byteLength < minBytes) return null;

  let offset = 40;
  const positions = new Float32Array(buffer.slice(offset, offset + vertCount * 12));
  offset += vertCount * 12;
  const normals = new Float32Array(buffer.slice(offset, offset + vertCount * 12));
  offset += vertCount * 12;
  const uvs = new Float32Array(buffer.slice(offset, offset + vertCount * 8));
  offset += vertCount * 8;
  const colors = new Uint8Array(buffer.slice(offset, offset + vertCount * 4));
  offset += vertCount * 4;
  const indices = new Uint32Array(buffer.slice(offset, offset + idxCount * 4));
  offset += idxCount * 4;

  const groups: DecodedHm3mGroup[] = [];
  for (let i = 0; i < groupCount; i++) {
    const start = view.getUint32(offset, true);
    const count = view.getUint32(offset + 4, true);
    const materialIndex = view.getUint32(offset + 8, true);
    offset += 12;
    groups.push({ start, count, materialIndex });
  }

  const materials: DecodedHm3mMaterial[] = [];
  const bytes = new Uint8Array(buffer);
  for (let i = 0; i < materialCount; i++) {
    if (offset + 6 > buffer.byteLength) return null;
    const rgba: [number, number, number, number] = [
      view.getUint8(offset),
      view.getUint8(offset + 1),
      view.getUint8(offset + 2),
      view.getUint8(offset + 3),
    ];
    const texLen = view.getUint16(offset + 4, true);
    offset += 6;
    if (offset + texLen > buffer.byteLength) return null;
    const textureName =
      texLen > 0 ? UTF8_DECODER.decode(bytes.subarray(offset, offset + texLen)) : "";
    offset += texLen;
    materials.push({ rgba, textureName });
  }

  return {
    positions,
    normals,
    uvs,
    colors,
    indices,
    hasColors: (flags & 1) !== 0,
    boundingSphere,
    groups,
    materials,
  };
}

/** Decodes an `HMTX` binary RGBA8 texture buffer from Rust. */
export function decodeHmtxTexture(buffer: ArrayBuffer): DecodedHmtxTexture | null {
  if (buffer.byteLength < 12) return null;
  const view = new DataView(buffer);
  const magic = String.fromCharCode(
    view.getUint8(0),
    view.getUint8(1),
    view.getUint8(2),
    view.getUint8(3),
  );
  if (magic !== "HMTX") return null;

  const width = view.getUint32(4, true);
  const height = view.getUint32(8, true);
  const byteLen = width * height * 4;
  if (width === 0 || height === 0 || buffer.byteLength < 12 + byteLen) {
    return null;
  }

  return {
    width,
    height,
    rgba: new Uint8Array(buffer.slice(12, 12 + byteLen)),
  };
}

/** Converts SA-MP `0xAARRGGBB` tint to CSS `#rrggbb`, returning `null` when `0` (untinted). */
export function argbToHexColor(argb: number): string | null {
  if (argb === 0) return null;
  const rgb = argb & 0xffffff;
  return `#${rgb.toString(16).padStart(6, "0")}`;
}

/** Converts SA-MP `0xAARRGGBB` to CSS `rgba(r, g, b, a)`. */
export function argbToCssRgba(argb: number): string {
  const a = ((argb >>> 24) & 0xff) / 255;
  const r = (argb >>> 16) & 0xff;
  const g = (argb >>> 8) & 0xff;
  const b = argb & 0xff;
  return `rgba(${r}, ${g}, ${b}, ${a.toFixed(3)})`;
}

/** Converts CSS `#rrggbb` to SA-MP `0xFFRRGGBB` (`0xAARRGGBB`, for ObjectMaterial/MaterialText). */
export function hexToArgb(hex: string): number {
  const clean = hex.trim().replace(/^#/, "").replace(/^0x/i, "");
  const rgb = Number.parseInt(clean, 16);
  if (Number.isNaN(rgb)) return 0xffffffff;
  if (clean.length <= 6) {
    return (0xff000000 | (rgb & 0xffffff)) >>> 0;
  }
  return rgb >>> 0;
}

/**
 * Extracts CSS `#rrggbb` from a SA-MP `0xRRGGBBAA` color string (used by 3D Text Labels,
 * GangZones, and MapIcons) or a 6-digit `#rrggbb` string.
 */
export function rgbaHexToCssHex(raw: string | undefined, fallback: string): string {
  if (!raw) return fallback;
  const clean = raw.trim().replace(/^#/, "").replace(/^0x/i, "");
  if (!/^[0-9a-fA-F]{6,8}$/.test(clean)) return fallback;
  if (clean.length === 6) {
    return `#${clean.toLowerCase()}`;
  }
  const padded = clean.padStart(8, "0");
  return `#${padded.slice(0, 6).toLowerCase()}`;
}

/**
 * Serializes CSS `#rrggbb` to SA-MP `0xRRGGBBAA`, preserving an existing 8-digit alpha byte when
 * provided (otherwise using `defaultAlphaHex`, e.g. `"FF"` for labels/icons or `"80"` for gangzones).
 */
export function cssHexToSampRgba(params: {
  hex: string;
  defaultAlphaHex: string;
  existing?: string;
}): string {
  const rgbClean = params.hex.trim().replace(/^#/, "").replace(/^0x/i, "").slice(0, 6).toUpperCase();
  const rgb = /^[0-9A-F]{6}$/.test(rgbClean) ? rgbClean : "FFFFFF";
  let alpha = params.defaultAlphaHex.trim().toUpperCase().padStart(2, "0").slice(-2);
  if (params.existing) {
    const prev = params.existing.trim().replace(/^#/, "").replace(/^0x/i, "");
    if (/^[0-9a-fA-F]{8}$/.test(prev)) {
      alpha = prev.slice(6, 8).toUpperCase();
    }
  }
  return `0x${rgb}${alpha}`;
}

/** Returns the default GTA SA / SA-MP model ID for each element kind (exhaustive). */
export function defaultModelForKind(kind: ElementKind): number {
  switch (kind) {
    case "object":
      return 19353;
    case "vehicle":
      return 411;
    case "actor":
      return 105;
    case "npc":
      return 280;
    case "pickup":
      return 1240;
    case "checkpoint":
      return 1317;
    case "mapicon":
      return 52;
    case "label":
      return 1239;
    case "pathpoint":
      return 1318;
    case "sound":
      return 2232;
    case "class":
      return 0;
    case "gangzone":
    case "area":
      return 0;
    default: {
      const _exhaustive: never = kind;
      return _exhaustive;
    }
  }
}

/** Matches Rust `haumea_core::mapcheck::is_explicitly_floating`. */
export function isElementExplicitlyFloating(obj: PlacedObject): boolean {
  const af = obj.extra.allow_floating?.trim().toLowerCase();
  if (af === "1" || af === "true" || af === "yes" || af === "on") {
    return true;
  }
  const gr = obj.extra.grounded?.trim().toLowerCase();
  if (gr === "0" || gr === "false" || gr === "no" || gr === "off") {
    return true;
  }
  return false;
}

/** Parses a numeric string preserving `0` and falling back only when blank or non-finite. */
export function parseFiniteFloat(raw: string | undefined, fallback: number): number {
  if (raw === undefined || raw.trim() === "") return fallback;
  const n = Number.parseFloat(raw);
  return Number.isFinite(n) ? n : fallback;
}

export interface SampTextSegment {
  text: string;
  color: string;
}

/**
 * Parses SA-MP multiline text containing inline `{RRGGBB}` color codes into styled segments per line.
 */
export function parseSampColorLines(raw: string, defaultHex = "#ffffff"): SampTextSegment[][] {
  const normalized = raw.replace(/\r\n/g, "\n").replace(/\\n/g, "\n");
  const lines = normalized.split("\n");
  let activeColor = defaultHex;
  const out: SampTextSegment[][] = [];
  const tagRe = /\{([0-9a-fA-F]{6})\}/g;

  for (const line of lines) {
    const segs: SampTextSegment[] = [];
    let lastIdx = 0;
    tagRe.lastIndex = 0;
    let match = tagRe.exec(line);
    while (match !== null) {
      if (match.index > lastIdx) {
        segs.push({ text: line.slice(lastIdx, match.index), color: activeColor });
      }
      activeColor = `#${match[1] ?? "ffffff"}`;
      lastIdx = match.index + match[0].length;
      match = tagRe.exec(line);
    }
    if (lastIdx < line.length) {
      segs.push({ text: line.slice(lastIdx), color: activeColor });
    }
    if (segs.length === 0) {
      segs.push({ text: "", color: activeColor });
    }
    out.push(segs);
  }
  return out;
}

// ============================================================================
// Mission / Filterscript / Playtest / Scene Architecture / Video Domain
// ============================================================================

export const MissionDiagnosticSchema = z.object({
  severity: z.enum(["error", "warning"]),
  code: z.string(),
  message: z.string(),
  stage_id: z.string().nullable().optional(),
  entity_key: z.string().nullable().optional(),
});
export type MissionDiagnostic = z.infer<typeof MissionDiagnosticSchema>;

export const ActiveCheckpointSchema = z.object({
  position: Vec3Schema,
  radius: z.number(),
  race: z.boolean(),
});

export const ActiveDialogSchema = z.object({
  dialog_id: z.number(),
  style: z.enum(["msgbox", "input", "list", "password"]),
  title: z.string(),
  body: z.string(),
  button1: z.string(),
  button2: z.string(),
});

export const ChatEntrySchema = z.object({
  time_sec: z.number(),
  color: z.string(),
  text: z.string(),
});

export const PlaySessionSchema = z.object({
  active: z.boolean(),
  mission_id: z.string().nullable(),
  player_pos: Vec3Schema,
  player_heading: z.number(),
  player_skin: z.number(),
  in_vehicle_id: z.number().nullable(),
  in_vehicle_model: z.number().nullable(),
  health: z.number(),
  money: z.number(),
  score: z.number(),
  elapsed_sec: z.number(),
  current_stage_id: z.string().nullable(),
  reached_stages: z.array(z.string()),
  completed: z.boolean(),
  failed_reason: z.string().nullable(),
  active_checkpoint: ActiveCheckpointSchema.nullable(),
  active_dialog: ActiveDialogSchema.nullable(),
  objective: z.string(),
  game_text: z.string().nullable(),
  chat_log: z.array(ChatEntrySchema),
  collision_blocks: z.number(),
});
export type PlaySession = z.infer<typeof PlaySessionSchema>;

export const MissionStateResponseSchema = z.object({
  mission_revision: z.number(),
  mission: z.record(z.unknown()).nullable(),
  filterscript_pwn: z.string().nullable(),
  diagnostics: z.array(MissionDiagnosticSchema),
  play_session: PlaySessionSchema.nullable(),
  last_playtest: z.record(z.unknown()).nullable(),
  mcp_socket_path: z.string(),
});
export type MissionStateResponse = z.infer<typeof MissionStateResponseSchema>;

export const ArchitectureZoneSchema = z.object({
  id: z.string(),
  name: z.string(),
  role: z.string(),
  description: z.string(),
  center: z.tuple([z.number(), z.number(), z.number()]),
  radius: z.number(),
  element_ids: z.array(z.number()),
  groups: z.array(
    z.object({
      name: z.string(),
      element_ids: z.array(z.number()),
      counts_by_kind: z.record(z.number()),
    }),
  ),
  warning_count: z.number(),
});

export const FlowNodeSchema = z.object({
  id: z.string(),
  kind: z.string(),
  label: z.string(),
  subtitle: z.string(),
  zone: z.string().nullable(),
  position: z.tuple([z.number(), z.number(), z.number()]).nullable(),
  layer: z.number(),
  lane: z.number(),
});

export const FlowEdgeSchema = z.object({
  from: z.string(),
  to: z.string(),
  label: z.string(),
  kind: z.string(),
});

export const SceneArchitectureSchema = z.object({
  summary: z.object({
    map_name: z.string(),
    format: PawnFormatSchema,
    total_elements: z.number(),
    total_removals: z.number(),
    bounds_min: z.tuple([z.number(), z.number(), z.number()]).nullable(),
    bounds_max: z.tuple([z.number(), z.number(), z.number()]).nullable(),
    budgets: z.array(
      z.object({
        kind: z.string(),
        count: z.number(),
        limit: z.number().nullable(),
      }),
    ),
    grounding: z.object({
      grounded: z.number(),
      floating: z.number(),
      buried: z.number(),
      no_ground: z.number(),
      exempt: z.number(),
    }),
    mission_id: z.string().nullable(),
    mission_title: z.string().nullable(),
    stage_count: z.number(),
    shot_count: z.number(),
  }),
  zones: z.array(ArchitectureZoneSchema),
  flow_nodes: z.array(FlowNodeSchema),
  flow_edges: z.array(FlowEdgeSchema),
  issues: z.array(
    z.object({
      severity: z.enum(["error", "warning"]),
      code: z.string(),
      message: z.string(),
    }),
  ),
  mermaid: z.string(),
});
export type SceneArchitecture = z.infer<typeof SceneArchitectureSchema>;

export const RecordResultSchema = z.object({
  output_path: z.string(),
  encoder: z.string(),
  frames_rendered: z.number(),
  width: z.number(),
  height: z.number(),
  fps: z.number(),
  duration_sec: z.number(),
  storyboard_path: z.string().nullable(),
  frames_dir: z.string().nullable(),
  note: z.string().nullable(),
});
export type RecordResult = z.infer<typeof RecordResultSchema>;

export type PlayInput =
  | { action: "move_vector"; dx: number; dy: number; sprint?: boolean; dt?: number }
  | { action: "move_to"; target: Vec3; speed?: number; max_sec?: number }
  | { action: "teleport"; position: Vec3; heading?: number }
  | { action: "command"; text: string }
  | { action: "interact" }
  | { action: "enter_vehicle"; entity_key?: string }
  | { action: "exit_vehicle" }
  | { action: "dialog_respond"; button: number; listitem: number; input_text: string }
  | { action: "tick"; dt: number };

export function buildMcpClientConfigJson(socketPath: string): string {
  return JSON.stringify(
    {
      mcpServers: {
        "haumea-studio": {
          command: "haumea-mcp",
          args: ["--socket", socketPath],
        },
      },
    },
    null,
    2,
  );
}

export const DEMO_GROVE_MISSION = {
  id: "grove_express",
  title: "Grove Street Express",
  description: "Talk to Sweet, choose a delivery route, board the Infernus, and hit the dropoff.",
  author: "Haumea Studio RS",
  command: "/groveexpress",
  format: "streamer",
  target_runtime: "open_mp",
  start_position: { x: 2491.5, y: -1669.0, z: 13.34 },
  start_heading: 270.0,
  player_skin: 105,
  environment: { hour: 17, minute: 30, weather: 1 },
  zones: [
    {
      id: "grove_hub",
      name: "Grove Street Hub",
      role: "briefing",
      center: { x: 2496.0, y: -1670.0, z: 13.34 },
      radius: 28.0,
      group: "GroveHub",
      description: "Briefing & Infernus garage",
    },
    {
      id: "dropoff",
      name: "East Grove Dropoff",
      role: "objective",
      center: { x: 2518.0, y: -1670.0, z: 13.5 },
      radius: 18.0,
      group: "Dropoff",
      description: "Final delivery checkpoint",
    },
  ],
  entities: [
    {
      key: "sweet_boss",
      kind: "actor",
      model_id: 106,
      position: { x: 2495.5, y: -1668.5, z: 13.34 },
      rotation: { x: 0, y: 0, z: 90 },
      label: "Sweet",
      group: "GroveHub",
      zone: "grove_hub",
      snap_to_ground: true,
    },
    {
      key: "grove_infernus",
      kind: "vehicle",
      model_id: 411,
      position: { x: 2501.0, y: -1672.0, z: 13.34 },
      rotation: { x: 0, y: 0, z: 270 },
      label: "Infernus",
      group: "GroveHub",
      zone: "grove_hub",
      snap_to_ground: true,
      extra: { plate: "GROVE-01" },
    },
  ],
  stages: [
    {
      id: "talk_sweet",
      title: "Talk to Sweet",
      objective: "Walk to Sweet and press F/E",
      zone: "grove_hub",
      trigger: { kind: "interact_actor", entity_key: "sweet_boss", radius: 4.5, prompt: "Press F/E to talk to Sweet" },
      on_enter: [{ kind: "play_actor_anim", entity_key: "sweet_boss", library: "PED", name: "IDLE_chat", looped: true }],
      on_complete: [
        {
          kind: "show_dialog",
          dialog_id: 901,
          style: "list",
          title: "Grove Express Briefing",
          body: "Standard Delivery (+$5,000)\nVIP Rush Delivery (+$10,000)",
          button1: "Accept",
          button2: "Decline",
        },
      ],
      next_stage: "accept_brief",
    },
    {
      id: "accept_brief",
      title: "Choose Contract",
      objective: "Select a contract option in the dialog",
      zone: "grove_hub",
      trigger: { kind: "dialog_choice", dialog_id: 901, expected_button: 1 },
      next_stage: "board_car",
    },
    {
      id: "board_car",
      title: "Board the Infernus",
      objective: "Press F/E near the Infernus to enter",
      zone: "grove_hub",
      trigger: { kind: "enter_vehicle", entity_key: "grove_infernus", model_id: 411 },
      next_stage: "deliver_cp",
    },
    {
      id: "deliver_cp",
      title: "Drive to Dropoff",
      objective: "Drive through the East Grove checkpoint",
      zone: "dropoff",
      trigger: { kind: "enter_checkpoint", position: { x: 2518.0, y: -1670.0, z: 13.5 }, radius: 4.5, race: false },
      on_complete: [{ kind: "give_reward", money: 5000, score: 10, message: "Delivery complete! +$5,000" }],
    },
  ],
  shots: [
    {
      id: "grove_flyover",
      name: "Grove Street Flyover",
      fps: 12,
      keyframes: [
        { time_sec: 0, position: [2480, -1684, 19], target: [2496, -1670, 14], fov: 60, caption: "Grove Street Hub" },
        { time_sec: 2.5, position: [2526, -1684, 21], target: [2505, -1670, 14], fov: 56, caption: "Ready to Play" },
      ],
    },
  ],
} as const;
