// GLSL ES 3.00 fragment shaders for the NodeHive GPU field (see nh-webgl-graphics skill).
// Two kinds share the same uniforms; `kind` is compiled in via a #define so there is
// no runtime branch cost. Bayer-8 dither per Codrops (recursive, high-frequency, cheap).
// Palette arrives as uniforms (canvas cannot read CSS tokens); values mirror theme.css.

export const VERT_SRC = `#version 300 es
precision highp float;
// Fullscreen triangle from gl_VertexID — no vertex buffer, no attributes.
const vec2 verts[3] = vec2[3](vec2(-1.0, -1.0), vec2(3.0, -1.0), vec2(-1.0, 3.0));
void main() { gl_Position = vec4(verts[gl_VertexID], 0.0, 1.0); }`;

// `kindDefine` is "FLOWFIELD" or "GRADIENTFIELD"; prepended as `#define <kind> 1`.
export function fragSrc(kindDefine: "FLOWFIELD" | "GRADIENTFIELD"): string {
  return `#version 300 es
precision highp float;
#define ${kindDefine} 1
out vec4 fragColor;

uniform float uTime;
uniform vec2  uResolution;
uniform vec2  uMouse;        // device px, origin bottom-left; (<0,<0) = no pointer
uniform float uIntensity;    // 0..1 overall amplitude
uniform vec3  uAmber;
uniform vec3  uInk;
uniform vec3  uPaper;
uniform int   uRipple;       // 1 = pointer ripple feed enabled

float hash(vec2 p) {
  p = fract(p * vec2(123.34, 345.45));
  p += dot(p, p + 34.345);
  return fract(p.x * p.y);
}
float noise(vec2 p) {
  vec2 i = floor(p), f = fract(p);
  vec2 u = f * f * (3.0 - 2.0 * f);
  return mix(mix(hash(i), hash(i + vec2(1, 0)), u.x),
             mix(hash(i + vec2(0, 1)), hash(i + vec2(1, 1)), u.x), u.y);
}
float fbm(vec2 p) {
  float a = 0.5, s = 0.0;
  for (int i = 0; i < 5; i++) { s += a * noise(p); p *= 2.02; a *= 0.5; }
  return s;
}
// Recursive Bayer 8x8 ordered-dither mask.
float Bayer2(vec2 a) { a = floor(a); return fract(a.x / 2.0 + a.y * a.y * 0.75); }
#define Bayer4(a) (Bayer2(0.5 * (a)) * 0.25 + Bayer2(a))
#define Bayer8(a) (Bayer4(0.5 * (a)) * 0.25 + Bayer2(a))

void main() {
  vec2 frag = gl_FragCoord.xy;
  float aspect = uResolution.x / uResolution.y;
  vec2 uv = frag / uResolution;
  vec2 p = vec2(uv.x * aspect, uv.y);

#ifdef FLOWFIELD
  float t = uTime * 0.04;
  vec2 q = vec2(fbm(p * 2.2 + vec2(0.0, t)), fbm(p * 2.2 + vec2(5.2, -t)));
  float field = fbm(p * 2.6 + q * 1.8 + vec2(t * 1.5, 0.0));
  float inkAmt = 0.16;
  float hotAmt = 0.10;
#else // GRADIENTFIELD
  vec2 c = vec2(0.5 * aspect, 0.5) + 0.12 * vec2(sin(uTime * 0.05), cos(uTime * 0.04));
  float field = 1.0 - smoothstep(0.0, 1.1, distance(p, c));
  float inkAmt = 0.10;
  float hotAmt = 0.04;
#endif

  if (uRipple == 1 && uMouse.x > 0.0) {
    vec2 m = uMouse / uResolution;
    m.x *= aspect;
    float r = distance(p, m);
    field += 0.35 * exp(-pow(r * 6.0, 2.0));
  }

  float px = 2.0; // dither cell in device px
  float dith = Bayer8(frag / px) - 0.5;
  float lifted = field * uIntensity + dith * 0.55;
  float ink = smoothstep(0.45, 0.85, lifted);
  float hot = smoothstep(0.72, 0.98, lifted);

  vec3 col = mix(uPaper, uInk, ink * inkAmt);
  col = mix(col, uAmber, hot * hotAmt);
  // Vignette to paper so edges never fight overlaid copy.
  col = mix(uPaper, col, smoothstep(1.15, 0.2, distance(uv, vec2(0.5))));
  fragColor = vec4(col, 1.0);
}`;
}
