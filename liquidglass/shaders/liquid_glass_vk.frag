#version 450

// Santokki Physically-Inspired Liquid Glass Fragment Shader (Vulkan GLSL 450)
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
    float radius = u.backdropAndShape.z;
    float squircleN = u.backdropAndShape.w;
    float bevelW = max(u.optics.x, 1.0);
    vec2 invBackdrop = 1.0 / max(u.backdropAndShape.xy, vec2(1.0));
    vec2 basePx = u.rectOriginAndSize.xy + vLocalPx;

    // Pre-SDF flat-interior fast-path: skips evalSDF, discard, refraction,
    // dispersion, rim ALU, and mip derivatives for 95%+ of 1080p/4K/8K pixels.
    vec2 ap = abs(vLocalPx + vec2(0.5) - halfSize);
    vec2 dEdge = halfSize - ap;
    vec2 qCorner = ap - (halfSize - vec2(radius));
    if (min(dEdge.x, dEdge.y) >= bevelW && min(qCorner.x, qCorner.y) <= 0.0) {
        vec3 bg = applyVibrancy(textureLod(uBackdrop, clamp(basePx * invBackdrop, 0.0, 1.0), 0.0).rgb, u.lighting.w);
        outColor = vec4(mix(bg, u.tintRGBA.rgb, u.tintRGBA.a), 1.0);
        return;
    }

    float sd;
    vec2 grad;
    evalSDF(vLocalPx, size, radius, squircleN, sd, grad);

    float cov = clamp(0.5 - sd, 0.0, 1.0);
    if (cov <= 0.0) {
        discard;
    }

    float thickness = u.optics.y;
    float ior = u.optics.z;
    float disp = u.optics.w;
    float edgeDist = max(-sd, 0.0);

    float invBevel = 1.0 / bevelW;
    float uBevel = clamp(1.0 - edgeDist * invBevel, 0.0, 1.0);
    float circleU = 1.0 - sqrt(max(0.0, 1.0 - uBevel * uBevel));
    float gradR = min(radius * 1.5, min(size.x, size.y) * 0.5);
    vec2 smGrad = grad;
    if (abs(gradR - radius) > 0.5) {
        float tmpSD;
        evalSDF(vLocalPx, size, gradR, squircleN, tmpSD, smGrad);
    }
    float sinT = circleU * 0.88;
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
    vec3 tinted = mix(bg, u.tintRGBA.rgb, u.tintRGBA.a * (1.0 - 0.65 * circleU));

    // Schlick Fresnel + backdrop-lit adaptive ~1.15px specular rim wire.
    float om = 1.0 - cosT;
    float om2 = om * om;
    float fresnel = u.lighting.x + (1.0 - u.lighting.x) * (om2 * om2 * om);

    float rimWire = exp2(-edgeDist * 1.254517);
    float align = dot(smGrad, vec2(-0.70710678, -0.70710678));
    float diagCatch = align > 0.0 ? align * sqrt(align) : (-align) * sqrt(-align) * 0.85;
    float gate = smoothstep(0.03, 0.72, rawLuma);
    float rimAmb = (0.10 + 0.24 * diagCatch) * rimWire * u.lighting.y;
    float rimAdapt = ((0.68 + 0.55 * diagCatch) * u.lighting.y + fresnel * 0.28) * rimWire;
    float rimTotal = rimAmb + rimAdapt * gate;
    float caustic = u.lighting.z * (4.0 * circleU * (1.0 - circleU)) * (0.5 - 0.5 * align);

    vec3 baseCol = tinted * (1.0 - caustic);
    vec3 rimTint = mix(vec3(1.0), baseCol, 0.30);
    vec3 col = clamp(baseCol + rimTotal * rimTint, 0.0, 1.0);
    outColor = vec4(col * cov, cov);
}
