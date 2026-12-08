import { describe, expect, it } from "vitest";
import {
  CameraStateSchema,
  SceneSnapshotSchema,
  argbToCssRgba,
  argbToHexColor,
  cssHexToSampRgba,
  decodeHm3dMesh,
  decodeHm3mMesh,
  decodeHmtxTexture,
  hexToArgb,
  iplQuatToThreeQuaternion,
  parseSampColorLines,
  rgbaHexToCssHex,
  sampEulerToThreeQuaternion,
  threeQuaternionToSampEuler,
} from "./domain";

describe("SA-MP Euler Rz*Rx*Ry <-> Three.js Quaternion", () => {
  it("roundtrips arbitrary and gimbal-lock rotations identically", () => {
    const cases = [
      { x: 0, y: 0, z: 0 },
      { x: 15, y: 25, z: 35 },
      { x: -40, y: 60, z: 135 },
      { x: 89.9999, y: -45.2, z: -90 },
    ];
    for (const deg of cases) {
      const q1 = sampEulerToThreeQuaternion(deg);
      const back = threeQuaternionToSampEuler(q1);
      const q2 = sampEulerToThreeQuaternion(back);
      // Quaternions q and -q represent the same rotation
      const dot = Math.abs(q1.dot(q2));
      expect(dot).toBeGreaterThan(0.99999);
    }
  });
});

describe("Binary HM3D / HMTX decoders", () => {
  it("decodes packed HM3D mesh buffer", () => {
    // 3 vertices, 3 indices => 32 + 3*36 + 3*4 = 152 bytes
    const buf = new ArrayBuffer(152);
    const view = new DataView(buf);
    view.setUint8(0, "H".charCodeAt(0));
    view.setUint8(1, "M".charCodeAt(0));
    view.setUint8(2, "3".charCodeAt(0));
    view.setUint8(3, "D".charCodeAt(0));
    view.setUint32(4, 3, true);
    view.setUint32(8, 3, true);
    view.setUint32(12, 1, true);
    view.setFloat32(32, 1.5, true); // v0.x
    view.setUint32(32 + 3 * 36 + 8, 2, true); // idx[2] = 2

    const mesh = decodeHm3dMesh(buf);
    expect(mesh).not.toBeNull();
    expect(mesh?.positions[0]).toBeCloseTo(1.5);
    expect(mesh?.indices[2]).toBe(2);
    expect(mesh?.hasColors).toBe(true);
  });

  it("decodes packed HMTX RGBA8 texture buffer", () => {
    const buf = new ArrayBuffer(12 + 4 * 4);
    const view = new DataView(buf);
    view.setUint8(0, "H".charCodeAt(0));
    view.setUint8(1, "M".charCodeAt(0));
    view.setUint8(2, "T".charCodeAt(0));
    view.setUint8(3, "X".charCodeAt(0));
    view.setUint32(4, 2, true);
    view.setUint32(8, 2, true);
    view.setUint8(12, 255);
    view.setUint8(15, 255);

    const tex = decodeHmtxTexture(buf);
    expect(tex).not.toBeNull();
    expect(tex?.width).toBe(2);
    expect(tex?.height).toBe(2);
    expect(tex?.rgba[0]).toBe(255);
  });

  it("decodes packed HM3M multi-material mesh buffer", () => {
    const texBytes = new TextEncoder().encode("brick_wall");
    const total = 40 + 3 * 36 + 3 * 4 + 12 + 6 + texBytes.length;
    const buf = new ArrayBuffer(total);
    const view = new DataView(buf);
    view.setUint8(0, "H".charCodeAt(0));
    view.setUint8(1, "M".charCodeAt(0));
    view.setUint8(2, "3".charCodeAt(0));
    view.setUint8(3, "M".charCodeAt(0));
    view.setUint32(4, 3, true); // verts
    view.setUint32(8, 3, true); // indices
    view.setUint32(12, 7, true); // flags
    view.setUint32(32, 1, true); // 1 group
    view.setUint32(36, 1, true); // 1 material
    view.setFloat32(40, 2.25, true); // v0.x
    const groupOff = 40 + 3 * 36 + 3 * 4;
    view.setUint32(groupOff, 0, true);
    view.setUint32(groupOff + 4, 3, true);
    view.setUint32(groupOff + 8, 0, true);
    const matOff = groupOff + 12;
    view.setUint8(matOff, 240);
    view.setUint8(matOff + 1, 220);
    view.setUint8(matOff + 2, 200);
    view.setUint8(matOff + 3, 255);
    view.setUint16(matOff + 4, texBytes.length, true);
    new Uint8Array(buf, matOff + 6).set(texBytes);

    const mesh = decodeHm3mMesh(buf);
    expect(mesh).not.toBeNull();
    expect(mesh?.positions[0]).toBeCloseTo(2.25);
    expect(mesh?.groups).toEqual([{ start: 0, count: 3, materialIndex: 0 }]);
    expect(mesh?.materials).toEqual([
      { rgba: [240, 220, 200, 255], textureName: "brick_wall" },
    ]);
  });
});

describe("Boundary validation & helpers", () => {
  it("validates SceneSnapshot and parses ARGB colors", () => {
    const parsed = SceneSnapshotSchema.parse({
      map_name: "demo",
      format: "streamer",
      objects: [],
      removals: [],
      can_undo: false,
      can_redo: false,
      dirty: false,
    });
    expect(parsed.map_name).toBe("demo");
    expect(parsed.scene_revision).toBe(0);
    expect(argbToHexColor(0)).toBeNull();
    expect(argbToHexColor(0xffff0088)).toBe("#ff0088");
    expect(argbToCssRgba(0x80ff8040)).toBe("rgba(255, 128, 64, 0.502)");

    const q = iplQuatToThreeQuaternion({ x: 0, y: 0, z: 0, w: 1 });
    expect(q.w).toBeCloseTo(1);
  });

  it("parses SA-MP inline {RRGGBB} color codes and multiline 3D labels", () => {
    const lines = parseSampColorLines("{FFD700}Grove Street\\n{FFFFFF}Line 2", "#00ff00");
    expect(lines).toEqual([
      [{ text: "Grove Street", color: "#FFD700" }],
      [{ text: "Line 2", color: "#FFFFFF" }],
    ]);
    expect(hexToArgb("#ff8040")).toBe(0xffff8040);
    const cam = CameraStateSchema.parse({
      camera_revision: 3,
      position: [1, 2, 3],
      target: [4, 5, 6],
      up: [0, 0, 1],
      fov: 60,
      viewport: [1280, 720],
    });
    expect(cam.camera_revision).toBe(3);
  });

  it("handles SA-MP 0xRRGGBBAA colors without channel shifts", () => {
    // Yellow 3DTextLabel (hv_native.pwn) and translucent red GangZone
    expect(rgbaHexToCssHex("0xFFFF00FF", "#ffffff")).toBe("#ffff00");
    expect(rgbaHexToCssHex("0xFF000088", "#ffffff")).toBe("#ff0000");
    expect(rgbaHexToCssHex("#34D399", "#ffffff")).toBe("#34d399");
    expect(rgbaHexToCssHex(undefined, "#ffe866")).toBe("#ffe866");
    expect(
      cssHexToSampRgba({ hex: "#ff0000", defaultAlphaHex: "FF" }),
    ).toBe("0xFF0000FF");
    expect(
      cssHexToSampRgba({ hex: "#ff0000", defaultAlphaHex: "80", existing: "0x00FF0066" }),
    ).toBe("0xFF000066");
  });
});
