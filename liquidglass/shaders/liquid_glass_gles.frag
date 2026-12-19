#version 300 es
precision highp float;

// Santokki Carbon Physically-Grounded Liquid Glass Fragment Shader (OpenGL ES 3.0 / WebGL 2)
// Implements C2-continuous convex lens dome normals, Snell's-law radial magnification,
// rim-only chromatic dispersion, Schlick Fresnel studio sheen, dual opposing rim
// catchlights, focused internal caustic band + meniscus depth cushion, and IGN micro-dither.

in vec2 vLocalPx;
out vec4 outColor;

uniform sampler2D uBackdrop;
uniform vec4 uRectOriginAndSize; // (originX, originY, width, height)
uniform vec4 uBackdropAndShape;  // (backdropW, backdropH, cornerRadius, squircleN)
uniform vec4 uOptics;            // (bevelWidth, thickness, ior, dispersion)
uniform vec4 uTintRGBA;          // (r, g, b, a)
uniform vec4 uLighting;          // (fresnelF0, specularStrength, causticStrength, vibrancy)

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
    return (T.xy / max(-T.z, 0.25)) * thickness;
}

void main() {
    vec2 size = uRectOriginAndSize.zw;
    vec2 halfSize = size * 0.5;
    float radius = uBackdropAndShape.z;
    float bevelW = max(uOptics.x, 1.0);
    vec2 invBackdrop = 1.0 / max(uBackdropAndShape.xy, vec2(1.0));
    vec2 basePx = uRectOriginAndSize.xy + vLocalPx;

    // Pre-SDF flat-interior fast-path: skips evalSDF, discard, refraction,
    // dispersion, rim ALU, and mip derivatives for 95%+ of 1080p/4K/8K pixels.
    vec2 ap = abs(vLocalPx + vec2(0.5) - halfSize);
    vec2 dEdge = halfSize - ap;
    vec2 qCorner = ap - (halfSize - vec2(radius));
    if (min(dEdge.x, dEdge.y) >= bevelW && min(qCorner.x, qCorner.y) <= 0.0) {
        vec3 bg = textureLod(uBackdrop, clamp(basePx * invBackdrop, 0.0, 1.0), 0.0).rgb;
        float luma = dot(bg, vec3(0.2126, 0.7152, 0.0722));
        float vib = uLighting.w;
        bg = clamp(bg * vib + luma * (1.0 - vib), 0.0, 1.0);
        outColor = vec4(mix(bg, uTintRGBA.rgb, uTintRGBA.a), 1.0);
        return;
    }

    float sd;
    vec2 grad;
    evalSDF(vLocalPx, size, radius, uBackdropAndShape.w, sd, grad);

    float cov = clamp(0.5 - sd, 0.0, 1.0);
    if (cov <= 0.0) {
        discard;
    }

    float edgeDist = max(-sd, 0.0);
    float uBevel = clamp(1.0 - edgeDist / bevelW, 0.0, 1.0);
    float domeU = uBevel * sqrt(uBevel) * (1.28 - 0.28 * uBevel);
    float gradR = min(max(radius * 1.35, bevelW + 4.0), min(size.x, size.y) * 0.5);
    vec2 smGrad = grad;
    if (abs(gradR - radius) > 0.5) {
        float tmpSD;
        evalSDF(vLocalPx, size, gradR, uBackdropAndShape.w, tmpSD, smGrad);
    }
    float sinT = domeU * 0.93;
    float cosT = sqrt(max(0.0, 1.0 - sinT * sinT));
    vec3 N = vec3(smGrad * sinT, cosT);

    vec3 bg;
    if (uOptics.w > 1e-4 && uBevel > 1e-4) {
        vec2 offR = evalSnellOffset(N, max(1.0, uOptics.z - uOptics.w), uOptics.y);
        vec2 offG = evalSnellOffset(N, uOptics.z, uOptics.y);
        vec2 offB = evalSnellOffset(N, uOptics.z + uOptics.w, uOptics.y);
        bg.r = textureLod(uBackdrop, clamp((basePx + offR) * invBackdrop, 0.0, 1.0), 0.0).r;
        bg.g = textureLod(uBackdrop, clamp((basePx + offG) * invBackdrop, 0.0, 1.0), 0.0).g;
        bg.b = textureLod(uBackdrop, clamp((basePx + offB) * invBackdrop, 0.0, 1.0), 0.0).b;
    } else {
        vec2 offG = evalSnellOffset(N, uOptics.z, uOptics.y);
        bg = textureLod(uBackdrop, clamp((basePx + offG) * invBackdrop, 0.0, 1.0), 0.0).rgb;
    }

    float rawLuma = dot(bg, vec3(0.2126, 0.7152, 0.0722));
    bg = clamp(mix(vec3(rawLuma), bg, uLighting.w), 0.0, 1.0);
    vec3 tinted = mix(bg, uTintRGBA.rgb, uTintRGBA.a * (1.0 - 0.85 * domeU * domeU));

    float om = 1.0 - cosT;
    float om2 = om * om;
    float grazingFresnel = (1.0 - uLighting.x) * (om2 * om2 * om);

    float align = dot(smGrad, vec2(-0.58, -0.81461647));
    float keyPos = max(align, 0.0);
    float bncPos = max(-align, 0.0);
    float keyCatch = keyPos * sqrt(keyPos);
    float bounceCatch = bncPos * bncPos * 0.68;
    float dirCatch = keyCatch + bounceCatch;

    float rimWire = exp2(-edgeDist * 1.154156);
    float fresnelSheen = grazingFresnel * (0.42 + 0.88 * keyCatch + 0.30 * bounceCatch);
    float gate = smoothstep(0.03, 0.72, rawLuma);
    float rimAmb = ((0.16 + 0.56 * dirCatch) * rimWire + fresnelSheen * 0.48) * uLighting.y;
    float rimAdapt = ((0.58 + 0.72 * dirCatch) * rimWire + fresnelSheen * 0.95) * uLighting.y;
    float rimTotal = rimAmb + rimAdapt * gate;

    float focusBell = 4.0 * domeU * (1.0 - domeU);
    float causticGlow = uLighting.z * 0.85 * focusBell * (1.0 - domeU * 0.45) * (0.55 + 0.55 * bncPos);
    float wallBell = domeU * domeU * (1.0 - 0.35 * rimWire);
    float depthDark = uLighting.z * 0.95 * wallBell * (0.72 + 0.28 * bncPos);
    float causticMod = clamp(1.0 + causticGlow - depthDark, 0.65, 1.35);

    vec3 baseCol = clamp(tinted * causticMod, 0.0, 1.0);
    float dither = (fract(52.9829189 * fract(dot(vLocalPx, vec2(0.06711056, 0.00583715)))) - 0.5) * (1.0 / 255.0);
    vec3 col = clamp(baseCol + rimTotal * mix(vec3(1.0), baseCol, 0.28) + vec3(dither), 0.0, 1.0);
    outColor = vec4(col * cov, cov);
}
