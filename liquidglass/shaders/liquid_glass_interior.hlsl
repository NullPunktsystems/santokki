// Santokki Liquid Glass Split-Draw Interior Fast-Path (Direct3D 11 / HLSL SM 5.0)
// Samples pre-tinted 1/4-res Dual-Kawase backdrop with zero SDF, zero discard,
// zero ALU, and opaque ROP compression for sub-1ms 8K compositing.

Texture2D uPreTintedBlur : register(t0);
SamplerState uLinearSampler : register(s0);

struct InteriorPSInput {
    float4 position : SV_POSITION;
    float2 uv       : TEXCOORD0;
};

float4 PSMainInterior(InteriorPSInput input) : SV_TARGET {
    return float4(uPreTintedBlur.SampleLevel(uLinearSampler, input.uv, 0.0).rgb, 1.0);
}
