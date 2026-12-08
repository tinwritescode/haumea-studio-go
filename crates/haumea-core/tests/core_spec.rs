use haumea_core::game::GameMount;
use haumea_core::ide::{ModelKind, parse_ide};
use haumea_core::img::ImgArchive;
use haumea_core::ipl::{parse_binary_ipl, parse_text_ipl};
use haumea_core::math::{
    RotationDegrees, RwQuat, Vec3, ipl_quat_to_world_quat, rotation_degrees_to_basis,
    rotation_degrees_to_rw_quat, rw_quat_to_basis, rw_quat_to_rotation_degrees,
};
use haumea_core::pawn::{export_pawn, parse_pawn};
use haumea_core::rw::{decode_dxt1, decode_dxt5, encode_mesh_binary, parse_dff, parse_txd};
use haumea_core::scene::{MapDocument, MaterialOverride, PawnFormat};
use std::path::PathBuf;
use std::process::Command;

fn fixtures_root() -> PathBuf {
    // crates/haumea-core -> workspace root is 2 levels up
    let ws_root = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .parent()
        .unwrap()
        .parent()
        .unwrap()
        .to_path_buf();
    let standalone = ws_root.join("tests/fixtures");
    if standalone.exists() {
        return standalone;
    }
    // Fallback when nested inside the upstream Haumea-Studio monorepo
    ws_root.parent().unwrap().join("tools/haumea/tests")
}

fn approx(a: f64, b: f64, eps: f64) -> bool {
    (a - b).abs() <= eps
}

#[test]
fn samp_euler_rz_rx_ry_roundtrips_through_rw_conjugated_quaternion() {
    let cases = [
        RotationDegrees::new(0.0, 0.0, 0.0),
        RotationDegrees::new(15.0, 25.0, 35.0),
        RotationDegrees::new(-40.0, 60.0, 135.0),
        RotationDegrees::new(89.999992, -45.199764, -89.999961),
        RotationDegrees::new(-90.0, 30.0, 120.0),
        RotationDegrees::new(180.0, 90.0, 0.0),
    ];

    for deg in cases {
        let basis_orig = rotation_degrees_to_basis(deg);
        let q = rotation_degrees_to_rw_quat(deg);
        let basis_from_q = rw_quat_to_basis(q);

        // Basis must match to tight precision even at gimbal lock
        for (a, b) in [
            (basis_orig.right, basis_from_q.right),
            (basis_orig.up, basis_from_q.up),
            (basis_orig.at, basis_from_q.at),
        ] {
            assert!(approx(a.x, b.x, 1e-5), "deg={deg:?} a={a:?} b={b:?}");
            assert!(approx(a.y, b.y, 1e-5), "deg={deg:?} a={a:?} b={b:?}");
            assert!(approx(a.z, b.z, 1e-5), "deg={deg:?} a={a:?} b={b:?}");
        }

        // Round-tripped Euler angles must reconstruct the identical rotation basis
        let recovered = rw_quat_to_rotation_degrees(q);
        let basis_recovered = rotation_degrees_to_basis(recovered);
        for (a, b) in [
            (basis_orig.right, basis_recovered.right),
            (basis_orig.up, basis_recovered.up),
            (basis_orig.at, basis_recovered.at),
        ] {
            assert!(approx(a.x, b.x, 1e-4), "deg={deg:?} recovered={recovered:?}");
            assert!(approx(a.y, b.y, 1e-4), "deg={deg:?} recovered={recovered:?}");
            assert!(approx(a.z, b.z, 1e-4), "deg={deg:?} recovered={recovered:?}");
        }
    }

    // 90 deg yaw around +Z maps +X -> +Y, and RW stores the CONJUGATE (-z)
    let yaw90 = rotation_degrees_to_rw_quat(RotationDegrees::new(0.0, 0.0, 90.0));
    assert!(approx(yaw90.z, -std::f64::consts::FRAC_1_SQRT_2, 1e-6));
    assert!(approx(yaw90.w, std::f64::consts::FRAC_1_SQRT_2, 1e-6));
    let world_q = yaw90.to_world_quat();
    assert!(approx(world_q[2], std::f64::consts::FRAC_1_SQRT_2, 1e-6));
}

#[test]
fn ipl_heading_only_quirk_suppresses_small_xy_tilt() {
    let q = RwQuat::new(
        0.02,
        -0.03,
        -std::f64::consts::FRAC_1_SQRT_2,
        std::f64::consts::FRAC_1_SQRT_2,
    );
    let world = ipl_quat_to_world_quat(q);
    assert!(approx(world[0], 0.0, 1e-6));
    assert!(approx(world[1], 0.0, 1e-6));
    assert!(world[2].abs() > 0.6);
}

#[test]
fn img_v2_archive_parses_and_reads_entries_case_insensitively() {
    // Build a valid VER2 IMG archive with 1 sector header + 1 sector payload
    let mut bytes = vec![0u8; 4096];
    bytes[0..4].copy_from_slice(b"VER2");
    bytes[4..8].copy_from_slice(&1u32.to_le_bytes());
    // Entry 0: offset=1 sector, streaming_size=1, archive_size=0, name="Wall001.dff"
    bytes[8..12].copy_from_slice(&1u32.to_le_bytes());
    bytes[12..14].copy_from_slice(&1u16.to_le_bytes());
    bytes[14..16].copy_from_slice(&0u16.to_le_bytes());
    let name = b"Wall001.dff";
    bytes[16..16 + name.len()].copy_from_slice(name);
    bytes[2048..2053].copy_from_slice(b"HELLO");

    let archive = ImgArchive::from_bytes(bytes).expect("parse VER2 IMG");
    assert_eq!(archive.entries().len(), 1);
    let data = archive
        .get("wall001.dff")
        .expect("read entry")
        .expect("entry exists");
    assert_eq!(&data[0..5], b"HELLO");
    assert_eq!(data.len(), 2048);
}

#[test]
fn ide_parses_objs_tobj_anim_cars_peds_and_txdp() {
    let sample = r#"
# comment line
objs
1271, gunbox, gunbox, 40, 128
19353, wall001, all_walls, 100, 0
end
tobj
3555, compmedhos2_LAe, comedhos1_la, 80, 128, 20, 6
end
anim
1502, Gen_doorINT04, int_doors, door_anim, 50, 160
end
cars
411, infernus, infernus, car, INFERNUS, INFERNU, null, executive, 5, 0, 0, -1, 0.7, 0.7, 0
end
peds
280, lapd1, lapd1, COP, STAT_COP, swat, 1FFF, 0, null, 9,9, PED_TYPE_EMG, VOICE_EMG_LAPD1, VOICE_EMG_LAPD8
end
txdp
child_txd, parent_txd
end
"#;
    let ide = parse_ide(sample);
    assert_eq!(ide.models.len(), 6);
    assert_eq!(ide.models[0].id, 1271);
    assert_eq!(ide.models[0].kind, ModelKind::Object);
    assert_eq!(
        ide.models[2].kind,
        ModelKind::TimedObject {
            time_on: 20,
            time_off: 6
        }
    );
    assert_eq!(
        ide.models[3].kind,
        ModelKind::AnimatedObject {
            anim_name: "door_anim".to_string()
        }
    );
    assert_eq!(ide.models[4].kind, ModelKind::Vehicle);
    assert_eq!(ide.models[5].kind, ModelKind::Ped);
    assert_eq!(
        ide.txd_parents,
        vec![("child_txd".to_string(), "parent_txd".to_string())]
    );
}

