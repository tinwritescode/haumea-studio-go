import { useEffect, useRef } from "react";
import * as THREE from "three";
import { OrbitControls } from "three/examples/jsm/controls/OrbitControls.js";
import { TransformControls } from "three/examples/jsm/controls/TransformControls.js";
import {
  fetchModelMultimaterialMesh,
  fetchTextureRgba,
  getWorldInstancesNear,
  isTauriRuntime,
} from "../api";
import {
  type DecodedHm3mMaterial,
  type GizmoMode,
  type MaterialOverride,
  type PlacedObject,
  type RotationDegrees,
  type Vec3,
  argbToCssRgba,
  argbToHexColor,
  iplQuatToThreeQuaternion,
  sampEulerToThreeQuaternion,
  threeQuaternionToSampEuler,
} from "../domain";

interface SceneViewportProps {
  objects: readonly PlacedObject[];
  selectedId: number | null;
  gizmoMode: GizmoMode;
  gameMountedVersion: number;
  onSelect: (id: number | null) => void;
  onCommitTransform: (id: number, position: Vec3, rotation: RotationDegrees) => void;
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

function createMaterialTextTexture(
  mat: Extract<MaterialOverride, { kind: "text" }>,
): THREE.CanvasTexture {
  const canvas = document.createElement("canvas");
  const isSquare =
    mat.material_size === 10 ||
    mat.material_size === 30 ||
    mat.material_size === 50 ||
    mat.material_size === 70 ||
    mat.material_size === 90 ||
    mat.material_size === 110 ||
    mat.material_size === 130 ||
    mat.material_size === 140;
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

    const lines = mat.text.replace(/\r\n/g, "\n").split("\n");
    const fontScale = canvas.height / 140;
    const px = Math.max(14, Math.min(86, Math.round((mat.font_size || 24) * fontScale)));
    const face = mat.font_face.trim() || "Arial";
    ctx.font = `${mat.bold ? "700 " : ""}${px}px "${face}", sans-serif`;
    ctx.fillStyle = argbToCssRgba(mat.font_color_argb === 0 ? 0xffffffff : mat.font_color_argb);
    ctx.textBaseline = "middle";
    ctx.textAlign = mat.alignment === 0 ? "left" : mat.alignment === 2 ? "right" : "center";

    const x =
      mat.alignment === 0 ? 24 : mat.alignment === 2 ? canvas.width - 24 : canvas.width / 2;
    const lineHeight = px * 1.24;
    const totalHeight = lines.length * lineHeight;
    const startY = (canvas.height - totalHeight) / 2 + lineHeight / 2;

    for (let i = 0; i < lines.length; i++) {
      ctx.fillText(lines[i] ?? "", x, startY + i * lineHeight, canvas.width - 36);
    }
  }

  const texture = new THREE.CanvasTexture(canvas);
  texture.colorSpace = THREE.SRGBColorSpace;
  texture.needsUpdate = true;
  return texture;
}

function disposeMeshOwnedResources(mesh: THREE.Mesh): void {
  const owned: unknown = mesh.userData.ownedTextures;
  if (Array.isArray(owned)) {
    for (const tex of owned) {
      if (tex instanceof THREE.Texture) {
        tex.dispose();
      }
    }
  }
  mesh.userData.ownedTextures = [];

  if (Array.isArray(mesh.material)) {
    for (const m of mesh.material) {
      m.dispose();
    }
  } else {
    mesh.material.dispose();
  }
}

function clearWorldGroup(group: THREE.Group): void {
  for (const child of group.children) {
    if (child instanceof THREE.Mesh) {
      disposeMeshOwnedResources(child);
    }
  }
  group.clear();
}

function clearLightsGroup(group: THREE.Group): void {
  for (const child of group.children) {
    if (child instanceof THREE.PointLight) {
      child.dispose();
    }
  }
  group.clear();
}

