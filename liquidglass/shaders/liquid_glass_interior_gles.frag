#version 300 es
precision highp float;

// Santokki Liquid Glass Split-Draw Interior Fast-Path (OpenGL ES 3.0 / WebGL 2)
// Samples pre-tinted Dual-Kawase backdrop with zero SDF, zero discard, and
// exact sRGB-to-linear output matching when rendering into an sRGB framebuffer.

in vec2 vUV;
out vec4 outColor;

uniform sampler2D uPreTintedBlur;
uniform float uOutputLinear;

vec3 srgbToLinear(vec3 srgb) {
    vec3 c = clamp(srgb, 0.0, 1.0);
    vec3 lo = c * (1.0 / 12.92);
    vec3 hi = pow((c + 0.055) * (1.0 / 1.055), vec3(2.4));
    return mix(hi, lo, vec3(lessThanEqual(c, vec3(0.04045))));
}

void main() {
    vec3 col = textureLod(uPreTintedBlur, vUV, 0.0).rgb;
    if (uOutputLinear > 0.5) {
        col = srgbToLinear(col);
    }
    outColor = vec4(col, 1.0);
}