#[test]
fn text_and_binary_ipl_parse_instances() {
    let text = r#"
inst
3563, LODpmedhos2_LAe, 0, 2063.132813, -1731.78125, 15.2734375, 0, 0, 0, 1, -1
3555, compmedhos2_LAe, 0, 2063.132813, -1731.78125, 15.2734375, 0, 0, 0, 1, 0
end
"#;
    let insts = parse_text_ipl(text);
    assert_eq!(insts.len(), 2);
    assert_eq!(insts[0].model_id, 3563);
    assert_eq!(insts[1].lod_index, 0);

    // Build a valid binary bnry IPL with 1 instance at offset 76
    let mut bin = vec![0u8; 76 + 40];
    bin[0..4].copy_from_slice(b"bnry");
    bin[4..8].copy_from_slice(&1i32.to_le_bytes()); // num_insts
    bin[0x1C..0x20].copy_from_slice(&76u32.to_le_bytes()); // inst_offset
    let o = 76;
    bin[o..o + 4].copy_from_slice(&100.0f32.to_le_bytes());
    bin[o + 4..o + 8].copy_from_slice(&(-200.0f32).to_le_bytes());
    bin[o + 8..o + 12].copy_from_slice(&15.5f32.to_le_bytes());
    bin[o + 12..o + 16].copy_from_slice(&0.0f32.to_le_bytes());
    bin[o + 16..o + 20].copy_from_slice(&0.0f32.to_le_bytes());
    bin[o + 20..o + 24].copy_from_slice(&0.0f32.to_le_bytes());
    bin[o + 24..o + 28].copy_from_slice(&1.0f32.to_le_bytes());
    bin[o + 28..o + 32].copy_from_slice(&1271i32.to_le_bytes());
    bin[o + 32..o + 36].copy_from_slice(&0i32.to_le_bytes());
    bin[o + 36..o + 40].copy_from_slice(&(-1i32).to_le_bytes());

    let parsed = parse_binary_ipl(&bin).expect("parse binary IPL");
    assert_eq!(parsed.len(), 1);
    assert_eq!(parsed[0].model_id, 1271);
    assert!(approx(parsed[0].position.x, 100.0, 1e-4));
    assert!(approx(parsed[0].position.z, 15.5, 1e-4));
}

#[test]
fn dxt1_and_dxt5_decoders_produce_exact_rgba8_pixels() {
    // Solid red DXT1 block: color0 = RGB565(31, 0, 0) = 0xF800, color1 = 0x0000, all indices = 0
    let dxt1_block: [u8; 8] = [0x00, 0xF8, 0x00, 0x00, 0, 0, 0, 0];
    let rgba = decode_dxt1(&dxt1_block, 4, 4);
    assert_eq!(rgba.len(), 4 * 4 * 4);
    assert_eq!(&rgba[0..4], &[255, 0, 0, 255]);

    // DXT5 block with alpha0 = 128, alpha1 = 128, all alpha indices = 0, solid green RGB565(0,63,0) = 0x07E0
    let mut dxt5_block = [0u8; 16];
    dxt5_block[0] = 128;
    dxt5_block[1] = 128;
    dxt5_block[8] = 0xE0;
    dxt5_block[9] = 0x07;
    let rgba5 = decode_dxt5(&dxt5_block, 4, 4);
    assert_eq!(rgba5.len(), 4 * 4 * 4);
    assert_eq!(&rgba5[0..4], &[0, 255, 0, 128]);
}

#[test]
fn mounts_synthetic_gta_sa_fixture_and_parses_real_dff_and_txd() {
    let dir = tempfile::tempdir().expect("tempdir");
    let script = fixtures_root().join("fixture/make_game.py");
    let status = Command::new("python3")
        .arg(&script)
        .arg(dir.path())
        .status()
        .expect("run make_game.py");
    assert!(status.success(), "make_game.py failed");

    let mount = GameMount::open(dir.path()).expect("mount synthetic GTA SA");
    let summary = mount.summary();
    assert!(summary.model_count >= 50, "expected >=50 models, got {}", summary.model_count);
    assert!(summary.world_instance_count >= 3);
    assert!(summary.has_samp_assets);

    // Load a GTA object DFF (1271 = gunbox) and a SA-MP object DFF (19353 = wall001)
    let gunbox = mount
        .load_model_mesh(1271)
        .expect("load gunbox")
        .expect("gunbox mesh present");
    assert_eq!(gunbox.geometries.len(), 1);
    assert_eq!(gunbox.geometries[0].positions.len(), 24);
    assert_eq!(gunbox.geometries[0].submeshes[0].indices.len(), 36);
    assert_eq!(
        gunbox.geometries[0].materials[0].texture_name.as_deref(),
        Some("gunbox")
    );

    // Binary mesh encoding starts with magic "HM3D" and contains vertex/index payload
    let bin = encode_mesh_binary(&gunbox);
    assert_eq!(&bin[0..4], b"HM3D");
    assert!(bin.len() > 24 * 32);

    // Load TXD texture and verify RGBA8 output
    let tex = mount
        .load_texture("gunbox", "gunbox")
        .expect("load gunbox tex")
        .expect("gunbox tex present");
    assert_eq!(tex.width, 8);
    assert_eq!(tex.height, 8);
    assert_eq!(tex.rgba.len(), 8 * 8 * 4);

    // Verify SA-MP object from SAMP/SAMP.img
    let wall = mount
        .load_model_mesh(19353)
        .expect("load wall001")
        .expect("wall001 present");
    assert_eq!(wall.geometries[0].positions.len(), 24);

    // Verify prelit model (754 = sm_des_cactiigrp) carries vertex colors
    let cactus = mount
        .load_model_mesh(754)
        .expect("load cactus")
        .expect("cactus present");
    assert_eq!(cactus.geometries[0].colors.len(), 24);
    assert_eq!(cactus.geometries[0].colors[0], [230, 120, 40, 255]);

    // Sanity check direct parse_dff / parse_txd error path on truncated bytes
    assert!(parse_dff(&[0u8; 4]).is_err());
    assert!(parse_txd(&[0u8; 4]).is_err());
}

