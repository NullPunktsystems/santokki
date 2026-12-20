#version 450

// Santokki Carbon Physically-Grounded Liquid Glass Fragment Shader (Vulkan GLSL 450)
// Implements C2-continuous convex lens dome normals, Snell's-law radial magnification,
// rim-only chromatic dispersion, Schlick Fresnel studio sheen, dual opposing rim
// catchlights, focused internal caustic band + meniscus depth cushion, and IGN micro-dither.
// Matches liquidglass.Engine CPU reference oracle 1:1.

layout(location = 0) in vec2 vLocalPx;
layout(location = 0) out vec4 outColor;

layout(set = 0, binding = 0) uniform sampler2D uBackdrop;

layout(std140, set = 0, binding = 1) uniform LiquidGlassUBO {
    vec4 rectOriginAndSize; // (originX, originY, width, height)
    vec4 backdropAndShape;  // (backdropW, backdropH, cornerRadius, squircleN)
    vec4 optics;            // (bevelWidth, thickness, ior, dispersion)
    vec4 tintRGBA;          // (r, g, b, a)
    vec4 lighting;          // (fresnelF0, specularStrength, causticStrength, vibrancy)
} u;

void evalSDF(vec2 localPx, vec2 size, float radius, float squircleN, out float sd, out vec2 grad) {
    vec2 halfSize = size * 0.5;
    vec2 p = localPx + vec2(0.5) - halfSize;
    vec2 s = vec2(p.x < 0.0 ? -1.0 : 1.0, p.y < 0.0 ? -1.0 : 1.0);
    vec2 q = abs(p) - (halfSize - vec2(radius));
    if (q.x > 0.0 && q.y > 0.0) {
        if (squircleN <= 2.01) {
            float d = length(q);
            sd = d - radius;
            grad = d > 1e-6 ? (s * q / d) : vec2(0.0);
            return;
        }
        if (squircleN >= 3.99 && squircleN <= 4.01) {
            vec2 q2 = q * q;
            float d = sqrt(sqrt(q2.x * q2.x + q2.y * q2.y));
            sd = d - radius;
            vec2 g = q2 * q;
            float gl = length(g);
            grad = gl > 1e-6 ? (s * g / gl) : vec2(0.0);
            return;
        }
        float d = pow(pow(q.x, squircleN) + pow(q.y, squircleN), 1.0 / squircleN);
        sd = d - radius;
        vec2 g = vec2(pow(q.x, squircleN - 1.0), pow(q.y, squircleN - 1.0));
        float gl = length(g);
        grad = gl > 1e-6 ? (s * g / gl) : vec2(0.0);
        return;
    }
    if (q.x > q.y) {
        sd = q.x - radius;
        grad = vec2(s.x, 0.0);
    } else {
        sd = q.y - radius;
        grad = vec2(0.0, s.y);
    }
}

vec2 evalSnellOffset(vec3 N, float ior, float thickness) {
    if (ior <= 1.0001 || thickness <= 0.0) {
        return vec2(0.0);
    }
    float eta = 1.0 / ior;
    vec3 T = refract(vec3(0.0, 0.0, -1.0), N, eta);
    float denom = max(-T.z, 0.25);
    return (T.xy / denom) * thickness;
}

vec3 applyVibrancy(vec3 rgb, float vib) {
    float luma = dot(rgb, vec3(0.2126, 0.7152, 0.0722));
    return clamp(mix(vec3(luma), rgb, vib), 0.0, 1.0);
}

