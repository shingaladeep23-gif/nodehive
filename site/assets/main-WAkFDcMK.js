const U=`#version 300 es
precision highp float;
// Fullscreen triangle from gl_VertexID — no vertex buffer, no attributes.
const vec2 verts[3] = vec2[3](vec2(-1.0, -1.0), vec2(3.0, -1.0), vec2(-1.0, 3.0));
void main() { gl_Position = vec4(verts[gl_VertexID], 0.0, 1.0); }`;function W(n){return`#version 300 es
precision highp float;
#define ${n} 1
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
}`}const K=[1,.7,0],X=[.06,.06,.07],Y=[.95,.95,.955];function z(n,i={}){const e=n.getContext("webgl2",{antialias:!1,alpha:!0,premultipliedAlpha:!1,powerPreference:"low-power"});if(!e)return{destroy(){},supported:!1};const f=typeof window.matchMedia=="function"&&window.matchMedia("(prefers-reduced-motion: reduce)").matches,m=typeof window.matchMedia=="function"&&window.matchMedia("(pointer: fine)").matches,P=i.dprCap??2,O=(i.kind??"flowfield")==="gradientField"?"GRADIENTFIELD":"FLOWFIELD",p=(o,r)=>{const s=e.createShader(o);return s?(e.shaderSource(s,r),e.compileShader(s),e.getShaderParameter(s,e.COMPILE_STATUS)?s:(console.warn("[glField] shader compile:",e.getShaderInfoLog(s)),e.deleteShader(s),null)):null},_=p(e.VERTEX_SHADER,U),S=p(e.FRAGMENT_SHADER,W(O)),u=e.createProgram();if(!_||!S||!u)return{destroy(){},supported:!1};if(e.attachShader(u,_),e.attachShader(u,S),e.linkProgram(u),!e.getProgramParameter(u,e.LINK_STATUS))return console.warn("[glField] link:",e.getProgramInfoLog(u)),{destroy(){},supported:!1};e.useProgram(u);const g=e.createVertexArray();e.bindVertexArray(g);const c=o=>e.getUniformLocation(u,o),y=c("uTime"),l=c("uResolution"),a=c("uMouse"),x=c("uIntensity"),E=c("uAmber"),C=c("uInk"),T=c("uPaper"),F=c("uRipple"),k=!!i.ripple&&!f&&m;e.uniform3fv(E,i.amber??K),e.uniform3fv(C,i.ink??X),e.uniform3fv(T,i.paper??Y),e.uniform1f(x,i.intensity??.9),e.uniform1i(F,k?1:0);const h=[-1,-1],q=o=>{const r=n.getBoundingClientRect();if(r.width===0||r.height===0)return;const s=n.width/r.width,w=n.height/r.height;h[0]=(o.clientX-r.left)*s,h[1]=(r.height-(o.clientY-r.top))*w},A=()=>{h[0]=-1,h[1]=-1};k&&(window.addEventListener("pointermove",q,{passive:!0}),window.addEventListener("pointerleave",A,{passive:!0}));const R=()=>{const o=Math.min(window.devicePixelRatio||1,P),r=Math.max(1,Math.floor(n.clientWidth*o)),s=Math.max(1,Math.floor(n.clientHeight*o));(n.width!==r||n.height!==s)&&(n.width=r,n.height=s),e.viewport(0,0,n.width,n.height),e.uniform2f(l,n.width,n.height)},I=typeof ResizeObserver<"u"?new ResizeObserver(()=>R()):null;I?.observe(n),R();let v=0,b=!1;const N=performance.now(),L=o=>{e.uniform1f(y,(o-N)/1e3),e.uniform2f(a,h[0],h[1]),e.drawArrays(e.TRIANGLES,0,3)},B=o=>{L(o),b&&(v=requestAnimationFrame(B))},M=()=>{b||f||(b=!0,v=requestAnimationFrame(B))},t=()=>{b=!1,v&&cancelAnimationFrame(v),v=0},d=typeof IntersectionObserver<"u"?new IntersectionObserver(o=>{const r=o[0];if(f){R(),L(performance.now());return}r.isIntersecting?M():t()},{threshold:.01}):null;return d?d.observe(n):f?L(performance.now()):M(),{supported:!0,destroy(){t(),d?.disconnect(),I?.disconnect(),k&&(window.removeEventListener("pointermove",q),window.removeEventListener("pointerleave",A)),e.getExtension("WEBGL_lose_context")?.loseContext()}}}const j="rgba(15,16,18,0.30)",$="rgba(15,16,18,0.08)",J="#ffb300",G="rgba(255,179,0,",Q={desktop:90,tablet:55,mobile:36,lowPower:24};function Z(){if(typeof window>"u")return"mobile";const n=typeof window.matchMedia=="function"&&window.matchMedia("(pointer: coarse)").matches,i=typeof navigator<"u"&&navigator.hardwareConcurrency?navigator.hardwareConcurrency:4,e=window.innerWidth;return i<=4&&(n||e<700)?"lowPower":e<700?"mobile":e<1100||n?"tablet":"desktop"}function ee(){return typeof window<"u"&&typeof window.matchMedia=="function"&&window.matchMedia("(prefers-reduced-motion: reduce)").matches}function te(n,i={}){const e=n.getContext("2d");if(!e)return{destroy(){}};const f=Z(),m=f==="lowPower",P=i.nodeCount??Q[f],O=i.linkDistance??(f==="desktop"?130:110),p=i.ignitionRadius??150,_=i.liveFraction??.08,S=O*O,u=m?1.5:2;let g=Math.min(typeof window<"u"&&window.devicePixelRatio||1,u),c=0,y=0,l=[];const a={x:-9999,y:-9999,active:!1};let x=0,E=!1,C=!0,T=!0;const F=ee();function k(){l=[];for(let t=0;t<P;t++)l.push({x:Math.random()*c,y:Math.random()*y,vx:(Math.random()-.5)*.12,vy:(Math.random()-.5)*.12,r:1.1+Math.random()*1.3,live:Math.random()<_});!l.some(t=>t.live)&&l.length>0&&(l[0].live=!0)}function h(){const t=n.getBoundingClientRect();c=Math.max(1,Math.round(t.width)),y=Math.max(1,Math.round(t.height)),g=Math.min(typeof window<"u"&&window.devicePixelRatio||1,u),n.width=Math.round(c*g),n.height=Math.round(y*g),e.setTransform(g,0,0,g,0,0)}function q(){for(const t of l){if(t.x+=t.vx,t.y+=t.vy,t.x<-20?t.x=c+20:t.x>c+20&&(t.x=-20),t.y<-20?t.y=y+20:t.y>y+20&&(t.y=-20),a.active){const o=a.x-t.x,r=a.y-t.y,s=o*o+r*r;if(s<p*p&&s>1){const w=Math.sqrt(s),D=(1-w/p)*.06;t.vx+=o/w*D,t.vy+=r/w*D}}t.vx*=.985,t.vy*=.985,Math.hypot(t.vx,t.vy)<.03&&(t.vx+=(Math.random()-.5)*.02,t.vy+=(Math.random()-.5)*.02)}}function A(){e.clearRect(0,0,c,y),e.lineWidth=1,e.strokeStyle=$;for(let t=0;t<l.length;t++){const d=l[t];for(let o=t+1;o<l.length;o++){const r=l[o],s=d.x-r.x,w=d.y-r.y,D=s*s+w*w;if(D<S){const H=1-D/S;e.globalAlpha=H*.9,e.beginPath(),e.moveTo(d.x,d.y),e.lineTo(r.x,r.y),e.stroke()}}}if(e.globalAlpha=1,a.active){const t=e.createRadialGradient(a.x,a.y,0,a.x,a.y,p);t.addColorStop(0,G+"0.12)"),t.addColorStop(1,G+"0)"),e.fillStyle=t,e.beginPath(),e.arc(a.x,a.y,p,0,Math.PI*2),e.fill()}for(const t of l){let d=t.live;if(a.active){const o=a.x-t.x,r=a.y-t.y;o*o+r*r<(p*.55)**2&&(d=!0)}if(d){const o=e.createRadialGradient(t.x,t.y,0,t.x,t.y,t.r*5);o.addColorStop(0,G+"0.35)"),o.addColorStop(1,G+"0)"),e.fillStyle=o,e.beginPath(),e.arc(t.x,t.y,t.r*5,0,Math.PI*2),e.fill(),e.fillStyle=J}else e.fillStyle=j;e.beginPath(),e.arc(t.x,t.y,t.r,0,Math.PI*2),e.fill()}}function R(){E&&(q(),A(),x=window.requestAnimationFrame(R))}function I(){E||F||!C||!T||(E=!0,x=window.requestAnimationFrame(R))}function v(){E=!1,x&&(window.cancelAnimationFrame(x),x=0)}function b(t){const d=n.getBoundingClientRect();a.x=t.clientX-d.left,a.y=t.clientY-d.top,a.active=!0}function N(){a.active=!1,a.x=-9999,a.y=-9999}function L(){C=document.visibilityState==="visible",C?I():v()}function B(){h(),F&&A()}const M=typeof IntersectionObserver<"u"?new IntersectionObserver(t=>{T=t[0]?.isIntersecting??!0,T?I():v()},{threshold:0}):null;return h(),k(),window.addEventListener("resize",B,{passive:!0}),n.addEventListener("pointermove",b,{passive:!0}),n.addEventListener("pointerleave",N,{passive:!0}),document.addEventListener("visibilitychange",L),M&&M.observe(n),F?A():I(),{destroy(){v(),window.removeEventListener("resize",B),n.removeEventListener("pointermove",b),n.removeEventListener("pointerleave",N),document.removeEventListener("visibilitychange",L),M&&M.disconnect(),l=[]}}}const ne=typeof window.matchMedia=="function"&&window.matchMedia("(prefers-reduced-motion: reduce)").matches;function oe(){const n=document.getElementById("hero-field");if(!(n instanceof HTMLCanvasElement))return;z(n,{kind:"flowfield",ripple:!0,intensity:.9}).supported||te(n)}function ie(){const n=document.getElementById("divider-field");n instanceof HTMLCanvasElement&&z(n,{kind:"gradientField",ripple:!1,intensity:.3})}function re(){const n=Array.from(document.querySelectorAll("[data-reveal]"));if(n.length===0)return;if(ne||typeof IntersectionObserver>"u"){for(const e of n)e.classList.add("is-revealed");return}const i=new IntersectionObserver((e,f)=>{for(const m of e)m.isIntersecting&&(m.target.classList.add("is-revealed"),f.unobserve(m.target))},{rootMargin:"0px 0px -10% 0px",threshold:.05});for(const e of n)i.observe(e)}function ae(){const n=document.getElementById("nav-toggle"),i=document.getElementById("nav-menu");!n||!i||n.addEventListener("click",()=>{const e=i.classList.toggle("is-open");n.setAttribute("aria-expanded",e?"true":"false")})}function se(){const n=document.querySelectorAll("[data-copy]");for(const i of Array.from(n))i.addEventListener("click",()=>{const e=i.getAttribute("data-copy");if(!e)return;const m=document.querySelector(e)?.textContent?.trim();!m||!navigator.clipboard||navigator.clipboard.writeText(m).then(()=>{const P=i.textContent;i.textContent="copied",window.setTimeout(()=>{i.textContent=P},1400)})})}function V(){oe(),ie(),re(),ae(),se()}document.readyState==="loading"?document.addEventListener("DOMContentLoaded",V,{once:!0}):V();