#[test]
fn pawn_parses_golden_maps_and_preserves_gimbal_lock_rotations_losslessly() {
    let maps_dir = fixtures_root().join("pawn/maps");

    // 1. hv_rotation.pwn — untouched rotations must survive verbatim across roundtrip
    let rot_src = std::fs::read_to_string(maps_dir.join("hv_rotation.pwn")).unwrap();
    let parsed_rot = parse_pawn("hv_rotation", &rot_src);
    assert_eq!(parsed_rot.report.objects_imported, 8);
    let exported_rot = export_pawn(&parsed_rot.document);
    assert!(exported_rot.contains("180.000000, 90.000000, 0.000000"));
    assert!(exported_rot.contains("89.999992, -45.199764, -89.999961"));
    assert!(exported_rot.contains("-89.999992, -44.349185, 90.850593"));
    // Idempotent second roundtrip
    let exported_rot_2 = export_pawn(&parse_pawn("hv_rotation", &exported_rot).document);
    assert_eq!(exported_rot, exported_rot_2);

    // 2. hv_native.pwn — objects, materials, material text, removals, vehicles, pickups, labels, actors, classes, gangzones, NPCs
    let native_src = std::fs::read_to_string(maps_dir.join("hv_native.pwn")).unwrap();
    let parsed_native = parse_pawn("hv_native", &native_src);
    assert_eq!(parsed_native.document.format(), PawnFormat::Native);
    assert!(parsed_native.report.objects_imported >= 18);
    assert_eq!(parsed_native.report.materials_imported, 2);
    assert_eq!(parsed_native.report.removals_imported, 1);
    let sign = &parsed_native.document.objects()[1];
    assert_eq!(sign.group.as_deref(), Some("Shop"));
    assert!(matches!(
        sign.materials.first(),
        Some(MaterialOverride::Text { text, .. }) if text == "OPEN"
    ));

    // 3. hv_streamer.pwn — streamer detection, checkpoints & SetDynamicObjectMaterial
    let streamer_src = std::fs::read_to_string(maps_dir.join("hv_streamer.pwn")).unwrap();
    let parsed_streamer = parse_pawn("hv_streamer", &streamer_src);
    assert_eq!(parsed_streamer.document.format(), PawnFormat::Streamer);
    assert!(parsed_streamer.report.objects_imported >= 20);
    assert_eq!(parsed_streamer.report.materials_imported, 2);
    let out1 = export_pawn(&parsed_streamer.document);
    assert!(out1.contains("#include <streamer>"));
    assert!(out1.contains("CreateDynamicObject("));
    assert!(out1.contains("SetDynamicObjectMaterial("));
    assert!(out1.contains("CreateDynamicCP("));
    assert!(out1.contains("CreateDynamicRaceCP("));
    assert!(
        out1.contains(
            "CreateDynamic3DTextLabel(\"Welcome\", 0xFFFF00FF, 1602.000000, -1900.000000, 14.000000, 25.00, INVALID_PLAYER_ID, INVALID_VEHICLE_ID, 1, 0, -1, -1, 200.00);"
        ),
        "STREAMER_3D_TEXT_LABEL_SD must resolve to 200.00, not draw_distance:\n{out1}"
    );
    let out2 = export_pawn(&parse_pawn("hv_streamer", &out1).document);
    assert_eq!(out1, out2);

    // 4. hv_removals.pwn — model -1 area removal + specific building removal
    let rem_src = std::fs::read_to_string(maps_dir.join("hv_removals.pwn")).unwrap();
    let parsed_rem = parse_pawn("hv_removals", &rem_src);
    assert_eq!(parsed_rem.report.removals_imported, 2);
    assert_eq!(parsed_rem.document.removals()[0].model_id, -1);
    assert_eq!(parsed_rem.document.removals()[1].model_id, 4206);
}

#[test]
fn scene_document_supports_edits_materials_duplicate_and_undo_redo() {
    let mut doc = MapDocument::new("plaza", PawnFormat::Streamer);
    let obj = doc.add_object(19353, Vec3::new(10.0, 20.0, 5.0), RotationDegrees::new(0.0, 0.0, 90.0));
    assert_eq!(doc.objects().len(), 1);
    assert!(doc.snapshot().can_undo);

    doc.update_transform(
        obj.id,
        Vec3::new(15.0, 25.0, 6.0),
        RotationDegrees::new(10.0, 0.0, 45.0),
    )
    .expect("update transform");
    assert_eq!(doc.objects()[0].position, Vec3::new(15.0, 25.0, 6.0));

    doc.set_material(
        obj.id,
        MaterialOverride::Texture {
            slot: 0,
            source_model: 19297,
            txd_name: "matcolours".into(),
            texture_name: "white".into(),
            color_argb: 0xFFFF0000,
        },
    )
    .expect("set material");
    assert_eq!(doc.objects()[0].materials.len(), 1);

    let copy = doc
        .duplicate_object(obj.id, Vec3::new(2.0, 0.0, 0.0))
        .expect("duplicate");
    assert_eq!(doc.objects().len(), 2);
    assert_eq!(copy.position, Vec3::new(17.0, 25.0, 6.0));

    assert!(doc.undo()); // undo duplicate
    assert_eq!(doc.objects().len(), 1);
    assert!(doc.undo()); // undo material
    assert!(doc.objects()[0].materials.is_empty());
    assert!(doc.undo()); // undo transform
    assert_eq!(doc.objects()[0].position, Vec3::new(10.0, 20.0, 5.0));

    assert!(doc.redo()); // redo transform
    assert_eq!(doc.objects()[0].position, Vec3::new(15.0, 25.0, 6.0));

    doc.delete_object(obj.id).expect("delete");
    assert!(doc.objects().is_empty());
    assert!(doc.undo()); // restore deleted object
    assert_eq!(doc.objects().len(), 1);
}

#[test]
fn col_raycast_interiors_mapcheck_mta_and_scratch_sessions_work() {
    use haumea_core::mapcheck::run_map_check;
    use haumea_core::pawn::parse_mta_map;
    use haumea_core::scene::ElementKind;
    use std::collections::BTreeMap;

    // 1. Mount synthetic GTA SA and verify COL1 loading + world raycast + enex interior
    let dir = tempfile::tempdir().expect("tempdir");
    let script = fixtures_root().join("fixture/make_game.py");
    assert!(
        Command::new("python3")
            .arg(&script)
            .arg(dir.path())
            .status()
            .unwrap()
            .success()
    );
    let mount = GameMount::open(dir.path()).expect("mount");
    assert!(mount.summary().col_count >= 40);
    assert_eq!(mount.interiors().len(), 1);
    assert_eq!(mount.interiors()[0].key, "AMMUN1");

    // Raycast straight down onto PershingPool_LAn (model 4206 @ 1479.55, -1639.61, 13.65)
    let ground = mount.ground_z_at(1479.55, -1639.61, 15.0);
    assert!(ground.is_some(), "expected COL hit on world building 4206");

    // 2. MTA .map XML import
    let mta = r#"
<map edf:definitions="editor_main">
  <object id="gate_1" model="980" posX="100.0" posY="200.0" posZ="12.5" rotX="0" rotY="0" rotZ="90" />
  <removeWorldObject id="rem_1" model="4206" posX="1479.55" posY="-1639.61" posZ="13.65" radius="5.0" />
</map>
"#;
    let parsed = parse_mta_map("mta_demo", mta);
    assert_eq!(parsed.report.objects_imported, 1);
    assert_eq!(parsed.report.removals_imported, 1);

    // 3. MapCheck catches checkpoint in native format + scratch session rollback restores cleanly
    let mut doc = MapDocument::new("check_test", PawnFormat::Native);
    doc.begin_session("agentA", "sess-1".into()).unwrap();
    doc.add_element(
        ElementKind::Checkpoint,
        1317,
        Vec3::new(0.0, 0.0, 5.0),
        RotationDegrees::default(),
        BTreeMap::new(),
    );
    let check = run_map_check(&doc, Some(&mount));
    assert_eq!(check.errors, 1);
    assert_eq!(check.items[0].category, "checkpoints");

    let (rolled_id, remaining) = doc.rollback_session("agentA").unwrap();
    assert_eq!(rolled_id, "sess-1");
    assert_eq!(remaining, 0);
}

