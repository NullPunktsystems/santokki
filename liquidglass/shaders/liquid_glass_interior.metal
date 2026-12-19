#include <metal_stdlib>
using namespace metal;

// Santokki Liquid Glass Split-Draw Interior Fast-Path (Metal MSL)
// Samples pre-tinted 1/4-res Dual-Kawase backdrop with zero SDF, zero discard,
// zero ALU, and opaque ROP compression for sub-1ms 8K compositing.

struct InteriorVertexOut {
    float4 position [[position]];
    float2 uv;
};

fragment half4 liquidGlassInteriorFragment(
    InteriorVertexOut in [[stage_in]],
    texture2d<half> preTintedBlur [[texture(0)]],
    sampler linearSampler [[sampler(0)]]
) {
    return half4(preTintedBlur.sample(linearSampler, in.uv, level(0.0)).rgb, 1.0h);
}
