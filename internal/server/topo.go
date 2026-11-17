package server

import (
	"net"
	"net/http"
	"sync"
)

// On-demand in-process server so the TUI can pop open the live web topology
// without the user starting `gcrun serve` separately. Started once, on an
// ephemeral localhost port; dies with the TUI process.
var (
	runOnce sync.Once
	runAddr string
	runErr  error
)

// EnsureRunning lazily starts the API+topo server on 127.0.0.1:<free port> and
// returns its address (host:port). Subsequent calls return the same address.
func EnsureRunning(defaultProject string) (string, error) {
	runOnce.Do(func() {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			runErr = err
			return
		}
		runAddr = ln.Addr().String()
		srv := New(defaultProject, "*")
		go func() { _ = http.Serve(ln, srv.Handler()) }()
	})
	return runAddr, runErr
}

func (s *Server) handleTopo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(topoHTML))
}

// topoHTML is the live, self-contained animated topology page. It reads
// ?name=&project= from the URL and pulls /api/services, /api/topology,
// /api/metrics to render + poll.
const topoHTML = `<!doctype html><html lang="ko"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>gcrun · topology</title>
<style>
:root{--bg:#0f1118;--panel:#171a26;--line:#242838;--text:#cad2e6;--dim:#6b7394;--dimmer:#3a4059;
--flow:#5cc8ff;--ok:#7ee081;--warn:#ffcf5c;--crit:#ff6b8a;--sql:#5b8cff;--redis:#ff7a90;--kafka:#b98cff;--elk:#ffb454;--lb:#4fd6c9;--bastion:#7ee081;--env:#5cc8ff;
--mono:ui-monospace,"SF Mono",Menlo,Consolas,monospace;--sans:system-ui,-apple-system,"Segoe UI",sans-serif}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--text);font-family:var(--sans)}
.wrap{border-top:3px solid var(--env);min-height:100vh;display:flex;flex-direction:column}
.head{display:flex;align-items:center;gap:14px;flex-wrap:wrap;padding:14px 18px;border-bottom:1px solid var(--line);background:linear-gradient(180deg,#181c29,#141824)}
.badge{font-family:var(--mono);font-weight:600;font-size:13px;color:#0f1118;background:var(--flow);padding:3px 9px;border-radius:6px}
.env{font-family:var(--mono);font-weight:700;font-size:12px;letter-spacing:.08em;color:#0f1118;background:var(--env);padding:4px 10px;border-radius:6px}
.title{font-size:15px;font-weight:600}.title .svc{color:#fff}.sub{font-family:var(--mono);font-size:12px;color:var(--dim)}
.chips{margin-left:auto;display:flex;gap:8px;flex-wrap:wrap}
.chip{font-family:var(--mono);font-size:11.5px;color:var(--dim);background:#12151f;border:1px solid var(--line);border-radius:7px;padding:4px 9px;display:flex;gap:6px;align-items:baseline}
.chip b{font-size:13px;color:var(--text);font-variant-numeric:tabular-nums}.chip.crit b{color:var(--crit)}.chip.ok b{color:var(--ok)}.chip.warn b{color:var(--warn)}
.prodwarn{display:none;align-items:center;gap:8px;padding:7px 18px;background:rgba(255,107,138,.12);border-bottom:1px solid rgba(255,107,138,.3);font-family:var(--mono);font-size:12px;color:var(--crit);font-weight:600}
.wrap.prod .prodwarn{display:flex}
canvas{display:block;width:100%;flex:1}
.foot{padding:8px 18px 12px;font-family:var(--mono);font-size:11px;color:var(--dimmer)}
.err{padding:40px;text-align:center;color:var(--crit);font-family:var(--mono)}
</style></head>
<body><div class="wrap" id="wrap">
<div class="head"><span class="badge">☁ gcrun</span><span class="env" id="env">…</span>
<div><div class="title">네트워크 토폴로지 — <span class="svc" id="svc">…</span></div><div class="sub" id="sub"></div></div>
<div class="chips" id="chips"></div></div>
<div class="prodwarn">⚠ PROD 환경을 보고 있습니다 — 변경 작업 주의</div>
<canvas id="c"></canvas>
<div class="foot" id="foot">live · /api 데이터 폴링</div></div>
<script>
const P=new URLSearchParams(location.search),NAME=P.get('name'),PROJ=P.get('project')||'';
const Q='?name='+encodeURIComponent(NAME||'')+(PROJ?'&project='+encodeURIComponent(PROJ):'');
const css=getComputedStyle(document.documentElement),C=n=>css.getPropertyValue(n).trim();
const cv=document.getElementById('c'),ctx=cv.getContext('2d');
let W=0,H=0,dpr=1,N={},E=[],parts=[],CRIT=false;
const KINDS=[['Cloud SQL','--sql'],['Redis','--redis'],['Kafka','--kafka'],['ELK','--elk'],['Internal LB','--lb'],['기타','--text']];
function resize(){W=cv.clientWidth;H=cv.clientHeight;dpr=Math.min(2,devicePixelRatio||1);cv.width=W*dpr;cv.height=H*dpr;ctx.setTransform(dpr,0,0,dpr,0,0);}
const px=n=>N[n].fx*W,py=n=>N[n].fy*H;
function ep(e){const ax=px(e.a),ay=py(e.a),bx=px(e.b),by=py(e.b);return{ax,ay,bx,by,cx:(ax+bx)/2,cy:(ay+by)/2-Math.abs(bx-ax)*.1}}
function at(p,t){const u=1-t;return{x:u*u*p.ax+2*u*t*p.cx+t*t*p.bx,y:u*u*p.ay+2*u*t*p.cy+t*t*p.by}}
function build(topo,svcSum,m){
  const isProd=/pro?d/.test(PROJ)||/pro?d/.test(NAME||'');
  document.documentElement.style.setProperty('--env',isProd?'#ff6b8a':'#5cc8ff');
  document.getElementById('env').textContent=isProd?'PROD':'DEV';
  document.getElementById('wrap').classList.toggle('prod',isProd);
  document.getElementById('svc').textContent=topo.Service||NAME;
  document.getElementById('sub').textContent=(PROJ||'')+' · '+(topo.VPC||'')+' · '+(topo.Ingress||'');
  // metrics
  const rb=(m&&m.ReqByClass)||{},last=a=>a&&a.length?a[a.length-1]:0;
  let total=0;for(const k in rb)total+=last(rb[k]);
  const err=total>0?last(rb['5xx'])/total*100:0;CRIT=err>=5;
  const p95=last(m&&m.P95),cpu=last(m&&m.CPU),mem=last(m&&m.Mem),act=last(m&&m.InstActive);
  const mx=svcSum?svcSum.maxScale:'';
  const fmtL=v=>v>=1000?(v/1000).toFixed(1)+'s':Math.round(v)+'ms';
  const chips=[['req',total.toFixed(2)+'/s',''],['5xx',err.toFixed(1)+'%',err>=5?'crit':'ok'],
    ['p95',fmtL(p95),p95>=5000?'warn':'ok'],['cpu',Math.round(cpu*100)+'%',''],
    ['mem',Math.round(mem*100)+'%',mem>=.8?'warn':''],['inst',Math.round(act)+(mx?'/'+mx:''),'']];
  const ch=document.getElementById('chips');ch.innerHTML='';
  chips.forEach(([k,v,c])=>{const e=document.createElement('div');e.className='chip'+(c?' '+c:'');e.innerHTML='<span>'+k+'</span><b>'+v+'</b>';ch.appendChild(e)});
  // group endpoints by kind
  const groups={};(topo.Endpoints||[]).forEach(x=>{(groups[x.Kind]=groups[x.Kind]||[]).push(x)});
  N={ingress:{fx:.06,fy:.30,r:16,c:'--text',label:'요청',sub:'ingress'},
     lb:{fx:.27,fy:.30,r:20,c:'--lb',label:'내부 LB',sub:topo.LB&&topo.LB.LBIP||'internal'},
     svc:{fx:.50,fy:.44,r:34,c:CRIT?'--crit':'--flow',label:topo.Service||NAME,sub:CRIT?('5xx '+err.toFixed(1)+'%'):'정상',crit:CRIT}};
  const present=KINDS.filter(([k])=>groups[k]&&groups[k].length);
  present.forEach(([k,col],i)=>{const fy=present.length>1?.12+i*(.74/(present.length-1)):.44;
    const g=groups[k],names=g.map(x=>x.Name).slice(0,3).join('·');
    N['g'+i]={fx:.84,fy,r:20,c:col,label:k+(g.length>1?' ×'+g.length:''),sub:names};});
  const bs=(topo.Bastions||[])[0];
  N.you={fx:.06,fy:.87,r:14,c:'--text',label:'당신',sub:'laptop'};
  if(bs)N.bastion={fx:.27,fy:.87,r:17,c:'--bastion',label:'bastion',sub:bs.InternalIP||''};
  E=[{a:'ingress',b:'lb',err:err/100,rate:Math.min(1,.2+total)},{a:'lb',b:'svc',err:err/100,rate:Math.min(1,.2+total)}];
  present.forEach((_,i)=>E.push({a:'svc',b:'g'+i,err:.02,rate:.5}));
  E.push({a:'you',b:'bastion',err:0,rate:.2,ctrl:true});if(bs)E.push({a:'bastion',b:'lb',err:0,rate:.12,ctrl:true});
  E=E.filter(e=>N[e.a]&&N[e.b]);
  document.getElementById('foot').textContent='live · '+(PROJ||'active')+' · 메트릭 5초 폴링';
}
function vpc(){const x=.185*W,y=.04*H,w=.955*W-x,h=.94*H-y;ctx.save();ctx.strokeStyle=CRIT?'rgba(255,107,138,.4)':C('--dimmer');ctx.setLineDash([6,6]);ctx.strokeRect(x,y,w,h);ctx.setLineDash([]);ctx.fillStyle=C('--dim');ctx.font='600 12px '+C('--mono');ctx.fillText('VPC',x+10,y+18);ctx.restore();}
function node(k){const n=N[k],x=px(k),y=py(k),c=C(n.c),t=performance.now()/1000,pl=n.crit?.5+.5*Math.sin(t*4):.5+.5*Math.sin(t*1.6+x);
  const g=ctx.createRadialGradient(x,y,1,x,y,n.r*2.4);g.addColorStop(0,c+'55');g.addColorStop(1,'transparent');ctx.fillStyle=g;ctx.beginPath();ctx.arc(x,y,n.r*2.4,0,7);ctx.fill();
  ctx.beginPath();ctx.arc(x,y,n.r+3+pl*(n.crit?6:2),0,7);ctx.strokeStyle=c+(n.crit?'ff':'88');ctx.lineWidth=n.crit?2.5:1.2;ctx.stroke();
  ctx.beginPath();ctx.arc(x,y,n.r,0,7);ctx.fillStyle=C('--panel');ctx.fill();ctx.lineWidth=2;ctx.strokeStyle=c;ctx.stroke();
  ctx.textAlign='center';ctx.fillStyle=C('--text');ctx.font='600 12.5px '+C('--sans');ctx.fillText(n.label,x,y+n.r+16);
  ctx.fillStyle=n.crit?C('--crit'):C('--dim');ctx.font='11px '+C('--mono');ctx.fillText(n.sub||'',x,y+n.r+30);}
function frame(){ctx.clearRect(0,0,W,H);if(!N.svc){requestAnimationFrame(frame);return;}vpc();
  E.forEach(e=>{const p=ep(e);ctx.beginPath();ctx.moveTo(p.ax,p.ay);ctx.quadraticCurveTo(p.cx,p.cy,p.bx,p.by);ctx.strokeStyle=e.ctrl?'rgba(126,224,129,.18)':'rgba(90,100,140,.28)';ctx.lineWidth=e.ctrl?1:1.4;ctx.setLineDash(e.ctrl?[4,5]:[]);ctx.stroke();ctx.setLineDash([]);
    if(Math.random()<e.rate*.05)parts.push({e,t:0,err:Math.random()<e.err,ctrl:e.ctrl,sp:.006+Math.random()*.006});});
  for(let i=parts.length-1;i>=0;i--){const q=parts[i];q.t+=q.sp;if(q.t>=1){parts.splice(i,1);continue;}const pt=at(ep(q.e),q.t);const c=q.ctrl?C('--bastion'):(q.err?C('--crit'):C('--flow'));ctx.shadowColor=c;ctx.shadowBlur=8;ctx.beginPath();ctx.arc(pt.x,pt.y,q.err?3.2:2.6,0,7);ctx.fillStyle=c;ctx.fill();ctx.shadowBlur=0;}
  Object.keys(N).forEach(node);requestAnimationFrame(frame);}
async function jget(u){const r=await fetch(u);if(!r.ok)throw new Error(u+' → '+r.status);return r.json();}
async function loadAll(){
  const [svcs,topo]=await Promise.all([jget('/api/services'+(PROJ?'?project='+encodeURIComponent(PROJ):'')),jget('/api/topology'+Q)]);
  const sum=(svcs||[]).find(s=>s.name===NAME)||null;
  let m={};try{m=await jget('/api/metrics'+Q+'&window=60')}catch(e){}
  build(topo,sum,m);
}
async function pollMetrics(){try{const m=await jget('/api/metrics'+Q+'&window=60');const topo=await jget('/api/topology'+Q);const svcs=await jget('/api/services'+(PROJ?'?project='+encodeURIComponent(PROJ):''));build(topo,(svcs||[]).find(s=>s.name===NAME),m);}catch(e){}}
addEventListener('resize',resize);resize();requestAnimationFrame(frame);
loadAll().catch(e=>{document.getElementById('wrap').innerHTML='<div class="err">토폴로지를 불러오지 못했습니다: '+e.message+'</div>'});
setInterval(pollMetrics,5000);
</script></body></html>`