#[test]
fn malformed_img_col_and_rw_buffers_fail_safely_without_oom() {
    use haumea_core::col::{ColModel, parse_col_archive};
    use haumea_core::img::ImgArchive;
    use haumea_core::rw::{
        DffGeometry, DffMaterial, DffModel, DffSubmesh, encode_multimaterial_mesh_binary, parse_dff,
    };

    // 1. IMG v2 with huge entry_count must error instead of OOM
    let dir = tempfile::tempdir().unwrap();
    let bad_img = dir.path().join("bad.img");
    let mut img_bytes = Vec::new();
    img_bytes.extend_from_slice(b"VER2");
    img_bytes.extend_from_slice(&u32::MAX.to_le_bytes());
    std::fs::write(&bad_img, &img_bytes).unwrap();
    assert!(ImgArchive::open(&bad_img).is_err());

    // 2. COL1 with num_lines = 1 followed by 1 box parses cleanly without shifting offsets
    let mut col1 = Vec::new();
    col1.extend_from_slice(b"COLL");
    let size_pos = col1.len();
    col1.extend_from_slice(&0u32.to_le_bytes()); // patched below
    let mut name = [0u8; 22];
    name[..9].copy_from_slice(b"test_col1");
    col1.extend_from_slice(&name);
    col1.extend_from_slice(&42i16.to_le_bytes());
    // 40-byte Col1 bounds: radius + center + min + max
    col1.extend_from_slice(&[0u8; 40]);
    col1.extend_from_slice(&0u32.to_le_bytes()); // 0 spheres
    col1.extend_from_slice(&1u32.to_le_bytes()); // 1 line (24 bytes)
    col1.extend_from_slice(&[0u8; 24]);
    col1.extend_from_slice(&1u32.to_le_bytes()); // 1 box (28 bytes)
    for f in [-1.0f32, -1.0, 0.0, 1.0, 1.0, 2.0] {
        col1.extend_from_slice(&f.to_le_bytes());
    }
    col1.extend_from_slice(&[0u8; 4]); // surface
    col1.extend_from_slice(&0u32.to_le_bytes()); // 0 verts
    col1.extend_from_slice(&0u32.to_le_bytes()); // 0 faces
    let payload_size = (col1.len() - 8) as u32;
    col1[size_pos..size_pos + 4].copy_from_slice(&payload_size.to_le_bytes());

    let cols = parse_col_archive(&col1).expect("parse col1");
    assert_eq!(cols.len(), 1);
    assert_eq!(cols[0].name, "test_col1");
    assert_eq!(cols[0].boxes.len(), 1);

    // 3. Non-collidable alpha overlay (0 primitives, non-zero culling bounds) must not block rays
    let alpha_overlay = ColModel {
        name: "alpha_only".into(),
        model_id: 5676,
        bounds_min: Vec3::new(-5.0, -5.0, -5.0),
        bounds_max: Vec3::new(5.0, 5.0, 5.0),
        bounds_center: Vec3::new(0.0, 0.0, 0.0),
        bounds_radius: 9.0,
        spheres: Vec::new(),
        boxes: Vec::new(),
        vertices: Vec::new(),
        faces: Vec::new(),
    };
    assert!(
        alpha_overlay
            .raycast_local(Vec3::new(0.0, 0.0, 10.0), Vec3::new(0.0, 0.0, -1.0), 30.0)
            .is_none()
    );

    // 4. Truncated RW DFF fails safely
    assert!(parse_dff(&[0x10, 0x00, 0x00, 0x00, 0xFF, 0xFF, 0x00, 0x00, 0, 0, 0, 0]).is_err());

    // 5. HM3M multi-material binary encoder packs groups and material texture names
    let dff = DffModel {
        frame_names: vec!["root".into()],
        frames: Vec::new(),
        hanim_bones: Vec::new(),
        atomics: Vec::new(),
        geometries: vec![DffGeometry {
            positions: vec![[0.0, 0.0, 0.0], [1.0, 0.0, 0.0], [0.0, 1.0, 0.0]],
            normals: vec![[0.0, 0.0, 1.0]; 3],
            uvs: vec![[0.0, 0.0], [1.0, 0.0], [0.0, 1.0]],
            colors: vec![[255, 255, 255, 255]; 3],
            bounding_sphere: [0.0, 0.0, 0.0, 1.0],
            materials: vec![DffMaterial {
                color: [240, 230, 220, 255],
                texture_name: Some("wall_plaster".into()),
                mask_name: None,
            }],
            submeshes: vec![DffSubmesh {
                material_index: 0,
                indices: vec![0, 1, 2],
            }],
            skin: None,
        }],
        embedded_col: None,
    };
    let hm3m = encode_multimaterial_mesh_binary(&dff);
    assert_eq!(&hm3m[0..4], b"HM3M");
    assert_eq!(u32::from_le_bytes(hm3m[4..8].try_into().unwrap()), 3);
    assert_eq!(u32::from_le_bytes(hm3m[32..36].try_into().unwrap()), 1);
    assert_eq!(u32::from_le_bytes(hm3m[36..40].try_into().unwrap()), 1);
}

#[test]
fn pawn_escapes_newlines_parses_ex_and_enforces_single_session() {
    use haumea_core::scene::ElementKind;
    use std::collections::BTreeMap;

    let src = r#"
#include <streamer>
new tmpobjid;
tmpobjid = CreateDynamicObjectEx(19477, 2200.0, -1720.0, 14.5, 0.0, 0.0, 90.0, 220.0, 180.0);
SetDynamicObjectMaterialText(tmpobjid, 0, "LINE 1\nLINE 2", 130, "Arial", 28, 1, 0xFFFFFFFF, 0xFF102030, 1);
"#;
    let parsed = parse_pawn("sign_test", src);
    assert_eq!(parsed.document.objects().len(), 1);
    let obj = &parsed.document.objects()[0];
    assert!((obj.stream_distance - 220.0).abs() < 1e-3);
    assert!((obj.draw_distance - 180.0).abs() < 1e-3);

    let exported = export_pawn(&parsed.document);
    assert!(exported.contains("\"LINE 1\\nLINE 2\""));
    assert!(!exported.contains("\\\\n"));

    // Native format must emit SetPlayerMapIcon instead of CreateDynamicMapIcon
    let mut native_doc = MapDocument::new("native_icon", PawnFormat::Native);
    native_doc.add_element(
        ElementKind::Mapicon,
        52,
        Vec3::new(10.0, 20.0, 3.0),
        RotationDegrees::default(),
        BTreeMap::new(),
    );
    let native_code = export_pawn(&native_doc);
    assert!(native_code.contains("SetPlayerMapIcon("));
    assert!(!native_code.contains("CreateDynamicMapIcon("));

    // Single active session exclusivity + monotonic IDs across rollback
    native_doc.begin_session("agentA", "s1".into()).unwrap();
    assert!(native_doc.begin_session("agentB", "s2".into()).is_err());
    let temp = native_doc.add_object(19353, Vec3::new(1.0, 2.0, 3.0), RotationDegrees::default());
    native_doc.rollback_session("agentA").unwrap();
    let after = native_doc.add_object(19353, Vec3::new(4.0, 5.0, 6.0), RotationDegrees::default());
    assert!(after.id > temp.id);
}

