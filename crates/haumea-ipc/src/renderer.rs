use crate::bitmap_font::{argb_to_rgba, render_text_rgba};
use crate::state::{CameraState, EngineState, EnvironmentState};
use bytemuck::{Pod, Zeroable};
use haumea_core::game::{GameMount, is_world_instance_removed};
use haumea_core::math::{Basis3, RwQuat, Vec3, ipl_quat_to_world_quat, rotation_degrees_to_basis, rw_quat_to_basis};
use haumea_core::rw::{DecodedTexture, DffGeometry, DffModel};
use haumea_core::scene::{ElementKind, MaterialOverride, PlacedObject};
use std::collections::HashMap;
use std::sync::{Arc, Mutex, OnceLock};
use wgpu::util::DeviceExt;

const WGSL_SHADER: &str = r#"
struct Uniforms {
    view_proj: mat4x4<f32>,
    camera_pos: vec4<f32>,
    sun_dir: vec4<f32>,
    sky_zenith: vec4<f32>,
    sky_horizon: vec4<f32>,
    fog_color: vec4<f32>,
    params: vec4<f32>, // x = fog_start, y = fog_end, z = ambient, w = sun_strength
};

@group(0) @binding(0) var<uniform> u: Uniforms;
@group(1) @binding(0) var t_diffuse: texture_2d<f32>;
@group(1) @binding(1) var s_diffuse: sampler;

struct SkyOut {
    @builtin(position) pos: vec4<f32>,
    @location(0) uv: vec2<f32>,
};

@vertex
fn vs_sky(@builtin(vertex_index) idx: u32) -> SkyOut {
    var pos = array<vec2<f32>, 3>(
        vec2<f32>(-1.0, -1.0),
        vec2<f32>(3.0, -1.0),
        vec2<f32>(-1.0, 3.0),
    );
    let p = pos[idx];
    var out: SkyOut;
    out.pos = vec4<f32>(p, 0.9999, 1.0);
    out.uv = vec2<f32>(p.x * 0.5 + 0.5, 0.5 - p.y * 0.5);
    return out;
}

@fragment
fn fs_sky(in: SkyOut) -> @location(0) vec4<f32> {
    let t = clamp(in.uv.y, 0.0, 1.0);
    if (t < 0.58) {
        let k = smoothstep(0.0, 0.58, t);
        let c = mix(u.sky_zenith.rgb, u.sky_horizon.rgb, k);
        return vec4<f32>(c, 1.0);
    } else {
        let k = smoothstep(0.58, 1.0, t);
        let ground = u.fog_color.rgb * 0.55;
        let c = mix(u.sky_horizon.rgb * 0.85, ground, k);
        return vec4<f32>(c, 1.0);
    }
}

struct VertexIn {
    @location(0) position: vec3<f32>,
    @location(1) normal: vec3<f32>,
    @location(2) uv: vec2<f32>,
    @location(3) color: vec4<f32>,
    @location(4) flags: f32, // 0.0 = lit, 1.0 = unlit
};

struct VertexOut {
    @builtin(position) clip_pos: vec4<f32>,
    @location(0) world_pos: vec3<f32>,
    @location(1) normal: vec3<f32>,
    @location(2) uv: vec2<f32>,
    @location(3) color: vec4<f32>,
    @location(4) unlit: f32,
};

@vertex
fn vs_main(v: VertexIn) -> VertexOut {
    var out: VertexOut;
    out.clip_pos = u.view_proj * vec4<f32>(v.position, 1.0);
    out.world_pos = v.position;
    out.normal = v.normal;
    out.uv = v.uv;
    out.color = v.color;
    out.unlit = v.flags;
    return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
    let tex = textureSample(t_diffuse, s_diffuse, in.uv);
    let alpha = tex.a * in.color.a;
    if (alpha < 0.14) {
        discard;
    }
    var rgb = tex.rgb * in.color.rgb;
    if (in.unlit < 0.5) {
        let n = normalize(in.normal);
        let ndl = max(dot(n, normalize(u.sun_dir.xyz)), 0.0);
        let back_fill = max(-dot(n, normalize(u.sun_dir.xyz)), 0.0) * 0.18;
        let hemi = mix(0.84, 1.06, n.z * 0.5 + 0.5);
        let light = clamp(u.params.z * hemi + (ndl + back_fill) * u.params.w, 0.22, 1.38);
        rgb = rgb * light;
        let dist = distance(in.world_pos, u.camera_pos.xyz);
        let fog = clamp((dist - u.params.x) / max(u.params.y - u.params.x, 1.0), 0.0, 0.65);
        rgb = mix(rgb, u.fog_color.rgb, fog);
    }
    return vec4<f32>(clamp(rgb, vec3<f32>(0.0), vec3<f32>(1.0)), alpha);
}
"#;

#[repr(C)]
#[derive(Copy, Clone, Pod, Zeroable)]
struct GpuVertex {
    position: [f32; 3],
    normal: [f32; 3],
    uv: [f32; 2],
    color: [f32; 4],
    flags: f32,
}

#[repr(C)]
#[derive(Copy, Clone, Pod, Zeroable)]
struct Uniforms {
    view_proj: [[f32; 4]; 4],
    camera_pos: [f32; 4],
    sun_dir: [f32; 4],
    sky_zenith: [f32; 4],
    sky_horizon: [f32; 4],
    fog_color: [f32; 4],
    params: [f32; 4],
}

#[derive(Clone, Hash, PartialEq, Eq)]
enum TextureKey {
    White,
    Game { txd: String, name: String },
    Inline(u64),
}

struct DrawBatch {
    tex_key: TextureKey,
    translucent: bool,
    vertices: Vec<GpuVertex>,
}

struct SceneGeometryPack {
    batches: Vec<DrawBatch>,
    inline_textures: HashMap<u64, Arc<DecodedTexture>>,
}

struct AssetCache {
    mount_epoch: u64,
    models: HashMap<i32, Option<Arc<DffModel>>>,
    textures: HashMap<(String, String), Option<Arc<DecodedTexture>>>,
}

impl AssetCache {
    fn new() -> Self {
        Self {
            mount_epoch: 0,
            models: HashMap::new(),
            textures: HashMap::new(),
        }
    }

    fn sync_game(&mut self, game: &GameMount) {
        let epoch = game.mount_epoch();
        if self.mount_epoch != epoch {
            self.mount_epoch = epoch;
            self.models.clear();
            self.textures.clear();
        }
    }

    fn get_model(&mut self, game: &GameMount, model_id: i32) -> Option<Arc<DffModel>> {
        if let Some(entry) = self.models.get(&model_id) {
            return entry.clone();
        }
        let loaded = game.load_model_mesh(model_id).ok().flatten().map(Arc::new);
        if self.models.len() > 1500 {
            self.models.clear();
        }
        self.models.insert(model_id, loaded.clone());
        loaded
    }

    fn get_texture(
        &mut self,
        game: &GameMount,
        txd: &str,
        tex_name: &str,
    ) -> Option<Arc<DecodedTexture>> {
        let k = (txd.to_ascii_lowercase(), tex_name.to_ascii_lowercase());
        if let Some(entry) = self.textures.get(&k) {
            return entry.clone();
        }
        let loaded = game.load_texture(txd, tex_name).ok().flatten().map(Arc::new);
        if self.textures.len() > 2500 {
            self.textures.clear();
        }
        self.textures.insert(k, loaded.clone());
        loaded
    }
}

struct GpuContext {
    device: wgpu::Device,
    queue: wgpu::Queue,
    sky_pipeline: wgpu::RenderPipeline,
    opaque_pipeline: wgpu::RenderPipeline,
    translucent_pipeline: wgpu::RenderPipeline,
    uniform_bgl: wgpu::BindGroupLayout,
    texture_bgl: wgpu::BindGroupLayout,
    sampler: wgpu::Sampler,
    white_bg: wgpu::BindGroup,
    tex_bgs: HashMap<(String, String), wgpu::BindGroup>,
    tex_mount_epoch: u64,
}

