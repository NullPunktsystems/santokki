#include <metal_stdlib>
using namespace metal;

// Santokki Carbon Physically-Grounded Liquid Glass Fragment Shader (Metal MSL)
// Implements C2-continuous convex lens dome normals, Snell's-law radial magnification,
// rim-only chromatic dispersion, Schlick Fresnel studio sheen, dual opposing rim
// catchlights, focused internal caustic band + meniscus depth cushion, and IGN micro-dither.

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
    float minDim = min(size.x, size.y);
    float radius = clamp(u.backdropAndShape.z, 0.0, minDim * 0.5);
    float maxBevel = max(1.0, 0.26 * minDim);
    float bevelW = clamp(min(u.optics.x, maxBevel), 1.0, maxBevel);
    float thickness = min(u.optics.y, max(1.0, 0.85 * minDim));
    float2 invBackdrop = 1.0 / max(u.backdropAndShape.xy, float2(1.0));
    float2 basePx = u.rectOriginAndSize.xy + in.localPx;

    float vY = clamp((in.localPx.y + 0.5) / max(size.y, 1.0), 0.0, 1.0);
    float topGlow = pow(max(1.0 - vY * 3.5714, 0.0), 1.8) * 0.08;
    float botBounce = pow(max((vY - 0.60) / 0.40, 0.0), 2.2) * 0.025;
    float3 domeSheen = float3(0.86, 0.92, 1.0) * topGlow + float3(0.78, 0.86, 0.98) * botBounce;

    float2 ap = abs(in.localPx + float2(0.5) - halfSize);
    float2 dEdge = halfSize - ap;
    float2 qCorner = ap - (halfSize - float2(radius));
    if (min(dEdge.x, dEdge.y) >= bevelW + 0.6 && min(qCorner.x, qCorner.y) <= 0.0) {
        half3 bg = half3(backdrop.sample(linearSampler, clamp(basePx * invBackdrop, 0.0, 1.0), level(0.0)).rgb);
        half luma = dot(bg, half3(0.2126h, 0.7152h, 0.0722h));
        half vib = half(u.lighting.w);
        bg = clamp(bg * vib + luma * (1.0h - vib), 0.0h, 1.0h);
        return float4(clamp(float3(mix(bg, half3(u.tintRGBA.rgb), half(u.tintRGBA.a))) + domeSheen, 0.0, 1.0), 1.0);
    }

    float sd;
    float2 grad;
    evalSDF(in.localPx, size, radius, u.backdropAndShape.w, sd, grad);

    if (sd >= 3.2) {
        discard_fragment();
    }
    float aa = max(fwidth(sd), 1.0);
    float cov = smoothstep(0.65 * aa, -0.65 * aa, sd);
    float shDist = max(sd - 0.45 * max(grad.y, 0.0), 0.0);
    float shadowA = 0.12 * exp2(-shDist * shDist * 0.55) * (1.0 - cov);
    if (cov <= 0.0) {
        if (shadowA < (0.5 / 255.0)) {
            discard_fragment();
        }
        return float4(0.0, 0.0, 0.0, shadowA);
    }

    float edgeDist = max(-sd, 0.0);
    float tBev = clamp(edgeDist / bevelW, 0.0, 1.0);
    float uBevel = 1.0 - tBev;
    float domeU = 1.0 - tBev * tBev * tBev * (tBev * (6.0 * tBev - 15.0) + 10.0);
    float gradR = min(max(radius * 1.35, bevelW + 4.0), minDim * 0.5);
    float2 smGrad = grad;
    if (abs(gradR - radius) > 0.5) {
        float tmpSD;
        evalSDF(in.localPx, size, gradR, u.backdropAndShape.w, tmpSD, smGrad);
    }
    float sinT = domeU * 0.90;
    float cosT = sqrt(max(0.0, 1.0 - sinT * sinT));
    float3 N = float3(smGrad * sinT, cosT);

    float3 bg;
    if (u.optics.w > 1e-4 && uBevel > 1e-4) {
        float2 offR = evalSnellOffset(N, max(1.0, u.optics.z - u.optics.w), thickness);
        float2 offG = evalSnellOffset(N, u.optics.z, thickness);
        float2 offB = evalSnellOffset(N, u.optics.z + u.optics.w, thickness);
        bg.r = backdrop.sample(linearSampler, clamp((basePx + offR) * invBackdrop, 0.0, 1.0), level(0.0)).r;
        bg.g = backdrop.sample(linearSampler, clamp((basePx + offG) * invBackdrop, 0.0, 1.0), level(0.0)).g;
        bg.b = backdrop.sample(linearSampler, clamp((basePx + offB) * invBackdrop, 0.0, 1.0), level(0.0)).b;
    } else {
        float2 offG = evalSnellOffset(N, u.optics.z, thickness);
        bg = backdrop.sample(linearSampler, clamp((basePx + offG) * invBackdrop, 0.0, 1.0), level(0.0)).rgb;
    }

    float rawLuma = dot(bg, float3(0.2126, 0.7152, 0.0722));
    bg = clamp(mix(float3(rawLuma), bg, u.lighting.w), 0.0, 1.0);
    float3 tinted = mix(bg, u.tintRGBA.rgb, u.tintRGBA.a * (1.0 - 0.45 * domeU * domeU));

    float om = 1.0 - cosT;
    float om2 = om * om;
    float grazingFresnel = (1.0 - u.lighting.x) * (om2 * om2 * om);

    float align = dot(smGrad, float2(-0.58, -0.81461647));
    float keyPos = max(align, 0.0);
    float bncPos = max(-align, 0.0);
    float keyCatch = keyPos * sqrt(keyPos);
    float bounceCatch = bncPos * bncPos;
    float dirCatch = 0.78 * keyCatch + 0.48 * bounceCatch;

    float rimDist = (sd + 0.85) / 0.72;
    float rimWire = exp(-(rimDist * rimDist));
    float fresnelSheen = grazingFresnel * (0.18 + 0.78 * keyCatch + 0.48 * bounceCatch);
    float gate = smoothstep(0.03, 0.72, rawLuma);
    float rimAmb = min(((0.22 + 0.72 * dirCatch) * rimWire + fresnelSheen * 0.24) * u.lighting.y, 0.88);
    float rimAdapt = min(((0.18 + 0.56 * dirCatch) * rimWire + fresnelSheen * 0.36) * u.lighting.y, 0.64);
    float rimTotal = rimAmb + rimAdapt * gate;

    float focusBell = 4.0 * domeU * (1.0 - domeU);
    float causticGlow = u.lighting.z * 0.85 * focusBell * (1.0 - domeU * 0.45) * (0.55 + 0.55 * bncPos);
    float wallBell = domeU * domeU * (1.0 - 0.35 * rimWire);
    float depthDark = u.lighting.z * 0.95 * wallBell * (0.72 + 0.28 * bncPos);
    float causticMod = clamp(1.0 + causticGlow - depthDark, 0.65, 1.35);

    float3 baseCol = clamp(tinted * causticMod + domeSheen, 0.0, 1.0);
    float dither = (fract(52.9829189 * fract(dot(in.localPx, float2(0.06711056, 0.00583715)))) - 0.5) * (1.0 / 255.0);
    float3 col = clamp(baseCol + rimTotal * mix(float3(1.0), baseCol, 0.28) + float3(dither), 0.0, 1.0);
    return float4(col * cov, clamp(cov + shadowA, 0.0, 1.0));
}