#[test]
fn ifp_anp3_parses_and_deforms_skinned_dff() {
    use haumea_core::ifp::parse_ifp;
    use haumea_core::rw::{
        DffFrame, DffGeometry, DffMaterial, DffModel, DffSkin, DffSubmesh, HAnimBone,
    };

    // Build a minimal valid ANP3 binary with 1 animation ("wave"), 1 root bone (bone_id=0),
    // 2 keyframes (t=0 identity, t=1s rotated 90 deg around Z + shifted +1 on X).
    let mut anp3 = Vec::new();
    anp3.extend_from_slice(b"ANP3");
    anp3.extend_from_slice(&0u32.to_le_bytes()); // offset_eof placeholder
    let mut lib_name = [0u8; 24];
    lib_name[..3].copy_from_slice(b"PED");
    anp3.extend_from_slice(&lib_name);
    anp3.extend_from_slice(&1u32.to_le_bytes()); // 1 anim

    let mut anim_name = [0u8; 24];
    anim_name[..4].copy_from_slice(b"wave");
    anp3.extend_from_slice(&anim_name);
    anp3.extend_from_slice(&1u32.to_le_bytes()); // 1 bone
    anp3.extend_from_slice(&32u32.to_le_bytes()); // frame_data_size (2 * 16)
    anp3.extend_from_slice(&1u32.to_le_bytes());

    let mut bone_name = [0u8; 24];
    bone_name[..4].copy_from_slice(b"Root");
    anp3.extend_from_slice(&bone_name);
    anp3.extend_from_slice(&4i32.to_le_bytes()); // frame_type 4 = rot + trans
    anp3.extend_from_slice(&2i32.to_le_bytes()); // 2 frames
    anp3.extend_from_slice(&0i32.to_le_bytes()); // bone_id 0

    // Frame 0: identity quat (0,0,0,1), t=0, trans=(0,0,0)
    for v in [0i16, 0, 0, 4096, 0, 0, 0, 0] {
        anp3.extend_from_slice(&v.to_le_bytes());
    }
    // Frame 1: +90 deg around Z in RenderWare row-vector space (qz = +sin(45) = +2896, qw = 2896), t=60 (1.0s), trans=(1024,0,0)
    for v in [0i16, 0, 2896, 2896, 60, 1024, 0, 0] {
        anp3.extend_from_slice(&v.to_le_bytes());
    }

    let lib = parse_ifp(&anp3).expect("parse ANP3");
    assert_eq!(lib.name, "PED");
    let anim = lib.find("wave").expect("wave anim");
    assert!((anim.duration - 1.0).abs() < 1e-4);

    let pose_mid = anim.sample_bone_pose(Some(0), "Root", 0.5, false).unwrap();
    let trans_mid = pose_mid.translation.unwrap();
    assert!((trans_mid[0] - 0.5).abs() < 1e-3);

    // Build a minimal skinned DFF model with 1 bone at origin and verify posed_geometries transforms vertex
    let identity4 = [
        [1.0, 0.0, 0.0, 0.0],
        [0.0, 1.0, 0.0, 0.0],
        [0.0, 0.0, 1.0, 0.0],
        [0.0, 0.0, 0.0, 1.0],
    ];
    let model = DffModel {
        frame_names: vec!["clump".into(), "Root".into()],
        frames: vec![
            DffFrame {
                name: "clump".into(),
                rotation: [[1.0, 0.0, 0.0], [0.0, 1.0, 0.0], [0.0, 0.0, 1.0]],
                position: [0.0, 0.0, 0.0],
                parent: -1,
                hanim_node_id: None,
            },
            DffFrame {
                name: "Root".into(),
                rotation: [[1.0, 0.0, 0.0], [0.0, 1.0, 0.0], [0.0, 0.0, 1.0]],
                position: [0.0, 0.0, 0.0],
                parent: 0,
                hanim_node_id: Some(0),
            },
        ],
        hanim_bones: vec![HAnimBone {
            node_id: 0,
            node_index: 0,
            flags: 0,
        }],
        atomics: Vec::new(),
        geometries: vec![DffGeometry {
            positions: vec![[1.0, 0.0, 0.0]],
            normals: vec![[1.0, 0.0, 0.0]],
            uvs: vec![[0.0, 0.0]],
            colors: vec![[255, 255, 255, 255]],
            materials: vec![DffMaterial {
                color: [255, 255, 255, 255],
                texture_name: None,
                mask_name: None,
            }],
            submeshes: vec![DffSubmesh {
                material_index: 0,
                indices: vec![],
            }],
            bounding_sphere: [0.0, 0.0, 0.0, 2.0],
            skin: Some(DffSkin {
                num_bones: 1,
                bone_indices: vec![[0, 0, 0, 0]],
                bone_weights: vec![[1.0, 0.0, 0.0, 0.0]],
                inv_bind_matrices: vec![identity4],
            }),
        }],
        embedded_col: None,
    };

    let posed = model.posed_geometries(Some(anim), 1.0, false);
    let p = posed[0].positions[0];
    // Vertex (1,0,0) rotated +90 deg around Z -> (0, 1, 0), plus translation (+1, 0, 0) -> (1, 1, 0)
    assert!((p[0] - 1.0).abs() < 1e-2, "expected x~1.0, got {p:?}");
    assert!((p[1] - 1.0).abs() < 1e-2, "expected y~1.0, got {p:?}");
}