impl GpuContext {
    fn try_new() -> Option<Self> {
        let instance = wgpu::Instance::new(&wgpu::InstanceDescriptor {
            backends: wgpu::Backends::PRIMARY | wgpu::Backends::GL,
            ..Default::default()
        });
        let adapter = pollster::block_on(instance.request_adapter(&wgpu::RequestAdapterOptions {
            power_preference: wgpu::PowerPreference::HighPerformance,
            compatible_surface: None,
            force_fallback_adapter: false,
        }))?;
        let (device, queue) = pollster::block_on(adapter.request_device(
            &wgpu::DeviceDescriptor {
                label: Some("haumea-offscreen-device"),
                required_features: wgpu::Features::empty(),
                required_limits: wgpu::Limits::downlevel_webgl2_defaults()
                    .using_resolution(adapter.limits()),
                memory_hints: wgpu::MemoryHints::Performance,
            },
            None,
        ))
        .ok()?;

        let shader = device.create_shader_module(wgpu::ShaderModuleDescriptor {
            label: Some("haumea-preview-wgsl"),
            source: wgpu::ShaderSource::Wgsl(WGSL_SHADER.into()),
        });

        let uniform_bgl = device.create_bind_group_layout(&wgpu::BindGroupLayoutDescriptor {
            label: Some("uniform-bgl"),
            entries: &[wgpu::BindGroupLayoutEntry {
                binding: 0,
                visibility: wgpu::ShaderStages::VERTEX_FRAGMENT,
                ty: wgpu::BindingType::Buffer {
                    ty: wgpu::BufferBindingType::Uniform,
                    has_dynamic_offset: false,
                    min_binding_size: None,
                },
                count: None,
            }],
        });

        let texture_bgl = device.create_bind_group_layout(&wgpu::BindGroupLayoutDescriptor {
            label: Some("texture-bgl"),
            entries: &[
                wgpu::BindGroupLayoutEntry {
                    binding: 0,
                    visibility: wgpu::ShaderStages::FRAGMENT,
                    ty: wgpu::BindingType::Texture {
                        sample_type: wgpu::TextureSampleType::Float { filterable: true },
                        view_dimension: wgpu::TextureViewDimension::D2,
                        multisampled: false,
                    },
                    count: None,
                },
                wgpu::BindGroupLayoutEntry {
                    binding: 1,
                    visibility: wgpu::ShaderStages::FRAGMENT,
                    ty: wgpu::BindingType::Sampler(wgpu::SamplerBindingType::Filtering),
                    count: None,
                },
            ],
        });

        let sky_layout = device.create_pipeline_layout(&wgpu::PipelineLayoutDescriptor {
            label: Some("sky-layout"),
            bind_group_layouts: &[&uniform_bgl],
            push_constant_ranges: &[],
        });

        let color_format = wgpu::TextureFormat::Rgba8Unorm;
        let depth_format = wgpu::TextureFormat::Depth32Float;

        let sky_pipeline = device.create_render_pipeline(&wgpu::RenderPipelineDescriptor {
            label: Some("sky-pipeline"),
            layout: Some(&sky_layout),
            vertex: wgpu::VertexState {
                module: &shader,
                entry_point: Some("vs_sky"),
                buffers: &[],
                compilation_options: Default::default(),
            },
            fragment: Some(wgpu::FragmentState {
                module: &shader,
                entry_point: Some("fs_sky"),
                targets: &[Some(wgpu::ColorTargetState {
                    format: color_format,
                    blend: None,
                    write_mask: wgpu::ColorWrites::ALL,
                })],
                compilation_options: Default::default(),
            }),
            primitive: wgpu::PrimitiveState::default(),
            depth_stencil: Some(wgpu::DepthStencilState {
                format: depth_format,
                depth_write_enabled: false,
                depth_compare: wgpu::CompareFunction::Always,
                stencil: wgpu::StencilState::default(),
                bias: wgpu::DepthBiasState::default(),
            }),
            multisample: wgpu::MultisampleState::default(),
            multiview: None,
            cache: None,
        });

        let scene_layout = device.create_pipeline_layout(&wgpu::PipelineLayoutDescriptor {
            label: Some("scene-layout"),
            bind_group_layouts: &[&uniform_bgl, &texture_bgl],
            push_constant_ranges: &[],
        });

        let vertex_layout = wgpu::VertexBufferLayout {
            array_stride: std::mem::size_of::<GpuVertex>() as wgpu::BufferAddress,
            step_mode: wgpu::VertexStepMode::Vertex,
            attributes: &[
                wgpu::VertexAttribute {
                    offset: 0,
                    shader_location: 0,
                    format: wgpu::VertexFormat::Float32x3,
                },
                wgpu::VertexAttribute {
                    offset: 12,
                    shader_location: 1,
                    format: wgpu::VertexFormat::Float32x3,
                },
                wgpu::VertexAttribute {
                    offset: 24,
                    shader_location: 2,
                    format: wgpu::VertexFormat::Float32x2,
                },
                wgpu::VertexAttribute {
                    offset: 32,
                    shader_location: 3,
                    format: wgpu::VertexFormat::Float32x4,
                },
                wgpu::VertexAttribute {
                    offset: 48,
                    shader_location: 4,
                    format: wgpu::VertexFormat::Float32,
                },
            ],
        };

        let make_scene_pipeline = |label: &str, depth_write: bool| {
            device.create_render_pipeline(&wgpu::RenderPipelineDescriptor {
                label: Some(label),
                layout: Some(&scene_layout),
                vertex: wgpu::VertexState {
                    module: &shader,
                    entry_point: Some("vs_main"),
                    buffers: std::slice::from_ref(&vertex_layout),
                    compilation_options: Default::default(),
                },
                fragment: Some(wgpu::FragmentState {
                    module: &shader,
                    entry_point: Some("fs_main"),
                    targets: &[Some(wgpu::ColorTargetState {
                        format: color_format,
                        blend: Some(wgpu::BlendState::ALPHA_BLENDING),
                        write_mask: wgpu::ColorWrites::ALL,
                    })],
                    compilation_options: Default::default(),
                }),
                primitive: wgpu::PrimitiveState {
                    topology: wgpu::PrimitiveTopology::TriangleList,
                    cull_mode: None,
                    ..Default::default()
                },
                depth_stencil: Some(wgpu::DepthStencilState {
                    format: depth_format,
                    depth_write_enabled: depth_write,
                    depth_compare: wgpu::CompareFunction::LessEqual,
                    stencil: wgpu::StencilState::default(),
                    bias: wgpu::DepthBiasState::default(),
                }),
                multisample: wgpu::MultisampleState::default(),
                multiview: None,
                cache: None,
            })
        };

        let opaque_pipeline = make_scene_pipeline("opaque-pipeline", true);
        let translucent_pipeline = make_scene_pipeline("translucent-pipeline", false);

        let sampler = device.create_sampler(&wgpu::SamplerDescriptor {
            label: Some("linear-repeat"),
            address_mode_u: wgpu::AddressMode::Repeat,
            address_mode_v: wgpu::AddressMode::Repeat,
            address_mode_w: wgpu::AddressMode::Repeat,
            mag_filter: wgpu::FilterMode::Linear,
            min_filter: wgpu::FilterMode::Linear,
            mipmap_filter: wgpu::FilterMode::Nearest,
            ..Default::default()
        });

        let white_bg = upload_rgba_bind_group(
            &device,
            &queue,
            &texture_bgl,
            &sampler,
            1,
            1,
            &[255, 255, 255, 255],
        );

        Some(Self {
            device,
            queue,
            sky_pipeline,
            opaque_pipeline,
            translucent_pipeline,
            uniform_bgl,
            texture_bgl,
            sampler,
            white_bg,
            tex_bgs: HashMap::new(),
            tex_mount_epoch: 0,
        })
    }

    fn get_or_upload_game_tex(
        &mut self,
        game: &GameMount,
        cache: &mut AssetCache,
        txd: &str,
        name: &str,
    ) -> Option<&wgpu::BindGroup> {
        let epoch = game.mount_epoch();
        if self.tex_mount_epoch != epoch {
            self.tex_mount_epoch = epoch;
            self.tex_bgs.clear();
        }
        let key = (txd.to_ascii_lowercase(), name.to_ascii_lowercase());
        if !self.tex_bgs.contains_key(&key) {
            let tex = cache.get_texture(game, txd, name)?;
            if tex.width == 0 || tex.height == 0 {
                return None;
            }
            let bg = upload_rgba_bind_group(
                &self.device,
                &self.queue,
                &self.texture_bgl,
                &self.sampler,
                tex.width,
                tex.height,
                &tex.rgba,
            );
            self.tex_bgs.insert(key.clone(), bg);
        }
        self.tex_bgs.get(&key)
    }

