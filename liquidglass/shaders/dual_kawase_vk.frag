#version 450

// Santokki Dual-Kawase Live Backdrop Blur Fragment Shader (Vulkan GLSL 450)
// Supports both 5-tap downsample (mode == 0) and 8-tap upsample (mode == 1).

layout(location = 0) in vec2 vUV;
layout(location = 0) out vec4 outColor;

layout(set = 0, binding = 0) uniform sampler2D uSrc;

layout(std140, set = 0, binding = 1) uniform KawaseUBO {
    vec4 texelAndOffset; // (invW, invH, offsetPx, mode: 0=down, 1=up)
} u;

void main() {
    vec2 halfPixel = u.texelAndOffset.xy * u.texelAndOffset.z;
    if (u.texelAndOffset.w < 0.5) {
        // 5-tap Dual-Kawase downsample (exact 2*center + 4*diagonal / 6).
        vec4 sum = texture(uSrc, vUV) * 2.0;
        sum += texture(uSrc, vUV - halfPixel);
        sum += texture(uSrc, vUV + halfPixel);
        sum += texture(uSrc, vUV + vec2(halfPixel.x, -halfPixel.y));
        sum += texture(uSrc, vUV - vec2(halfPixel.x, -halfPixel.y));
        outColor = vec4((sum / 6.0).rgb, 1.0);
    } else {
        // 8-tap Dual-Kawase upsample.
        vec4 sum = texture(uSrc, vUV + vec2(-halfPixel.x * 2.0, 0.0));
        sum += texture(uSrc, vUV + vec2(-halfPixel.x, halfPixel.y)) * 2.0;
        sum += texture(uSrc, vUV + vec2(0.0, halfPixel.y * 2.0));
        sum += texture(uSrc, vUV + vec2(halfPixel.x, halfPixel.y)) * 2.0;
        sum += texture(uSrc, vUV + vec2(halfPixel.x * 2.0, 0.0));
        sum += texture(uSrc, vUV + vec2(halfPixel.x, -halfPixel.y)) * 2.0;
        sum += texture(uSrc, vUV + vec2(0.0, -halfPixel.y * 2.0));
        sum += texture(uSrc, vUV + vec2(-halfPixel.x, -halfPixel.y)) * 2.0;
        outColor = vec4((sum / 12.0).rgb, 1.0);
    }
}