#[test]
fn filtered_raycast_skips_removed_buildings_and_custom_models_mount() {
    use haumea_core::scene::RemovedBuilding;
    use std::collections::BTreeMap;

    let dir = tempfile::tempdir().expect("tempdir");
    let script = fixtures_root().join("fixture/make_game.py");
    assert!(
        Command::new("python3")
            .arg(&script)
            .arg(dir.path())
            .status()
            .unwrap()
            .success()
    );
    let mut mount = GameMount::open(dir.path()).expect("mount");

    // Without removals, raycast hits building 4206
    let hit_before = mount.ground_z_at_filtered(1479.55, -1639.61, 15.0, &[]);
    assert!(hit_before.is_some());

    // With RemoveBuildingForPlayer covering 4206, filtered raycast skips it
    let removals = vec![RemovedBuilding {
        id: 1,
        model_id: 4206,
        position: Vec3::new(1479.55, -1639.61, 13.65),
        radius: 5.0,
    }];
    let hit_after = mount.ground_z_at_filtered(1479.55, -1639.61, 15.0, &removals);
    assert!(
        hit_after.is_none(),
        "removed world building must not block filtered raycast"
    );

    // Mount workspace artconfig.txt custom model (-2101)
    let ws = tempfile::tempdir().expect("workspace");
    let models_dir = ws.path().join("models");
    std::fs::create_dir_all(&models_dir).unwrap();
    // Copy an existing valid DFF from synthetic game IMG if available, or write a minimal empty file
    std::fs::write(models_dir.join("custom_prop.dff"), b"placeholder").unwrap();
    std::fs::write(models_dir.join("custom_prop.txd"), b"placeholder").unwrap();
    std::fs::write(
        models_dir.join("artconfig.txt"),
        "AddSimpleModel(-1, 18849, -2101, \"custom_prop.dff\", \"custom_prop.txd\");\n",
    )
    .unwrap();
    let count = mount.mount_workspace_models(ws.path());
    assert_eq!(count, 1);
    assert_eq!(mount.summary().custom_model_count, 1);
    let custom = mount.get_model(-2101).expect("custom model -2101");
    assert_eq!(custom.model_name, "custom_prop");

    // Verify Scene update_properties changes model_id cleanly with undo/redo
    let mut doc = MapDocument::new("actor_skin", PawnFormat::Streamer);
    let actor = doc.add_element(
        haumea_core::scene::ElementKind::Actor,
        105,
        Vec3::new(0.0, 0.0, 3.0),
        RotationDegrees::default(),
        BTreeMap::new(),
    );
    let mut props = BTreeMap::new();
    props.insert("skin".into(), "280".into());
    doc.update_properties(actor.id, &props).unwrap();
    assert_eq!(doc.objects()[0].model_id, 280);
    assert!(doc.undo());
    assert_eq!(doc.objects()[0].model_id, 105);
    assert!(doc.redo());
    assert_eq!(doc.objects()[0].model_id, 280);
}

#[test]
fn map_check_warns_on_floating_elements_unless_explicitly_exempt() {
    use haumea_core::mapcheck::{GroundStatus, evaluate_ground_support, run_map_check};
    use haumea_core::scene::ElementKind;
    use std::collections::BTreeMap;

    let dir = tempfile::tempdir().expect("tempdir");
    let script = fixtures_root().join("fixture/make_game.py");
    assert!(
        Command::new("python3")
            .arg(&script)
            .arg(dir.path())
            .status()
            .unwrap()
            .success()
    );
    let mount = GameMount::open(dir.path()).expect("mount");
    let (gz, _) = mount
        .ground_z_at(1479.55, -1639.61, 15.0)
        .expect("ground hit at PershingPool");

    let mut doc = MapDocument::new("grounding_check", PawnFormat::Streamer);
    // 1. Floating actor (+2.5m above ground) -> must warn!
    let floating_actor = doc.add_element(
        ElementKind::Actor,
        105,
        Vec3::new(1479.55, -1639.61, gz + 3.5),
        RotationDegrees::default(),
        BTreeMap::new(),
    );
    // 2. Grounded actor (at gz + 1.0) -> must pass!
    let grounded_actor = doc.add_element(
        ElementKind::Actor,
        105,
        Vec3::new(1479.55, -1639.61, gz + 1.0),
        RotationDegrees::default(),
        BTreeMap::new(),
    );
    // 3. Floating object explicitly marked allow_floating=1 -> must be Exempt (no warning)!
    let mut float_extra = BTreeMap::new();
    float_extra.insert("allow_floating".into(), "1".into());
    let exempt_obj = doc.add_element(
        ElementKind::Object,
        19353,
        Vec3::new(1479.55, -1639.61, gz + 8.0),
        RotationDegrees::default(),
        float_extra,
    );
    // 4. 3D Text Label floating in air -> naturally exempt (no warning)!
    let label = doc.add_element(
        ElementKind::Label,
        1239,
        Vec3::new(1479.55, -1639.61, gz + 4.0),
        RotationDegrees::default(),
        BTreeMap::new(),
    );

    let report = run_map_check(&doc, Some(&mount));
    let grounding_warnings: Vec<_> = report
        .items
        .iter()
        .filter(|i| i.category == "grounding")
        .collect();
    assert_eq!(
        grounding_warnings.len(),
        1,
        "only the non-exempt floating actor should warn: {grounding_warnings:?}"
    );
    assert_eq!(grounding_warnings[0].instance_ids, vec![floating_actor.id]);

    assert_eq!(
        evaluate_ground_support(&grounded_actor, doc.objects(), doc.removals(), &mount).status,
        GroundStatus::Grounded
    );
    assert_eq!(
        evaluate_ground_support(&exempt_obj, doc.objects(), doc.removals(), &mount).status,
        GroundStatus::Exempt
    );
    assert_eq!(
        evaluate_ground_support(&label, doc.objects(), doc.removals(), &mount).status,
        GroundStatus::Exempt
    );

    // Verify @float and NPC_ApplyAnimation roundtrip cleanly through Pawn export/import
    let mut npc_extra = BTreeMap::new();
    npc_extra.insert("allow_floating".into(), "1".into());
    npc_extra.insert("anim_lib".into(), "DANCING".into());
    npc_extra.insert("anim_name".into(), "dnce_M_a".into());
    doc.add_element(
        ElementKind::Npc,
        280,
        Vec3::new(1479.55, -1639.61, gz + 5.0),
        RotationDegrees::new(0.0, 0.0, 90.0),
        npc_extra,
    );
    let pawn = export_pawn(&doc);
    assert!(pawn.contains("@float"), "expected @float tag in exported Pawn:\n{pawn}");
    assert!(
        pawn.contains("NPC_ApplyAnimation("),
        "expected NPC_ApplyAnimation in exported Pawn:\n{pawn}"
    );
    let reparsed = parse_pawn("grounding_check", &pawn).document;
    let reparsed_obj = reparsed
        .objects()
        .iter()
        .find(|o| o.kind == ElementKind::Object && o.model_id == 19353)
        .expect("reparsed exempt object");
    assert_eq!(
        reparsed_obj.extra.get("allow_floating").map(String::as_str),
        Some("1")
    );
    let reparsed_npc = reparsed
        .objects()
        .iter()
        .find(|o| o.kind == ElementKind::Npc)
        .expect("reparsed npc");
    assert_eq!(
        reparsed_npc.extra.get("allow_floating").map(String::as_str),
        Some("1")
    );
    assert_eq!(
        reparsed_npc.extra.get("anim_lib").map(String::as_str),
        Some("DANCING")
    );
    assert_eq!(
        reparsed_npc.extra.get("anim_name").map(String::as_str),
        Some("dnce_M_a")
    );
}

