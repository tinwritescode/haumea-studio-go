import { useEffect, useRef } from "react";
import * as THREE from "three";
import { OrbitControls } from "three/examples/jsm/controls/OrbitControls.js";
import { TransformControls } from "three/examples/jsm/controls/TransformControls.js";
import {
  type WorldInstance,
  fetchModelMultimaterialMesh,
  fetchPosedModelMesh,
  fetchTextureRgba,
  getWorldInstancesNear,
  isTauriRuntime,
} from "../api";
import {
  type CameraState,
  type DecodedHm3mMaterial,
  type GizmoMode,
  type MaterialOverride,
  type PlacedObject,
  type PlaySession,
  type RemovedBuilding,
  type RotationDegrees,
  type Vec3,
  WorldInstanceSchema,
  argbToCssRgba,
  argbToHexColor,
  iplQuatToThreeQuaternion,
  parseSampColorLines,
  rgbaHexToCssHex,
  sampEulerToThreeQuaternion,
  threeQuaternionToSampEuler,
} from "../domain";

export interface AnimPlaybackState {
  targetId: number | null;
  library: string;
  name: string;
  duration: number;
  playing: boolean;
  looped: boolean;
  speed: number;
  timeSec: number;
}

interface SceneViewportProps {
  objects: readonly PlacedObject[];
  removals: readonly RemovedBuilding[];
  selectedId: number | null;
  gizmoMode: GizmoMode;
  gameMountedVersion: number;
  hour: number;
  interior: number;
  allInteriors: boolean;
  pickWorldMode: boolean;
  externalCamera: CameraState | null;
  animPlayback: AnimPlaybackState | null;
  playSession?: PlaySession | null;
  onSelect: (id: number | null) => void;
  onPickWorldInstance: (inst: WorldInstance | null) => void;
  onCommitTransform: (id: number, position: Vec3, rotation: RotationDegrees) => void;
  onCameraChange: (pos: [number, number, number], target: [number, number, number]) => void;
  onAnimTimeTick?: (timeSec: number) => void;
  onCanvasReady?: (canvas: HTMLCanvasElement | null) => void;
}

interface CachedMultiAsset {
  geometry: THREE.BufferGeometry;
  materials: DecodedHm3mMaterial[];
  hasVertexColors: boolean;
}

interface LightSpec {
  color: number;
  intensity: number;
  distance: number;
  zOffset: number;
  isDirectBulb: boolean;
}

const MAX_ACTIVE_POINT_LIGHTS = 16;

function colorForModelId(modelId: number): number {
  const h = ((modelId * 2654435761) >>> 0) & 0xffffff;
  const r = 80 + (h & 0x7f);
  const g = 80 + ((h >> 8) & 0x7f);
  const b = 80 + ((h >> 16) & 0x7f);
  return (r << 16) | (g << 8) | b;
}

function lightSpecForModel(modelId: number): LightSpec | null {
  switch (modelId) {
    case 19281:
      return { color: 0xfff3d4, intensity: 4.5, distance: 20, zOffset: 0, isDirectBulb: true };
    case 19282:
      return { color: 0xffa680, intensity: 3.6, distance: 16, zOffset: 0, isDirectBulb: true };
    case 19283:
      return { color: 0x8ccaff, intensity: 3.6, distance: 16, zOffset: 0, isDirectBulb: true };
    case 19284:
      return { color: 0x8df0b4, intensity: 3.6, distance: 16, zOffset: 0, isDirectBulb: true };
    case 19295:
    case 19296:
    case 19297:
    case 19298:
      return { color: 0xffe29c, intensity: 3.2, distance: 15, zOffset: 0, isDirectBulb: true };
    case 1232:
      return { color: 0xffe6b2, intensity: 4.0, distance: 22, zOffset: 2.8, isDirectBulb: false };
    case 1568:
      return { color: 0xffe8ba, intensity: 2.8, distance: 15, zOffset: 1.7, isDirectBulb: false };
    case 1226:
    case 1294:
    case 3853:
      return { color: 0xffe4ad, intensity: 3.6, distance: 22, zOffset: 3.2, isDirectBulb: false };
    default:
      return null;
  }
}

function createZUpPanelGeometry(
  thickness: number,
  width: number,
  height: number,
): THREE.BufferGeometry {
  const geo = new THREE.BoxGeometry(width, height, thickness);
  geo.rotateX(Math.PI / 2);
  geo.rotateZ(Math.PI / 2);
  return geo;
}

interface DrawSampTextOptions {
  ctx: CanvasRenderingContext2D;
  text: string;
  width: number;
  height: number;
  defaultHex: string;
  fontPx: number;
  fontFace: string;
  bold: boolean;
  alignment: number;
  shadow: boolean;
}

function drawSampMultilineCanvas(opts: DrawSampTextOptions): void {
  const { ctx, text, width, height, defaultHex, fontPx, fontFace, bold, alignment, shadow } = opts;
  const lines = parseSampColorLines(text, defaultHex);
  ctx.font = `${bold ? "700 " : ""}${fontPx}px "${fontFace}", sans-serif`;
  ctx.textBaseline = "middle";
  ctx.textAlign = "left";

  const lineHeight = fontPx * 1.24;
  const totalHeight = lines.length * lineHeight;
  const startY = (height - totalHeight) / 2 + lineHeight / 2;

  for (let i = 0; i < lines.length; i++) {
    const segs = lines[i] ?? [];
    const totalW = segs.reduce((acc, s) => acc + ctx.measureText(s.text).width, 0);
    let x =
      alignment === 0
        ? 20
        : alignment === 2
          ? Math.max(20, width - 20 - totalW)
          : Math.max(12, (width - totalW) / 2);
    const y = startY + i * lineHeight;
    for (const seg of segs) {
      if (shadow) {
        ctx.fillStyle = "rgba(0,0,0,0.82)";
        ctx.fillText(seg.text, x + 2, y + 2);
      }
      ctx.fillStyle = seg.color;
      ctx.fillText(seg.text, x, y);
      x += ctx.measureText(seg.text).width;
    }
  }
}

function createMaterialTextTexture(
  mat: Extract<MaterialOverride, { kind: "text" }>,
): THREE.CanvasTexture {
  const canvas = document.createElement("canvas");
  const isSquare = [10, 30, 50, 70, 90, 110, 130, 140].includes(mat.material_size);
  canvas.width = 512;
  canvas.height = isSquare ? 512 : 256;

  const ctx = canvas.getContext("2d");
  if (ctx) {
    const bgAlpha = (mat.back_color_argb >>> 24) & 0xff;
    if (bgAlpha > 0) {
      ctx.fillStyle = argbToCssRgba(mat.back_color_argb);
      ctx.fillRect(0, 0, canvas.width, canvas.height);
    } else {
      ctx.clearRect(0, 0, canvas.width, canvas.height);
    }
    const fontScale = canvas.height / 140;
    const px = Math.max(14, Math.min(82, Math.round((mat.font_size || 24) * fontScale)));
    const defaultHex = argbToHexColor(mat.font_color_argb) ?? "#ffffff";
    drawSampMultilineCanvas({
      ctx,
      text: mat.text,
      width: canvas.width,
      height: canvas.height,
      defaultHex,
      fontPx: px,
      fontFace: mat.font_face.trim() || "Arial",
      bold: mat.bold,
      alignment: mat.alignment,
      shadow: false,
    });
  }

  const texture = new THREE.CanvasTexture(canvas);
  texture.colorSpace = THREE.SRGBColorSpace;
  texture.needsUpdate = true;
  return texture;
}