    fn render(
        &mut self,
        width: u32,
        height: u32,
        uniforms: &Uniforms,
        pack: &SceneGeometryPack,
        game: Option<&GameMount>,
        cache: &mut AssetCache,
    ) -> Vec<u8> {
        let color_tex = self.device.create_texture(&wgpu::TextureDescriptor {
            label: Some("offscreen-color"),
            size: wgpu::Extent3d {
                width,
                height,
                depth_or_array_layers: 1,
            },
            mip_level_count: 1,
            sample_count: 1,
            dimension: wgpu::TextureDimension::D2,
            format: wgpu::TextureFormat::Rgba8Unorm,
            usage: wgpu::TextureUsages::RENDER_ATTACHMENT | wgpu::TextureUsages::COPY_SRC,
            view_formats: &[],
        });
        let color_view = color_tex.create_view(&wgpu::TextureViewDescriptor::default());

        let depth_tex = self.device.create_texture(&wgpu::TextureDescriptor {
            label: Some("offscreen-depth"),
            size: wgpu::Extent3d {
                width,
                height,
                depth_or_array_layers: 1,
            },
            mip_level_count: 1,
            sample_count: 1,
            dimension: wgpu::TextureDimension::D2,
            format: wgpu::TextureFormat::Depth32Float,
            usage: wgpu::TextureUsages::RENDER_ATTACHMENT,
            view_formats: &[],
        });
        let depth_view = depth_tex.create_view(&wgpu::TextureViewDescriptor::default());

        let uniform_buf = self
            .device
            .create_buffer_init(&wgpu::util::BufferInitDescriptor {
                label: Some("uniform-buf"),
                contents: bytemuck::bytes_of(uniforms),
                usage: wgpu::BufferUsages::UNIFORM,
            });
        let uniform_bg = self.device.create_bind_group(&wgpu::BindGroupDescriptor {
            label: Some("uniform-bg"),
            layout: &self.uniform_bgl,
            entries: &[wgpu::BindGroupEntry {
                binding: 0,
                resource: uniform_buf.as_entire_binding(),
            }],
        });

        // Pre-upload inline textures (MaterialText, 3D Text Labels) & vertex buffers
        let mut inline_bgs: HashMap<u64, wgpu::BindGroup> = HashMap::new();
        for (&id, tex) in &pack.inline_textures {
            let bg = upload_rgba_bind_group(
                &self.device,
                &self.queue,
                &self.texture_bgl,
                &self.sampler,
                tex.width,
                tex.height,
                &tex.rgba,
            );
            inline_bgs.insert(id, bg);
        }

        // Evict stale texture cache only between frames (never mid-frame)
        if self.tex_bgs.len() > 1200 {
            self.tex_bgs.clear();
        }
        // Warm game textures into self.tex_bgs before creating the render pass borrow
        if let Some(g) = game {
            for batch in &pack.batches {
                if let TextureKey::Game { ref txd, ref name } = batch.tex_key {
                    let _ = self.get_or_upload_game_tex(g, cache, txd, name);
                }
            }
        }

        let gpu_batches: Vec<(wgpu::Buffer, u32, TextureKey, bool)> = pack
            .batches
            .iter()
            .filter(|b| !b.vertices.is_empty())
            .map(|b| {
                let vbuf = self
                    .device
                    .create_buffer_init(&wgpu::util::BufferInitDescriptor {
                        label: Some("batch-vb"),
                        contents: bytemuck::cast_slice(&b.vertices),
                        usage: wgpu::BufferUsages::VERTEX,
                    });
                (vbuf, b.vertices.len() as u32, b.tex_key.clone(), b.translucent)
            })
            .collect();

        let mut encoder = self
            .device
            .create_command_encoder(&wgpu::CommandEncoderDescriptor {
                label: Some("offscreen-encoder"),
            });

        {
            let mut rpass = encoder.begin_render_pass(&wgpu::RenderPassDescriptor {
                label: Some("scene-pass"),
                color_attachments: &[Some(wgpu::RenderPassColorAttachment {
                    view: &color_view,
                    resolve_target: None,
                    ops: wgpu::Operations {
                        load: wgpu::LoadOp::Clear(wgpu::Color {
                            r: uniforms.sky_horizon[0] as f64,
                            g: uniforms.sky_horizon[1] as f64,
                            b: uniforms.sky_horizon[2] as f64,
                            a: 1.0,
                        }),
                        store: wgpu::StoreOp::Store,
                    },
                })],
                depth_stencil_attachment: Some(wgpu::RenderPassDepthStencilAttachment {
                    view: &depth_view,
                    depth_ops: Some(wgpu::Operations {
                        load: wgpu::LoadOp::Clear(1.0),
                        store: wgpu::StoreOp::Discard,
                    }),
                    stencil_ops: None,
                }),
                timestamp_writes: None,
                occlusion_query_set: None,
            });

            // 1. Sky backdrop
            rpass.set_pipeline(&self.sky_pipeline);
            rpass.set_bind_group(0, &uniform_bg, &[]);
            rpass.draw(0..3, 0..1);

            // 2. Opaque & alpha-tested geometry, then 3. Translucent elements
            for (pipeline, want_translucent) in [
                (&self.opaque_pipeline, false),
                (&self.translucent_pipeline, true),
            ] {
                rpass.set_pipeline(pipeline);
                rpass.set_bind_group(0, &uniform_bg, &[]);
                for (vbuf, count, key, translucent) in &gpu_batches {
                    if *translucent != want_translucent {
                        continue;
                    }
                    let bg = match key {
                        TextureKey::White => &self.white_bg,
                        TextureKey::Game { txd, name } => self
                            .tex_bgs
                            .get(&(txd.to_ascii_lowercase(), name.to_ascii_lowercase()))
                            .unwrap_or(&self.white_bg),
                        TextureKey::Inline(id) => inline_bgs.get(id).unwrap_or(&self.white_bg),
                    };
                    rpass.set_bind_group(1, bg, &[]);
                    rpass.set_vertex_buffer(0, vbuf.slice(..));
                    rpass.draw(0..*count, 0..1);
                }
            }
        }

        let unpadded_bpr = width * 4;
        let align = wgpu::COPY_BYTES_PER_ROW_ALIGNMENT;
        let padded_bpr = unpadded_bpr.div_ceil(align) * align;
        let readback_buf = self.device.create_buffer(&wgpu::BufferDescriptor {
            label: Some("readback-buf"),
            size: (padded_bpr as u64) * (height as u64),
            usage: wgpu::BufferUsages::COPY_DST | wgpu::BufferUsages::MAP_READ,
            mapped_at_creation: false,
        });

        encoder.copy_texture_to_buffer(
            wgpu::TexelCopyTextureInfo {
                texture: &color_tex,
                mip_level: 0,
                origin: wgpu::Origin3d::ZERO,
                aspect: wgpu::TextureAspect::All,
            },
            wgpu::TexelCopyBufferInfo {
                buffer: &readback_buf,
                layout: wgpu::TexelCopyBufferLayout {
                    offset: 0,
                    bytes_per_row: Some(padded_bpr),
                    rows_per_image: Some(height),
                },
            },
            wgpu::Extent3d {
                width,
                height,
                depth_or_array_layers: 1,
            },
        );

        self.queue.submit(Some(encoder.finish()));

        let slice = readback_buf.slice(..);
        let (tx, rx) = std::sync::mpsc::channel();
        slice.map_async(wgpu::MapMode::Read, move |res| {
            let _ = tx.send(res);
        });
        self.device.poll(wgpu::Maintain::Wait);
        let mapped_ok = rx.recv().ok().and_then(|r| r.ok()).is_some();
        if !mapped_ok {
            return vec![0u8; (width * height * 4) as usize];
        }

        let data = slice.get_mapped_range();
        let mut out = vec![0u8; (unpadded_bpr * height) as usize];
        for y in 0..height as usize {
            let src_start = y * padded_bpr as usize;
            let dst_start = y * unpadded_bpr as usize;
            out[dst_start..dst_start + unpadded_bpr as usize]
                .copy_from_slice(&data[src_start..src_start + unpadded_bpr as usize]);
        }
        drop(data);
        readback_buf.unmap();
        out
    }
}

fn upload_rgba_bind_group(
    device: &wgpu::Device,
    queue: &wgpu::Queue,
    layout: &wgpu::BindGroupLayout,
    sampler: &wgpu::Sampler,
    width: u32,
    height: u32,
    rgba: &[u8],
) -> wgpu::BindGroup {
    let tex = device.create_texture(&wgpu::TextureDescriptor {
        label: Some("cached-txd"),
        size: wgpu::Extent3d {
            width,
            height,
            depth_or_array_layers: 1,
        },
        mip_level_count: 1,
        sample_count: 1,
        dimension: wgpu::TextureDimension::D2,
        format: wgpu::TextureFormat::Rgba8Unorm,
        usage: wgpu::TextureUsages::TEXTURE_BINDING | wgpu::TextureUsages::COPY_DST,
        view_formats: &[],
    });
    queue.write_texture(
        wgpu::TexelCopyTextureInfo {
            texture: &tex,
            mip_level: 0,
            origin: wgpu::Origin3d::ZERO,
            aspect: wgpu::TextureAspect::All,
        },
        rgba,
        wgpu::TexelCopyBufferLayout {
            offset: 0,
            bytes_per_row: Some(width * 4),
            rows_per_image: Some(height),
        },
        wgpu::Extent3d {
            width,
            height,
            depth_or_array_layers: 1,
        },
    );
    let view = tex.create_view(&wgpu::TextureViewDescriptor::default());
    device.create_bind_group(&wgpu::BindGroupDescriptor {
        label: Some("txd-bg"),
        layout,
        entries: &[
            wgpu::BindGroupEntry {
                binding: 0,
                resource: wgpu::BindingResource::TextureView(&view),
            },
            wgpu::BindGroupEntry {
                binding: 1,
                resource: wgpu::BindingResource::Sampler(sampler),
            },
        ],
    })
}

struct RendererSingleton {
    gpu: Option<GpuContext>,
    cache: AssetCache,
}

fn global_renderer() -> &'static Mutex<RendererSingleton> {
    static INSTANCE: OnceLock<Mutex<RendererSingleton>> = OnceLock::new();
    INSTANCE.get_or_init(|| {
        Mutex::new(RendererSingleton {
            gpu: GpuContext::try_new(),
            cache: AssetCache::new(),
        })
    })
}

/// Returns true if the hardware `wgpu` GPU offscreen backend initialized on this machine.
pub fn is_gpu_renderer_active() -> bool {
    global_renderer()
        .lock()
        .map(|g| g.gpu.is_some())
        .unwrap_or(false)
}

/// Immutable snapshot of scene render inputs so callers (like Tauri commands) can drop
/// `Mutex<EngineState>` before invoking GPU or software rendering.
#[derive(Clone)]
pub struct RenderSnapshot {
    pub game: Option<Arc<GameMount>>,
    pub objects: Vec<PlacedObject>,
    pub removals: Vec<haumea_core::scene::RemovedBuilding>,
    pub environment: EnvironmentState,
    pub view: crate::state::ViewSettings,
}

impl RenderSnapshot {
    pub fn from_state(state: &EngineState) -> Self {
        Self {
            game: state.game.clone(),
            objects: state.document.objects().to_vec(),
            removals: state.document.removals().to_vec(),
            environment: state.environment.clone(),
            view: state.view.clone(),
        }
    }
}