#[test]
fn pawn_roundtrip_preserves_world_interior_and_stream_distance_across_kinds() {
    use haumea_core::scene::ElementKind;
    use std::collections::BTreeMap;

    let mut doc = MapDocument::new("scope_roundtrip", PawnFormat::Streamer);

    let mut actor_extra = BTreeMap::new();
    actor_extra.insert("world".into(), "7".into());
    actor_extra.insert("interior".into(), "3".into());
    actor_extra.insert("stream_distance".into(), "125.5".into());
    // Empty anim strings must not emit ApplyDynamicActorAnimation
    actor_extra.insert("anim_lib".into(), "".into());
    actor_extra.insert("anim_name".into(), "".into());
    doc.add_element(
        ElementKind::Actor,
        105,
        Vec3::new(10.0, 20.0, 15.0),
        RotationDegrees::new(0.0, 0.0, 90.0),
        actor_extra,
    );

    let mut cp_extra = BTreeMap::new();
    cp_extra.insert("world".into(), "12".into());
    cp_extra.insert("interior".into(), "4".into());
    cp_extra.insert("stream_distance".into(), "140.0".into());
    cp_extra.insert("size".into(), "2.5".into());
    doc.add_element(
        ElementKind::Checkpoint,
        1317,
        Vec3::new(30.0, 40.0, 15.0),
        RotationDegrees::default(),
        cp_extra,
    );

    let mut race_extra = BTreeMap::new();
    race_extra.insert("checkpoint_kind".into(), "race".into());
    race_extra.insert("race_type".into(), "1".into());
    race_extra.insert("next_x".into(), "50.0".into());
    race_extra.insert("next_y".into(), "60.0".into());
    race_extra.insert("next_z".into(), "15.0".into());
    race_extra.insert("size".into(), "6.0".into());
    race_extra.insert("world".into(), "9".into());
    race_extra.insert("interior".into(), "2".into());
    race_extra.insert("stream_distance".into(), "350.0".into());
    doc.add_element(
        ElementKind::Checkpoint,
        1317,
        Vec3::new(40.0, 50.0, 15.0),
        RotationDegrees::default(),
        race_extra,
    );

    let mut label_extra = BTreeMap::new();
    label_extra.insert("text".into(), "Interior Sign".into());
    label_extra.insert("color".into(), "0xFFFF00FF".into());
    label_extra.insert("world".into(), "5".into());
    label_extra.insert("interior".into(), "6".into());
    label_extra.insert("draw_distance".into(), "45.0".into());
    label_extra.insert("stream_distance".into(), "90.0".into());
    doc.add_element(
        ElementKind::Label,
        1239,
        Vec3::new(60.0, 70.0, 16.0),
        RotationDegrees::default(),
        label_extra,
    );

    let mut icon_extra = BTreeMap::new();
    icon_extra.insert("icon_type".into(), "52".into());
    icon_extra.insert("color".into(), "0xFF8800FF".into());
    icon_extra.insert("world".into(), "8".into());
    icon_extra.insert("interior".into(), "1".into());
    icon_extra.insert("stream_distance".into(), "175.0".into());
    doc.add_element(
        ElementKind::Mapicon,
        52,
        Vec3::new(80.0, 90.0, 15.0),
        RotationDegrees::default(),
        icon_extra,
    );

    let mut pickup_extra = BTreeMap::new();
    pickup_extra.insert("pickup_type".into(), "2".into());
    pickup_extra.insert("world".into(), "4".into());
    pickup_extra.insert("interior".into(), "5".into());
    pickup_extra.insert("stream_distance".into(), "85.0".into());
    doc.add_element(
        ElementKind::Pickup,
        1240,
        Vec3::new(90.0, 100.0, 15.0),
        RotationDegrees::default(),
        pickup_extra,
    );

    let mut npc_extra = BTreeMap::new();
    npc_extra.insert("world".into(), "11".into());
    npc_extra.insert("interior".into(), "2".into());
    doc.add_element(
        ElementKind::Npc,
        107,
        Vec3::new(110.0, 120.0, 15.0),
        RotationDegrees::new(0.0, 0.0, 45.0),
        npc_extra,
    );

    let code = export_pawn(&doc);
    assert!(
        !code.contains("ApplyDynamicActorAnimation("),
        "empty anim_lib/anim_name must not emit ApplyDynamicActorAnimation:\n{code}"
    );
    let reparsed = parse_pawn("scope_roundtrip", &code).document;

    let actor = reparsed
        .objects()
        .iter()
        .find(|o| o.kind == ElementKind::Actor)
        .expect("actor");
    assert_eq!((actor.world_id, actor.interior_id), (7, 3));
    assert!((actor.stream_distance - 125.5).abs() < 0.05);

    let normal_cp = reparsed
        .objects()
        .iter()
        .find(|o| {
            o.kind == ElementKind::Checkpoint
                && o.extra.get("checkpoint_kind").map(String::as_str) == Some("normal")
        })
        .expect("normal cp");
    assert_eq!((normal_cp.world_id, normal_cp.interior_id), (12, 4));
    assert!((normal_cp.stream_distance - 140.0).abs() < 0.05);

    let race_cp = reparsed
        .objects()
        .iter()
        .find(|o| {
            o.kind == ElementKind::Checkpoint
                && o.extra.get("checkpoint_kind").map(String::as_str) == Some("race")
        })
        .expect("race cp");
    assert_eq!((race_cp.world_id, race_cp.interior_id), (9, 2));
    assert!((race_cp.stream_distance - 350.0).abs() < 0.05);

    let label = reparsed
        .objects()
        .iter()
        .find(|o| o.kind == ElementKind::Label)
        .expect("label");
    assert_eq!((label.world_id, label.interior_id), (5, 6));
    assert!((label.draw_distance - 45.0).abs() < 0.05);
    assert!((label.stream_distance - 90.0).abs() < 0.05);

    let icon = reparsed
        .objects()
        .iter()
        .find(|o| o.kind == ElementKind::Mapicon)
        .expect("mapicon");
    assert_eq!((icon.world_id, icon.interior_id), (8, 1));
    assert!((icon.stream_distance - 175.0).abs() < 0.05);

    let pickup = reparsed
        .objects()
        .iter()
        .find(|o| o.kind == ElementKind::Pickup)
        .expect("pickup");
    assert_eq!((pickup.world_id, pickup.interior_id), (4, 5));
    assert!((pickup.stream_distance - 85.0).abs() < 0.05);

    let npc = reparsed
        .objects()
        .iter()
        .find(|o| o.kind == ElementKind::Npc)
        .expect("npc");
    assert_eq!((npc.world_id, npc.interior_id), (11, 2));
}

