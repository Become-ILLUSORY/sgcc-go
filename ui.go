package main

const indexHTML = `<!DOCTYPE html>
<html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>电网数据同步控制台</title>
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
</style></head><body>
<header><h1>⚡ 电网数据同步控制台</h1>
<nav id="tabs" style="display:none">
<button data-tab="monitor" class="on">监控</button>
<button data-tab="payments">交费记录</button>
</nav></header>
<main>
<div class="err" id="err"></div>
<div id="view"></div>
</main>
<script>
const $=s=>document.querySelector(s);
let state=null,currentCons=null,tab='monitor',payPage=1;
function showErr(m){const e=$('#err');e.textContent=m||'';e.style.display=m?'block':'none'}
async function api(path,opts){const r=await fetch(path,opts);const d=await r.json().catch(()=>({}));
 if(r.status===401){renderAccess();throw new Error('unauthorized')}
 if(!r.ok)throw new Error(d.error||('HTTP '+r.status));return d}
function post(path,body){return api(path,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body||{})})}
async function boot(){
 try{state=await api('/api/state')}catch(e){return}
 if(state.setup===false)return renderSetup();
 $('#tabs').style.display='flex';
 if(!state.loggedIn)return renderLogin();
 if(state.households&&state.households.length&&!currentCons)currentCons=state.households[0].Household.cons_no;
 render();
}
document.querySelectorAll('#tabs button').forEach(b=>b.onclick=()=>{
 tab=b.dataset.tab;document.querySelectorAll('#tabs button').forEach(x=>x.classList.toggle('on',x===b));render()});
function renderSetup(){$('#view').innerHTML=` + "`" + `
 <div class="card center"><h3>首次设置</h3>
 <label>控制台访问密码（至少6位）</label><input id="pw" type="password">
 <label>QQ邮箱</label><input id="qq" placeholder="123456@qq.com">
 <label>QQ邮箱 SMTP 授权码（QQ邮箱设置→账户→开启SMTP服务后生成）</label><input id="code">
 <label>收件邮箱（可多个，逗号分隔；留空=发给自己）</label><input id="to" placeholder="a@qq.com, b@163.com">
 <label>余额提醒阈值（元）</label><input id="low" type="number" value="20">
 <button class="btn" onclick="doSetup()">保存并进入</button>
 <p class="note">授权码只保存在本机加密配置中。每日 06:25 同步后发送日报。</p></div>` + "`" + `}
async function doSetup(){try{await post('/api/setup',{password:$('#pw').value,qqEmail:$('#qq').value,
 qqAuthCode:$('#code').value,mailTo:$('#to').value,lowBalance:parseFloat($('#low').value)||20});showErr('');boot()}
 catch(e){showErr(e.message)}}
function renderAccess(){$('#tabs').style.display='none';$('#view').innerHTML=` + "`" + `
 <div class="card center"><h3>输入访问密码</h3><input id="pw" type="password">
 <button class="btn" onclick="doAccess()">进入</button></div>` + "`" + `}
async function doAccess(){try{await post('/api/access',{password:$('#pw').value});showErr('');boot()}catch(e){showErr(e.message)}}
function renderLogin(){$('#view').innerHTML=` + "`" + `
 <div class="card center"><h3>登录网上国网账号</h3>
 <p class="note">一个账号可绑定多个户号，登录后自动同步全部户号。</p>
 <label>手机号</label><input id="phone" inputmode="numeric" placeholder="11位手机号">
 <div class="row"><input id="sms" inputmode="numeric" placeholder="短信验证码" style="flex:1">
 <button class="btn ghost" id="smsBtn" onclick="sendSMS()">获取验证码</button></div>
 <button class="btn" style="width:100%" onclick="doLogin()">登录</button>
 <p class="note">登录状态由本机托管，过期会邮件提醒。</p>
 <hr style="border:none;border-top:1px solid #e5e7eb;margin:18px 0">
 <h3>导入小程序登录态（备选）</h3>
 <p class="note">短信登录不可用时，可用 ProxyPin 等工具抓包微信「网上国网」小程序打开首页的请求，导出 HAR 后在此上传；文件只在本机解析，登录态加密保存。也可以直接粘贴 token。</p>
 <input type="file" id="harFile" accept=".har,.json">
 <button class="btn" style="width:100%" onclick="importHAR()">上传 HAR 导入</button>
 <label>或粘贴 token</label><input id="tokenPaste" placeholder="36 位登录 token">
 <button class="btn ghost" style="width:100%" onclick="importToken()">粘贴导入</button></div>` + "`" + `}
async function sendSMS(){const b=$('#smsBtn');b.disabled=true;
 try{await post('/api/sms',{phone:$('#phone').value.trim()});let n=60;b.textContent=n+'s';
  const t=setInterval(()=>{n--;if(n<=0){clearInterval(t);b.disabled=false;b.textContent='获取验证码'}else b.textContent=n+'s'},1000)}
 catch(e){showErr(e.message);b.disabled=false}}
async function importHAR(){const f=$('#harFile').files[0];if(!f)return showErr('先选择 HAR 文件');
 try{const r=await fetch('/api/import-token',{method:'POST',body:await f.text()});const d=await r.json();
 if(!r.ok)throw new Error(d.error||r.status);showErr('');boot()}catch(e){showErr(e.message)}}
async function importToken(){try{const r=await fetch('/api/import-token',{method:'POST',body:$('#tokenPaste').value.trim()});
 const d=await r.json();if(!r.ok)throw new Error(d.error||r.status);showErr('');boot()}catch(e){showErr(e.message)}}
let pendingRisk=null;
async function doLogin(risk){try{
 const d=await post('/api/login',{phone:$('#phone').value.trim(),code:$('#sms').value.trim(),risk:risk||null});
 if(d.needCaptcha){return showCaptcha(d.aid,d.kind)}
 showErr('');setTimeout(boot,1500);$('#view').innerHTML='<div class="card center">登录成功，正在首次同步…</div>'}
 catch(e){showErr(e.message)}}
function showCaptcha(aid,kind){
 const load=()=>{const cap=new TencentCaptcha(aid,res=>{
   if(res.ret===0){doLogin({complexSliderRet:0,complexSliderType:kind,ticket:res.ticket})}
   else showErr('滑块验证未完成')});cap.show()};
 if(window.TencentCaptcha)load();
 else{const s=document.createElement('script');s.src='https://turing.captcha.qcloud.com/TJCaptcha.js';
  s.onload=load;s.onerror=()=>showErr('滑块组件加载失败，请检查网络');document.head.appendChild(s)}}
function fmt(v,d=2){return v==null?'--':Number(v).toFixed(d)}
function cur(){return (state.households||[]).find(h=>h.Household.cons_no===currentCons)||(state.households||[])[0]}
function render(){tab==='monitor'?renderMonitor():renderPayments()}
function householdSelect(){return ` + "`" + `<select onchange="currentCons=this.value;payPage=1;render()" style="max-width:420px">
 ${(state.households||[]).map(h=>` + "`" + `<option value="${h.Household.cons_no}" ${h.Household.cons_no===currentCons?'selected':''}>
 ${h.Household.cons_name||'户号'} · ${h.Household.cons_no_dst||h.Household.cons_no}</option>` + "`" + `).join('')}</select>` + "`" + `}
function renderMonitor(){const s=cur();if(!s){$('#view').innerHTML='<div class="card">暂无户号数据，点击立即同步。</div>'+syncBtn()+'<div class="card"><button class="btn ghost" onclick="doLogout()">退出登录</button></div>';return}
 const sn=s.Snapshot||{};const payable=sn.payable>0;
 const lastMonth=(s.Monthly||[]).length>1?s.Monthly[s.Monthly.length-2]:null;
 $('#view').innerHTML=` + "`" + `
 <div class="card"><div class="row" style="justify-content:space-between">
 <div><h3 style="margin:0">户号概览</h3><p class="note">${state.phone||''} · 更新于 ${sn.updated_at||'--'}</p></div>
 <div class="row">${householdSelect()}<button class="btn" onclick="doSync(this)">立即同步</button>
 <button class="btn ghost" onclick="mailTest(this)">测试邮件</button><button class="btn ghost" onclick="doLogout()">退出登录</button></div></div>
 <div class="grid">
 ${stat(payable?'应交金额':'余额','¥'+fmt(payable?sn.payable:sn.balance),'',s.LowBalance?'red':'teal')}
 ${stat('昨日用电',s.YesterdayPq==null?'--':fmt(s.YesterdayPq),'度')}
 ${stat('上月用电',lastMonth?fmt(lastMonth.pq):fmt(sn.last_month_pq),'度')}
 ${stat('年度用电',fmt(s.YearPq),'度')}
 ${stat('当月总电量',fmt(s.MonthPq),'度')}
 ${stat('谷电量（本月）',s.HasTOU?fmt(s.ValleyPq):'--','度')}
 ${stat('峰电量（本月）',s.HasTOU?fmt(s.PeakPq):'--','度')}
 ${stat('应交金额',payable?'¥'+fmt(sn.payable):'已交清','',payable?'red':'teal')}
 </div>
 ${s.HasTOU?'':'<p class="note">日用电谷/峰分时接口待验证（小程序包内无此接口），图表先展示已积累的日数据；余额、月电量、交费记录不受影响。</p>'}
 </div>
 <div class="card"><h3>月用电量（近12个月）</h3>${monthlyChart(s.Monthly||[])}</div>
 <div class="card"><h3>日用电量与谷/峰分时（近30天）</h3>${dailyChart(s.Daily||[])}</div>
 <div class="card"><h3>日报收件人</h3>
 <p class="note">每日 06:25 日报和提醒邮件发给这些邮箱，可多个，逗号分隔；留空只发给发件 QQ 邮箱。</p>
 <div class="row"><input id="mailTo" style="flex:1" placeholder="a@qq.com, b@163.com" value="${state.mailTo||''}">
 <button class="btn" onclick="saveMailTo(this)">保存</button>
 <button class="btn ghost" onclick="mailTest(this)">测试邮件</button></div></div>` + "`" + `}
function syncBtn(){return '<div class="card"><button class="btn" onclick="doSync(this)">立即同步</button></div>'}
function stat(k,v,u,cls){return ` + "`" + `<div class="stat"><div class="k">${k}</div><div class="v ${cls||''}">${v} <span class="u">${u}</span></div></div>` + "`" + `}
async function doSync(b){b.disabled=true;b.textContent='同步中…';
 try{await post('/api/sync');showErr('');state=await api('/api/state');render()}
 catch(e){showErr(e.message);b.disabled=false;b.textContent='立即同步'}}
async function saveMailTo(b){b.disabled=true;try{const d=await post('/api/settings',{mailTo:$('#mailTo').value});
 state.mailTo=$('#mailTo').value;alert('已保存，收件人 '+(d.recipients||[]).length+' 个')}catch(e){showErr(e.message)}b.disabled=false}
async function doLogout(){if(!confirm('退出当前国网账号？本地历史数据和邮件设置会保留。'))return;
 try{await post('/api/logout');state=null;boot()}catch(e){showErr(e.message)}}
async function mailTest(b){b.disabled=true;try{await post('/api/mail-test');alert('测试邮件已发送')}catch(e){showErr(e.message)}b.disabled=false}
function monthlyChart(list){if(!list.length)return '<p class="note">暂无月数据，同步后自动回填近12个月。</p>';
 const W=960,H=280,P=44,maxP=Math.max(...list.map(m=>m.pq),1),maxF=Math.max(...list.map(m=>m.fee),1);
 const bw=(W-P*2)/list.length;let bars='',labels='',line='';
 list.forEach((m,i)=>{const x=P+i*bw+bw*0.2,h=(H-70)*m.pq/maxP,y=H-40-h;
  bars+=` + "`" + `<rect x="${x}" y="${y}" width="${bw*0.6}" height="${h}" rx="4" fill="#14b8a6"><title>${m.ym} ${fmt(m.pq)}度 ¥${fmt(m.fee)}</title></rect>` + "`" + `;
  labels+=` + "`" + `<text x="${x+bw*0.3}" y="${H-18}" font-size="11" fill="#6b7280" text-anchor="middle">${m.ym.slice(4)}月</text>` + "`" + `;
  const ly=H-40-(H-70)*m.fee/maxF;line+=(i?'L':'M')+(x+bw*0.3)+' '+ly+' '});
 return ` + "`" + `<svg viewBox="0 0 ${W} ${H}" style="width:100%">${bars}<path d="${line}" fill="none" stroke="#f59e0b" stroke-width="2.5"/>${labels}</svg>
 <p class="note">柱：电量（度）　线：电费（元）</p>` + "`" + `}
function dailyChart(list){if(!list.length)return '<p class="note">暂无日数据。日分时接口验证后将自动回填近30天。</p>';
 const W=960,H=280,P=44,max=Math.max(...list.map(d=>d.total),1),bw=(W-P*2)/list.length;let out='';
 list.forEach((d,i)=>{const x=P+i*bw+bw*0.15,w=bw*0.7;let y=H-40;
  const seg=(v,c)=>{const h=(H-70)*v/max;y-=h;return ` + "`" + `<rect x="${x}" y="${y}" width="${w}" height="${h}" fill="${c}"><title>${d.date} 总${fmt(d.total)} 谷${fmt(d.valley)} 峰${fmt(d.peak)}</title></rect>` + "`" + `};
  out+=seg(d.valley,'#38bdf8')+seg(d.flat,'#a7f3d0')+seg(d.peak,'#fb923c')+seg(d.tip,'#f43f5e');
  if(i%5===0)out+=` + "`" + `<text x="${x+w/2}" y="${H-18}" font-size="11" fill="#6b7280" text-anchor="middle">${d.date.slice(5)}</text>` + "`" + `});
 return ` + "`" + `<svg viewBox="0 0 ${W} ${H}" style="width:100%">${out}</svg>
 <p class="note">谷（蓝）/ 平（绿）/ 峰（橙）/ 尖（红）堆叠</p>` + "`" + `}
async function renderPayments(){const s=cur();
 $('#view').innerHTML=` + "`" + `<div class="card"><div class="row" style="justify-content:space-between">
 <h3 style="margin:0">交费记录</h3>${householdSelect()}</div><div id="payList">加载中…</div>
 <div class="row" style="margin-top:12px"><button class="btn ghost" onclick="payPage=Math.max(1,payPage-1);renderPayments()">上一页</button>
 <span id="payInfo" class="note"></span>
 <button class="btn ghost" onclick="payPage++;renderPayments()">下一页</button></div></div>` + "`" + `;
 if(!s)return;
 try{const d=await api('/api/payments?consNo='+encodeURIComponent(s.Household.cons_no)+'&page='+payPage);
  $('#payList').innerHTML=d.list&&d.list.length?` + "`" + `<table><tr><th>交费日期</th><th>金额</th><th>渠道</th></tr>
  ${d.list.map(p=>` + "`" + `<tr><td>${p.pay_date}</td><td>¥${fmt(p.amount)}</td><td>${p.channel||'--'}</td></tr>` + "`" + `).join('')}</table>` + "`" + `
   :'<p class="note">暂无交费记录，同步后显示近一年记录。</p>';
  $('#payInfo').textContent='第 '+d.page+' 页 · 共 '+d.total+' 条'}
 catch(e){showErr(e.message)}}
boot();
</script></body></html>`