/// Renders the live GTA SA world + placed objects/vehicles/actors/NPCs/3D labels/markers using
/// real RenderWare DFF meshes & TXD textures via hardware `wgpu` (with textured software fallback).
pub fn render_scene_rgba(
    state: &EngineState,
    cam: &CameraState,
    width: u32,
    height: u32,
    show_collision: bool,
) -> Vec<u8> {
    let snap = RenderSnapshot::from_state(state);
    render_snapshot_rgba(&snap, cam, width, height, show_collision)
}

/// Renders a previously captured `RenderSnapshot` without holding `Mutex<EngineState>`.
pub fn render_snapshot_rgba(
    snap: &RenderSnapshot,
    cam: &CameraState,
    width: u32,
    height: u32,
    show_collision: bool,
) -> Vec<u8> {
    let w = width.clamp(64, 1920);
    let h = height.clamp(64, 1080);

    let Ok(mut guard) = global_renderer().lock() else {
        return vec![0u8; (w * h * 4) as usize];
    };
    if let Some(ref game) = snap.game {
        guard.cache.sync_game(game);
    }

    let pack = build_scene_geometry(snap, cam, show_collision, &mut guard.cache);
    let uniforms = build_uniforms(cam, &snap.environment, w, h, false);

    let RendererSingleton { gpu, cache } = &mut *guard;
    if let Some(gpu_ctx) = gpu.as_mut() {
        gpu_ctx.render(w, h, &uniforms, &pack, snap.game.as_deref(), cache)
    } else {
        render_software_textured(w, h, &uniforms, &pack, snap.game.as_deref(), cache)
    }
}

/// Renders a single GTA SA / SA-MP / custom 0.3.DL model centered in a studio turntable frame
/// with real DFF geometry & TXD textures.
pub fn render_asset_preview_rgba(
    game: Option<&GameMount>,
    model_id: i32,
    angle_rad: f64,
    size: u32,
) -> Vec<u8> {
    let s = size.clamp(64, 1024);
    let Ok(mut guard) = global_renderer().lock() else {
        return vec![0u8; (s * s * 4) as usize];
    };
    if let Some(g) = game {
        guard.cache.sync_game(g);
    }

    let mut batches_map: HashMap<(TextureKey, bool), Vec<GpuVertex>> = HashMap::new();
    let mut min_b = [f32::INFINITY; 3];
    let mut max_b = [f32::NEG_INFINITY; 3];
    let mut has_geom = false;

    if let Some(g) = game
        && let Some(dff) = guard.cache.get_model(g, model_id)
    {
        let geoms = dff.posed_geometries(None, 0.0, true);
        let txd_name = g
            .get_model(model_id)
            .map(|m| m.txd_name.as_str())
            .unwrap_or("");
        let identity = Basis3 {
            right: Vec3::new(1.0, 0.0, 0.0),
            up: Vec3::new(0.0, 1.0, 0.0),
            at: Vec3::new(0.0, 0.0, 1.0),
        };
        for geom in &geoms {
            for p in &geom.positions {
                has_geom = true;
                for axis in 0..3 {
                    min_b[axis] = min_b[axis].min(p[axis]);
                    max_b[axis] = max_b[axis].max(p[axis]);
                }
            }
        }
        append_dff_geometries(
            &mut batches_map,
            &geoms,
            txd_name,
            Vec3::new(0.0, 0.0, 0.0),
            identity,
            &[],
            None,
            &mut HashMap::new(),
            &mut 1u64,
            g,
        );
    }

    if !has_geom {
        // Clean neutral studio box fallback when model DFF does not exist in mounted archives
        min_b = [-0.6, -0.6, -0.6];
        max_b = [0.6, 0.6, 0.6];
        let identity = Basis3 {
            right: Vec3::new(1.0, 0.0, 0.0),
            up: Vec3::new(0.0, 1.0, 0.0),
            at: Vec3::new(0.0, 0.0, 1.0),
        };
        append_box(
            &mut batches_map,
            Vec3::new(0.0, 0.0, 0.0),
            identity,
            min_b,
            max_b,
            [0.45, 0.72, 0.96, 1.0],
            false,
            false,
        );
    }

    let center = [
        (min_b[0] + max_b[0]) * 0.5,
        (min_b[1] + max_b[1]) * 0.5,
        (min_b[2] + max_b[2]) * 0.5,
    ];
    let ext_x = (max_b[0] - min_b[0]).max(0.2);
    let ext_y = (max_b[1] - min_b[1]).max(0.2);
    let ext_z = (max_b[2] - min_b[2]).max(0.2);
    let radius = (ext_x * ext_x + ext_y * ext_y + ext_z * ext_z).sqrt() * 0.5;
    let dist = (radius * 2.45).max(1.2) as f64;

    // Subtle studio floor disc under the model
    let floor_r = (radius * 1.35).max(0.8);
    append_disc(
        &mut batches_map,
        [center[0], center[1], min_b[2] - 0.01],
        floor_r,
        28,
        [0.22, 0.25, 0.30, 1.0],
    );

    let elev = 0.36f64;
    let cam = CameraState {
        position: [
            center[0] as f64 + dist * elev.cos() * angle_rad.cos(),
            center[1] as f64 + dist * elev.cos() * angle_rad.sin(),
            center[2] as f64 + dist * elev.sin(),
        ],
        target: [center[0] as f64, center[1] as f64, center[2] as f64],
        up: [0.0, 0.0, 1.0],
        fov: 45.0,
        viewport: [s, s],
    };

    let pack = SceneGeometryPack {
        batches: batches_map
            .into_iter()
            .map(|((tex_key, translucent), vertices)| DrawBatch {
                tex_key,
                translucent,
                vertices,
            })
            .collect(),
        inline_textures: HashMap::new(),
    };

    let studio_env = EnvironmentState {
        hour: 13,
        minute: 0,
        ..Default::default()
    };
    let uniforms = build_uniforms(&cam, &studio_env, s, s, true);

    let RendererSingleton { gpu, cache } = &mut *guard;
    if let Some(gpu_ctx) = gpu.as_mut() {
        gpu_ctx.render(s, s, &uniforms, &pack, game, cache)
    } else {
        render_software_textured(s, s, &uniforms, &pack, game, cache)
    }
}