function create3DLabelTexture(text: string, colorHex: string): THREE.CanvasTexture {
  const canvas = document.createElement("canvas");
  canvas.width = 512;
  canvas.height = 192;
  const ctx = canvas.getContext("2d");
  if (ctx) {
    ctx.clearRect(0, 0, canvas.width, canvas.height);
    ctx.fillStyle = "rgba(12, 18, 30, 0.72)";
    ctx.beginPath();
    ctx.roundRect(10, 10, canvas.width - 20, canvas.height - 20, 14);
    ctx.fill();
    ctx.strokeStyle = "rgba(96, 165, 250, 0.55)";
    ctx.lineWidth = 2;
    ctx.stroke();

    const lineCount = text.replace(/\r\n/g, "\n").replace(/\\n/g, "\n").split("\n").length;
    const px = Math.max(18, Math.min(34, Math.floor(124 / Math.max(1, lineCount))));
    drawSampMultilineCanvas({
      ctx,
      text,
      width: canvas.width,
      height: canvas.height,
      defaultHex: colorHex,
      fontPx: px,
      fontFace: "Inter, Arial",
      bold: true,
      alignment: 1,
      shadow: true,
    });
  }
  const texture = new THREE.CanvasTexture(canvas);
  texture.colorSpace = THREE.SRGBColorSpace;
  texture.needsUpdate = true;
  return texture;
}

function disposeObjectResources(obj3d: THREE.Object3D): void {
  const ownedTex: unknown = obj3d.userData.ownedTextures;
  if (Array.isArray(ownedTex)) {
    for (const tex of ownedTex) {
      if (tex instanceof THREE.Texture) tex.dispose();
    }
  }
  obj3d.userData.ownedTextures = [];

  if (obj3d.userData.ownedGeometry instanceof THREE.BufferGeometry) {
    obj3d.userData.ownedGeometry.dispose();
    obj3d.userData.ownedGeometry = null;
  }

  if (obj3d instanceof THREE.Mesh || obj3d instanceof THREE.Sprite) {
    if (Array.isArray(obj3d.material)) {
      for (const m of obj3d.material) m.dispose();
    } else {
      obj3d.material.dispose();
    }
  }
}

function clearWorldGroup(group: THREE.Group): void {
  for (const child of group.children) {
    disposeObjectResources(child);
  }
  group.clear();
}

function clearLightsGroup(group: THREE.Group): void {
  for (const child of group.children) {
    if (child instanceof THREE.PointLight) child.dispose();
  }
  group.clear();
}

function applySelectionEmissive(
  obj3d: THREE.Object3D,
  modelId: number,
  materials: readonly MaterialOverride[],
  isSelected: boolean,
): void {
  if (!(obj3d instanceof THREE.Mesh)) return;
  const lightSpec = lightSpecForModel(modelId);
  const slot0 = materials.find((m) => m.slot === 0) ?? materials[0];
  const list = Array.isArray(obj3d.material) ? obj3d.material : [obj3d.material];
  for (const m of list) {
    if (!(m instanceof THREE.MeshStandardMaterial)) continue;
    if (lightSpec?.isDirectBulb) {
      m.emissive.setHex(isSelected ? 0x1d4ed8 : lightSpec.color);
      m.emissiveIntensity = isSelected ? 0.85 : 1.1;
    } else if (slot0 && slot0.kind === "text" && !Array.isArray(obj3d.material)) {
      m.emissive.setHex(isSelected ? 0x1d4ed8 : 0x1a1a1a);
      m.emissiveIntensity = isSelected ? 0.35 : 0.12;
    } else {
      m.emissive.setHex(isSelected ? 0x1d4ed8 : 0x000000);
      m.emissiveIntensity = isSelected ? 0.32 : 0;
    }
  }
}

function resolveFallbackTintHex(obj: PlacedObject): string | null {
  for (const mat of obj.materials) {
    if (mat.kind === "texture") {
      const hex = argbToHexColor(mat.color_argb);
      if (hex !== null) return hex;
    }
  }
  return null;
}

function parseExtraNumber(extra: Record<string, string>, key: string, fallback: number): number {
  const raw = extra[key];
  if (raw === undefined) return fallback;
  const n = Number.parseFloat(raw);
  return Number.isFinite(n) ? n : fallback;
}

