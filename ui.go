package main

const indexHTML = `<!DOCTYPE html>
<html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>我的电费</title>
<style>
:root{--teal:#0f766e;--teal2:#14b8a6;--bg:#f3f6f6;--card:#fff;--text:#1f2937;--muted:#6b7280;--line:#e5e7eb;--red:#b91c1c}
*{box-sizing:border-box}body{margin:0;font-family:-apple-system,"PingFang SC","Microsoft YaHei",sans-serif;background:var(--bg);color:var(--text)}
header{background:linear-gradient(120deg,#0f766e,#0d9488);color:#fff;padding:18px 20px;display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px}
header h1{font-size:19px;margin:0;font-weight:600}
nav{display:flex;gap:8px}nav button{background:rgba(255,255,255,.16);color:#fff;border:0;padding:8px 18px;border-radius:999px;cursor:pointer;font-size:14px}
nav button.on{background:#fff;color:var(--teal);font-weight:600}
main{max-width:1060px;margin:0 auto;padding:18px 14px 48px}
.card{background:var(--card);border-radius:14px;padding:18px;margin-bottom:14px;box-shadow:0 1px 3px rgba(0,0,0,.06)}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(150px,1fr));gap:12px}
.stat{background:#f8fafc;border:1px solid var(--line);border-radius:12px;padding:14px}
.stat .k{color:var(--muted);font-size:13px}.stat .v{font-size:24px;font-weight:700;margin-top:6px}
.stat .u{font-size:13px;color:var(--muted);font-weight:400}
.red{color:var(--red)} .teal{color:var(--teal)}
select,input{width:100%;padding:11px 12px;border:1px solid var(--line);border-radius:10px;font-size:15px;margin:6px 0 12px;background:#fff}
label{font-size:13px;color:var(--muted)}
.btn{background:var(--teal);color:#fff;border:0;padding:11px 22px;border-radius:10px;font-size:15px;cursor:pointer}
.btn:disabled{opacity:.5}.btn.ghost{background:#fff;color:var(--teal);border:1px solid var(--teal)}
.row{display:flex;gap:10px;flex-wrap:wrap;align-items:center}
table{width:100%;border-collapse:collapse}td,th{padding:10px 8px;border-bottom:1px solid var(--line);text-align:left;font-size:14px}
th{color:var(--muted);font-weight:500}
.err{background:#fef2f2;border:1px solid #fecaca;color:var(--red);padding:12px;border-radius:10px;margin-bottom:12px;display:none}
.note{color:var(--muted);font-size:13px;line-height:1.6}
h3{margin:0 0 12px;font-size:16px}
.center{max-width:440px;margin:40px auto}
.toast{position:fixed;left:50%;bottom:28px;transform:translateX(-50%);background:#111827;color:#fff;padding:12px 20px;border-radius:999px;font-size:14px;display:none;z-index:9;box-shadow:0 6px 20px rgba(0,0,0,.25)}
.hint{color:var(--muted);font-size:12px;margin:-6px 0 12px;line-height:1.5}
.chartwrap svg{width:100%;height:auto;display:block}
.legend{display:flex;gap:14px;flex-wrap:wrap;font-size:13px;color:var(--muted);margin-bottom:8px}
.detail{background:#f8fafc;border:1px solid var(--line);border-radius:12px;padding:14px;margin-top:10px}
.dhead{display:flex;justify-content:space-between;align-items:baseline;flex-wrap:wrap;gap:6px;font-size:15px}
.dbig{font-size:26px;font-weight:700;color:var(--teal)}.dbig small{font-size:13px;color:var(--muted);font-weight:400}
.drows{display:grid;grid-template-columns:repeat(auto-fit,minmax(100px,1fr));gap:8px;margin-top:10px}
.drow{font-size:13px;color:var(--muted)}.drow b{display:block;font-size:17px;color:var(--text);margin-top:2px}
.dot{display:inline-block;width:10px;height:10px;border-radius:3px;margin-right:6px}
.seg{display:flex;gap:6px;flex-wrap:wrap;margin-bottom:10px}
.seg button{border:1px solid var(--line);background:#fff;color:var(--muted);padding:8px 16px;border-radius:999px;cursor:pointer;font-size:14px;min-height:40px}
.seg button.on{background:var(--teal);color:#fff;border-color:var(--teal);font-weight:600}
@media (max-width:640px){
 header{padding:14px 14px}header h1{font-size:17px}
 nav{order:3;width:100%}nav button{flex:1;padding:10px 8px;min-height:44px}
 #account{gap:6px}#accountPhone{font-size:13px}
 #logoutBtn{padding:8px 12px!important;min-height:40px}
 main{padding:12px 10px 40px}.card{padding:14px;border-radius:12px}
 .grid{grid-template-columns:repeat(2,1fr);gap:10px}
 .stat{padding:12px}.stat .v{font-size:20px}
 .btn{min-height:46px;padding:11px 18px}
 select,input{font-size:16px;padding:12px}
 .row>.btn{flex:1}
 table td,table th{padding:10px 6px;font-size:13px}
 .center{margin:20px auto}
}
</style></head><body>
<header><h1>⚡ 我的电费</h1>
<nav id="tabs" style="display:none">
<button data-tab="monitor" class="on">用电概览</button>
<button data-tab="payments">交费记录</button>
</nav>
<div id="account" style="display:none;align-items:center;gap:10px">
<span id="accountPhone" style="font-size:14px;opacity:.92"></span>
<button id="logoutBtn" onclick="doLogout()" style="background:rgba(255,255,255,.16);color:#fff;border:0;padding:8px 16px;border-radius:999px;cursor:pointer;font-size:14px">退出登录</button>
</div></header>
<main>
<div class="err" id="err"></div><div class="toast" id="toast"></div>
<div id="view"></div>
</main>
<script>
const $=s=>document.querySelector(s);
let state=null,currentCons=null,tab='monitor',payPage=1,gran='day';
function showErr(m){const e=$('#err');e.textContent=m||'';e.style.display=m?'block':'none';if(m&&e.scrollIntoView)try{e.scrollIntoView({behavior:'smooth',block:'center'})}catch(_){}}
let toastTimer=null;
function toast(m){const t=$('#toast');t.textContent=m;t.style.display='block';clearTimeout(toastTimer);toastTimer=setTimeout(()=>t.style.display='none',3200)}
function esc(s){return String(s==null?'':s).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]))}
async function api(path,opts){opts=opts||{};let r;try{r=await fetch(path,opts)}catch(e){throw new Error('连不上服务，请检查网络')}
 const d=await r.json().catch(()=>({}));
 if(r.status===401&&!opts.skipAuthRedirect){renderAccess();const e=new Error(d.error||'请先输入访问密码');e.auth=true;throw e}
 if(!r.ok)throw new Error(d.error||'操作失败，请稍后再试');return d}
function post(path,body,opts){return api(path,Object.assign({method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body||{})},opts||{}))}
async function boot(){
 try{state=await api('/api/state')}catch(e){if(e.auth)return;$('#view').innerHTML='<div class="card center"><h3>暂时打不开</h3><p class="note">'+esc(e.message)+'</p><button class="btn" onclick="boot()">重试</button></div>';return}
 if(state.setup===false){$('#tabs').style.display='none';$('#account').style.display='none';return renderSetup()}
 if(!state.loggedIn){$('#tabs').style.display='none';$('#account').style.display='none';return renderLogin()}
 $('#tabs').style.display='flex';$('#account').style.display='flex';
 $('#accountPhone').textContent=state.phone||'';
 if(state.households&&state.households.length&&!currentCons)currentCons=state.households[0].Household.cons_no;
 render();
}
document.querySelectorAll('#tabs button').forEach(b=>b.onclick=()=>{
 tab=b.dataset.tab;document.querySelectorAll('#tabs button').forEach(x=>x.classList.toggle('on',x===b));render()});
function renderSetup(){$('#view').innerHTML=` + "`" + `
 <div class="card center"><h3>欢迎使用，先完成设置</h3>
 <p class="note">设置好后，每天早上 6:25 会把电费情况发到你的邮箱。</p>
 <label>设置一个访问密码</label><input id="pw" type="password" autocomplete="new-password" placeholder="至少 6 位，以后打开页面时输入" onkeydown="if(event.key==='Enter')doSetup()">
 <label>发邮件用的 QQ 邮箱</label><input id="qq" type="email" autocomplete="email" placeholder="例如 123456@qq.com" onkeydown="if(event.key==='Enter')doSetup()">
 <label>QQ 邮箱授权码</label><input id="code" autocomplete="off" placeholder="不是 QQ 密码，见下方说明" onkeydown="if(event.key==='Enter')doSetup()">
 <p class="hint">在 QQ 邮箱网页版打开「设置 → 账户」，开启 SMTP 服务后会生成一串授权码，填到这里。授权码只保存在这台机器上。</p>
 <label>日报发给谁（可填多个邮箱，逗号分开）</label><input id="to" placeholder="留空就发给上面的 QQ 邮箱" onkeydown="if(event.key==='Enter')doSetup()">
 <label>余额低于多少元时提醒</label><input id="low" type="number" value="20">
 <button class="btn" style="width:100%" id="setupBtn" onclick="doSetup()">保存，开始使用</button></div>` + "`" + `}
async function doSetup(){
 if($('#pw').value.length<6)return showErr('访问密码至少要 6 位');
 if(!/^[^@\s]+@[^@\s]+$/.test($('#qq').value.trim()))return showErr('请填写正确的 QQ 邮箱');
 if(!$('#code').value.trim())return showErr('请填写 QQ 邮箱授权码（不是 QQ 密码）');
 const badTo=$('#to').value.split(/[,，;；\s]+/).filter(x=>x&&!/^[^@\s]+@[^@\s]+$/.test(x));
 if(badTo.length)return showErr('日报收件邮箱格式不对：'+badTo[0]);
 const b=$('#setupBtn');b.disabled=true;b.textContent='保存中…';
 try{await post('/api/setup',{password:$('#pw').value,qqEmail:$('#qq').value.trim(),
 qqAuthCode:$('#code').value.trim(),mailTo:$('#to').value.trim(),lowBalance:parseFloat($('#low').value)||20});
 showErr('');toast('设置完成');boot()}
 catch(e){if(e.auth)return;showErr(e.message);b.disabled=false;b.textContent='保存，开始使用'}}
function renderAccess(){$('#tabs').style.display='none';$('#account').style.display='none';showErr('');$('#view').innerHTML=` + "`" + `
 <div class="card center"><h3>请输入访问密码</h3>
 <input id="pw" type="password" autocomplete="current-password" placeholder="首次设置时定的密码" onkeydown="if(event.key==='Enter')doAccess()">
 <button class="btn" style="width:100%" id="accessBtn" onclick="doAccess()">进入</button></div>` + "`" + `;$('#pw').focus()}
async function doAccess(){const pw=$('#pw');if(!pw.value)return showErr('请先输入访问密码');
 const b=$('#accessBtn');b.disabled=true;b.textContent='验证中…';
 try{await post('/api/access',{password:pw.value},{skipAuthRedirect:true});showErr('');boot()}
 catch(e){showErr(e.message);pw.value='';pw.focus();b.disabled=false;b.textContent='进入'}}
function renderLogin(){$('#tabs').style.display='none';$('#account').style.display='none';$('#view').innerHTML=` + "`" + `
 <div class="card center"><h3>登录网上国网</h3>
 <p class="note">用网上国网的手机号登录，名下所有户号会自动同步。</p>
 <label>手机号</label><input id="phone" type="tel" autocomplete="tel" inputmode="numeric" maxlength="11" placeholder="请输入 11 位手机号" onkeydown="if(event.key==='Enter')sendSMS()">
 <label>短信验证码</label>
 <div class="row"><input id="sms" autocomplete="one-time-code" inputmode="numeric" maxlength="6" placeholder="6 位验证码" style="flex:1" onkeydown="if(event.key==='Enter')doLogin()">
 <button class="btn ghost" id="smsBtn" onclick="sendSMS()">获取验证码</button></div>
 <button class="btn" style="width:100%" id="loginBtn" onclick="doLogin()">登录</button>
 <p class="note">登录后不用每天重复登录；如果过期，日报邮件会提醒你。</p>
 </div>` + "`" + `}
async function sendSMS(){
 const phone=$('#phone').value.trim();
 if(!/^1\d{10}$/.test(phone))return showErr('请先输入正确的 11 位手机号');
 const b=$('#smsBtn');b.disabled=true;b.textContent='发送中…';showErr('');
 try{await post('/api/sms',{phone});toast('验证码已发送，请查看短信');$('#sms').focus();
  let n=60;b.textContent=n+' 秒后重发';
  const t=setInterval(()=>{n--;if(n<=0){clearInterval(t);b.disabled=false;b.textContent='重新获取'}else b.textContent=n+' 秒后重发'},1000)}
 catch(e){if(e.auth)return;showErr(e.message);b.disabled=false;b.textContent='获取验证码'}}
async function doLogin(){
 const phone=$('#phone').value.trim(),code=$('#sms').value.trim();
 if(!/^1\d{10}$/.test(phone))return showErr('请先输入正确的 11 位手机号');
 if(!/^\d{4,8}$/.test(code))return showErr('请先获取并输入短信验证码');
 const b=$('#loginBtn');b.disabled=true;b.textContent='登录中…';showErr('');
 try{await post('/api/login',{phone,code});
  $('#view').innerHTML='<div class="card center"><h3>登录成功</h3><p class="note">正在同步你的户号和电费数据，稍等一下…</p></div>';
  setTimeout(boot,1500)}
 catch(e){if(e.auth)return;showErr(e.message);b.disabled=false;b.textContent='登录'}}
function fmt(v,d=2){const n=Number(v);return v==null||!isFinite(n)?'--':n.toFixed(d)}
function cur(){return ((state&&state.households)||[]).find(h=>h.Household.cons_no===currentCons)||(state.households||[])[0]}
function render(){tab==='monitor'?renderMonitor():renderPayments()}
function householdSelect(){return ` + "`" + `<select onchange="currentCons=this.value;payPage=1;render()" style="max-width:420px">
 ${((state&&state.households)||[]).map(h=>` + "`" + `<option value="${esc(h.Household.cons_no)}" ${h.Household.cons_no===currentCons?'selected':''}>
 ${esc(h.Household.cons_name||'户号')} · ${esc(h.Household.cons_no_dst||h.Household.cons_no)}</option>` + "`" + `).join('')}</select>` + "`" + `}
function renderMonitor(){const s=cur();if(!s){$('#view').innerHTML='<div class="card center"><h3>还没有数据</h3><p class="note">点下面的按钮，把户号和电费同步过来。</p><button class="btn" onclick="doSync(this)">立即同步</button></div>';return}
 const sn=s.Snapshot||{};const payable=sn.payable>0;
 const lastMonth=(s.Monthly||[]).length>1?s.Monthly[s.Monthly.length-2]:null;
 $('#view').innerHTML=` + "`" + `
 <div class="card"><div class="row" style="justify-content:space-between">
 <div><h3 style="margin:0">户号概览</h3><p class="note">数据更新于 ${sn.updated_at||'--'}</p></div>
 <div class="row">${householdSelect()}<button class="btn" onclick="doSync(this)">刷新数据</button></div></div>
 <div class="grid">
 ${stat('余额','¥'+fmt(sn.balance),'',s.LowBalance?'red':'teal')}
 ${stat('昨日用电',s.YesterdayPq==null?'--':fmt(s.YesterdayPq),'度')}
 ${stat('上月用电',lastMonth?fmt(lastMonth.pq):fmt(sn.last_month_pq),'度')}
 ${stat('年度用电',fmt(s.YearPq),'度')}
 ${stat('当月总电量',fmt(s.MonthPq),'度')}
 ${stat('谷电量（本月）',s.HasTOU?fmt(s.ValleyPq):'--','度')}
 ${stat('峰电量（本月）',s.HasTOU?fmt(s.PeakPq):'--','度')}
 ${stat('应交金额',payable?'¥'+fmt(sn.payable):'已交清','',payable?'red':'teal')}
 </div>
 ${s.HasTOU?'':'<p class="note">谷/峰分时电量同步后显示。</p>'}
 </div>
 <div class="card"><h3>用电量</h3>
 <div class="seg">${['hour:小时','day:日','month:月','year:年'].map(x=>{const [k,t]=x.split(':');
  return ` + "`" + `<button class="${gran===k?'on':''}" onclick="gran='${k}';render()">${t}</button>` + "`" + `}).join('')}</div>
 ${granChart(s)}
 <p class="note">日用电量含谷/平/峰/尖分时，月/年为官方账单汇总；小时用电量由每次同步的累计值差分积累，同步越勤越细。</p></div>
 <div class="card"><h3>日报收件人</h3>
 <p class="note">每天早上 6:25 的电费日报发到这些邮箱，可填多个，逗号分开；留空就发给设置里的 QQ 邮箱。</p>
 <div class="row"><input id="mailTo" style="flex:1" placeholder="a@qq.com, b@163.com" value="${esc(state.mailTo||'')}">
 <button class="btn" onclick="saveMailTo(this)">保存</button>
 <button class="btn ghost" onclick="mailTest(this)">测试邮件</button></div></div>` + "`" + `}
function stat(k,v,u,cls){return ` + "`" + `<div class="stat"><div class="k">${k}</div><div class="v ${cls||''}">${v} <span class="u">${u}</span></div></div>` + "`" + `}
async function doSync(b){const old=b.textContent;b.disabled=true;b.textContent='同步中…';
 try{await post('/api/sync');showErr('');state=await api('/api/state');render();toast('数据已更新')}
 catch(e){if(e.auth)return;showErr('同步失败：'+e.message);b.disabled=false;b.textContent=old}}
async function saveMailTo(b){const old=b.textContent;b.disabled=true;b.textContent='保存中…';
 try{const d=await post('/api/settings',{mailTo:$('#mailTo').value});
 state.mailTo=$('#mailTo').value;showErr('');toast('已保存，日报将发给 '+(d.recipients||[]).length+' 个邮箱')}
 catch(e){if(e.auth)return;showErr(e.message)}b.disabled=false;b.textContent=old}
async function doLogout(){if(!confirm('确定退出当前国网账号吗？历史数据和邮件设置会保留，下次登录后继续同步。'))return;
 const b=$('#logoutBtn');b.disabled=true;
 try{await post('/api/logout');state=null;currentCons=null;tab='monitor';showErr('');toast('已退出登录');boot()}
 catch(e){if(e.auth)return;showErr(e.message);b.disabled=false}}
async function mailTest(b){const old=b.textContent;b.disabled=true;b.textContent='发送中…';
 try{await post('/api/mail-test');showErr('');toast('测试邮件已发送，请查收（包括垃圾箱）')}
 catch(e){if(e.auth)return;showErr(e.message)}b.disabled=false;b.textContent=old}
function granChart(s){
 if(gran==='month')return monthlyChart(s.Monthly||[]);
 if(gran==='year')return yearlyChart(s.Yearly||[]);
 if(gran==='hour')return hourlyChart(s.Hourly||[]);
 return dailyChart(s.Daily||[])}
var chartDetails=[];
function pickBar(i){var d=document.getElementById('chartDetail');if(d)d.innerHTML=chartDetails[i]||'';
 document.querySelectorAll('[data-bar]').forEach(function(g){var on=+g.getAttribute('data-bar')===i;
  g.style.opacity=on?'1':'0.45';var o=g.querySelector('.selbox');if(o)o.setAttribute('stroke',on?'#0f766e':'none')})}
function chartShell(svg,details,sel,legend,hint){chartDetails=details;
 return (legend||'')+'<div class="chartwrap">'+svg+'</div><div class="detail" id="chartDetail">'+(details[sel]||'')+'</div>'
  +'<p class="note">'+hint+'</p>'}
function detailBox(title,big,unit,rows){
 return '<div class="dhead"><span>'+title+'</span><span class="dbig">'+big+' <small>'+unit+'</small></span></div>'
  +(rows.length?'<div class="drows">'+rows.map(function(r){
    return '<div class="drow">'+(r[2]?'<span class="dot" style="background:'+r[2]+'"></span>':'')+r[0]+'<b>'+r[1]+'</b></div>'}).join('')+'</div>':'')}
function barGroup(i,x,bw,sel,inner){
 return '<g data-bar="'+i+'" onclick="pickBar('+i+')" style="cursor:pointer;opacity:'+(i===sel?'1':'0.45')+'">'
  +'<rect x="'+x+'" y="6" width="'+bw+'" height="248" fill="transparent"/>'
  +'<rect class="selbox" x="'+(x+1)+'" y="6" width="'+(bw-2)+'" height="248" fill="none" stroke="'+(i===sel?'#0f766e':'none')+'" stroke-width="2" rx="6"/>'
  +inner+'</g>'}
function xLabel(x,text){return '<text x="'+x+'" y="282" font-size="13" fill="#6b7280" text-anchor="middle">'+text+'</text>'}
function lastPositive(list,val){for(var i=list.length-1;i>=0;i--)if(val(list[i])>0)return i;return list.length-1}
function dailyChart(list){list=(list||[]).slice(-32);
 if(!list.length)return '<p class="note">暂无日用电数据，点「刷新数据」同步一次。</p>';
 var W=640,H=300,P=30,bw=(W-P*2)/list.length;
 var eff=function(d){var t=(d.valley||0)+(d.flat||0)+(d.peak||0)+(d.tip||0);return d.total>0?d.total:t};
 var max=Math.max.apply(null,list.map(eff).concat([1]));
 var sel=lastPositive(list,eff),out='';
 var cols=[['valley','谷','#38bdf8'],['flat','平','#a7f3d0'],['peak','峰','#fb923c'],['tip','尖','#f43f5e']];
 list.forEach(function(d,i){var x=P+i*bw,w=Math.max(bw*0.68,3),bx=x+(bw-w)/2,y=254,inner='';
  var tou=(d.valley||0)+(d.flat||0)+(d.peak||0)+(d.tip||0);
  if(tou>0){cols.forEach(function(c){var v=d[c[0]]||0;if(v<=0)return;var h=220*v/max;y-=h;
   inner+='<rect x="'+bx+'" y="'+y+'" width="'+w+'" height="'+h+'" fill="'+c[2]+'"/>'})}
  else{var h2=220*eff(d)/max;inner+='<rect x="'+bx+'" y="'+(254-h2)+'" width="'+w+'" height="'+h2+'" fill="#14b8a6"/>'}
  out+=barGroup(i,x,bw,sel,inner);
  if(i%7===0||i===list.length-1)out+=xLabel(x+bw/2,String(d.date||'').slice(5))});
 var details=list.map(function(d){var tou=(d.valley||0)+(d.flat||0)+(d.peak||0)+(d.tip||0);
  var rows=tou>0?cols.map(function(c){return [c[1]+'电量',fmt(d[c[0]]||0)+' 度',c[2]]}):[];
  return detailBox(esc(d.date),fmt(eff(d)),'度',rows)});
 var legend='<div class="legend">'+cols.map(function(c){
  return '<span><span class="dot" style="background:'+c[2]+'"></span>'+c[1]+'</span>'}).join('')+'</div>';
 return chartShell('<svg viewBox="0 0 '+W+' '+H+'">'+out+'</svg>',details,sel,legend,
  '近 32 天日用电量，点任意一根柱子看那天的详细数字。')}
function monthlyChart(list){list=(list||[]).slice(-12);
 if(!list.length)return '<p class="note">暂无月数据，点「刷新数据」后会自动补齐近 12 个月。</p>';
 var W=640,H=300,P=34,bw=(W-P*2)/list.length;
 var maxP=Math.max.apply(null,list.map(function(m){return m.pq||0}).concat([1]));
 var maxF=Math.max.apply(null,list.map(function(m){return m.fee||0}).concat([1]));
 var sel=lastPositive(list,function(m){return m.pq||0}),out='',line='';
 list.forEach(function(m,i){var x=P+i*bw,w=bw*0.58,bx=x+(bw-w)/2,h=210*(m.pq||0)/maxP,y=254-h;
  var inner='<rect x="'+bx+'" y="'+y+'" width="'+w+'" height="'+h+'" rx="4" fill="#14b8a6"/>'
   +'<text x="'+(x+bw/2)+'" y="'+(y-6)+'" font-size="12" fill="#374151" text-anchor="middle">'+fmt(m.pq,0)+'</text>';
  out+=barGroup(i,x,bw,sel,inner);
  out+=xLabel(x+bw/2,String(m.ym||'').slice(4)+'月');
  var ly=254-210*(m.fee||0)/maxF;line+=(i?'L':'M')+(x+bw/2)+' '+ly+' '});
 out+='<path d="'+line+'" fill="none" stroke="#f59e0b" stroke-width="2.5" pointer-events="none"/>';
 var details=list.map(function(m){var ym=String(m.ym||'');
  var rows=[['电费',m.fee>0?'¥'+fmt(m.fee):'未出账']];
  if(m.pq>0&&m.fee>0)rows.push(['每度约','¥'+fmt(m.fee/m.pq)]);
  return detailBox(ym.slice(0,4)+'年'+(+ym.slice(4))+'月',fmt(m.pq),'度',rows)});
 return chartShell('<svg viewBox="0 0 '+W+' '+H+'">'+out+'</svg>',details,sel,
  '<div class="legend"><span><span class="dot" style="background:#14b8a6"></span>电量（柱，数字为度）</span><span><span class="dot" style="background:#f59e0b"></span>电费（线）</span></div>',
  '点任意一个月份看电量和电费。')}
function yearlyChart(list){list=list||[];
 if(!list.length)return '<p class="note">暂无年数据，同步后会自动汇总。</p>';
 var W=640,H=300,P=34,bw=(W-P*2)/list.length;
 var max=Math.max.apply(null,list.map(function(m){return m.pq||0}).concat([1]));
 var sel=lastPositive(list,function(m){return m.pq||0}),out='';
 list.forEach(function(m,i){var x=P+i*bw,w=Math.min(bw*0.5,90),bx=x+(bw-w)/2,h=210*(m.pq||0)/max,y=254-h;
  var inner='<rect x="'+bx+'" y="'+y+'" width="'+w+'" height="'+h+'" rx="4" fill="#14b8a6"/>'
   +'<text x="'+(x+bw/2)+'" y="'+(y-6)+'" font-size="13" fill="#374151" text-anchor="middle">'+fmt(m.pq,0)+' 度</text>';
  out+=barGroup(i,x,bw,sel,inner);out+=xLabel(x+bw/2,String(m.ym||'')+'年')});
 var details=list.map(function(m){
  return detailBox(String(m.ym||'')+'年',fmt(m.pq),'度',[['电费合计',m.fee>0?'¥'+fmt(m.fee):'未出账']])});
 return chartShell('<svg viewBox="0 0 '+W+' '+H+'">'+out+'</svg>',details,sel,'','点任意一年看全年电量和电费。')}
function hourlyChart(list){var pts=[];
 for(var i=1;i<(list||[]).length;i++){var d=list[i].total_pq-list[i-1].total_pq;
  if(d>=0)pts.push({h:String(list[i].ts||'').slice(11,16),v:d})}
 if(!pts.length)return '<p class="note">今天的小时数据还在积累：每次同步记一个点，至少同步两次后这里会显示每小时用电。</p>';
 var W=640,H=300,P=34,bw=(W-P*2)/pts.length;
 var max=Math.max.apply(null,pts.map(function(p){return p.v}).concat([0.01]));
 var sel=lastPositive(pts,function(p){return p.v}),out='';
 pts.forEach(function(p,i){var x=P+i*bw,w=Math.max(bw*0.6,3),bx=x+(bw-w)/2,h=210*p.v/max,y=254-h;
  out+=barGroup(i,x,bw,sel,'<rect x="'+bx+'" y="'+y+'" width="'+w+'" height="'+h+'" rx="3" fill="#14b8a6"/>');
  if(pts.length<=12||i%3===0)out+=xLabel(x+bw/2,p.h)});
 var details=pts.map(function(p){return detailBox('今天 '+p.h+' 前一小时',fmt(p.v),'度',[])});
 return chartShell('<svg viewBox="0 0 '+W+' '+H+'">'+out+'</svg>',details,sel,'','点任意一根柱子看那个时段用了多少电。')}
async function renderPayments(){const s=cur();
 $('#view').innerHTML=` + "`" + `<div class="card"><div class="row" style="justify-content:space-between">
 <h3 style="margin:0">交费记录</h3>${householdSelect()}</div><div id="payList">加载中…</div>
 <div class="row" style="margin-top:12px"><button class="btn ghost" id="payPrev" onclick="payPage=Math.max(1,payPage-1);renderPayments()">上一页</button>
 <span id="payInfo" class="note"></span>
 <button class="btn ghost" id="payNext" onclick="payPage++;renderPayments()">下一页</button></div></div>` + "`" + `;
 if(!s){$('#payList').innerHTML='<p class="note">还没有户号数据，先到「用电概览」同步一次。</p>';return}
 try{const d=await api('/api/payments?consNo='+encodeURIComponent(s.Household.cons_no)+'&page='+payPage);
  $('#payList').innerHTML=d.list&&d.list.length?` + "`" + `<table><tr><th>交费日期</th><th>金额</th><th>渠道</th></tr>
  ${d.list.map(p=>` + "`" + `<tr><td>${esc(p.pay_date)}</td><td>¥${fmt(p.amount)}</td><td>${esc(p.channel||'--')}</td></tr>` + "`" + `).join('')}</table>` + "`" + `
   :'<p class="note">暂无交费记录。点「用电概览」里的刷新数据后，这里会显示近一年的记录。</p>';
  $('#payInfo').textContent='第 '+d.page+' 页 · 共 '+d.total+' 条';
  $('#payPrev').disabled=d.page<=1;$('#payNext').disabled=d.page*20>=d.total}
 catch(e){if(e.auth)return;$('#payList').innerHTML='<p class="note">交费记录没加载出来。</p>';showErr(e.message)}}
boot();
</script></body></html>`