fn build_scene_geometry(
    snap: &RenderSnapshot,
    cam: &CameraState,
    show_collision: bool,
    cache: &mut AssetCache,
) -> SceneGeometryPack {
    let mut batches_map: HashMap<(TextureKey, bool), Vec<GpuVertex>> = HashMap::new();
    let mut inline_textures: HashMap<u64, Arc<DecodedTexture>> = HashMap::new();
    let mut next_inline_id = 1u64;

    let focus = cam.target;
    let cam_pos = cam.position;
    let (_, cam_right, cam_up) = cam.basis();
    let removals = &snap.removals;

    // 1. Nearby GTA SA world buildings & terrain (real DFF + TXD, skipping RemoveBuildingForPlayer)
    if let Some(ref game) = snap.game {
        let query_x = (focus[0] + cam_pos[0]) * 0.5;
        let query_y = (focus[1] + cam_pos[1]) * 0.5;
        let mut nearby: Vec<_> = game
            .world_instances_in_radius(query_x, query_y, 175.0)
            .into_iter()
            .filter(|(_, inst)| {
                (inst.interior == snap.view.interior || snap.view.all_interiors)
                    && !game.is_lod_instance(inst)
                    && !is_world_instance_removed(inst, removals)
            })
            .collect();
        nearby.sort_by(|(_, a), (_, b)| {
            let da = (a.position.x - cam_pos[0]).powi(2) + (a.position.y - cam_pos[1]).powi(2);
            let db = (b.position.x - cam_pos[0]).powi(2) + (b.position.y - cam_pos[1]).powi(2);
            da.total_cmp(&db)
        });

        let mut total_verts = 0usize;
        for (_, inst) in nearby.into_iter().take(280) {
            if total_verts > 260_000 {
                break;
            }
            let wq = ipl_quat_to_world_quat(inst.rotation);
            let basis = rw_quat_to_basis(RwQuat::new(-wq[0], -wq[1], -wq[2], wq[3]));
            let txd_name = game
                .get_model(inst.model_id)
                .map(|m| m.txd_name.as_str())
                .unwrap_or("");

            if let Some(dff) = cache.get_model(game, inst.model_id) {
                let geoms = dff.posed_geometries(None, 0.0, true);
                let added = append_dff_geometries(
                    &mut batches_map,
                    &geoms,
                    txd_name,
                    inst.position,
                    basis,
                    &[],
                    None,
                    &mut inline_textures,
                    &mut next_inline_id,
                    game,
                );
                total_verts += added;
            } else if let Some(col) = game.get_collision(inst.model_id) {
                append_col_mesh(
                    &mut batches_map,
                    col,
                    inst.position,
                    basis,
                    [0.58, 0.56, 0.52, 1.0],
                    false,
                    false,
                );
            }

            if show_collision && let Some(col) = game.get_collision(inst.model_id) {
                append_col_mesh(
                    &mut batches_map,
                    col,
                    inst.position,
                    basis,
                    [0.18, 0.92, 0.35, 0.28],
                    true,
                    true,
                );
            }
        }
    }

    // 2. Placed map elements (objects, vehicles, actors, NPCs, pickups, 3D labels, checkpoints, gangzones, map icons)
    for obj in &snap.objects {
        let basis = rotation_degrees_to_basis(obj.rotation);
        let pos = obj.position;

        match obj.kind {
            ElementKind::Label => {
                let text = obj
                    .extra
                    .get("text")
                    .map(String::as_str)
                    .or(obj.label.as_deref())
                    .unwrap_or("3D Text");
                let color_argb = obj
                    .extra
                    .get("color")
                    .and_then(|s| parse_samp_rgba_color(s))
                    .map(rgba_bytes_to_argb)
                    .unwrap_or(0xFF_FF_E8_66);
                let rast = render_text_rgba(text, 384, 128, color_argb, 0xB8_0F_17_2A, 1, true, true);
                let id = next_inline_id;
                next_inline_id += 1;
                inline_textures.insert(
                    id,
                    Arc::new(DecodedTexture {
                        name: format!("label_{id}"),
                        width: rast.width,
                        height: rast.height,
                        rgba: rast.rgba,
                    }),
                );
                append_billboard_quad(
                    &mut batches_map,
                    TextureKey::Inline(id),
                    [pos.x as f32, pos.y as f32, (pos.z + 0.35) as f32],
                    [cam_right[0] as f32, cam_right[1] as f32, cam_right[2] as f32],
                    [cam_up[0] as f32, cam_up[1] as f32, cam_up[2] as f32],
                    2.4,
                    0.8,
                );
                continue;
            }
            ElementKind::Checkpoint => {
                let radius = obj
                    .extra
                    .get("size")
                    .and_then(|s| s.parse::<f32>().ok())
                    .unwrap_or(2.0)
                    .clamp(0.4, 25.0);
                append_cylinder(
                    &mut batches_map,
                    [pos.x as f32, pos.y as f32, pos.z as f32],
                    radius,
                    2.6,
                    24,
                    [0.96, 0.22, 0.22, 0.42],
                );
                continue;
            }
            ElementKind::Gangzone => {
                let min_x = obj
                    .extra
                    .get("min_x")
                    .and_then(|s| s.parse::<f64>().ok())
                    .unwrap_or(pos.x - 10.0);
                let min_y = obj
                    .extra
                    .get("min_y")
                    .and_then(|s| s.parse::<f64>().ok())
                    .unwrap_or(pos.y - 10.0);
                let max_x = obj
                    .extra
                    .get("max_x")
                    .and_then(|s| s.parse::<f64>().ok())
                    .unwrap_or(pos.x + 10.0);
                let max_y = obj
                    .extra
                    .get("max_y")
                    .and_then(|s| s.parse::<f64>().ok())
                    .unwrap_or(pos.y + 10.0);
                let rgba = obj
                    .extra
                    .get("color")
                    .and_then(|s| parse_samp_rgba_color(s))
                    .unwrap_or([64, 200, 120, 110]);
                let color = [
                    rgba[0] as f32 / 255.0,
                    rgba[1] as f32 / 255.0,
                    rgba[2] as f32 / 255.0,
                    (rgba[3] as f32 / 255.0).clamp(0.22, 0.55),
                ];
                let identity = Basis3 {
                    right: Vec3::new(1.0, 0.0, 0.0),
                    up: Vec3::new(0.0, 1.0, 0.0),
                    at: Vec3::new(0.0, 0.0, 1.0),
                };
                append_box(
                    &mut batches_map,
                    Vec3::new((min_x + max_x) * 0.5, (min_y + max_y) * 0.5, pos.z),
                    identity,
                    [
                        ((min_x - max_x).abs() * -0.5) as f32,
                        ((min_y - max_y).abs() * -0.5) as f32,
                        -0.25,
                    ],
                    [
                        ((min_x - max_x).abs() * 0.5) as f32,
                        ((min_y - max_y).abs() * 0.5) as f32,
                        1.2,
                    ],
                    color,
                    true,
                    true,
                );
                continue;
            }
            ElementKind::Mapicon => {
                let rgba = obj
                    .extra
                    .get("color")
                    .and_then(|s| parse_samp_rgba_color(s))
                    .unwrap_or([250, 200, 40, 230]);
                let color = [
                    rgba[0] as f32 / 255.0,
                    rgba[1] as f32 / 255.0,
                    rgba[2] as f32 / 255.0,
                    (rgba[3] as f32 / 255.0).clamp(0.4, 0.95),
                ];
                append_box(
                    &mut batches_map,
                    pos,
                    basis,
                    [-0.4, -0.4, 0.0],
                    [0.4, 0.4, 1.1],
                    color,
                    true,
                    true,
                );
                continue;
            }
            _ => {}
        }

        // Mesh-backed elements: Object, Vehicle, Actor, Npc, Pickup
        let mut rendered_mesh = false;
        if let Some(ref game) = snap.game
            && let Some(dff) = cache.get_model(game, obj.model_id)
        {
            let anim_lib = obj.extra.get("anim_lib").map(String::as_str);
            let anim_name = obj.extra.get("anim_name").map(String::as_str);
            let anim_time = obj
                .extra
                .get("anim_time")
                .and_then(|s| s.parse::<f32>().ok())
                .unwrap_or(0.0);
            let anim = match (anim_lib, anim_name) {
                (Some(lib), Some(name)) if !lib.is_empty() && !name.is_empty() => {
                    game.load_animation(lib, name).ok().flatten()
                }
                _ => None,
            };
            let geoms = dff.posed_geometries(anim.as_ref(), anim_time, true);
            let txd_name = game
                .get_model(obj.model_id)
                .map(|m| m.txd_name.as_str())
                .unwrap_or("");
            let added = append_dff_geometries(
                &mut batches_map,
                &geoms,
                txd_name,
                pos,
                basis,
                &obj.materials,
                Some(obj),
                &mut inline_textures,
                &mut next_inline_id,
                game,
            );
            rendered_mesh = added > 0;
        }

        if !rendered_mesh {
            let (min, max, color) = fallback_box_for_element(obj, snap.game.as_deref());
            append_box(&mut batches_map, pos, basis, min, max, color, false, false);
        }

        if show_collision
            && let Some(ref game) = snap.game
            && let Some(col) = game.get_collision(obj.model_id)
        {
            append_col_mesh(
                &mut batches_map,
                col,
                pos,
                basis,
                [0.25, 0.85, 1.0, 0.35],
                true,
                true,
            );
        }
    }

    SceneGeometryPack {
        batches: batches_map
            .into_iter()
            .map(|((tex_key, translucent), vertices)| DrawBatch {
                tex_key,
                translucent,
                vertices,
            })
            .collect(),
        inline_textures,
    }
}

