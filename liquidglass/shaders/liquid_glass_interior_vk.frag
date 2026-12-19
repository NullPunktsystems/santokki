#version 450

// Santokki Liquid Glass Split-Draw Interior Fast-Path (Vulkan GLSL 450)
// Samples pre-tinted 1/4-res Dual-Kawase backdrop with zero SDF, zero discard,
// zero ALU, and opaque ROP Delta Color Compression for sub-1ms 8K compositing.

layout(location = 0) in vec2 vUV;
layout(location = 0) out vec4 outColor;

layout(set = 0, binding = 0) uniform sampler2D uPreTintedBlur;

void main() {
    outColor = vec4(textureLod(uPreTintedBlur, vUV, 0.0).rgb, 1.0);
}
