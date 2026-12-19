// Santokki Physically-Inspired Liquid Glass Pixel Shader (Direct3D 11 HLSL SM 5.0)

Texture2D uBackdrop : register(t0);
SamplerState uLinearSampler : register(s0);

cbuffer LiquidGlassCB : register(b0) {
    float4 uRectOriginAndSize; // (originX, originY, width, height)
    float4 uBackdropAndShape;  // (backdropW, backdropH, cornerRadius, squircleN)
    float4 uOptics;            // (bevelWidth, thickness, ior, dispersion)
    float4 uTintRGBA;          // (r, g, b, a)
    float4 uLighting;          // (fresnelF0, specularStrength, causticStrength, vibrancy)
};

struct PSInput {
    float4 position : SV_POSITION;
    float2 localPx  : TEXCOORD0;
};

void evalSDF(float2 localPx, float2 size, float radius, float squircleN, out float sd, out float2 grad) {
    float2 halfSize = size * 0.5;
    float2 p = localPx + float2(0.5, 0.5) - halfSize;
    float2 s = float2(p.x < 0.0 ? -1.0 : 1.0, p.y < 0.0 ? -1.0 : 1.0);
    float2 q = abs(p) - (halfSize - float2(radius, radius));
    if (q.x > 0.0 && q.y > 0.0) {
        if (squircleN <= 2.01) {
            float d = length(q);
            sd = d - radius;
            grad = d > 1e-6 ? (s * q / d) : float2(0.0, 0.0);
            return;
        }
        if (squircleN >= 3.99 && squircleN <= 4.01) {
            float2 q2 = q * q;
            float d = sqrt(sqrt(q2.x * q2.x + q2.y * q2.y));
            sd = d - radius;
            float2 g = q2 * q;
            float gl = length(g);
            grad = gl > 1e-6 ? (s * g / gl) : float2(0.0, 0.0);
            return;
        }
        float d = pow(pow(q.x, squircleN) + pow(q.y, squircleN), 1.0 / squircleN);
        sd = d - radius;
        float2 g = float2(pow(q.x, squircleN - 1.0), pow(q.y, squircleN - 1.0));
        float gl = length(g);
        grad = gl > 1e-6 ? (s * g / gl) : float2(0.0, 0.0);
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

float2 evalSnellOffset(float3 N, float ior, float thickness) {
    if (ior <= 1.0001 || thickness <= 0.0) {
        return float2(0.0, 0.0);
    }
    float eta = 1.0 / ior;
    float3 T = refract(float3(0.0, 0.0, -1.0), N, eta);
    return (T.xy / max(-T.z, 0.25)) * thickness;
}

float4 PSMain(PSInput input) : SV_TARGET {
    float2 size = uRectOriginAndSize.zw;
    float2 halfSize = size * 0.5;
    float radius = uBackdropAndShape.z;
    float bevelW = max(uOptics.x, 1.0);
    float2 invBackdrop = 1.0 / max(uBackdropAndShape.xy, float2(1.0, 1.0));
    float2 basePx = uRectOriginAndSize.xy + input.localPx;

    float2 ap = abs(input.localPx + float2(0.5, 0.5) - halfSize);
    float2 dEdge = halfSize - ap;
    float2 qCorner = ap - (halfSize - float2(radius, radius));
    if (min(dEdge.x, dEdge.y) >= bevelW && min(qCorner.x, qCorner.y) <= 0.0) {
        float3 bg = uBackdrop.SampleLevel(uLinearSampler, saturate(basePx * invBackdrop), 0.0).rgb;
        float luma = dot(bg, float3(0.2126, 0.7152, 0.0722));
        float vib = uLighting.w;
        bg = saturate(bg * vib + luma * (1.0 - vib));
        return float4(lerp(bg, uTintRGBA.rgb, uTintRGBA.a), 1.0);
    }

    float sd;
    float2 grad;
    evalSDF(input.localPx, size, radius, uBackdropAndShape.w, sd, grad);

    float cov = saturate(0.5 - sd);
    if (cov <= 0.0) {
        discard;
    }

    float edgeDist = max(-sd, 0.0);
    float uBevel = saturate(1.0 - edgeDist * (1.0 / bevelW));
    float circleU = 1.0 - sqrt(max(0.0, 1.0 - uBevel * uBevel));
    float gradR = min(radius * 1.5, min(size.x, size.y) * 0.5);
    float2 smGrad = grad;
    if (abs(gradR - radius) > 0.5) {
        float tmpSD;
        evalSDF(input.localPx, size, gradR, uBackdropAndShape.w, tmpSD, smGrad);
    }
    float sinT = circleU * 0.88;
    float cosT = sqrt(max(0.0, 1.0 - sinT * sinT));
    float3 N = float3(smGrad * sinT, cosT);

    float3 bg;
    if (uOptics.w > 1e-4 && uBevel > 1e-4) {
        float2 offR = evalSnellOffset(N, max(1.0, uOptics.z - uOptics.w), uOptics.y);
        float2 offG = evalSnellOffset(N, uOptics.z, uOptics.y);
        float2 offB = evalSnellOffset(N, uOptics.z + uOptics.w, uOptics.y);
        bg.r = uBackdrop.SampleLevel(uLinearSampler, saturate((basePx + offR) * invBackdrop), 0.0).r;
        bg.g = uBackdrop.SampleLevel(uLinearSampler, saturate((basePx + offG) * invBackdrop), 0.0).g;
        bg.b = uBackdrop.SampleLevel(uLinearSampler, saturate((basePx + offB) * invBackdrop), 0.0).b;
    } else {
        float2 offG = evalSnellOffset(N, uOptics.z, uOptics.y);
        bg = uBackdrop.SampleLevel(uLinearSampler, saturate((basePx + offG) * invBackdrop), 0.0).rgb;
    }

    float rawLuma = dot(bg, float3(0.2126, 0.7152, 0.0722));
    bg = saturate(lerp(float3(rawLuma, rawLuma, rawLuma), bg, uLighting.w));
    float3 tinted = lerp(bg, uTintRGBA.rgb, uTintRGBA.a * (1.0 - 0.65 * circleU));

    float om = 1.0 - cosT;
    float om2 = om * om;
    float fresnel = uLighting.x + (1.0 - uLighting.x) * (om2 * om2 * om);
    float rimWire = exp2(-edgeDist * 1.254517);
    float align = dot(smGrad, float2(-0.70710678, -0.70710678));
    float diagCatch = align > 0.0 ? align * sqrt(align) : (-align) * sqrt(-align) * 0.85;
    float gate = smoothstep(0.03, 0.72, rawLuma);
    float rimAmb = (0.10 + 0.24 * diagCatch) * rimWire * uLighting.y;
    float rimAdapt = ((0.68 + 0.55 * diagCatch) * uLighting.y + fresnel * 0.28) * rimWire;
    float rimTotal = rimAmb + rimAdapt * gate;
    float caustic = uLighting.z * (4.0 * circleU * (1.0 - circleU)) * (0.5 - 0.5 * align);

    float3 baseCol = tinted * (1.0 - caustic);
    float3 col = saturate(baseCol + rimTotal * lerp(float3(1.0, 1.0, 1.0), baseCol, 0.30));
    return float4(col * cov, cov);
}