#[allow(clippy::too_many_arguments)]
fn append_dff_geometries(
    batches: &mut HashMap<(TextureKey, bool), Vec<GpuVertex>>,
    geoms: &[DffGeometry],
    default_txd: &str,
    pos: Vec3,
    basis: Basis3,
    overrides: &[MaterialOverride],
    placed_obj: Option<&PlacedObject>,
    inline_textures: &mut HashMap<u64, Arc<DecodedTexture>>,
    next_inline_id: &mut u64,
    game: &GameMount,
) -> usize {
    let mut added = 0usize;
    let mut global_mat_slot = 0usize;

    for geom in geoms {
        let local_mat_count = geom.materials.len().max(1);
        for sm in &geom.submeshes {
            let local_mat_idx = (sm.material_index as usize).min(local_mat_count - 1);
            let slot = global_mat_slot + local_mat_idx;
            let dff_mat = geom.materials.get(local_mat_idx);
            let ov = overrides.iter().find(|o| o.slot() as usize == slot);

            let mut tint = dff_mat
                .map(|m| {
                    [
                        m.color[0] as f32 / 255.0,
                        m.color[1] as f32 / 255.0,
                        m.color[2] as f32 / 255.0,
                        m.color[3] as f32 / 255.0,
                    ]
                })
                .unwrap_or([1.0, 1.0, 1.0, 1.0]);
            let mut use_vertex_colors = !geom.colors.is_empty();
            let mut unlit = 0.0f32;
            let mut translucent = tint[3] < 0.95;

            let tex_key = match ov {
                Some(MaterialOverride::Text {
                    text,
                    material_size,
                    bold,
                    font_color_argb,
                    back_color_argb,
                    alignment,
                    ..
                }) => {
                    let square = matches!(material_size, 10 | 30 | 50 | 70 | 90 | 110 | 130 | 140);
                    let rast = render_text_rgba(
                        text,
                        256,
                        if square { 256 } else { 128 },
                        *font_color_argb,
                        *back_color_argb,
                        *alignment,
                        *bold,
                        false,
                    );
                    let id = *next_inline_id;
                    *next_inline_id += 1;
                    inline_textures.insert(
                        id,
                        Arc::new(DecodedTexture {
                            name: format!("mattext_{id}"),
                            width: rast.width,
                            height: rast.height,
                            rgba: rast.rgba,
                        }),
                    );
                    tint = [1.0, 1.0, 1.0, 1.0];
                    use_vertex_colors = false;
                    unlit = 1.0;
                    translucent = ((*back_color_argb >> 24) & 0xFF) < 250;
                    TextureKey::Inline(id)
                }
                Some(MaterialOverride::Texture {
                    source_model,
                    txd_name,
                    texture_name,
                    color_argb,
                    ..
                }) => {
                    if *color_argb != 0 {
                        let c = argb_to_rgba(*color_argb);
                        tint = [
                            c[0] as f32 / 255.0,
                            c[1] as f32 / 255.0,
                            c[2] as f32 / 255.0,
                            if c[3] == 0 { 1.0 } else { c[3] as f32 / 255.0 },
                        ];
                        use_vertex_colors = false;
                    } else {
                        tint = [1.0, 1.0, 1.0, 1.0];
                    }
                    let clean_tex = texture_name.trim();
                    let clean_txd = txd_name.trim();
                    if !clean_tex.is_empty() && !clean_tex.eq_ignore_ascii_case("none") {
                        let resolved_txd = if !clean_txd.is_empty()
                            && !clean_txd.eq_ignore_ascii_case("none")
                        {
                            clean_txd.to_string()
                        } else if *source_model != -1 {
                            game.get_model(*source_model)
                                .map(|m| m.txd_name.clone())
                                .unwrap_or_else(|| default_txd.to_string())
                        } else {
                            default_txd.to_string()
                        };
                        TextureKey::Game {
                            txd: resolved_txd,
                            name: clean_tex.to_string(),
                        }
                    } else if let Some(orig_tex) = dff_mat.and_then(|m| m.texture_name.as_deref()) {
                        TextureKey::Game {
                            txd: default_txd.to_string(),
                            name: orig_tex.to_string(),
                        }
                    } else {
                        TextureKey::White
                    }
                }
                None => {
                    if let Some(orig_tex) = dff_mat.and_then(|m| m.texture_name.as_deref()) {
                        if !orig_tex.is_empty() {
                            // GTA SA uses bright material color (often white) multiplied with texture
                            tint[0] = tint[0].max(0.85);
                            tint[1] = tint[1].max(0.85);
                            tint[2] = tint[2].max(0.85);
                            TextureKey::Game {
                                txd: default_txd.to_string(),
                                name: orig_tex.to_string(),
                            }
                        } else {
                            TextureKey::White
                        }
                    } else {
                        TextureKey::White
                    }
                }
            };

            if placed_obj.is_some_and(|o| matches!(o.model_id, 19281..=19284 | 19295..=19298)) {
                unlit = 1.0;
            }

            let verts = batches.entry((tex_key, translucent)).or_default();
            for &[ia, ib, ic] in sm.indices.as_chunks::<3>().0 {
                let (a, b, c) = (ia as usize, ib as usize, ic as usize);
                if a >= geom.positions.len()
                    || b >= geom.positions.len()
                    || c >= geom.positions.len()
                {
                    continue;
                }
                let p0 = xform_point(pos, basis, geom.positions[a]);
                let p1 = xform_point(pos, basis, geom.positions[b]);
                let p2 = xform_point(pos, basis, geom.positions[c]);
                let face_n = compute_face_normal(p0, p1, p2);

                for (vi, wp) in [(a, p0), (b, p1), (c, p2)] {
                    let n = geom
                        .normals
                        .get(vi)
                        .map(|&ln| xform_dir(basis, ln))
                        .unwrap_or(face_n);
                    let uv = geom.uvs.get(vi).copied().unwrap_or([0.0, 0.0]);
                    let vc = if use_vertex_colors {
                        geom.colors.get(vi).copied().unwrap_or([255, 255, 255, 255])
                    } else {
                        [255, 255, 255, 255]
                    };
                    // Lift dark GTA night-prelit vertices slightly so daylight renders clearly
                    let vcol = [
                        (vc[0] as f32 / 255.0).max(0.32) * tint[0],
                        (vc[1] as f32 / 255.0).max(0.32) * tint[1],
                        (vc[2] as f32 / 255.0).max(0.32) * tint[2],
                        (vc[3] as f32 / 255.0) * tint[3],
                    ];
                    verts.push(GpuVertex {
                        position: wp,
                        normal: n,
                        uv,
                        color: vcol,
                        flags: unlit,
                    });
                    added += 1;
                }
            }
        }
        global_mat_slot += local_mat_count;
    }
    added
}

fn append_col_mesh(
    batches: &mut HashMap<(TextureKey, bool), Vec<GpuVertex>>,
    col: &haumea_core::col::ColModel,
    pos: Vec3,
    basis: Basis3,
    color: [f32; 4],
    translucent: bool,
    unlit: bool,
) {
    let flags = if unlit { 1.0 } else { 0.0 };
    let verts = batches.entry((TextureKey::White, translucent)).or_default();
    for &[ia, ib, ic] in &col.faces {
        if ia >= col.vertices.len() || ib >= col.vertices.len() || ic >= col.vertices.len() {
            continue;
        }
        let va = col.vertices[ia];
        let vb = col.vertices[ib];
        let vc = col.vertices[ic];
        let p0 = xform_point(pos, basis, [va.x as f32, va.y as f32, va.z as f32]);
        let p1 = xform_point(pos, basis, [vb.x as f32, vb.y as f32, vb.z as f32]);
        let p2 = xform_point(pos, basis, [vc.x as f32, vc.y as f32, vc.z as f32]);
        let n = compute_face_normal(p0, p1, p2);
        for p in [p0, p1, p2] {
            verts.push(GpuVertex {
                position: p,
                normal: n,
                uv: [0.0, 0.0],
                color,
                flags,
            });
        }
    }
    for b in &col.boxes {
        append_box(
            batches,
            pos,
            basis,
            [b.min.x as f32, b.min.y as f32, b.min.z as f32],
            [b.max.x as f32, b.max.y as f32, b.max.z as f32],
            color,
            translucent,
            unlit,
        );
    }
}

#[allow(clippy::too_many_arguments)]
fn append_box(
    batches: &mut HashMap<(TextureKey, bool), Vec<GpuVertex>>,
    pos: Vec3,
    basis: Basis3,
    min: [f32; 3],
    max: [f32; 3],
    color: [f32; 4],
    translucent: bool,
    unlit: bool,
) {
    let flags = if unlit { 1.0 } else { 0.0 };
    let c = [
        xform_point(pos, basis, [min[0], min[1], min[2]]),
        xform_point(pos, basis, [max[0], min[1], min[2]]),
        xform_point(pos, basis, [max[0], max[1], min[2]]),
        xform_point(pos, basis, [min[0], max[1], min[2]]),
        xform_point(pos, basis, [min[0], min[1], max[2]]),
        xform_point(pos, basis, [max[0], min[1], max[2]]),
        xform_point(pos, basis, [max[0], max[1], max[2]]),
        xform_point(pos, basis, [min[0], max[1], max[2]]),
    ];
    let faces = [
        (0, 2, 1),
        (0, 3, 2),
        (4, 5, 6),
        (4, 6, 7),
        (0, 1, 5),
        (0, 5, 4),
        (2, 3, 7),
        (2, 7, 6),
        (1, 2, 6),
        (1, 6, 5),
        (3, 0, 4),
        (3, 4, 7),
    ];
    let verts = batches.entry((TextureKey::White, translucent)).or_default();
    for (a, b, d) in faces {
        let n = compute_face_normal(c[a], c[b], c[d]);
        for p in [c[a], c[b], c[d]] {
            verts.push(GpuVertex {
                position: p,
                normal: n,
                uv: [0.0, 0.0],
                color,
                flags,
            });
        }
    }
}

fn append_billboard_quad(
    batches: &mut HashMap<(TextureKey, bool), Vec<GpuVertex>>,
    tex_key: TextureKey,
    center: [f32; 3],
    right: [f32; 3],
    up: [f32; 3],
    width: f32,
    height: f32,
) {
    let hw = width * 0.5;
    let hh = height * 0.5;
    let p_tl = [
        center[0] - right[0] * hw + up[0] * hh,
        center[1] - right[1] * hw + up[1] * hh,
        center[2] - right[2] * hw + up[2] * hh,
    ];
    let p_tr = [
        center[0] + right[0] * hw + up[0] * hh,
        center[1] + right[1] * hw + up[1] * hh,
        center[2] + right[2] * hw + up[2] * hh,
    ];
    let p_br = [
        center[0] + right[0] * hw - up[0] * hh,
        center[1] + right[1] * hw - up[1] * hh,
        center[2] + right[2] * hw - up[2] * hh,
    ];
    let p_bl = [
        center[0] - right[0] * hw - up[0] * hh,
        center[1] - right[1] * hw - up[1] * hh,
        center[2] - right[2] * hw - up[2] * hh,
    ];
    let white = [1.0, 1.0, 1.0, 1.0];
    let verts = batches.entry((tex_key, true)).or_default();
    let quad = [
        (p_tl, [0.0, 0.0]),
        (p_bl, [0.0, 1.0]),
        (p_br, [1.0, 1.0]),
        (p_tl, [0.0, 0.0]),
        (p_br, [1.0, 1.0]),
        (p_tr, [1.0, 0.0]),
    ];
    for (p, uv) in quad {
        verts.push(GpuVertex {
            position: p,
            normal: [0.0, 0.0, 1.0],
            uv,
            color: white,
            flags: 1.0,
        });
    }
}

fn append_cylinder(
    batches: &mut HashMap<(TextureKey, bool), Vec<GpuVertex>>,
    base: [f32; 3],
    radius: f32,
    height: f32,
    segments: usize,
    color: [f32; 4],
) {
    let verts = batches.entry((TextureKey::White, true)).or_default();
    for i in 0..segments {
        let a0 = (i as f32 / segments as f32) * std::f32::consts::TAU;
        let a1 = ((i + 1) as f32 / segments as f32) * std::f32::consts::TAU;
        let b0 = [base[0] + radius * a0.cos(), base[1] + radius * a0.sin(), base[2]];
        let b1 = [base[0] + radius * a1.cos(), base[1] + radius * a1.sin(), base[2]];
        let t0 = [b0[0], b0[1], base[2] + height];
        let t1 = [b1[0], b1[1], base[2] + height];
        let n = [a0.cos(), a0.sin(), 0.0];
        for p in [b0, b1, t1, b0, t1, t0] {
            verts.push(GpuVertex {
                position: p,
                normal: n,
                uv: [0.0, 0.0],
                color,
                flags: 1.0,
            });
        }
    }
}