export function SceneViewport({
  objects,
  removals,
  selectedId,
  gizmoMode,
  gameMountedVersion,
  hour,
  interior,
  allInteriors,
  pickWorldMode,
  externalCamera,
  animPlayback,
  playSession = null,
  onSelect,
  onPickWorldInstance,
  onCommitTransform,
  onCameraChange,
  onAnimTimeTick,
  onCanvasReady,
}: SceneViewportProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const nodeMapRef = useRef<Map<number, THREE.Object3D>>(new Map());
  const assetCacheRef = useRef<Map<number, CachedMultiAsset | null>>(new Map());
  const inFlightMeshRef = useRef<Map<number, Promise<CachedMultiAsset | null>>>(new Map());
  const texCacheRef = useRef<Map<string, THREE.DataTexture | null>>(new Map());
  const inFlightTexRef = useRef<Map<string, Promise<THREE.DataTexture | null>>>(new Map());
  const mountGenRef = useRef(0);
  const worldStreamGenRef = useRef(0);

  const transformRef = useRef<TransformControls | null>(null);
  const sceneRef = useRef<THREE.Scene | null>(null);
  const cameraRef = useRef<THREE.PerspectiveCamera | null>(null);
  const orbitRef = useRef<OrbitControls | null>(null);
  const gridRef = useRef<THREE.GridHelper | null>(null);
  const axesRef = useRef<THREE.AxesHelper | null>(null);
  const worldGroupRef = useRef<THREE.Group | null>(null);
  const lightsGroupRef = useRef<THREE.Group | null>(null);
  const hemiLightRef = useRef<THREE.HemisphereLight | null>(null);
  const sunLightRef = useRef<THREE.DirectionalLight | null>(null);
  const lastWorldCenterRef = useRef<THREE.Vector3 | null>(null);
  const lastWorldKeyRef = useRef<string>("");
  const appliedExternalCamRevRef = useRef<number>(-1);
  const streamWorldFnRef = useRef<((force?: boolean) => void) | null>(null);

  const fallbackGeoRef = useRef<THREE.BoxGeometry | null>(null);
  const signGeoRef = useRef<THREE.BufferGeometry | null>(null);
  const wallLargeGeoRef = useRef<THREE.BufferGeometry | null>(null);
  const wallSmallGeoRef = useRef<THREE.BufferGeometry | null>(null);
  const bulbGeoRef = useRef<THREE.SphereGeometry | null>(null);
  const beaconGeoRef = useRef<THREE.OctahedronGeometry | null>(null);

  const onSelectRef = useRef(onSelect);
  onSelectRef.current = onSelect;
  const onPickWorldRef = useRef(onPickWorldInstance);
  onPickWorldRef.current = onPickWorldInstance;
  const onCommitRef = useRef(onCommitTransform);
  onCommitRef.current = onCommitTransform;
  const onCameraChangeRef = useRef(onCameraChange);
  onCameraChangeRef.current = onCameraChange;
  const onAnimTimeTickRef = useRef(onAnimTimeTick);
  onAnimTimeTickRef.current = onAnimTimeTick;
  const onCanvasReadyRef = useRef(onCanvasReady);
  onCanvasReadyRef.current = onCanvasReady;
  const playActiveRef = useRef(false);
  playActiveRef.current = playSession?.active ?? false;
  const playGroupRef = useRef<THREE.Group | null>(null);
  const selectedIdRef = useRef(selectedId);
  selectedIdRef.current = selectedId;
  const pickWorldModeRef = useRef(pickWorldMode);
  pickWorldModeRef.current = pickWorldMode;
  const interiorRef = useRef(interior);
  interiorRef.current = interior;
  const allInteriorsRef = useRef(allInteriors);
  allInteriorsRef.current = allInteriors;
  const removalsSigRef = useRef("");
  removalsSigRef.current = removals.map((r) => `${r.id}:${r.model_id}:${r.radius}`).join(",");

  const pickFallbackGeo = (modelId: number): THREE.BufferGeometry => {
    const spec = lightSpecForModel(modelId);
    if (spec?.isDirectBulb && bulbGeoRef.current) return bulbGeoRef.current;
    if (modelId >= 19475 && modelId <= 19483 && signGeoRef.current) return signGeoRef.current;
    if ((modelId === 19377 || modelId === 19379 || modelId === 19378) && wallLargeGeoRef.current) {
      return wallLargeGeoRef.current;
    }
    if (modelId >= 19353 && modelId <= 19465 && wallSmallGeoRef.current) {
      return wallSmallGeoRef.current;
    }
    return fallbackGeoRef.current ?? new THREE.BoxGeometry(1.4, 1.4, 1.4);
  };

  const loadCachedTexture = (
    txdName: string,
    textureName: string,
    sourceModelId?: number,
  ): Promise<THREE.DataTexture | null> => {
    if (!isTauriRuntime()) return Promise.resolve(null);
    const cleanTex = textureName.trim();
    if (!cleanTex || cleanTex.toLowerCase() === "none") return Promise.resolve(null);
    const key = `${txdName.trim().toLowerCase()}|${cleanTex.toLowerCase()}|${sourceModelId ?? ""}`;
    if (texCacheRef.current.has(key)) {
      return Promise.resolve(texCacheRef.current.get(key) ?? null);
    }
    const pending = inFlightTexRef.current.get(key);
    if (pending) return pending;

    const gen = mountGenRef.current;
    const promise = fetchTextureRgba({ txdName, textureName: cleanTex, sourceModelId })
      .then((texData) => {
        if (gen !== mountGenRef.current) return null;
        if (!texData) {
          texCacheRef.current.set(key, null);
          return null;
        }
        const texture = new THREE.DataTexture(
          texData.rgba,
          texData.width,
          texData.height,
          THREE.RGBAFormat,
        );
        texture.colorSpace = THREE.SRGBColorSpace;
        texture.wrapS = THREE.RepeatWrapping;
        texture.wrapT = THREE.RepeatWrapping;
        texture.anisotropy = 4;
        texture.needsUpdate = true;
        texCacheRef.current.set(key, texture);
        return texture;
      })
      .catch(() => null)
      .finally(() => {
        if (gen === mountGenRef.current) {
          inFlightTexRef.current.delete(key);
        }
      });

    inFlightTexRef.current.set(key, promise);
    return promise;
  };

  const loadMultiAssetForModel = (modelId: number): Promise<CachedMultiAsset | null> => {
    if (!isTauriRuntime()) return Promise.resolve(null);
    if (assetCacheRef.current.has(modelId)) {
      return Promise.resolve(assetCacheRef.current.get(modelId) ?? null);
    }
    const pending = inFlightMeshRef.current.get(modelId);
    if (pending) return pending;

    const gen = mountGenRef.current;
    const promise = fetchModelMultimaterialMesh(modelId)
      .then((meshData) => {
        if (gen !== mountGenRef.current) return null;
        if (!meshData) {
          assetCacheRef.current.set(modelId, null);
          return null;
        }
        const geo = new THREE.BufferGeometry();
        geo.setAttribute("position", new THREE.BufferAttribute(meshData.positions, 3));
        geo.setAttribute("normal", new THREE.BufferAttribute(meshData.normals, 3));
        geo.setAttribute("uv", new THREE.BufferAttribute(meshData.uvs, 2));
        if (meshData.hasColors) {
          geo.setAttribute("color", new THREE.BufferAttribute(meshData.colors, 4, true));
        }
        geo.setIndex(new THREE.BufferAttribute(meshData.indices, 1));
        for (const group of meshData.groups) {
          geo.addGroup(group.start, group.count, group.materialIndex);
        }
        geo.computeBoundingBox();

        const cached: CachedMultiAsset = {
          geometry: geo,
          materials: meshData.materials,
          hasVertexColors: meshData.hasColors,
        };
        if (gen !== mountGenRef.current) {
          geo.dispose();
          return null;
        }
        assetCacheRef.current.set(modelId, cached);
        return cached;
      })
      .catch(() => null)
      .finally(() => {
        if (gen === mountGenRef.current) {
          inFlightMeshRef.current.delete(modelId);
        }
      });

    inFlightMeshRef.current.set(modelId, promise);
    return promise;
  };

  // Helper to stream GTA SA world buildings around current camera target
  const streamWorldAroundCamera = (force = false) => {
    if (!isTauriRuntime() || !worldGroupRef.current || !orbitRef.current || !cameraRef.current) {
      return;
    }
    const center = orbitRef.current.target;
    const worldKey = `${interiorRef.current}|${allInteriorsRef.current ? 1 : 0}|${removalsSigRef.current}`;
    const lastWorld = lastWorldCenterRef.current;
    if (!force && lastWorld && lastWorldKeyRef.current === worldKey && lastWorld.distanceTo(center) < 35) {
      return;
    }
    lastWorldCenterRef.current = center.clone();
    lastWorldKeyRef.current = worldKey;

    worldStreamGenRef.current += 1;
    const streamGen = worldStreamGenRef.current;
    const gen = mountGenRef.current;
    const worldGroup = worldGroupRef.current;
    gridRef.current?.position.set(center.x, center.y, center.z - 0.15);

    void getWorldInstancesNear({
      x: center.x,
      y: center.y,
      radius: 175,
      limit: 220,
      interior: interiorRef.current,
      allInteriors: allInteriorsRef.current,
    })
      .then(async (instances) => {
        if (streamGen !== worldStreamGenRef.current || gen !== mountGenRef.current) return;
        clearWorldGroup(worldGroup);
        for (const inst of instances) {
          if (streamGen !== worldStreamGenRef.current || gen !== mountGenRef.current) return;
          const asset = await loadMultiAssetForModel(inst.model_id);
          if (!asset || streamGen !== worldStreamGenRef.current || gen !== mountGenRef.current) {
            continue;
          }

          const slotCount = Math.max(1, asset.materials.length);
          const mats: THREE.MeshStandardMaterial[] = [];

          for (let slot = 0; slot < slotCount; slot++) {
            const dffMat = asset.materials[slot];
            const baseAlpha = dffMat ? dffMat.rgba[3] / 255 : 1;
            const mat = new THREE.MeshStandardMaterial({
              color: dffMat?.textureName ? 0xffffff : 0xc2bcb0,
              roughness: 0.86,
              metalness: 0.02,
              side: THREE.DoubleSide,
              transparent: baseAlpha < 0.99,
              opacity: baseAlpha,
              alphaTest: 0.15,
              vertexColors: asset.hasVertexColors,
            });
            if (dffMat && dffMat.textureName) {
              void loadCachedTexture("", dffMat.textureName, inst.model_id).then((tex) => {
                if (streamGen !== worldStreamGenRef.current || gen !== mountGenRef.current || !tex) {
                  return;
                }
                mat.map = tex;
                mat.needsUpdate = true;
              });
            }
            mats.push(mat);
          }

          const mesh = new THREE.Mesh(asset.geometry, mats);
          mesh.userData.ownedTextures = [];
          mesh.userData.worldInstance = inst;
          mesh.position.set(inst.position.x, inst.position.y, inst.position.z);
          mesh.quaternion.copy(iplQuatToThreeQuaternion(inst.rotation));
          worldGroup.add(mesh);
        }
      })
      .catch(() => {
        if (streamGen === worldStreamGenRef.current && gen === mountGenRef.current) {
          lastWorldCenterRef.current = null;
        }
      });
  };
  streamWorldFnRef.current = streamWorldAroundCamera;

  // Reset cached RenderWare GPU assets safely whenever a new GTA SA directory is mounted
  useEffect(() => {
    mountGenRef.current += 1;
    worldStreamGenRef.current += 1;

    const fallbackGeo = fallbackGeoRef.current;
    if (fallbackGeo) {
      for (const node of nodeMapRef.current.values()) {
        if (node instanceof THREE.Mesh) {
          node.geometry = fallbackGeo;
          node.userData.materialSig = "";
        }
      }
    }
    if (worldGroupRef.current) {
      clearWorldGroup(worldGroupRef.current);
    }
    lastWorldCenterRef.current = null;
    lastWorldKeyRef.current = "";

    for (const cached of assetCacheRef.current.values()) {
      cached?.geometry.dispose();
    }
    assetCacheRef.current.clear();
    inFlightMeshRef.current.clear();

    for (const tex of texCacheRef.current.values()) {
      tex?.dispose();
    }
    texCacheRef.current.clear();
    inFlightTexRef.current.clear();

    if (gameMountedVersion > 0) {
      streamWorldFnRef.current?.(true);
    }
  }, [gameMountedVersion]);

  // Re-stream world whenever interior, allInteriors, or RemoveBuildingForPlayer changes
  useEffect(() => {
    if (gameMountedVersion > 0) {
      streamWorldFnRef.current?.(true);
    }
  }, [interior, allInteriors, removals, gameMountedVersion]);

  // Update day/night lighting & sky palette from environment hour
  useEffect(() => {
    const scene = sceneRef.current;
    const hemi = hemiLightRef.current;
    const sun = sunLightRef.current;
    if (!scene || !hemi || !sun) return;
    const h = ((hour % 24) + 24) % 24;
    if (h >= 6 && h < 19) {
      const t = (h - 6) / 13;
      const elev = Math.sin(t * Math.PI);
      const warm = 1 - Math.min(1, elev * 1.4);
      const sky = new THREE.Color().setRGB(
        0.48 + warm * 0.32,
        0.72 + warm * 0.02,
        0.93 - warm * 0.28,
      );
      scene.background = sky;
      scene.fog = new THREE.Fog(sky.clone().lerp(new THREE.Color(0xdbeafe), 0.25), 180, 560);
      hemi.intensity = 0.85 + elev * 0.45;
      sun.intensity = 0.85 + elev * 0.75;
      sun.position.set(Math.cos(t * Math.PI) * 80, -40, 20 + elev * 85);
    } else {
      const nightSky = new THREE.Color(0x0c1424);
      scene.background = nightSky;
      scene.fog = new THREE.Fog(0x111a2e, 140, 460);
      hemi.intensity = 0.42;
      sun.intensity = 0.28;
      sun.position.set(-40, 50, 65);
    }
  }, [hour]);

  // Apply external camera updates (from MCP move_camera, Teleport, or Interior Goto)
  useEffect(() => {
    if (!externalCamera || !cameraRef.current || !orbitRef.current) return;
    if (externalCamera.camera_revision === appliedExternalCamRevRef.current) return;
    appliedExternalCamRevRef.current = externalCamera.camera_revision;
    cameraRef.current.position.set(
      externalCamera.position[0],
      externalCamera.position[1],
      externalCamera.position[2],
    );
    orbitRef.current.target.set(
      externalCamera.target[0],
      externalCamera.target[1],
      externalCamera.target[2],
    );
    orbitRef.current.update();
    streamWorldFnRef.current?.(false);
  }, [externalCamera]);

  // Initialize Three.js Z-up WebGL2 viewport once
  useEffect(() => {
    const container = containerRef.current;
    if (!container) return;

    const scene = new THREE.Scene();
    scene.background = new THREE.Color(0x88bce8);
    scene.fog = new THREE.Fog(0xb6d6f0, 190, 560);
    sceneRef.current = scene;

    const camera = new THREE.PerspectiveCamera(
      60,
      Math.max(1, container.clientWidth) / Math.max(1, container.clientHeight),
      0.1,
      5000,
    );
    camera.up.set(0, 0, 1);
    camera.position.set(2484, -1682, 17.5);
    cameraRef.current = camera;

    const renderer = new THREE.WebGLRenderer({ antialias: true });
    renderer.setPixelRatio(Math.min(window.devicePixelRatio, 2));
    renderer.setSize(container.clientWidth, container.clientHeight);
    renderer.outputColorSpace = THREE.SRGBColorSpace;
    renderer.toneMapping = THREE.ACESFilmicToneMapping;
    renderer.toneMappingExposure = 1.08;
    container.appendChild(renderer.domElement);
    onCanvasReadyRef.current?.(renderer.domElement);

    const orbit = new OrbitControls(camera, renderer.domElement);
    orbit.enableDamping = true;
    orbit.dampingFactor = 0.08;
    orbit.target.set(2496, -1670, 13.8);
    orbitRef.current = orbit;

    let cameraSyncTimer: number | null = null;
    const scheduleCameraSync = () => {
      if (cameraSyncTimer !== null) window.clearTimeout(cameraSyncTimer);
      cameraSyncTimer = window.setTimeout(() => {
        cameraSyncTimer = null;
        const p = camera.position;
        const t = orbit.target;
        onCameraChangeRef.current([p.x, p.y, p.z], [t.x, t.y, t.z]);
        streamWorldFnRef.current?.(false);
      }, 220);
    };
    orbit.addEventListener("change", scheduleCameraSync);

    const transform = new TransformControls(camera, renderer.domElement);
    transform.setMode("translate");
    transform.addEventListener("dragging-changed", (event) => {
      orbit.enabled = !event.value;
      if (!event.value && transform.object) {
        const activeId = selectedIdRef.current;
        if (activeId !== null) {
          const p = transform.object.position;
          const rot = threeQuaternionToSampEuler(transform.object.quaternion);
          onCommitRef.current(activeId, { x: p.x, y: p.y, z: p.z }, rot);
        }
      }
    });
    scene.add(transform.getHelper());
    transformRef.current = transform;

    const grid = new THREE.GridHelper(200, 100, 0x3b4d6b, 0x1f2735);
    grid.rotation.x = Math.PI / 2;
    scene.add(grid);
    gridRef.current = grid;

    const worldGroup = new THREE.Group();
    scene.add(worldGroup);
    worldGroupRef.current = worldGroup;

    const lightsGroup = new THREE.Group();
    scene.add(lightsGroup);
    lightsGroupRef.current = lightsGroup;

    const playGroup = new THREE.Group();
    scene.add(playGroup);
    playGroupRef.current = playGroup;

    const axes = new THREE.AxesHelper(6);
    scene.add(axes);
    axesRef.current = axes;

    const hemi = new THREE.HemisphereLight(0xf2f8ff, 0x9b8f7a, 1.15);
    scene.add(hemi);
    hemiLightRef.current = hemi;
    const sun = new THREE.DirectionalLight(0xfff5db, 1.4);
    sun.position.set(45, -35, 70);
    scene.add(sun);
    sunLightRef.current = sun;
    const fill = new THREE.DirectionalLight(0xcbe6ff, 0.55);
    fill.position.set(-40, 35, 35);
    scene.add(fill);

    const fallbackGeo = new THREE.BoxGeometry(1.4, 1.4, 1.4);
    const signGeo = createZUpPanelGeometry(0.08, 3.0, 1.5);
    const wallLargeGeo = createZUpPanelGeometry(0.18, 9.6, 3.2);
    const wallSmallGeo = createZUpPanelGeometry(0.18, 3.2, 3.2);
    const bulbGeo = new THREE.SphereGeometry(0.18, 12, 12);
    const beaconGeo = new THREE.OctahedronGeometry(0.55, 0);
    beaconGeo.translate(0, 0, 0.6);

    fallbackGeoRef.current = fallbackGeo;
    signGeoRef.current = signGeo;
    wallLargeGeoRef.current = wallLargeGeo;
    wallSmallGeoRef.current = wallSmallGeo;
    bulbGeoRef.current = bulbGeo;
    beaconGeoRef.current = beaconGeo;

    const raycaster = new THREE.Raycaster();
    const pointer = new THREE.Vector2();
    let downX = 0;
    let downY = 0;

    const handlePointerDown = (e: PointerEvent) => {
      downX = e.clientX;
      downY = e.clientY;
    };

    const handlePointerUp = (e: PointerEvent) => {
      if (e.button !== 0 || transform.dragging) return;
      if (Math.hypot(e.clientX - downX, e.clientY - downY) > 4) return;
      const rect = renderer.domElement.getBoundingClientRect();
      pointer.x = ((e.clientX - rect.left) / rect.width) * 2 - 1;
      pointer.y = -((e.clientY - rect.top) / rect.height) * 2 + 1;
      raycaster.setFromCamera(pointer, camera);

      if (pickWorldModeRef.current || e.altKey) {
        const worldHits = raycaster.intersectObjects(worldGroup.children, false);
        const hitObj = worldHits[0]?.object;
        const parsed = WorldInstanceSchema.safeParse(hitObj?.userData.worldInstance);
        if (parsed.success) {
          onPickWorldRef.current(parsed.data);
          return;
        }
      }

      const nodes = Array.from(nodeMapRef.current.values());
      const hits = raycaster.intersectObjects(nodes, false);
      const firstHit = hits[0]?.object;
      if (firstHit) {
        for (const [id, node] of nodeMapRef.current.entries()) {
          if (node === firstHit) {
            onPickWorldRef.current(null);
            onSelectRef.current(id);
            return;
          }
        }
      }
      onSelectRef.current(null);
    };

    renderer.domElement.addEventListener("pointerdown", handlePointerDown);
    renderer.domElement.addEventListener("pointerup", handlePointerUp);

    const keys = new Set<string>();
    const onKeyDown = (e: KeyboardEvent) => {
      if (
        playActiveRef.current ||
        e.target instanceof HTMLInputElement ||
        e.target instanceof HTMLTextAreaElement ||
        e.target instanceof HTMLSelectElement
      ) {
        return;
      }
      keys.add(e.key.toLowerCase());
    };
    const onKeyUp = (e: KeyboardEvent) => keys.delete(e.key.toLowerCase());
    const onBlur = () => keys.clear();
    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("keyup", onKeyUp);
    window.addEventListener("blur", onBlur);

    const resizeObserver = new ResizeObserver(() => {
      const w = Math.max(1, container.clientWidth);
      const h = Math.max(1, container.clientHeight);
      camera.aspect = w / h;
      camera.updateProjectionMatrix();
      renderer.setSize(w, h);
    });
    resizeObserver.observe(container);

    const forward = new THREE.Vector3();
    const right = new THREE.Vector3();
    const move = new THREE.Vector3();
    let rafId = 0;

    const animate = () => {
      rafId = requestAnimationFrame(animate);
      const speed = keys.has("shift") ? 1.15 : 0.32;
      move.set(0, 0, 0);
      camera.getWorldDirection(forward);
      right.crossVectors(forward, camera.up).normalize();

      if (keys.has("w")) move.addScaledVector(forward, speed);
      if (keys.has("s")) move.addScaledVector(forward, -speed);
      if (keys.has("d")) move.addScaledVector(right, speed);
      if (keys.has("a")) move.addScaledVector(right, -speed);
      if (keys.has("e")) move.z += speed;
      if (keys.has("q")) move.z -= speed;

      if (move.lengthSq() > 0) {
        camera.position.add(move);
        orbit.target.add(move);
        scheduleCameraSync();
      }

      orbit.update();
      renderer.render(scene, camera);
    };
    animate();

    return () => {
      mountGenRef.current += 1;
      worldStreamGenRef.current += 1;
      lastWorldCenterRef.current = null;
      if (cameraSyncTimer !== null) window.clearTimeout(cameraSyncTimer);
      cancelAnimationFrame(rafId);
      resizeObserver.disconnect();
      orbit.removeEventListener("change", scheduleCameraSync);
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("keyup", onKeyUp);
      window.removeEventListener("blur", onBlur);
      renderer.domElement.removeEventListener("pointerdown", handlePointerDown);
      renderer.domElement.removeEventListener("pointerup", handlePointerUp);
      transform.dispose();
      orbit.dispose();
      grid.dispose();
      axes.dispose();
      fallbackGeo.dispose();
      signGeo.dispose();
      wallLargeGeo.dispose();
      wallSmallGeo.dispose();
      bulbGeo.dispose();
      beaconGeo.dispose();
      for (const node of nodeMapRef.current.values()) {
        disposeObjectResources(node);
      }
      nodeMapRef.current.clear();
      clearWorldGroup(worldGroup);
      clearLightsGroup(lightsGroup);
      for (const cached of assetCacheRef.current.values()) {
        cached?.geometry.dispose();
      }
      assetCacheRef.current.clear();
      inFlightMeshRef.current.clear();
      for (const tex of texCacheRef.current.values()) {
        tex?.dispose();
      }
      texCacheRef.current.clear();
      inFlightTexRef.current.clear();
      onCanvasReadyRef.current?.(null);
      clearWorldGroup(playGroup);
      renderer.dispose();
      renderer.domElement.remove();
    };
  }, []);

  useEffect(() => {
    transformRef.current?.setMode(gizmoMode);
  }, [gizmoMode]);

  // Sync scene elements (objects, vehicles, actors, NPCs, pickups, 3D labels, checkpoints, gangzones, mapicons)
  useEffect(() => {
    const scene = sceneRef.current;
    const fallbackGeo = fallbackGeoRef.current;
    const lightsGroup = lightsGroupRef.current;
    if (!scene || !fallbackGeo || !lightsGroup) return;

    const liveIds = new Set(objects.map((o) => o.id));
    for (const [id, node] of nodeMapRef.current.entries()) {
      if (!liveIds.has(id)) {
        if (transformRef.current?.object === node) {
          transformRef.current.detach();
        }
        scene.remove(node);
        disposeObjectResources(node);
        nodeMapRef.current.delete(id);
      }
    }

    // Rebuild PointLights for SA-MP light fixtures
    clearLightsGroup(lightsGroup);
    const directLightCandidates: { obj: PlacedObject; spec: LightSpec }[] = [];
    const fixtureLightCandidates: { obj: PlacedObject; spec: LightSpec }[] = [];
    for (const obj of objects) {
      if (obj.kind !== "object") continue;
      const spec = lightSpecForModel(obj.model_id);
      if (!spec) continue;
      if (spec.isDirectBulb) directLightCandidates.push({ obj, spec });
      else fixtureLightCandidates.push({ obj, spec });
    }
    const chosenLights = [...directLightCandidates, ...fixtureLightCandidates].slice(
      0,
      MAX_ACTIVE_POINT_LIGHTS,
    );
    for (const { obj, spec } of chosenLights) {
      const pt = new THREE.PointLight(spec.color, spec.intensity, spec.distance, 1.5);
      pt.position.set(obj.position.x, obj.position.y, obj.position.z + spec.zOffset);
      lightsGroup.add(pt);
    }

    const gen = mountGenRef.current;

    const applyOverridesToSingleMaterial = (
      targetMesh: THREE.Mesh,
      mat: THREE.MeshStandardMaterial,
      obj: PlacedObject,
      isSelected: boolean,
    ) => {
      const slot0 = obj.materials.find((m) => m.slot === 0) ?? obj.materials[0];
      const lightSpec = lightSpecForModel(obj.model_id);

      if (slot0 && slot0.kind === "text") {
        const canvasTex = createMaterialTextTexture(slot0);
        targetMesh.userData.ownedTextures = [canvasTex];
        mat.map = canvasTex;
        mat.color.setHex(0xffffff);
        mat.transparent = ((slot0.back_color_argb >>> 24) & 0xff) < 255;
        mat.alphaTest = 0.05;
        mat.roughness = 0.55;
        mat.emissive.setHex(isSelected ? 0x1d4ed8 : 0x1a1a1a);
        mat.emissiveIntensity = isSelected ? 0.35 : 0.12;
        mat.needsUpdate = true;
        return;
      }

      if (lightSpec?.isDirectBulb) {
        mat.color.setHex(lightSpec.color);
        mat.emissive.setHex(isSelected ? 0x1d4ed8 : lightSpec.color);
        mat.emissiveIntensity = isSelected ? 0.85 : 1.1;
        mat.roughness = 0.2;
        mat.needsUpdate = true;
        return;
      }

      const tintHex = resolveFallbackTintHex(obj);
      mat.color.set(tintHex ?? colorForModelId(obj.model_id));
      mat.emissive.setHex(isSelected ? 0x1d4ed8 : 0x000000);
      mat.emissiveIntensity = isSelected ? 0.35 : 0;

      if (slot0 && slot0.kind === "texture") {
        void loadCachedTexture(
          slot0.txd_name,
          slot0.texture_name,
          slot0.source_model !== -1 ? slot0.source_model : undefined,
        ).then((tex) => {
          if (gen !== mountGenRef.current || !tex) return;
          if (targetMesh.material !== mat) return;
          mat.map = tex;
          if (slot0.color_argb === 0) mat.color.setHex(0xffffff);
          mat.needsUpdate = true;
        });
      }
      mat.needsUpdate = true;
    };

    const applyMultiAssetToMesh = (
      targetMesh: THREE.Mesh,
      asset: CachedMultiAsset,
      obj: PlacedObject,
      isSelected: boolean,
    ) => {
      disposeObjectResources(targetMesh);
      const ownedTextures: THREE.Texture[] = [];
      const overridesBySlot = new Map<number, MaterialOverride>();
      for (const ov of obj.materials) {
        overridesBySlot.set(ov.slot, ov);
      }

      const slotCount = Math.max(1, asset.materials.length);
      const mats: THREE.MeshStandardMaterial[] = [];

      for (let slot = 0; slot < slotCount; slot++) {
        const dffMat = asset.materials[slot];
        const ov = overridesBySlot.get(slot);
        const baseAlpha = dffMat ? dffMat.rgba[3] / 255 : 1;
        const baseRgbHex = dffMat
          ? (dffMat.rgba[0] << 16) | (dffMat.rgba[1] << 8) | dffMat.rgba[2]
          : 0xffffff;

        const mat = new THREE.MeshStandardMaterial({
          color: baseRgbHex,
          roughness: 0.78,
          metalness: 0.04,
          side: THREE.DoubleSide,
          transparent: baseAlpha < 0.99,
          opacity: baseAlpha,
          alphaTest: 0.15,
          vertexColors: asset.hasVertexColors,
        });

        if (isSelected) {
          mat.emissive.setHex(0x1d4ed8);
          mat.emissiveIntensity = 0.32;
        }

        if (ov && ov.kind === "text") {
          const canvasTex = createMaterialTextTexture(ov);
          ownedTextures.push(canvasTex);
          mat.map = canvasTex;
          mat.color.setHex(0xffffff);
          mat.vertexColors = false;
          mat.transparent = ((ov.back_color_argb >>> 24) & 0xff) < 255;
          mat.opacity = 1;
          mat.alphaTest = 0.05;
        } else if (ov && ov.kind === "texture") {
          const tint = argbToHexColor(ov.color_argb);
          if (tint !== null) {
            mat.color.set(tint);
            mat.vertexColors = false;
          } else {
            mat.color.setHex(0xffffff);
          }
          const wantsTex =
            ov.texture_name.trim().length > 0 &&
            ov.texture_name.trim().toLowerCase() !== "none";
          if (wantsTex) {
            void loadCachedTexture(
              ov.txd_name,
              ov.texture_name,
              ov.source_model !== -1 ? ov.source_model : undefined,
            ).then((tex) => {
              if (gen !== mountGenRef.current || !tex) return;
              if (targetMesh.material !== mats) return;
              mat.map = tex;
              mat.needsUpdate = true;
            });
          } else if (dffMat && dffMat.textureName) {
            void loadCachedTexture("", dffMat.textureName, obj.model_id).then((tex) => {
              if (gen !== mountGenRef.current || !tex) return;
              if (targetMesh.material !== mats) return;
              mat.map = tex;
              mat.needsUpdate = true;
            });
          }
        } else if (dffMat && dffMat.textureName) {
          void loadCachedTexture("", dffMat.textureName, obj.model_id).then((tex) => {
            if (gen !== mountGenRef.current || !tex) return;
            if (targetMesh.material !== mats) return;
            mat.map = tex;
            mat.color.setHex(0xffffff);
            mat.needsUpdate = true;
          });
        }

        mats.push(mat);
      }

      targetMesh.userData.ownedTextures = ownedTextures;
      targetMesh.geometry = asset.geometry;
      targetMesh.material = mats;
    };

    for (const obj of objects) {
      const existingNode = nodeMapRef.current.get(obj.id);
      const isSelected = obj.id === selectedId;

      // 3D Text Label billboard sprite
      if (obj.kind === "label") {
        const text = obj.extra.text ?? obj.label ?? "3D Text";
        const colorHex = rgbaHexToCssHex(obj.extra.color, "#ffe866");
        const sig = `label|${text}|${colorHex}|${isSelected ? 1 : 0}`;
        let sprite: THREE.Sprite;
        if (existingNode instanceof THREE.Sprite) {
          sprite = existingNode;
        } else {
          if (existingNode) {
            scene.remove(existingNode);
            disposeObjectResources(existingNode);
          }
          sprite = new THREE.Sprite(new THREE.SpriteMaterial({ transparent: true, depthWrite: false }));
          sprite.scale.set(3.2, 1.2, 1);
          scene.add(sprite);
          nodeMapRef.current.set(obj.id, sprite);
        }
        sprite.position.set(obj.position.x, obj.position.y, obj.position.z);
        if (sprite.userData.materialSig !== sig) {
          disposeObjectResources(sprite);
          const tex = create3DLabelTexture(text, colorHex);
          sprite.material = new THREE.SpriteMaterial({
            map: tex,
            transparent: true,
            depthWrite: false,
            color: isSelected ? 0xdbeafe : 0xffffff,
          });
          sprite.userData.ownedTextures = [tex];
          sprite.userData.materialSig = sig;
        }
        continue;
      }

      // Checkpoint translucent red cylinder
      if (obj.kind === "checkpoint") {
        const size = Math.max(0.4, Math.min(25, parseExtraNumber(obj.extra, "size", 2.0)));
        const sig = `checkpoint|${size}|${isSelected ? 1 : 0}`;
        let cpMesh: THREE.Mesh;
        if (existingNode instanceof THREE.Mesh) {
          cpMesh = existingNode;
        } else {
          if (existingNode) {
            scene.remove(existingNode);
            disposeObjectResources(existingNode);
          }
          cpMesh = new THREE.Mesh(fallbackGeo, new THREE.MeshStandardMaterial());
          scene.add(cpMesh);
          nodeMapRef.current.set(obj.id, cpMesh);
        }
        cpMesh.position.set(obj.position.x, obj.position.y, obj.position.z);
        cpMesh.rotation.set(0, 0, 0);
        if (cpMesh.userData.materialSig !== sig) {
          disposeObjectResources(cpMesh);
          const geo = new THREE.CylinderGeometry(size, size, 2.6, 28, 1, true);
          geo.rotateX(Math.PI / 2);
          geo.translate(0, 0, 1.3);
          cpMesh.geometry = geo;
          cpMesh.userData.ownedGeometry = geo;
          cpMesh.material = new THREE.MeshStandardMaterial({
            color: isSelected ? 0x60a5fa : 0xef4444,
            emissive: isSelected ? 0x1d4ed8 : 0x991b1b,
            emissiveIntensity: 0.45,
            transparent: true,
            opacity: 0.42,
            side: THREE.DoubleSide,
            depthWrite: false,
          });
          cpMesh.userData.materialSig = sig;
        }
        continue;
      }

      // Gangzone translucent area box
      if (obj.kind === "gangzone") {
        const minX = parseExtraNumber(obj.extra, "min_x", obj.position.x - 10);
        const minY = parseExtraNumber(obj.extra, "min_y", obj.position.y - 10);
        const maxX = parseExtraNumber(obj.extra, "max_x", obj.position.x + 10);
        const maxY = parseExtraNumber(obj.extra, "max_y", obj.position.y + 10);
        const w = Math.max(1, Math.abs(maxX - minX));
        const d = Math.max(1, Math.abs(maxY - minY));
        const colHex = rgbaHexToCssHex(obj.extra.color, "#34d399");
        const sig = `gangzone|${w}|${d}|${colHex}|${isSelected ? 1 : 0}`;
        let gzMesh: THREE.Mesh;
        if (existingNode instanceof THREE.Mesh) {
          gzMesh = existingNode;
        } else {
          if (existingNode) {
            scene.remove(existingNode);
            disposeObjectResources(existingNode);
          }
          gzMesh = new THREE.Mesh(fallbackGeo, new THREE.MeshStandardMaterial());
          scene.add(gzMesh);
          nodeMapRef.current.set(obj.id, gzMesh);
        }
        gzMesh.position.set((minX + maxX) * 0.5, (minY + maxY) * 0.5, obj.position.z);
        gzMesh.rotation.set(0, 0, 0);
        if (gzMesh.userData.materialSig !== sig) {
          disposeObjectResources(gzMesh);
          const geo = new THREE.BoxGeometry(w, d, 1.2);
          geo.translate(0, 0, 0.6);
          gzMesh.geometry = geo;
          gzMesh.userData.ownedGeometry = geo;
          gzMesh.material = new THREE.MeshStandardMaterial({
            color: colHex,
            emissive: isSelected ? 0x1d4ed8 : 0x000000,
            emissiveIntensity: isSelected ? 0.35 : 0,
            transparent: true,
            opacity: 0.34,
            side: THREE.DoubleSide,
            depthWrite: false,
          });
          gzMesh.userData.materialSig = sig;
        }
        continue;
      }

      // MapIcon beacon
      if (obj.kind === "mapicon") {
        const sig = `mapicon|${obj.model_id}|${obj.extra.color ?? ""}|${isSelected ? 1 : 0}`;
        let iconMesh: THREE.Mesh;
        if (existingNode instanceof THREE.Mesh) {
          iconMesh = existingNode;
        } else {
          if (existingNode) {
            scene.remove(existingNode);
            disposeObjectResources(existingNode);
          }
          iconMesh = new THREE.Mesh(
            beaconGeoRef.current ?? fallbackGeo,
            new THREE.MeshStandardMaterial(),
          );
          scene.add(iconMesh);
          nodeMapRef.current.set(obj.id, iconMesh);
        }
        iconMesh.position.set(obj.position.x, obj.position.y, obj.position.z);
        if (iconMesh.userData.materialSig !== sig) {
          disposeObjectResources(iconMesh);
          const iconColor = rgbaHexToCssHex(obj.extra.color, "#facc15");
          iconMesh.geometry = beaconGeoRef.current ?? fallbackGeo;
          iconMesh.material = new THREE.MeshStandardMaterial({
            color: iconColor,
            emissive: isSelected ? 0x1d4ed8 : 0xb45309,
            emissiveIntensity: 0.55,
          });
          iconMesh.userData.materialSig = sig;
        }
        continue;
      }

      // Standard mesh-backed elements: Object, Vehicle, Actor, NPC, Pickup
      let targetMesh: THREE.Mesh;
      if (existingNode instanceof THREE.Mesh) {
        targetMesh = existingNode;
      } else {
        if (existingNode) {
          scene.remove(existingNode);
          disposeObjectResources(existingNode);
        }
        const mat = new THREE.MeshStandardMaterial({
          color: colorForModelId(obj.model_id),
          roughness: 0.72,
          metalness: 0.06,
        });
        targetMesh = new THREE.Mesh(pickFallbackGeo(obj.model_id), mat);
        targetMesh.userData.ownedTextures = [];
        scene.add(targetMesh);
        nodeMapRef.current.set(obj.id, targetMesh);
      }

      targetMesh.position.set(obj.position.x, obj.position.y, obj.position.z);
      targetMesh.quaternion.copy(sampEulerToThreeQuaternion(obj.rotation));

      const cachedAsset = assetCacheRef.current.get(obj.model_id);
      const nextSig = JSON.stringify([
        obj.kind,
        obj.model_id,
        gameMountedVersion,
        Boolean(cachedAsset),
        obj.materials,
      ]);

      if (targetMesh.userData.materialSig === nextSig) {
        applySelectionEmissive(targetMesh, obj.model_id, obj.materials, isSelected);
      } else if (cachedAsset) {
        targetMesh.userData.materialSig = nextSig;
        applyMultiAssetToMesh(targetMesh, cachedAsset, obj, isSelected);
      } else {
        targetMesh.userData.materialSig = nextSig;
        disposeObjectResources(targetMesh);
        const fallbackMat = new THREE.MeshStandardMaterial({
          color: colorForModelId(obj.model_id),
          roughness: 0.72,
          metalness: 0.06,
          side: THREE.DoubleSide,
        });
        targetMesh.geometry = pickFallbackGeo(obj.model_id);
        targetMesh.material = fallbackMat;
        applyOverridesToSingleMaterial(targetMesh, fallbackMat, obj, isSelected);

        if (cachedAsset === undefined) {
          void loadMultiAssetForModel(obj.model_id).then((asset) => {
            if (gen !== mountGenRef.current || !asset) return;
            if (nodeMapRef.current.get(obj.id) !== targetMesh) return;
            if (targetMesh.userData.materialSig !== nextSig) return;
            targetMesh.userData.materialSig = JSON.stringify([
              obj.kind,
              obj.model_id,
              gameMountedVersion,
              true,
              obj.materials,
            ]);
            applyMultiAssetToMesh(targetMesh, asset, obj, selectedIdRef.current === obj.id);
          });
        }
      }
    }

    if (selectedId !== null) {
      const target = nodeMapRef.current.get(selectedId);
      if (target) transformRef.current?.attach(target);
      else transformRef.current?.detach();
    } else {
      transformRef.current?.detach();
    }
  }, [objects, selectedId, gameMountedVersion]);

  // Live `.ifp` Animation Playback on the selected Actor/NPC
  useEffect(() => {
    if (!isTauriRuntime() || !animPlayback || animPlayback.targetId === null) return;
    if (!animPlayback.library || !animPlayback.name) return;

    const targetObj = objects.find((o) => o.id === animPlayback.targetId);
    if (!targetObj) return;
    const mesh = nodeMapRef.current.get(animPlayback.targetId);
    if (!(mesh instanceof THREE.Mesh)) return;

    let cancelled = false;
    let inFlight = false;
    let simTime = animPlayback.timeSec;
    let lastTick = performance.now();

    const applyPoseAt = async (t: number) => {
      if (inFlight || cancelled) return;
      inFlight = true;
      try {
        const posed = await fetchPosedModelMesh({
          modelId: targetObj.model_id,
          animLib: animPlayback.library,
          animName: animPlayback.name,
          timeSec: t,
          looped: animPlayback.looped,
        });
        if (cancelled || !posed) return;
        const liveMesh = nodeMapRef.current.get(targetObj.id);
        if (!(liveMesh instanceof THREE.Mesh)) return;
        // Wait until the real DFF asset has replaced the fallback box before cloning for animation
        const basePosAttr = liveMesh.geometry.getAttribute("position");
        if (
          !(basePosAttr instanceof THREE.BufferAttribute) ||
          basePosAttr.array.length !== posed.positions.length
        ) {
          return;
        }
        // Clone cached geometry once into an owned geometry so animating one actor never mutates others
        const existingOwned = liveMesh.userData.ownedGeometry;
        const animGeo: THREE.BufferGeometry =
          existingOwned instanceof THREE.BufferGeometry &&
          existingOwned.getAttribute("position")?.array.length === posed.positions.length
            ? existingOwned
            : liveMesh.geometry.clone();
        if (liveMesh.geometry !== animGeo) {
          if (existingOwned instanceof THREE.BufferGeometry) existingOwned.dispose();
          liveMesh.geometry = animGeo;
          liveMesh.userData.ownedGeometry = animGeo;
        }
        const posAttr = animGeo.getAttribute("position");
        if (posAttr instanceof THREE.BufferAttribute && posAttr.array.length === posed.positions.length) {
          posAttr.array.set(posed.positions);
          posAttr.needsUpdate = true;
        }
        const normAttr = animGeo.getAttribute("normal");
        if (normAttr instanceof THREE.BufferAttribute && normAttr.array.length === posed.normals.length) {
          normAttr.array.set(posed.normals);
          normAttr.needsUpdate = true;
        }
      } finally {
        inFlight = false;
      }
    };

    void applyPoseAt(simTime);
    if (!animPlayback.playing) {
      return () => {
        cancelled = true;
      };
    }

    const interval = window.setInterval(() => {
      const now = performance.now();
      const dt = ((now - lastTick) / 1000) * animPlayback.speed;
      lastTick = now;
      simTime += dt;
      if (animPlayback.duration > 0.01) {
        simTime = animPlayback.looped
          ? simTime % animPlayback.duration
          : Math.min(simTime, animPlayback.duration);
      }
      onAnimTimeTickRef.current?.(simTime);
      void applyPoseAt(simTime);
    }, 50);

    return () => {
      cancelled = true;
      window.clearInterval(interval);
    };
  }, [
    animPlayback?.targetId,
    animPlayback?.library,
    animPlayback?.name,
    animPlayback?.playing,
    animPlayback?.looped,
    animPlayback?.speed,
    animPlayback?.playing ? 0 : animPlayback?.timeSec,
    objects,
  ]);

  // Render live Play Mode player avatar and active mission checkpoint beacon
  useEffect(() => {
    const playGroup = playGroupRef.current;
    if (!playGroup) return;
    clearWorldGroup(playGroup);
    if (!playSession?.active) return;

    if (playSession.in_vehicle_id === null) {
      const avatarGeo = new THREE.CapsuleGeometry(0.38, 1.0, 6, 12);
      avatarGeo.rotateX(Math.PI / 2);
      const avatarMat = new THREE.MeshStandardMaterial({
        color: 0x38bdf8,
        emissive: 0x0ea5e9,
        emissiveIntensity: 0.45,
      });
      const avatar = new THREE.Mesh(avatarGeo, avatarMat);
      avatar.userData.ownedGeometry = avatarGeo;
      avatar.position.set(
        playSession.player_pos.x,
        playSession.player_pos.y,
        playSession.player_pos.z,
      );
      avatar.rotation.z = (playSession.player_heading * Math.PI) / 180;
      playGroup.add(avatar);
    }

    if (playSession.active_checkpoint) {
      const cp = playSession.active_checkpoint;
      const cpGeo = new THREE.CylinderGeometry(
        Math.max(1.2, cp.radius),
        Math.max(1.2, cp.radius),
        3.2,
        24,
        1,
        true,
      );
      cpGeo.rotateX(Math.PI / 2);
      const cpMat = new THREE.MeshStandardMaterial({
        color: 0xef4444,
        emissive: 0xdc2626,
        emissiveIntensity: 0.7,
        transparent: true,
        opacity: 0.42,
        side: THREE.DoubleSide,
        depthWrite: false,
      });
      const cpMesh = new THREE.Mesh(cpGeo, cpMat);
      cpMesh.userData.ownedGeometry = cpGeo;
      cpMesh.position.set(cp.position.x, cp.position.y, cp.position.z + 1.5);
      playGroup.add(cpMesh);
    }
  }, [playSession]);

  return (
    <div className="viewport-shell">
      <div ref={containerRef} className="viewport-canvas" />
      <div className="viewport-hud">
        <span>Z-Up GTA SA · WebGL2 Live</span>
        <span>
          {pickWorldMode
            ? "Pick World Mode: Click GTA building to inspect/remove"
            : "Orbit: Drag · Fly: WASD+Q/E (Shift fast) · Alt+Click: Pick World"}
        </span>
      </div>
    </div>
  );
}