#[test]
fn grounding_support_respects_world_and_interior_scopes() {
    use haumea_core::mapcheck::{
        GroundStatus, SupportScope, evaluate_ground_support, snap_z_for_element,
    };
    use haumea_core::scene::ElementKind;
    use std::collections::BTreeMap;

    let dir = tempfile::tempdir().expect("tempdir");
    let script = fixtures_root().join("fixture/make_game.py");
    assert!(
        Command::new("python3")
            .arg(&script)
            .arg(dir.path())
            .status()
            .unwrap()
            .success()
    );
    let mount = GameMount::open(dir.path()).expect("mount");
    let (gz, _) = mount
        .ground_z_at(1479.55, -1639.61, 15.0)
        .expect("synthetic world ground");

    // Place a solid platform (model 4206, which has real collision in make_game.py)
    // in world=1, interior=0 at +5m above exterior world terrain.
    let mut doc = MapDocument::new("scope_grounding", PawnFormat::Streamer);
    let mut plat_extra = BTreeMap::new();
    plat_extra.insert("world".into(), "1".into());
    plat_extra.insert("interior".into(), "0".into());
    let platform_z = gz + 5.0;
    let platform = doc.add_element(
        ElementKind::Object,
        4206,
        Vec3::new(1479.55, -1639.61, platform_z),
        RotationDegrees::default(),
        plat_extra,
    );

    // Same scope (world=1, interior=0): snapping from above platform MUST land on platform top (> gz + 4.0)
    let snap_w1 = snap_z_for_element(
        ElementKind::Actor,
        105,
        None,
        SupportScope::new(1, 0),
        1479.55,
        -1639.61,
        platform_z + 2.0,
        doc.objects(),
        doc.removals(),
        &mount,
    )
    .expect("snap_w1");
    assert!(
        snap_w1 > gz + 4.0,
        "world=1 actor must snap onto world=1 platform (> {}), got {snap_w1} (platform_z={})",
        gz + 4.0,
        platform.position.z
    );

    // Different world (world=2, interior=0): actor above platform must NOT be supported by world=1 platform.
    let mut world2_extra = BTreeMap::new();
    world2_extra.insert("world".into(), "2".into());
    world2_extra.insert("interior".into(), "0".into());
    let actor_w2 = doc.add_element(
        ElementKind::Actor,
        105,
        Vec3::new(1479.55, -1639.61, snap_w1),
        RotationDegrees::default(),
        world2_extra,
    );
    let eval_w2 = evaluate_ground_support(&actor_w2, doc.objects(), doc.removals(), &mount);
    assert_eq!(eval_w2.status, GroundStatus::Floating);
    assert!(
        eval_w2.support_z.is_some_and(|sz| (sz - gz).abs() < 0.25),
        "world=2 actor must ignore world=1 platform and fall through to world terrain ({gz}), got {:?}",
        eval_w2.support_z
    );

    let snap_w2 = snap_z_for_element(
        ElementKind::Actor,
        105,
        Some(actor_w2.id),
        SupportScope::new(2, 0),
        1479.55,
        -1639.61,
        snap_w1,
        doc.objects(),
        doc.removals(),
        &mount,
    )
    .expect("snap_w2");
    assert!(
        (snap_w2 - (gz + 1.0)).abs() < 0.25,
        "world=2 snap should land on world terrain (~{}), got {snap_w2}",
        gz + 1.0
    );

    // Different interior (interior=5): must NOT match exterior interior=0 world geometry or interior=0 platform.
    let mut int5_extra = BTreeMap::new();
    int5_extra.insert("world".into(), "1".into());
    int5_extra.insert("interior".into(), "5".into());
    let actor_int5 = doc.add_element(
        ElementKind::Actor,
        105,
        Vec3::new(1479.55, -1639.61, gz + 1.0),
        RotationDegrees::default(),
        int5_extra,
    );
    let eval_int5 = evaluate_ground_support(&actor_int5, doc.objects(), doc.removals(), &mount);
    assert_eq!(eval_int5.status, GroundStatus::NoGroundBelow);
    assert_eq!(eval_int5.support_z, None);
}

#[test]
fn parse_txd_texture_names_reads_headers_without_decoding_pixels() {
    use haumea_core::rw::{parse_txd, parse_txd_texture_names};

    // Build a minimal RW TextureDictionary containing one TextureNative whose pixel payload is
    // truncated/unreadable — header-only name scanning must still succeed without decoding pixels.
    fn chunk(kind: u32, payload: &[u8]) -> Vec<u8> {
        let mut out = Vec::with_capacity(12 + payload.len());
        out.extend_from_slice(&kind.to_le_bytes());
        out.extend_from_slice(&(payload.len() as u32).to_le_bytes());
        out.extend_from_slice(&0x1803FFFFu32.to_le_bytes());
        out.extend_from_slice(payload);
        out
    }

    let mut tex_struct = Vec::new();
    tex_struct.extend_from_slice(&9u32.to_le_bytes()); // platform_id = PC D3D9
    tex_struct.extend_from_slice(&0u32.to_le_bytes()); // filter_flags
    let mut name_buf = [0u8; 32];
    name_buf[..10].copy_from_slice(b"brick_wall");
    tex_struct.extend_from_slice(&name_buf);
    tex_struct.extend_from_slice(&[0u8; 32]); // mask_name
    // Intentionally stop before raster fields/pixels so full parse_txd fails while header scan succeeds.
    let native = chunk(0x0015, &chunk(0x0001, &tex_struct));
    let txd = chunk(0x0016, &native);

    assert!(
        parse_txd(&txd).expect("outer dict valid").textures.is_empty(),
        "full parse_txd should skip entry with missing raster payload"
    );
    let names = parse_txd_texture_names(&txd).expect("header-only scan must succeed");
    assert_eq!(names, vec!["brick_wall".to_string()]);
}

#[test]
fn dynamic_mapicon_only_file_detects_streamer_and_omitted_label_sd_defaults_to_200() {
    let src = "CreateDynamicMapIcon(100.0, 200.0, 15.0, 52, 0xFF8800FF, 4, 2, -1, 175.00);\n";
    let parsed = parse_pawn("icon_only", src);
    assert_eq!(parsed.document.format(), PawnFormat::Streamer);
    let exported = export_pawn(&parsed.document);
    assert!(
        exported.contains("CreateDynamicMapIcon(") && !exported.contains("SetPlayerMapIcon("),
        "expected streamer mapicon export:\n{exported}"
    );
    let reparsed = parse_pawn("icon_only", &exported).document;
    let icon = &reparsed.objects()[0];
    assert_eq!((icon.world_id, icon.interior_id), (4, 2));
    assert!((icon.stream_distance - 175.0).abs() < 0.05);

    // Omitted streamdistance on CreateDynamic3DTextLabel must default to STREAMER_3D_TEXT_LABEL_SD (200.0), not draw_distance (15.0)
    let lbl_src = "CreateDynamic3DTextLabel(\"Short\", 0xFFFF00FF, 1.0, 2.0, 3.0, 15.0);\n";
    let lbl_doc = parse_pawn("lbl_only", lbl_src).document;
    let lbl = &lbl_doc.objects()[0];
    assert!((lbl.draw_distance - 15.0).abs() < 0.05);
    assert!((lbl.stream_distance - 200.0).abs() < 0.05);

    // Omitted streamdistance on CreateDynamicPickup must default to STREAMER_PICKUP_SD (200.0) and roundtrip cleanly
    let pickup_src = "CreateDynamicPickup(1240, 2, 10.0, 20.0, 15.0);\n";
    let pickup_doc = parse_pawn("pickup_only", pickup_src).document;
    assert_eq!(pickup_doc.format(), PawnFormat::Streamer);
    let pickup = &pickup_doc.objects()[0];
    assert!((pickup.stream_distance - 200.0).abs() < 0.05);
    let pickup_out = export_pawn(&pickup_doc);
    assert!(
        pickup_out.contains("CreateDynamicPickup(1240, 2, 10.000000, 20.000000, 15.000000, -1, -1, -1, 200.00);"),
        "omitted CreateDynamicPickup streamdistance must roundtrip as 200.00:\n{pickup_out}"
    );
}