void main() {
    vec2 size = u.rectOriginAndSize.zw;
    vec2 halfSize = size * 0.5;
    float minDim = min(size.x, size.y);
    float radius = clamp(u.backdropAndShape.z, 0.0, minDim * 0.5);
    float squircleN = u.backdropAndShape.w;
    float maxBevel = max(1.0, 0.26 * minDim);
    float bevelW = clamp(min(u.optics.x, maxBevel), 1.0, maxBevel);
    float thickness = min(u.optics.y, max(1.0, 0.85 * minDim));
    vec2 invBackdrop = 1.0 / max(u.backdropAndShape.xy, vec2(1.0));
    vec2 basePx = u.rectOriginAndSize.xy + vLocalPx;

    // Subtle internal overhead studio dome reflection sheen (0.08 -> 0.00 over top 28% + bottom bounce).
    float vY = clamp((vLocalPx.y + 0.5) / max(size.y, 1.0), 0.0, 1.0);
    float topGlow = pow(max(1.0 - vY * 3.5714, 0.0), 1.8) * 0.08;
    float botBounce = pow(max((vY - 0.60) / 0.40, 0.0), 2.2) * 0.025;
    vec3 domeSheen = vec3(0.86, 0.92, 1.0) * topGlow + vec3(0.78, 0.86, 0.98) * botBounce;

    // Pre-SDF flat-interior fast-path: skips evalSDF, discard, refraction,
    // dispersion, rim ALU, and mip derivatives for 95%+ of 1080p/4K/8K pixels.
    vec2 ap = abs(vLocalPx + vec2(0.5) - halfSize);
    vec2 dEdge = halfSize - ap;
    vec2 qCorner = ap - (halfSize - vec2(radius));
    if (min(dEdge.x, dEdge.y) >= bevelW + 0.6 && min(qCorner.x, qCorner.y) <= 0.0) {
        vec3 bg = applyVibrancy(textureLod(uBackdrop, clamp(basePx * invBackdrop, 0.0, 1.0), 0.0).rgb, u.lighting.w);
        outColor = vec4(clamp(mix(bg, u.tintRGBA.rgb, u.tintRGBA.a) + domeSheen, 0.0, 1.0), 1.0);
        return;
    }

    float sd;
    vec2 grad;
    evalSDF(vLocalPx, size, radius, squircleN, sd, grad);

    if (sd >= 3.2) {
        discard;
    }
    float aa = max(fwidth(sd), 1.0);
    float cov = smoothstep(0.65 * aa, -0.65 * aa, sd);
    float shDist = max(sd - 0.45 * max(grad.y, 0.0), 0.0);
    float shadowA = 0.12 * exp2(-shDist * shDist * 0.55) * (1.0 - cov);
    if (cov <= 0.0) {
        if (shadowA < (0.5 / 255.0)) {
            discard;
        }
        outColor = vec4(0.0, 0.0, 0.0, shadowA);
        return;
    }

    float ior = u.optics.z;
    float disp = u.optics.w;
    float edgeDist = max(-sd, 0.0);

    // C2-continuous quintic bevel profile (zero discontinuity at edgeDist == bevelW).
    float tBev = clamp(edgeDist / bevelW, 0.0, 1.0);
    float uBevel = 1.0 - tBev;
    float domeU = 1.0 - tBev * tBev * tBev * (tBev * (6.0 * tBev - 15.0) + 10.0);
    float gradR = min(max(radius * 1.35, bevelW + 4.0), minDim * 0.5);
    vec2 smGrad = grad;
    if (abs(gradR - radius) > 0.5) {
        float tmpSD;
        evalSDF(vLocalPx, size, gradR, squircleN, tmpSD, smGrad);
    }
    float sinT = domeU * 0.90;
    float cosT = sqrt(max(0.0, 1.0 - sinT * sinT));
    vec3 N = vec3(smGrad * sinT, cosT);

    vec3 bg;
    if (disp > 1e-4 && uBevel > 1e-4) {
        vec2 offR = evalSnellOffset(N, max(1.0, ior - disp), thickness);
        vec2 offG = evalSnellOffset(N, ior, thickness);
        vec2 offB = evalSnellOffset(N, ior + disp, thickness);
        bg.r = textureLod(uBackdrop, clamp((basePx + offR) * invBackdrop, 0.0, 1.0), 0.0).r;
        bg.g = textureLod(uBackdrop, clamp((basePx + offG) * invBackdrop, 0.0, 1.0), 0.0).g;
        bg.b = textureLod(uBackdrop, clamp((basePx + offB) * invBackdrop, 0.0, 1.0), 0.0).b;
    } else {
        vec2 offG = evalSnellOffset(N, ior, thickness);
        bg = textureLod(uBackdrop, clamp((basePx + offG) * invBackdrop, 0.0, 1.0), 0.0).rgb;
    }

    float rawLuma = dot(bg, vec3(0.2126, 0.7152, 0.0722));
    bg = applyVibrancy(bg, u.lighting.w);
    vec3 tinted = mix(bg, u.tintRGBA.rgb, u.tintRGBA.a * (1.0 - 0.45 * domeU * domeU));

    // Schlick Fresnel sheen + dual opposing catchlights (top-left key + bottom-right bounce).
    float om = 1.0 - cosT;
    float om2 = om * om;
    float grazingFresnel = (1.0 - u.lighting.x) * (om2 * om2 * om);

    float align = dot(smGrad, vec2(-0.58, -0.81461647));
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

    // Focused internal caustic band + steep outer meniscus optical depth cushion.
    float focusBell = 4.0 * domeU * (1.0 - domeU);
    float causticGlow = u.lighting.z * 0.85 * focusBell * (1.0 - domeU * 0.45) * (0.55 + 0.55 * bncPos);
    float wallBell = domeU * domeU * (1.0 - 0.35 * rimWire);
    float depthDark = u.lighting.z * 0.95 * wallBell * (0.72 + 0.28 * bncPos);
    float causticMod = clamp(1.0 + causticGlow - depthDark, 0.65, 1.35);

    vec3 baseCol = clamp(tinted * causticMod + domeSheen, 0.0, 1.0);
    vec3 rimTint = mix(vec3(1.0), baseCol, 0.28);
    float dither = (fract(52.9829189 * fract(dot(vLocalPx, vec2(0.06711056, 0.00583715)))) - 0.5) * (1.0 / 255.0);
    vec3 col = clamp(baseCol + rimTotal * rimTint + vec3(dither), 0.0, 1.0);
    outColor = vec4(col * cov, clamp(cov + shadowA, 0.0, 1.0));
}
