#version 300 es
precision mediump float;

// Santokki Liquid Glass Split-Draw Interior Fast-Path (OpenGL ES 3.0 / WebGL 2)
// Samples pre-tinted 1/4-res Dual-Kawase backdrop with zero SDF, zero discard,
// zero ALU, and opaque ROP Delta Color Compression for sub-1ms 8K compositing.

in vec2 vUV;
out vec4 outColor;

uniform sampler2D uPreTintedBlur;

void main() {
    outColor = vec4(textureLod(uPreTintedBlur, vUV, 0.0).rgb, 1.0);
}
