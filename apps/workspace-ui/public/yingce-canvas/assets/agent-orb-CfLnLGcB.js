import{n as e,o as t}from"./rolldown-runtime-DAXXjFlN.js";import{X as n,st as r}from"./vendor-react-CZ21c_UE.js";import{Cu as i,df as a,ff as o,wu as s}from"./app-bootstrap-Bm0mib8x.js";var c=e((()=>{}));function l({size:e=56,color:t=`#6d5dfc`,className:n}){let r=(0,d.useRef)(null),[i,o]=(0,d.useState)(!1);return(0,d.useEffect)(()=>{let e=r.current;if(!e)return;let n=e.getContext(`webgl`,{alpha:!0,antialias:!0,premultipliedAlpha:!0});if(!n){o(!0);return}let i=(e,t)=>{let r=n.createShader(e);if(!r)throw Error(`无法创建 Fluid Orb shader`);if(n.shaderSource(r,t),n.compileShader(r),!n.getShaderParameter(r,n.COMPILE_STATUS)){let e=n.getShaderInfoLog(r)||`未知 shader 错误`;throw n.deleteShader(r),Error(e)}return r},a=0,s=()=>{},c=null,l=null,d=null,f=null;try{if(l=i(n.VERTEX_SHADER,p),d=i(n.FRAGMENT_SHADER,m),c=n.createProgram(),!c)throw Error(`无法创建 Fluid Orb program`);if(n.attachShader(c,l),n.attachShader(c,d),n.linkProgram(c),!n.getProgramParameter(c,n.LINK_STATUS))throw Error(n.getProgramInfoLog(c)||`Fluid Orb link 失败`);n.useProgram(c),f=n.createBuffer(),n.bindBuffer(n.ARRAY_BUFFER,f),n.bufferData(n.ARRAY_BUFFER,new Float32Array([-1,-1,1,-1,-1,1,-1,1,1,-1,1,1]),n.STATIC_DRAW);let r=n.getAttribLocation(c,`a_position`);n.enableVertexAttribArray(r),n.vertexAttribPointer(r,2,n.FLOAT,!1,0,0);let o=n.getUniformLocation(c,`u_resolution`),h=n.getUniformLocation(c,`u_time`),g=n.getUniformLocation(c,`u_color`),[_,v,y]=u(t);n.uniform3f(g,_/255,v/255,y/255);let b=window.matchMedia(`(prefers-reduced-motion: reduce)`),x=performance.now(),S=e.clientWidth,C=e.clientHeight,w=!0,T=t=>{a=0;let r=Math.min(window.devicePixelRatio||1,2),i=Math.max(1,Math.round(S*r)),s=Math.max(1,Math.round(C*r));(e.width!==i||e.height!==s)&&(e.width=i,e.height=s),n.viewport(0,0,i,s),n.clearColor(0,0,0,0),n.clear(n.COLOR_BUFFER_BIT),n.uniform2f(o,i,s),n.uniform1f(h,b.matches?.8:(t-x)/1e3),n.drawArrays(n.TRIANGLES,0,6),!b.matches&&w&&document.visibilityState!==`hidden`&&(a=window.requestAnimationFrame(T))},E=()=>{window.cancelAnimationFrame(a),a=w&&document.visibilityState!==`hidden`?window.requestAnimationFrame(T):0},D=typeof ResizeObserver>`u`?null:new ResizeObserver(([e])=>{S=e.contentRect.width,C=e.contentRect.height,b.matches&&E()});D?.observe(e);let O=typeof IntersectionObserver>`u`?null:new IntersectionObserver(([e])=>{w=e.isIntersecting,E()});O?.observe(e),document.addEventListener(`visibilitychange`,E),b.addEventListener(`change`,E),s=()=>{b.removeEventListener(`change`,E),document.removeEventListener(`visibilitychange`,E),D?.disconnect(),O?.disconnect()},E()}catch(e){console.warn(`Fluid Orb WebGL 初始化失败，已切换为 CSS 降级效果`,e),o(!0)}return()=>{window.cancelAnimationFrame(a),s(),f&&n.deleteBuffer(f),c&&n.deleteProgram(c),l&&n.deleteShader(l),d&&n.deleteShader(d)}},[t]),(0,f.jsxs)(`span`,{className:a(`fluid-orb`,i&&`is-fallback`,n),style:{width:e,height:e,"--fluid-orb-color":t},"aria-hidden":`true`,children:[(0,f.jsx)(`canvas`,{ref:r}),i?(0,f.jsx)(`span`,{className:`fluid-orb-fallback`}):null]})}function u(e){let t=e.trim().replace(/^#/,``),n=t.length===3?t.split(``).map(e=>e+e).join(``):t,r=Number.parseInt(n,16);return!Number.isFinite(r)||n.length!==6?[109,93,252]:[r>>16&255,r>>8&255,r&255]}var d,f,p,m,h=e((()=>{d=t(r(),1),o(),c(),f=n(),p=`
attribute vec2 a_position;
void main() {
  gl_Position = vec4(a_position, 0.0, 1.0);
}`,m=`
precision highp float;
uniform vec2 u_resolution;
uniform float u_time;
uniform vec3 u_color;

vec3 mod289(vec3 x) { return x - floor(x * (1.0 / 289.0)) * 289.0; }
vec4 mod289(vec4 x) { return x - floor(x * (1.0 / 289.0)) * 289.0; }
vec4 permute(vec4 x) { return mod289(((x * 34.0) + 1.0) * x); }
vec4 taylorInvSqrt(vec4 r) { return 1.79284291400159 - 0.85373472095314 * r; }

float snoise(vec3 v) {
  const vec2 C = vec2(1.0 / 6.0, 1.0 / 3.0);
  const vec4 D = vec4(0.0, 0.5, 1.0, 2.0);
  vec3 i = floor(v + dot(v, C.yyy));
  vec3 x0 = v - i + dot(i, C.xxx);
  vec3 g = step(x0.yzx, x0.xyz);
  vec3 l = 1.0 - g;
  vec3 i1 = min(g.xyz, l.zxy);
  vec3 i2 = max(g.xyz, l.zxy);
  vec3 x1 = x0 - i1 + C.xxx;
  vec3 x2 = x0 - i2 + C.yyy;
  vec3 x3 = x0 - D.yyy;
  i = mod289(i);
  vec4 p = permute(permute(permute(
      i.z + vec4(0.0, i1.z, i2.z, 1.0))
    + i.y + vec4(0.0, i1.y, i2.y, 1.0))
    + i.x + vec4(0.0, i1.x, i2.x, 1.0));
  float n_ = 0.142857142857;
  vec3 ns = n_ * D.wyz - D.xzx;
  vec4 j = p - 49.0 * floor(p * ns.z * ns.z);
  vec4 x_ = floor(j * ns.z);
  vec4 y_ = floor(j - 7.0 * x_);
  vec4 x = x_ * ns.x + ns.yyyy;
  vec4 y = y_ * ns.x + ns.yyyy;
  vec4 h = 1.0 - abs(x) - abs(y);
  vec4 b0 = vec4(x.xy, y.xy);
  vec4 b1 = vec4(x.zw, y.zw);
  vec4 s0 = floor(b0) * 2.0 + 1.0;
  vec4 s1 = floor(b1) * 2.0 + 1.0;
  vec4 sh = -step(h, vec4(0.0));
  vec4 a0 = b0.xzyw + s0.xzyw * sh.xxyy;
  vec4 a1 = b1.xzyw + s1.xzyw * sh.zzww;
  vec3 p0 = vec3(a0.xy, h.x);
  vec3 p1 = vec3(a0.zw, h.y);
  vec3 p2 = vec3(a1.xy, h.z);
  vec3 p3 = vec3(a1.zw, h.w);
  vec4 norm = taylorInvSqrt(vec4(dot(p0, p0), dot(p1, p1), dot(p2, p2), dot(p3, p3)));
  p0 *= norm.x; p1 *= norm.y; p2 *= norm.z; p3 *= norm.w;
  vec4 m = max(0.6 - vec4(dot(x0, x0), dot(x1, x1), dot(x2, x2), dot(x3, x3)), 0.0);
  m *= m;
  return 42.0 * dot(m * m, vec4(dot(p0, x0), dot(p1, x1), dot(p2, x2), dot(p3, x3)));
}

float fbm(vec3 p) {
  float value = 0.0;
  float amplitude = 0.5;
  for (int i = 0; i < 5; i++) {
    value += amplitude * snoise(p);
    p *= 2.0;
    amplitude *= 0.5;
  }
  return value;
}

void main() {
  // Center on the pixel grid. Dividing by the canvas size and then
  // stretching x by the aspect ratio shifts the disc whenever the
  // backing store is not square (border box, DPR rounding).
  vec2 p = (gl_FragCoord.xy - u_resolution.xy * 0.5) / (0.5 * min(u_resolution.x, u_resolution.y));
  float r = length(p);
  if (r > 1.0) discard;
  float y = p.y * 0.5 + 0.5;
  float t = u_time * 0.18;
  float n1 = fbm(vec3(p * 1.28, t));
  float n2 = fbm(vec3(p * 2.35 + n1 * 0.55, t * 1.22));
  float shape = smoothstep(1.0, 0.16, r + n2 * 0.2);
  float topGlow = smoothstep(0.16, 0.92, y);
  vec3 white = vec3(1.0);
  vec3 color = mix(u_color * 0.66, u_color * 1.17, n1 * 0.5 + 0.5);
  color = mix(color, white, topGlow * 0.96);
  color += vec3(0.11, 0.06, 0.17) * max(n2, 0.0) * (1.0 - topGlow);
  float rim = smoothstep(0.78, 0.99, r);
  color = mix(color, white, rim * 0.2);
  gl_FragColor = vec4(color, shape);
}`}));function g(e){return e===`running`||e===`queued`?`work`:e===`completed`?`done`:`idle`}function _({size:e=60,state:t=`idle`,color:n,className:r}){let i=s()?.agentOrb;return i?(0,v.jsx)(i,{size:e,state:t,className:r}):(0,v.jsx)(l,{size:e,color:n,className:r})}var v,y=e((()=>{h(),i(),v=n()}));export{g as n,y as r,_ as t};