function applySelectionEmissive(
  mesh: THREE.Mesh,
  modelId: number,
  materials: readonly MaterialOverride[],
  isSelected: boolean,
): void {
  const lightSpec = lightSpecForModel(modelId);
  const slot0 = materials.find((m) => m.slot === 0) ?? materials[0];
  const list = Array.isArray(mesh.material) ? mesh.material : [mesh.material];
  for (const m of list) {
    if (!(m instanceof THREE.MeshStandardMaterial)) continue;
    if (lightSpec?.isDirectBulb) {
      m.emissive.setHex(isSelected ? 0x1d4ed8 : lightSpec.color);
      m.emissiveIntensity = isSelected ? 0.85 : 1.1;
    } else if (slot0 && slot0.kind === "text" && !Array.isArray(mesh.material)) {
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

export function SceneViewport({
  objects,
  selectedId,
  gizmoMode,
  gameMountedVersion,
  onSelect,
  onCommitTransform,
}: SceneViewportProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const meshMapRef = useRef<Map<number, THREE.Mesh>>(new Map());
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
  const lastWorldCenterRef = useRef<THREE.Vector3 | null>(null);

  const fallbackGeoRef = useRef<THREE.BoxGeometry | null>(null);
  const signGeoRef = useRef<THREE.BufferGeometry | null>(null);
  const wallLargeGeoRef = useRef<THREE.BufferGeometry | null>(null);
  const wallSmallGeoRef = useRef<THREE.BufferGeometry | null>(null);
  const bulbGeoRef = useRef<THREE.SphereGeometry | null>(null);

  const onSelectRef = useRef(onSelect);
  onSelectRef.current = onSelect;
  const onCommitRef = useRef(onCommitTransform);
  onCommitRef.current = onCommitTransform;
  const selectedIdRef = useRef(selectedId);
  selectedIdRef.current = selectedId;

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

  // Reset cached RenderWare GPU assets safely whenever a new GTA SA directory is mounted
  useEffect(() => {
    mountGenRef.current += 1;
    worldStreamGenRef.current += 1;

    // Detach live meshes from old cached geometries before disposing them
    const fallbackGeo = fallbackGeoRef.current;
    if (fallbackGeo) {
      for (const mesh of meshMapRef.current.values()) {
        mesh.geometry = fallbackGeo;
        mesh.userData.materialSig = "";
      }
    }
    if (worldGroupRef.current) {
      clearWorldGroup(worldGroupRef.current);
    }
    lastWorldCenterRef.current = null;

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
  }, [gameMountedVersion]);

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
    // Right-handed Z-up (matching GTA San Andreas)
    camera.up.set(0, 0, 1);
    camera.position.set(14, -18, 12);
    cameraRef.current = camera;

    const renderer = new THREE.WebGLRenderer({ antialias: true });
    renderer.setPixelRatio(Math.min(window.devicePixelRatio, 2));
    renderer.setSize(container.clientWidth, container.clientHeight);
    renderer.outputColorSpace = THREE.SRGBColorSpace;
    renderer.toneMapping = THREE.ACESFilmicToneMapping;
    renderer.toneMappingExposure = 1.08;
    container.appendChild(renderer.domElement);

    const orbit = new OrbitControls(camera, renderer.domElement);
    orbit.enableDamping = true;
    orbit.dampingFactor = 0.08;
    orbit.target.set(0, 0, 1);
    orbitRef.current = orbit;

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

    // Ground grid rotated into XY plane (Z-up)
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

    const axes = new THREE.AxesHelper(6);
    scene.add(axes);
    axesRef.current = axes;

    // Bright Los Santos daylight studio lighting
    scene.add(new THREE.HemisphereLight(0xf2f8ff, 0x9b8f7a, 1.15));
    const sun = new THREE.DirectionalLight(0xfff5db, 1.4);
    sun.position.set(45, -35, 70);
    scene.add(sun);
    const fill = new THREE.DirectionalLight(0xcbe6ff, 0.55);
    fill.position.set(-40, 35, 35);
    scene.add(fill);

    const fallbackGeo = new THREE.BoxGeometry(1.4, 1.4, 1.4);
    const signGeo = createZUpPanelGeometry(0.08, 3.0, 1.5);
    const wallLargeGeo = createZUpPanelGeometry(0.18, 9.6, 3.2);
    const wallSmallGeo = createZUpPanelGeometry(0.18, 3.2, 3.2);
    const bulbGeo = new THREE.SphereGeometry(0.18, 12, 12);

    fallbackGeoRef.current = fallbackGeo;
    signGeoRef.current = signGeo;
    wallLargeGeoRef.current = wallLargeGeo;
    wallSmallGeoRef.current = wallSmallGeo;
    bulbGeoRef.current = bulbGeo;

    // Raycast click picking (distinguishing click from orbit drag)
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

      const meshes = Array.from(meshMapRef.current.values());
      const hits = raycaster.intersectObjects(meshes, false);
      const firstHit = hits[0]?.object;
      if (firstHit) {
        for (const [id, mesh] of meshMapRef.current.entries()) {
          if (mesh === firstHit) {
            onSelectRef.current(id);
            return;
          }
        }
      }
      onSelectRef.current(null);
    };

    renderer.domElement.addEventListener("pointerdown", handlePointerDown);
    renderer.domElement.addEventListener("pointerup", handlePointerUp);

    // WASD + QE fly camera movement
    const keys = new Set<string>();
    const onKeyDown = (e: KeyboardEvent) => {
      if (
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
      const speed = keys.has("shift") ? 0.65 : 0.2;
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
      }

      orbit.update();
      renderer.render(scene, camera);
    };
    animate();

    return () => {
      mountGenRef.current += 1;
      worldStreamGenRef.current += 1;
      lastWorldCenterRef.current = null;
      cancelAnimationFrame(rafId);
      resizeObserver.disconnect();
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
      for (const mesh of meshMapRef.current.values()) {
        disposeMeshOwnedResources(mesh);
      }
      meshMapRef.current.clear();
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
      renderer.dispose();
      renderer.domElement.remove();
    };
  }, []);

  // Sync gizmo mode
  useEffect(() => {
    transformRef.current?.setMode(gizmoMode);
  }, [gizmoMode]);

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

  // Sync scene objects, multi-material DFFs, Material/MaterialText overrides & PointLights
  useEffect(() => {
    const scene = sceneRef.current;
    const fallbackGeo = fallbackGeoRef.current;
    const lightsGroup = lightsGroupRef.current;
    if (!scene || !fallbackGeo || !lightsGroup) return;

    const liveIds = new Set(objects.map((o) => o.id));
    for (const [id, mesh] of meshMapRef.current.entries()) {
      if (!liveIds.has(id)) {
        if (transformRef.current?.object === mesh) {
          transformRef.current.detach();
        }
        scene.remove(mesh);
        disposeMeshOwnedResources(mesh);
        meshMapRef.current.delete(id);
      }
    }

    // Rebuild live Three.js PointLights for SA-MP light objects & street lamps (capped for WebGL2)
    clearLightsGroup(lightsGroup);
    const directLightCandidates: { obj: PlacedObject; spec: LightSpec }[] = [];
    const fixtureLightCandidates: { obj: PlacedObject; spec: LightSpec }[] = [];
    for (const obj of objects) {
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
          slot0.source_model >= 0 ? slot0.source_model : undefined,
        ).then((tex) => {
          if (gen !== mountGenRef.current || !tex) return;
          if (targetMesh.material !== mat) return;
          mat.map = tex;
          if (slot0.color_argb === 0) {
            mat.color.setHex(0xffffff);
          }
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
      disposeMeshOwnedResources(targetMesh);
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
            ov.texture_name.trim().toLowerCase() !== "none" &&
            ov.source_model >= 0;
          if (wantsTex) {
            void loadCachedTexture(ov.txd_name, ov.texture_name, ov.source_model).then((tex) => {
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
      let mesh = meshMapRef.current.get(obj.id);
      const isSelected = obj.id === selectedId;

      if (!mesh) {
        const mat = new THREE.MeshStandardMaterial({
          color: colorForModelId(obj.model_id),
          roughness: 0.72,
          metalness: 0.06,
        });
        mesh = new THREE.Mesh(pickFallbackGeo(obj.model_id), mat);
        mesh.userData.ownedTextures = [];
        scene.add(mesh);
        meshMapRef.current.set(obj.id, mesh);
      }

      mesh.position.set(obj.position.x, obj.position.y, obj.position.z);
      mesh.quaternion.copy(sampEulerToThreeQuaternion(obj.rotation));

      const targetMesh = mesh;
      const cachedAsset = assetCacheRef.current.get(obj.model_id);
      const nextSig = JSON.stringify([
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
        disposeMeshOwnedResources(targetMesh);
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
            if (meshMapRef.current.get(obj.id) !== targetMesh) return;
            if (targetMesh.userData.materialSig !== nextSig) return;
            targetMesh.userData.materialSig = JSON.stringify([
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

    // Attach TransformControls gizmo to the selected object
    if (selectedId !== null) {
      const target = meshMapRef.current.get(selectedId);
      if (target) {
        transformRef.current?.attach(target);
      } else {
        transformRef.current?.detach();
      }
    } else {
      transformRef.current?.detach();
    }
  }, [objects, selectedId, gameMountedVersion]);

  // Focus camera & stream nearby GTA SA multi-material world buildings when opening a map
  useEffect(() => {
    if (objects.length === 0 || !cameraRef.current || !orbitRef.current) return;
    let cx = 0;
    let cy = 0;
    let cz = 0;
    for (const o of objects) {
      cx += o.position.x;
      cy += o.position.y;
      cz += o.position.z;
    }
    cx /= objects.length;
    cy /= objects.length;
    cz /= objects.length;

    const centroid = new THREE.Vector3(cx, cy, cz);
    const dist = orbitRef.current.target.distanceTo(centroid);
    if (dist > 60) {
      orbitRef.current.target.copy(centroid);
      cameraRef.current.position.set(cx + 24, cy - 28, cz + 16);
      gridRef.current?.position.set(cx, cy, cz - 3.5);
    }

    if (!isTauriRuntime() || !worldGroupRef.current) return;
    const lastWorld = lastWorldCenterRef.current;
    if (lastWorld && lastWorld.distanceTo(centroid) < 40) return;
    lastWorldCenterRef.current = centroid.clone();

    worldStreamGenRef.current += 1;
    const streamGen = worldStreamGenRef.current;
    const gen = mountGenRef.current;
    const worldGroup = worldGroupRef.current;

    void getWorldInstancesNear(cx, cy, 115, 120)
      .then(async (instances) => {
        if (streamGen !== worldStreamGenRef.current || gen !== mountGenRef.current) return;
        clearWorldGroup(worldGroup);
        for (const inst of instances) {
          if (streamGen !== worldStreamGenRef.current || gen !== mountGenRef.current) return;
          if (inst.interior !== 0) continue;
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
  }, [objects, gameMountedVersion]);

  return (
    <div className="viewport-shell">
      <div ref={containerRef} className="viewport-canvas" />
      <div className="viewport-hud">
        <span>Z-Up (GTA SA · Multi-Material WebGL2)</span>
        <span>Orbit: LMB/RMB · Fly: WASD + Q/E · Gizmo: Move/Rotate</span>
      </div>
    </div>
  );
}