fn append_disc(
    batches: &mut HashMap<(TextureKey, bool), Vec<GpuVertex>>,
    center: [f32; 3],
    radius: f32,
    segments: usize,
    color: [f32; 4],
) {
    let verts = batches.entry((TextureKey::White, false)).or_default();
    for i in 0..segments {
        let a0 = (i as f32 / segments as f32) * std::f32::consts::TAU;
        let a1 = ((i + 1) as f32 / segments as f32) * std::f32::consts::TAU;
        let p0 = [
            center[0] + radius * a0.cos(),
            center[1] + radius * a0.sin(),
            center[2],
        ];
        let p1 = [
            center[0] + radius * a1.cos(),
            center[1] + radius * a1.sin(),
            center[2],
        ];
        for p in [center, p0, p1] {
            verts.push(GpuVertex {
                position: p,
                normal: [0.0, 0.0, 1.0],
                uv: [0.0, 0.0],
                color,
                flags: 0.0,
            });
        }
    }
}

fn fallback_box_for_element(
    obj: &PlacedObject,
    game: Option<&GameMount>,
) -> ([f32; 3], [f32; 3], [f32; 4]) {
    let (min, max) = if let Some(col) = game.and_then(|g| g.get_collision(obj.model_id)) {
        (
            [col.bounds_min.x as f32, col.bounds_min.y as f32, col.bounds_min.z as f32],
            [col.bounds_max.x as f32, col.bounds_max.y as f32, col.bounds_max.z as f32],
        )
    } else {
        match obj.kind {
            ElementKind::Vehicle => ([-1.0, -2.2, -0.6], [1.0, 2.2, 0.8]),
            ElementKind::Actor | ElementKind::Npc => ([-0.35, -0.35, -0.95], [0.35, 0.35, 0.9]),
            ElementKind::Pickup => ([-0.3, -0.3, -0.3], [0.3, 0.3, 0.3]),
            _ => ([-0.5, -0.5, -0.5], [0.5, 0.5, 0.5]),
        }
    };
    let color = match obj.kind {
        ElementKind::Vehicle => [0.95, 0.45, 0.32, 1.0],
        ElementKind::Actor | ElementKind::Npc => [0.34, 0.88, 0.54, 1.0],
        ElementKind::Pickup => [0.98, 0.84, 0.22, 1.0],
        _ => [0.35, 0.72, 0.96, 1.0],
    };
    (min, max, color)
}

fn build_uniforms(
    cam: &CameraState,
    env: &EnvironmentState,
    width: u32,
    height: u32,
    studio: bool,
) -> Uniforms {
    let view_proj = compute_view_proj(cam, width, height);
    let (sky_zenith, sky_horizon, fog_color, sun_dir, ambient, sun_strength) = if studio {
        (
            [0.14, 0.17, 0.22, 1.0],
            [0.24, 0.28, 0.35, 1.0],
            [0.20, 0.23, 0.29, 1.0],
            [0.48, -0.40, 0.78, 0.0],
            0.55,
            0.70,
        )
    } else {
        sky_palette_for_hour(env.hour as f32 + env.minute as f32 / 60.0)
    };
    Uniforms {
        view_proj,
        camera_pos: [
            cam.position[0] as f32,
            cam.position[1] as f32,
            cam.position[2] as f32,
            1.0,
        ],
        sun_dir,
        sky_zenith,
        sky_horizon,
        fog_color,
        params: [
            if studio { 500.0 } else { 90.0 },
            if studio { 2000.0 } else { 320.0 },
            ambient,
            sun_strength,
        ],
    }
}

fn sky_palette_for_hour(hour: f32) -> ([f32; 4], [f32; 4], [f32; 4], [f32; 4], f32, f32) {
    let h = hour.rem_euclid(24.0);
    if (6.0..18.5).contains(&h) {
        let day_t = ((h - 6.0) / 12.5).clamp(0.0, 1.0);
        let sun_angle = day_t * std::f32::consts::PI;
        let sun_z = sun_angle.sin().max(0.2);
        let sun_x = sun_angle.cos();
        let warm = 1.0 - (sun_z * 1.4).min(1.0);
        (
            [0.24 + warm * 0.16, 0.50 + warm * 0.06, 0.84 - warm * 0.18, 1.0],
            [0.64 + warm * 0.28, 0.78 + warm * 0.02, 0.94 - warm * 0.32, 1.0],
            [0.66 + warm * 0.20, 0.76, 0.88 - warm * 0.22, 1.0],
            [sun_x, -0.35, sun_z, 0.0],
            0.56,
            0.68,
        )
    } else {
        (
            [0.04, 0.07, 0.14, 1.0],
            [0.10, 0.14, 0.24, 1.0],
            [0.09, 0.12, 0.20, 1.0],
            [-0.35, 0.45, 0.72, 0.0],
            0.34,
            0.30,
        )
    }
}

/// Computes a column-major perspective `view_proj` matrix for right-handed Z-up world coordinates
/// into WebGPU clip space (`x,y in [-1, 1]`, `z in [0, 1]`).
fn compute_view_proj(cam: &CameraState, width: u32, height: u32) -> [[f32; 4]; 4] {
    let (fwd, right, up) = cam.basis();
    let pos = cam.position;

    let aspect = width as f64 / height.max(1) as f64;
    let fov_rad = cam.fov.clamp(20.0, 130.0).to_radians();
    let f = 1.0 / (fov_rad * 0.5).tan();
    let near = 0.25f64;
    let far = 2500.0f64;

    let sx = f / aspect;
    let sy = f;
    let sz = far / (far - near);
    let tz = -(far * near) / (far - near);

    let dot = |a: [f64; 3], b: [f64; 3]| a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
    let tx = -dot(pos, right);
    let ty = -dot(pos, up);
    let tf = -dot(pos, fwd);

    // Column-major matrix M where clip = M * vec4(p, 1.0):
    // clip.x = sx * (dot(p, right) + tx)
    // clip.y = sy * (dot(p, up) + ty)
    // clip.z = sz * (dot(p, fwd) + tf) + tz
    // clip.w = dot(p, fwd) + tf
    [
        [
            (sx * right[0]) as f32,
            (sy * up[0]) as f32,
            (sz * fwd[0]) as f32,
            fwd[0] as f32,
        ],
        [
            (sx * right[1]) as f32,
            (sy * up[1]) as f32,
            (sz * fwd[1]) as f32,
            fwd[1] as f32,
        ],
        [
            (sx * right[2]) as f32,
            (sy * up[2]) as f32,
            (sz * fwd[2]) as f32,
            fwd[2] as f32,
        ],
        [
            (sx * tx) as f32,
            (sy * ty) as f32,
            (sz * tf + tz) as f32,
            tf as f32,
        ],
    ]
}

