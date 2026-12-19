#include <metal_stdlib>
using namespace metal;

// Santokki Physically-Inspired Liquid Glass Fragment Shader (Metal MSL)

struct LiquidGlassUniforms {
    float4 rectOriginAndSize; // (originX, originY, width, height)
    float4 backdropAndShape;  // (backdropW, backdropH, cornerRadius, squircleN)
    float4 optics;            // (bevelWidth, thickness, ior, dispersion)
    float4 tintRGBA;          // (r, g, b, a)
    float4 lighting;          // (fresnelF0, specularStrength, causticStrength, vibrancy)
};

struct VertexOut {
    float4 position [[position]];
    float2 localPx;
};

static inline void evalSDF(float2 localPx, float2 size, float radius, float squircleN, thread float &sd, thread float2 &grad) {
    float2 halfSize = size * 0.5;
    float2 p = localPx + float2(0.5) - halfSize;
    float2 s = float2(p.x < 0.0 ? -1.0 : 1.0, p.y < 0.0 ? -1.0 : 1.0);
    float2 q = abs(p) - (halfSize - float2(radius));
    if (q.x > 0.0 && q.y > 0.0) {
        if (squircleN <= 2.01) {
            float d = length(q);
            sd = d - radius;
            grad = d > 1e-6 ? (s * q / d) : float2(0.0);
            return;
        }
        if (squircleN >= 3.99 && squircleN <= 4.01) {
            float2 q2 = q * q;
            float d = sqrt(sqrt(q2.x * q2.x + q2.y * q2.y));
            sd = d - radius;
            float2 g = q2 * q;
            float gl = length(g);
            grad = gl > 1e-6 ? (s * g / gl) : float2(0.0);
            return;
        }
        float d = pow(pow(q.x, squircleN) + pow(q.y, squircleN), 1.0 / squircleN);
        sd = d - radius;
        float2 g = float2(pow(q.x, squircleN - 1.0), pow(q.y, squircleN - 1.0));
        float gl = length(g);
        grad = gl > 1e-6 ? (s * g / gl) : float2(0.0);
        return;
    }
    if (q.x > q.y) {
        sd = q.x - radius;
        grad = float2(s.x, 0.0);
    } else {
        sd = q.y - radius;
        grad = float2(0.0, s.y);
    }
}

static inline float2 evalSnellOffset(float3 N, float ior, float thickness) {
    if (ior <= 1.0001 || thickness <= 0.0) {
        return float2(0.0);
    }
    float eta = 1.0 / ior;
    float3 T = refract(float3(0.0, 0.0, -1.0), N, eta);
    return (T.xy / max(-T.z, 0.25)) * thickness;
}

fragment float4 liquidGlassFragment(
    VertexOut in [[stage_in]],
    texture2d<float> backdrop [[texture(0)]],
    sampler linearSampler [[sampler(0)]],
    constant LiquidGlassUniforms &u [[buffer(0)]]
) {
    float2 size = u.rectOriginAndSize.zw;
    float2 halfSize = size * 0.5;
    float radius = u.backdropAndShape.z;
    float bevelW = max(u.optics.x, 1.0);
    float2 invBackdrop = 1.0 / max(u.backdropAndShape.xy, float2(1.0));
    float2 basePx = u.rectOriginAndSize.xy + in.localPx;

    float2 ap = abs(in.localPx + float2(0.5) - halfSize);
    float2 dEdge = halfSize - ap;
    float2 qCorner = ap - (halfSize - float2(radius));
    if (min(dEdge.x, dEdge.y) >= bevelW && min(qCorner.x, qCorner.y) <= 0.0) {
        half3 bg = half3(backdrop.sample(linearSampler, clamp(basePx * invBackdrop, 0.0, 1.0), level(0.0)).rgb);
        half luma = dot(bg, half3(0.2126h, 0.7152h, 0.0722h));
        half vib = half(u.lighting.w);
        bg = clamp(bg * vib + luma * (1.0h - vib), 0.0h, 1.0h);
        return float4(float3(mix(bg, half3(u.tintRGBA.rgb), half(u.tintRGBA.a))), 1.0);
    }

    float sd;
    float2 grad;
    evalSDF(in.localPx, size, radius, u.backdropAndShape.w, sd, grad);

    float cov = clamp(0.5 - sd, 0.0, 1.0);
    if (cov <= 0.0) {
        discard_fragment();
    }

    float edgeDist = max(-sd, 0.0);
    float uBevel = clamp(1.0 - edgeDist * (1.0 / bevelW), 0.0, 1.0);
    float circleU = 1.0 - sqrt(max(0.0, 1.0 - uBevel * uBevel));
    float gradR = min(radius * 1.5, min(size.x, size.y) * 0.5);
    float2 smGrad = grad;
    if (abs(gradR - radius) > 0.5) {
        float tmpSD;
        evalSDF(in.localPx, size, gradR, u.backdropAndShape.w, tmpSD, smGrad);
    }
    float sinT = circleU * 0.88;
    float cosT = sqrt(max(0.0, 1.0 - sinT * sinT));
    float3 N = float3(smGrad * sinT, cosT);

    float3 bg;
    if (u.optics.w > 1e-4 && uBevel > 1e-4) {
        float2 offR = evalSnellOffset(N, max(1.0, u.optics.z - u.optics.w), u.optics.y);
        float2 offG = evalSnellOffset(N, u.optics.z, u.optics.y);
        float2 offB = evalSnellOffset(N, u.optics.z + u.optics.w, u.optics.y);
        bg.r = backdrop.sample(linearSampler, clamp((basePx + offR) * invBackdrop, 0.0, 1.0), level(0.0)).r;
        bg.g = backdrop.sample(linearSampler, clamp((basePx + offG) * invBackdrop, 0.0, 1.0), level(0.0)).g;
        bg.b = backdrop.sample(linearSampler, clamp((basePx + offB) * invBackdrop, 0.0, 1.0), level(0.0)).b;
    } else {
        float2 offG = evalSnellOffset(N, u.optics.z, u.optics.y);
        bg = backdrop.sample(linearSampler, clamp((basePx + offG) * invBackdrop, 0.0, 1.0), level(0.0)).rgb;
    }

    float rawLuma = dot(bg, float3(0.2126, 0.7152, 0.0722));
    bg = clamp(mix(float3(rawLuma), bg, u.lighting.w), 0.0, 1.0);
    float3 tinted = mix(bg, u.tintRGBA.rgb, u.tintRGBA.a * (1.0 - 0.65 * circleU));

    float om = 1.0 - cosT;
    float om2 = om * om;
    float fresnel = u.lighting.x + (1.0 - u.lighting.x) * (om2 * om2 * om);
    float rimWire = exp2(-edgeDist * 1.254517);
    float align = dot(smGrad, float2(-0.70710678, -0.70710678));
    float diagCatch = align > 0.0 ? align * sqrt(align) : (-align) * sqrt(-align) * 0.85;
    float gate = smoothstep(0.03, 0.72, rawLuma);
    float rimAmb = (0.10 + 0.24 * diagCatch) * rimWire * u.lighting.y;
    float rimAdapt = ((0.68 + 0.55 * diagCatch) * u.lighting.y + fresnel * 0.28) * rimWire;
    float rimTotal = rimAmb + rimAdapt * gate;
    float caustic = u.lighting.z * (4.0 * circleU * (1.0 - circleU)) * (0.5 - 0.5 * align);

    float3 baseCol = tinted * (1.0 - caustic);
    float3 col = clamp(baseCol + rimTotal * mix(float3(1.0), baseCol, 0.30), 0.0, 1.0);
    return float4(col * cov, cov);
}
