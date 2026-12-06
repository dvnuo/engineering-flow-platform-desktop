// Spark A08 · self-contained Web Component
(()=>{
if(customElements.get('efp-flame'))return;
const states=Object.freeze(["idle", "thinking", "focus", "running", "waiting", "done", "curious", "confused", "surprise", "excited", "wink", "laugh", "love", "shy", "cool", "sleep", "sad", "error"]),shapes=Object.freeze(["classic", "round", "tall", "low", "swift"]),events=Object.freeze({"ready": "idle", "request_started": "thinking", "context_reading": "focus", "tool_running": "running", "approval_required": "waiting", "task_succeeded": "done", "task_failed": "error", "task_cancelled": "idle", "approval_denied": "idle", "inactive": "sleep"});
class EfpFlame extends HTMLElement {
  static observedAttributes=['state','paused','bare','shape'];
  constructor(){
    super();
    this.attachShadow({mode:'open'}).innerHTML=`<style>:host{display:inline-block;width:64px;aspect-ratio:1;vertical-align:middle}svg{display:block;width:100%;height:100%}:host(:not([tile])) rect,:host([bare]) rect{display:none}</style>
    <svg viewBox="0 0 340 340" aria-hidden="true">
    <defs>
    <clipPath id="tile"><path d="M170 0 H225 C267 0 296 3 318 27 C337 48 340 75 340 115 V225 Q340 286 319 311 C299 336 268 340 225 340 H115 C72 340 41 336 21 311 Q0 286 0 225 V115 C0 75 3 48 22 27 C44 3 73 0 115 0Z"/></clipPath>

    <linearGradient id="sun" x2=".24" y2="1"><stop stop-color="#ffdb00"/><stop offset=".37" stop-color="#ff7811"/><stop offset=".72" stop-color="#ff351d"/><stop offset="1" stop-color="#f80724"/></linearGradient>
    <radialGradient id="rose" cx="102%" cy="82%" r="78%"><stop stop-color="#f324a3"/><stop offset=".5" stop-color="#ff297e" stop-opacity=".8"/><stop offset="1" stop-color="#ff476f" stop-opacity="0"/></radialGradient>
    </defs><g clip-path="url(#tile)"><rect width="340" height="340" fill="white"/><g id="form"><path id="body"/><path id="tint" fill="url(#rose)"/></g><g id="face" fill="white"></g><g id="extra"></g></g></svg>`;
    this.q=s=>this.shadowRoot.querySelector(s);
    
    this.time=0;this.since=0;this.blinkAt=-2;
    this.motion=matchMedia('(prefers-reduced-motion: reduce)');
    this.refresh=()=>{this.last=0;this.tick(0)};
    this.tick=now=>{
      cancelAnimationFrame(this.frame);
      if(!this.isConnected)return;
      const stop=this.hasAttribute('paused')||this.motion.matches||document.hidden;
      if(!stop&&now&&this.last&&now-this.last<31){this.frame=requestAnimationFrame(this.tick);return}
      const dt=stop||!now||!this.last?0:Math.min(.1,(now-this.last)/1000);
      this.last=now;this.time+=dt;this.since+=dt;
      this.draw(this.time,this.since);
      if(!stop)this.frame=requestAnimationFrame(this.tick);
    };
  }
  connectedCallback(){this.motion.addEventListener('change',this.refresh);document.addEventListener('visibilitychange',this.refresh);this.refresh()}
  disconnectedCallback(){cancelAnimationFrame(this.frame);this.motion.removeEventListener('change',this.refresh);document.removeEventListener('visibilitychange',this.refresh)}
  attributeChangedCallback(k,old,v){if(k==='state'&&old!==v){this.since=0;this.time=0;this.blinkAt=-2;}if(this.isConnected)this.refresh()}
  play(state,shape='auto'){
    if(!states.includes(state)||!(shape==='auto'||shapes.includes(shape)))throw new RangeError('Unknown Spark state or shape');
    this.time=this.since=0;this.blinkAt=-2;
    this.setAttribute('shape',shape);this.setAttribute('state',state);
    this.removeAttribute('paused');this.refresh();return this;
  }
  event(key){if(!Object.hasOwn(events,key))throw new RangeError('Unknown Spark event');return this.play(events[key])}
  pause(){this.setAttribute('paused','');return this}
  resume(){this.removeAttribute('paused');return this}
  blink(){this.blinkAt=this.time+.09}
  draw(t,u=t){
    const s=states.includes(this.getAttribute('state'))?this.getAttribute('state'):'idle';
    const run=s==='running',think=s==='thinking',done=s==='done';
    const {sin,cos,PI,exp}=Math, phase=PI*2*t/6;
    const beat=phase*(run?10:think?6:4),amp=run?1.75:think?1.2:1;
    const lift=done?24*exp(-3*u)*sin(10*u):0;
    const breath=5*sin(phase*2)+lift;
    const x=amp*(10*sin(beat)+4*sin(phase*7))+(run?9:0);
    const y=amp*(10*cos(beat)+4*sin(phase*9))-breath;
    const j=amp*9*sin(beat+1.5),k=amp*10*cos(beat+1.1)-breath;
    const d=`M42 370 C7 310 15 233 ${62+j*.4} ${168+k*.45} Q${73+j*.4} ${153+k*.45} ${74+j*.4} ${171+k*.45} Q75 184 85 ${195-breath}
    C${87+x*.5} ${132+y} ${161+x} ${59+y} ${222+x} ${80+y} Q${234+x} ${84+y} ${219+x} ${94+y}
    C${195+x} ${109+y} ${177+x*.6} ${134+y*.6} ${177+x*.38} ${157-breath}
    C${205+j} ${127+k} ${253+j} ${103+k} ${293+j} ${118+k} Q${305+j} ${123+k} ${292+j} ${134+k}
    C${271+j} ${155+k} ${261+j*.6} 180 ${267+j*.45} ${204-breath}
    Q${290-x*.45} ${180-y*.4} ${315-x*.45} ${183-y*.4} Q${325-x*.45} ${184-y*.4} ${320-x*.45} ${195-y*.4}
    C306 235 331 273 291 370Z`;
    this.q('#body').setAttribute('fill','url(#sun)');
    const profile={sleep:'low',shy:'low',sad:'low',error:'low',love:'round',laugh:'round',wink:'round',excited:'tall',surprise:'tall',focus:'swift',running:'swift',curious:'round',waiting:'low',done:'tall'};
    const shape=this.getAttribute('shape');
    const mode=shapes.includes(shape)?shape:(profile[s]||'classic');
    const w=sin(phase*3),h=cos(phase*4);
    const hop=s==='excited'||s==='laugh'?Math.max(0,sin(phase*5))*14:0;
    let path=d,sy=1,sx=1,tilt=0;
    if(mode==='low'){sy=.72+.03*w;sx=1.015}
    if(mode==='tall'){sy=1.09+.035*w;sx=.93}
    if(mode==='round'){
      path=`M55 368 C5 294 17 193 105 ${146+y*.6} Q142 ${124+y*.5} 153 ${98+y*.5} Q${166+x} ${68+y} ${190+x} ${94+y} Q${207+x} ${116+y} 201 155 Q${246+j} ${131+k} ${274+j} ${142+k} Q288 ${146+k} 276 161 Q258 181 267 194 Q340 258 291 368Z`;
    }
    if(mode==='swift'){
      path=`M47 372 Q-8 257 69 ${154+k*.4} Q79 142 80 163 L85 188 Q130 ${67+y} ${286+x*.5} ${74+y} Q305 ${76+y} 282 ${89+y} Q223 116 196 159 Q250 ${127+k} 315 ${150+k} Q328 ${154+k} 309 ${163+k} Q268 177 257 210 Q292 ${195-j} 321 ${207-j} Q332 214 315 228 C287 253 331 309 292 372Z`;
    }
    if(s==='curious'||s==='confused')tilt=7+3*w;
    if(s==='shy')tilt=-5;
    if(s==='error')tilt=3*exp(-2*u)*sin(30*u);
    this.q('#body').setAttribute('d',path);this.q('#tint').setAttribute('d',path);
    this.q('#form').setAttribute('transform',`translate(170 ${340-hop}) rotate(${tilt}) scale(${sx} ${sy}) translate(-170 -340)`);
    const close=Math.min(...[1.25,4.15,4.49].map(a=>Math.abs(t%6-a)),Math.abs(t-this.blinkAt));
    const open=.09+.91*sin(Math.min(1,close/.12)*PI/2)**2;
    const dx=think?15*Math.tanh(2.8*sin(phase*2)):run?-9:s==='curious'?12:s==='shy'?-9:0;
    const dy=340-69*sy-breath*.55-hop-(think?16:0)-lift*.4;
    const line=(d,width=12,c='white')=>`<path d="${d}" fill="none" stroke="${c}" stroke-width="${width}" stroke-linecap="round" stroke-linejoin="round"/>`;
    const oval=(x,y,a,b,c='white')=>`<ellipse cx="${x}" cy="${y}" rx="${a}" ry="${b}" fill="${c}"/>`;
    const at=(x,y,r,inner)=>`<g transform="translate(${x} ${y}) scale(${r})">${inner}</g>`;
    const star='<path fill="white" d="M0 -32Q4 -5 27 0Q4 5 0 32Q-4 5 -27 0Q-4 -5 0 -32Z"/>';
    const heart='<path fill="white" d="M0 24C-51 -9 -15 -40 0 -17C15 -40 51 -9 0 24Z"/>';
    const smile=line('M-17 5Q0 -22 17 5');
    const shut=line('M-17 0Q0 14 17 0',10);
    let face='',extra='';
    for(const a of [-1,1]){
      let e=oval(0,0,19,26*open);
      switch(s){
        case 'done':e=smile;break;
        case 'wink':if(a===1)e=line('M15 -13L-15 0L15 10',11);break;
        case 'excited':e=at(0,0,1+.14*h*a,star);break;
        case 'love':e=at(0,0,1+.095*sin(phase*5),heart);break;
        case 'laugh':e=line(`M${16*a} -15L${-13*a} 0L${16*a} 15`,11);break;
        case 'sleep':e=shut;break;
        case 'sad':e=line('M-15 9Q0 -11 15 9',10)+line(`M${-11*a} -20L${13*a} -10`,7);break;
        case 'shy':e=oval(0,0,14,16*open)+oval(a*19,16,17,6,'#ffb8a6');break;
        case 'surprise':e=oval(0,-5,23,29+2*h);break;
        case 'focus':e=line(`M${-17*a} 7L${16*a} -6`,14);break;
        case 'running':e=line('M-10 12L8 0L-10 -12',12);break;
        case 'error':e=line('M-13 -13L13 13M-13 13L13 -13',11);break;
        case 'confused':e=oval(0,0,a===1?12:21,(a===1?15:24)*open)+line(a===1?'M-15 -30Q0 -43 15 -36':'M-14 -37L9 -30',7);break;
        case 'curious':e=oval(0,0,a===1?21:14,(a===1?29:20)*open);break;
        case 'waiting':e=line('M-14 0H14',12);break;
        case 'thinking':e=oval(0,0,16,21*open);break;
      }
      face+=at(a*48,0,sy<.85?.84:1,e);
    }
    if(s==='cool')face='<path fill="#341f32" d="M-83 -17H83L76 10Q72 27 49 27Q21 27 16 9L12 -4H-12L-16 9Q-21 27 -49 27Q-72 27 -76 10Z"/>'+line('M-55 -6L-63 6M42 -6L34 6',5);
    if(s==='surprise')face+=oval(0,21,8,11+2*w);
    if(s==='laugh')face+='<path d="M-19 9H19Q15 29 0 29Q-15 29 -19 9"/>';
    if(s==='sad')face+=oval(62,21+7*w,5,8,'#b6edff');
    if(s==='sleep')for(let i=0;i<2;i++)extra+=at(65+i*40,138-i*41+6*w,.75+i*.18,line('M-12 -12H12L-12 12H12',7,'#ff8935'));
    if(s==='waiting'||think)for(let i=0;i<3;i++)extra+=oval(56+21*i,think?78:128,5,5+3*sin(phase*4-i),'#ff8226');
    if(s==='done'||s==='excited')extra+=at(60,102,.58+.14*w,star.replace('white','#ffb200'))+at(287,57,.37+.13*h,star.replace('white','#ff6936'));
    if(s==='love')extra+=at(78,110+7*w,.56,heart.replace('white','#ff4574'));
    const f=this.q('#face');f.setAttribute('transform',`translate(${165+dx} ${dy}) rotate(${tilt})`);
    if(face!==this.prev){f.innerHTML=face;this.prev=face}
    if(extra!==this.oldExtra){this.q('#extra').innerHTML=extra;this.oldExtra=extra}
  }
}
customElements.define('efp-flame',EfpFlame);

})();