/// Textured DFF+TXD software fallback used only when no hardware `wgpu` adapter is available
/// (for example headless CI containers without Vulkan/Metal drivers).
fn render_software_textured(
    width: u32,
    height: u32,
    u: &Uniforms,
    pack: &SceneGeometryPack,
    game: Option<&GameMount>,
    cache: &mut AssetCache,
) -> Vec<u8> {
    let w = width as usize;
    let h = height as usize;
    let mut buf = vec![0u8; w * h * 4];
    let mut zbuf = vec![f32::INFINITY; w * h];

    for y in 0..h {
        let t = y as f32 / h.max(1) as f32;
        let rgb = if t < 0.58 {
            let k = t / 0.58;
            [
                u.sky_zenith[0] * (1.0 - k) + u.sky_horizon[0] * k,
                u.sky_zenith[1] * (1.0 - k) + u.sky_horizon[1] * k,
                u.sky_zenith[2] * (1.0 - k) + u.sky_horizon[2] * k,
            ]
        } else {
            let k = (t - 0.58) / 0.42;
            [
                u.sky_horizon[0] * 0.85 * (1.0 - k) + u.fog_color[0] * 0.55 * k,
                u.sky_horizon[1] * 0.85 * (1.0 - k) + u.fog_color[1] * 0.55 * k,
                u.sky_horizon[2] * 0.85 * (1.0 - k) + u.fog_color[2] * 0.55 * k,
            ]
        };
        let px = [
            (rgb[0].clamp(0.0, 1.0) * 255.0) as u8,
            (rgb[1].clamp(0.0, 1.0) * 255.0) as u8,
            (rgb[2].clamp(0.0, 1.0) * 255.0) as u8,
            255,
        ];
        for x in 0..w {
            let idx = (y * w + x) * 4;
            buf[idx..idx + 4].copy_from_slice(&px);
        }
    }

    let sun = normalize3([u.sun_dir[0], u.sun_dir[1], u.sun_dir[2]]);
    let proj = |p: [f32; 3]| -> Option<[f32; 4]> {
        let m = u.view_proj;
        let cx = m[0][0] * p[0] + m[1][0] * p[1] + m[2][0] * p[2] + m[3][0];
        let cy = m[0][1] * p[0] + m[1][1] * p[1] + m[2][1] * p[2] + m[3][1];
        let cz = m[0][2] * p[0] + m[1][2] * p[1] + m[2][2] * p[2] + m[3][2];
        let cw = m[0][3] * p[0] + m[1][3] * p[1] + m[2][3] * p[2] + m[3][3];
        if cw <= 0.25 {
            return None;
        }
        let inv_w = 1.0 / cw;
        let sx = (cx * inv_w * 0.5 + 0.5) * width as f32;
        let sy = (0.5 - cy * inv_w * 0.5) * height as f32;
        Some([sx, sy, cz * inv_w, inv_w])
    };

    for pass_translucent in [false, true] {
        for batch in &pack.batches {
            if batch.translucent != pass_translucent {
                continue;
            }
            let tex: Option<Arc<DecodedTexture>> = match &batch.tex_key {
                TextureKey::White => None,
                TextureKey::Inline(id) => pack.inline_textures.get(id).cloned(),
                TextureKey::Game { txd, name } => game.and_then(|g| cache.get_texture(g, txd, name)),
            };
            for tri in batch.vertices.as_chunks::<3>().0 {
                let (Some(p0), Some(p1), Some(p2)) = (
                    proj(tri[0].position),
                    proj(tri[1].position),
                    proj(tri[2].position),
                ) else {
                    continue;
                };
                let min_x = p0[0].min(p1[0]).min(p2[0]).floor().max(0.0) as i32;
                let max_x = p0[0].max(p1[0]).max(p2[0]).ceil().min((w - 1) as f32) as i32;
                let min_y = p0[1].min(p1[1]).min(p2[1]).floor().max(0.0) as i32;
                let max_y = p0[1].max(p1[1]).max(p2[1]).ceil().min((h - 1) as f32) as i32;
                if min_x > max_x || min_y > max_y {
                    continue;
                }
                let area = edge2(p0, p1, p2[0], p2[1]);
                if area.abs() < 1e-4 {
                    continue;
                }
                let inv_area = 1.0 / area;
                let n = normalize3(tri[0].normal);
                let light = if tri[0].flags > 0.5 {
                    1.0
                } else {
                    let ndl = (n[0] * sun[0] + n[1] * sun[1] + n[2] * sun[2]).max(0.0);
                    (u.params[2] + ndl * u.params[3]).clamp(0.25, 1.35)
                };

                for py in min_y..=max_y {
                    let fy = py as f32 + 0.5;
                    for px in min_x..=max_x {
                        let fx = px as f32 + 0.5;
                        let w0 = edge2(p1, p2, fx, fy) * inv_area;
                        let w1 = edge2(p2, p0, fx, fy) * inv_area;
                        let w2 = 1.0 - w0 - w1;
                        if w0 < 0.0 || w1 < 0.0 || w2 < 0.0 {
                            continue;
                        }
                        let depth = w0 * p0[2] + w1 * p1[2] + w2 * p2[2];
                        let pidx = (py as usize) * w + (px as usize);
                        if depth >= zbuf[pidx] {
                            continue;
                        }
                        let inv_w = w0 * p0[3] + w1 * p1[3] + w2 * p2[3];
                        let u_coord = (w0 * tri[0].uv[0] * p0[3]
                            + w1 * tri[1].uv[0] * p1[3]
                            + w2 * tri[2].uv[0] * p2[3])
                            / inv_w.max(1e-6);
                        let v_coord = (w0 * tri[0].uv[1] * p0[3]
                            + w1 * tri[1].uv[1] * p1[3]
                            + w2 * tri[2].uv[1] * p2[3])
                            / inv_w.max(1e-6);
                        let tc = if let Some(ref t) = tex {
                            sample_tex_nearest(t, u_coord, v_coord)
                        } else {
                            [1.0, 1.0, 1.0, 1.0]
                        };
                        let alpha = tc[3] * tri[0].color[3];
                        if alpha < 0.14 {
                            continue;
                        }
                        if !pass_translucent {
                            zbuf[pidx] = depth;
                        }
                        let sr = (tc[0] * tri[0].color[0] * light).clamp(0.0, 1.0);
                        let sg = (tc[1] * tri[0].color[1] * light).clamp(0.0, 1.0);
                        let sb = (tc[2] * tri[0].color[2] * light).clamp(0.0, 1.0);
                        let oidx = pidx * 4;
                        if pass_translucent && alpha < 0.99 {
                            let dr = buf[oidx] as f32 / 255.0;
                            let dg = buf[oidx + 1] as f32 / 255.0;
                            let db = buf[oidx + 2] as f32 / 255.0;
                            buf[oidx] = ((sr * alpha + dr * (1.0 - alpha)) * 255.0) as u8;
                            buf[oidx + 1] = ((sg * alpha + dg * (1.0 - alpha)) * 255.0) as u8;
                            buf[oidx + 2] = ((sb * alpha + db * (1.0 - alpha)) * 255.0) as u8;
                        } else {
                            buf[oidx] = (sr * 255.0) as u8;
                            buf[oidx + 1] = (sg * 255.0) as u8;
                            buf[oidx + 2] = (sb * 255.0) as u8;
                        }
                        buf[oidx + 3] = 255;
                    }
                }
            }
        }
    }

    buf
}

fn sample_tex_nearest(tex: &DecodedTexture, u: f32, v: f32) -> [f32; 4] {
    if tex.width == 0 || tex.height == 0 {
        return [1.0; 4];
    }
    let tx = ((u.rem_euclid(1.0) * tex.width as f32) as usize).min(tex.width as usize - 1);
    let ty = ((v.rem_euclid(1.0) * tex.height as f32) as usize).min(tex.height as usize - 1);
    let idx = (ty * tex.width as usize + tx) * 4;
    if idx + 3 < tex.rgba.len() {
        [
            tex.rgba[idx] as f32 / 255.0,
            tex.rgba[idx + 1] as f32 / 255.0,
            tex.rgba[idx + 2] as f32 / 255.0,
            tex.rgba[idx + 3] as f32 / 255.0,
        ]
    } else {
        [1.0; 4]
    }
}

fn edge2(a: [f32; 4], b: [f32; 4], px: f32, py: f32) -> f32 {
    (px - a[0]) * (b[1] - a[1]) - (py - a[1]) * (b[0] - a[0])
}

fn xform_point(pos: Vec3, b: Basis3, p: [f32; 3]) -> [f32; 3] {
    let x = p[0] as f64;
    let y = p[1] as f64;
    let z = p[2] as f64;
    [
        (pos.x + b.right.x * x + b.up.x * y + b.at.x * z) as f32,
        (pos.y + b.right.y * x + b.up.y * y + b.at.y * z) as f32,
        (pos.z + b.right.z * x + b.up.z * y + b.at.z * z) as f32,
    ]
}

fn xform_dir(b: Basis3, d: [f32; 3]) -> [f32; 3] {
    let x = d[0] as f64;
    let y = d[1] as f64;
    let z = d[2] as f64;
    normalize3([
        (b.right.x * x + b.up.x * y + b.at.x * z) as f32,
        (b.right.y * x + b.up.y * y + b.at.y * z) as f32,
        (b.right.z * x + b.up.z * y + b.at.z * z) as f32,
    ])
}

fn compute_face_normal(p0: [f32; 3], p1: [f32; 3], p2: [f32; 3]) -> [f32; 3] {
    let e1 = [p1[0] - p0[0], p1[1] - p0[1], p1[2] - p0[2]];
    let e2 = [p2[0] - p0[0], p2[1] - p0[1], p2[2] - p0[2]];
    normalize3([
        e1[1] * e2[2] - e1[2] * e2[1],
        e1[2] * e2[0] - e1[0] * e2[2],
        e1[0] * e2[1] - e1[1] * e2[0],
    ])
}

fn normalize3(v: [f32; 3]) -> [f32; 3] {
    let len = (v[0] * v[0] + v[1] * v[1] + v[2] * v[2]).sqrt();
    if len <= 1e-6 {
        [0.0, 0.0, 1.0]
    } else {
        [v[0] / len, v[1] / len, v[2] / len]
    }
}

/// Parses SA-MP `0xRRGGBBAA` color strings (used by 3D Text Labels, GangZones, MapIcons)
/// or 6-digit `#RRGGBB` strings into `[r, g, b, a]` bytes.
fn parse_samp_rgba_color(raw: &str) -> Option<[u8; 4]> {
    let s = raw
        .trim()
        .trim_start_matches("0x")
        .trim_start_matches("0X")
        .trim_start_matches('#');
    let parsed = u32::from_str_radix(s, 16).ok()?;
    if s.len() <= 6 {
        Some([
            ((parsed >> 16) & 0xFF) as u8,
            ((parsed >> 8) & 0xFF) as u8,
            (parsed & 0xFF) as u8,
            0xFF,
        ])
    } else {
        Some([
            ((parsed >> 24) & 0xFF) as u8,
            ((parsed >> 16) & 0xFF) as u8,
            ((parsed >> 8) & 0xFF) as u8,
            (parsed & 0xFF) as u8,
        ])
    }
}

fn rgba_bytes_to_argb(rgba: [u8; 4]) -> u32 {
    ((rgba[3] as u32) << 24)
        | ((rgba[0] as u32) << 16)
        | ((rgba[1] as u32) << 8)
        | (rgba[2] as u32)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn samp_rgba_color_decodes_rrggbbaa_without_channel_shift() {
        assert_eq!(parse_samp_rgba_color("0xFFFF00FF"), Some([255, 255, 0, 255]));
        assert_eq!(parse_samp_rgba_color("0xFF000088"), Some([255, 0, 0, 136]));
        assert_eq!(parse_samp_rgba_color("#FFE866"), Some([255, 232, 102, 255]));
        assert_eq!(rgba_bytes_to_argb([255, 255, 0, 255]), 0xFF_FF_FF_00);
    }
}
