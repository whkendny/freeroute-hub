const state = {role:'Admin', locked:false, combos:[], snapshots:[], endpoints:[], instances:[], traces:[], events:[], usage:null, pools:[], isolations:[], audits:[], alerts:[], report:null, baseline:null, draft:[], comboName:'workbuddy', client:'workbuddy', forecast:null, modelHealth:[], sessionSticky:null, switchCards:[], comboTemplates:[], webhooks:[], ollama:null, policy:null, shareLinks:[]};

function esc(s){return String(s??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]))}
function toast(msg){const t=document.getElementById('toast');t.textContent=msg;t.classList.add('show');clearTimeout(window._tt);window._tt=setTimeout(()=>t.classList.remove('show'),3200)}
async function api(path, opts={}){
  const headers={'X-FreeRoute-Role':state.role, ...(opts.headers||{})};
  if(opts.body)headers['Content-Type']='application/json';
  const res=await fetch(path,{...opts,headers});
  let json;try{json=await res.json()}catch{throw new Error('服务无响应')}
  if(!json.ok)throw new Error(json.error?.code+': '+json.error?.message);
  return json.data;
}
function go(p){document.querySelectorAll('.page').forEach(e=>e.classList.remove('active'));document.getElementById('p-'+p).classList.add('active');document.querySelectorAll('#nav button').forEach(b=>b.classList.toggle('active',b.dataset.page===p));refreshPage(p)}
document.getElementById('nav').addEventListener('click',e=>{const b=e.target.closest('button[data-page]');if(b)go(b.dataset.page)});
document.getElementById('roleSel').addEventListener('change',e=>{state.role=e.target.value;document.body.dataset.role=state.role;toast('角色切换为 '+state.role+'：写入口按权限矩阵收敛')});
document.getElementById('lockBtn').addEventListener('click',()=>{
  state.locked=!state.locked;document.body.dataset.locked=String(state.locked);
  document.getElementById('lockBtn').textContent='评测锁定：'+(state.locked?'开':'关');
  document.getElementById('lockBanner').style.display=state.locked?'block':'none';
  toast(state.locked?'评测锁定：单模型、禁 failover、combo 冻结':'已退出评测锁定');
});
document.getElementById('instanceSel').addEventListener('change',()=>loadOverview());

const CLIENTS={
  workbuddy:{constraints:['OpenAI 兼容 <code>/v1</code> · 统一 Key','<b>主模型 + 辅助任务模型</b>均须指向网关（R-08）','稳定流式 Tool Calling 与 JSON 输出']},
  dsh:{constraints:['<code>omniroute launch deepseek</code>（core 级）','Node ≥ 24.9.0 · 上下文 ≥ 98,304','四项 compat 开关 + <code>auxiliary-model</code> 改道']},
  feishu:{constraints:['公网 HTTPS <code>/v1/chat/completions</code>（P2）','接入验证使用<b>非流式</b>请求','能力收敛 combo，禁止全量 auto']},
  doubao:{constraints:['仅 OpenAI Chat Completions + Function Calling','自定义公网 URL 是否允许待 P2 实测','每人最多 10 个自定义模型']},
  agent:{constraints:['四协议任选 · MCP Server 129 工具','按 <code>launch:&lt;tool&gt;:&lt;sessionId&gt;</code> 打标隔离预算']}
};

function badge(status){const cls=status==='online'||status==='pass'||status==='green'||status==='已接入'?'b-green':status==='unauthorized'||status==='yellow'||status==='待修复'?'b-amber':'b-red';return `<span class="badge ${cls}">${esc(status==='online'?'在线':status==='unauthorized'?'未登录':status)}</span>`}

async function loadAll(){
  try{
    const [ov,cat,combos]=await Promise.all([api('/api/overview'),api('/api/catalog'),api('/api/combos')]);
    state.instances=ov.instances;state.usage=ov.usage;state.pools=ov.usage.pools;
    state.endpoints=cat.endpoints;state.isolations=cat.isolations;state.alerts=cat.alerts;
    state.combos=combos.combos;state.snapshots=combos.snapshots;
    const sel=document.getElementById('instanceSel');
    sel.innerHTML=state.instances.map(i=>`<option value="${esc(i.id)}">${esc(i.name)}</option>`).join('');
    if(state.instances[0])showInstance(state.instances[0].id);
    const csel=document.getElementById('comboSel');
    csel.innerHTML=state.combos.map(c=>`<option value="${esc(c.name)}">${esc(c.name)} · ${esc(c.strategy)}</option>`).join('');
    if(state.combos.some(c=>c.name===state.comboName))csel.value=state.comboName;
    else if(state.combos[0]){state.comboName=state.combos[0].name;csel.value=state.comboName}
    csel.addEventListener('change',()=>{state.comboName=csel.value;loadComboDraft()});
    loadComboDraft();renderOverview();renderSnapshots();renderGovernance();
    await Promise.all([loadTimeline(),loadUsage(),loadBaseline(),renderClient()]);
  }catch(e){toast('加载失败：'+e.message)}
}

function showInstance(id){const i=state.instances.find(x=>x.id===id);if(!i)return;
  document.getElementById('proxyBadge').textContent='代理接口：'+(i.proxyStatus==='online'?'在线':i.proxyStatus);
  document.getElementById('adminBadge').textContent='管理接口：'+(i.adminStatus==='online'?'已登录':i.adminStatus);
  document.getElementById('proxyBadge').className='badge '+(i.proxyStatus==='online'?'b-green':'b-red');
  document.getElementById('adminBadge').className='badge '+(i.adminStatus==='online'?'b-green':'b-amber');
}
async function probeSelected(){const id=document.getElementById('instanceSel').value;if(!id)return;
  try{const d=await api(`/api/instances/${encodeURIComponent(id)}/probe`,{method:'POST'});showInstance(id);toast(d.writeBlocked?('部分成功：'+ (d.errorCode||'管理未登录')):'双通道在线 · 版本 '+d.instance.version);
    await loadAll();
  }catch(e){toast('探活失败：'+e.message)}
}
function instanceState(i){
  if(i.disabled)return '停用';
  if(i.proxyStatus==='online'&&i.adminStatus==='online')return '双通道在线';
  if(i.proxyStatus==='online')return '代理在线/管理未登录';
  if(i.proxyStatus==='unreachable')return '离线';
  return '代理在线/管理未登录';
}
function renderOverview(){
  const u=state.usage||{rows:[],pools:[],totalRequests:0};
  const ok=u.rows.reduce((s,r)=>s+r.success,0);
  const rate=u.totalRequests?(ok/u.totalRequests*100).toFixed(1):'—';
  const totalRemain=u.pools.reduce((s,p)=>s+p.remainingTokens,0);
  const switches=state.events.filter(e=>e.firstByteBefore).length;
  document.getElementById('overviewMetrics').innerHTML=`
    <div class="card"><h2>免费请求成功率 <span class="hint">North Star</span></h2><div class="metric"><span class="big">${rate}%</span><span class="sub">${u.totalRequests} 次真实轨迹</span></div><p class="note">按 X-OmniRoute-Model 实际应答归因</p></div>
    <div class="card"><h2>池去重剩余额度 <span class="hint">不重复累加</span></h2><div class="metric"><span class="big">${(totalRemain/1e6).toFixed(1)}M</span><span class="sub">tokens · ${u.pools.length} 个池</span></div><p class="note">同池多模型共享，预算只扣一次（R-06）</p></div>
    <div class="card"><h2>首字节前主动切换 <span class="hint">NFR-05</span></h2><div class="metric"><span class="big">${switches}</span><span class="sub">切换事件 · 首字节后不可 failover</span></div><p class="note">隔离中端点：${state.isolations.filter(x=>x.active).length}</p></div>`;
  document.getElementById('instanceTable').innerHTML=`<table><thead><tr><th>实例</th><th>区域</th><th>代理</th><th>管理</th><th>状态</th><th>版本</th><th>操作</th></tr></thead><tbody>`+
    state.instances.map(i=>`<tr><td>${esc(i.name)}</td><td>${esc(i.region)}</td><td>${badge(i.proxyStatus)}</td><td>${badge(i.adminStatus)}</td><td>${esc(instanceState(i))}</td><td>${esc(i.version||'未锁定')}</td><td><button class="btn sm admin-only" onclick="probeSelected()">重新探活</button> <button class="btn sm danger admin-only" onclick="toggleInstanceDisabled('${esc(i.id)}', ${!i.disabled})">${i.disabled?'启用':'停用'}</button></td></tr>`).join('')+`</tbody></table>`;
}

async function toggleInstanceDisabled(id, disabled){
  try{await api(`/api/instances/${encodeURIComponent(id)}/disabled`,{method:'POST',body:JSON.stringify({disabled})});toast(disabled?'实例已停用（写操作阻断）':'实例已启用');await loadAll();}catch(e){toast('操作失败：'+e.message)}
}

function loadComboDraft(){const c=state.combos.find(x=>x.name===state.comboName);if(!c)return;state.draft=[...c.targets];document.getElementById('strategySel').value=c.strategy;renderTargets()}
function renderTargets(){
  const eps=Object.fromEntries(state.endpoints.map(e=>[e.id,e]));
  document.getElementById('targetList').innerHTML=state.draft.map((id,i)=>{
    const e=eps[id]||{tools:false,contextWindow:0,status:'unknown'};
    return `<div class="target"><span class="idx">${i+1}</span><div class="grow"><div class="name">${esc(id)} ${e.supportsTools?'<span class="badge b-green">工具✅</span>':'<span class="badge b-red">无工具</span>'}</div>
      <div class="meta">上下文 ${e.contextWindow||'—'} · ToS ${esc(e.tosFlag||'ok')} · 状态 ${esc(e.status||'—')}</div></div>
      <button class="btn sm admin-only lock-blocked" ${i===0?'disabled':''} onclick="moveTarget(${i},-1)">↑</button>
      <button class="btn sm admin-only lock-blocked" ${i===state.draft.length-1?'disabled':''} onclick="moveTarget(${i},1)">↓</button>
      <button class="btn sm danger admin-only lock-blocked" onclick="removeTarget(${i})">移除</button></div>`;
  }).join('');
  const epsMap=Object.fromEntries(state.endpoints.map(e=>[e.id,e]));
  const bad=state.draft.filter(id=>{const e=epsMap[id];return !e||!e.supportsTools||e.tosFlag==='avoid'||e.status==='isolated'||e.status==='probing'});
  const box=document.getElementById('validationBox');box.className=bad.length?'err-box':'ok-box';
  box.textContent=bad.length?`校验失败：${bad.join('、')} 不满足工具能力 / ToS / 验活要求（R-03/R-04）`:'校验通过：全部 target 支持工具调用且无 tos: avoid 命中。';
}
function moveTarget(i,d){const j=i+d;[state.draft[i],state.draft[j]]=[state.draft[j],state.draft[i]];renderTargets()}
function removeTarget(i){state.draft.splice(i,1);renderTargets()}
function applyTemplate(){const c=state.combos.find(x=>x.name==='workbuddy');if(c){state.draft=[...c.targets];document.getElementById('strategySel').value='context-relay';renderTargets();toast('已导入 workbuddy 模板草稿，需点击「保存并生效」')}}
function confirmSaveCombo(){document.getElementById('modalTitle').textContent='确认保存并生效';document.getElementById('modalBody').textContent='将按当前顺序生成新配置快照、写入审计并下发。策略：'+document.getElementById('strategySel').value;document.getElementById('modalMask').classList.add('open')}
function closeModal(){document.getElementById('modalMask').classList.remove('open')}
async function doConfirm(){closeModal();try{
  const c=state.combos.find(x=>x.name===state.comboName);
  const d=await api('/api/combos',{method:'POST',body:JSON.stringify({name:state.comboName,strategy:document.getElementById('strategySel').value,targets:state.draft,confirm:true,expectedVersion:c?.version||0})});
  toast('已生效：'+d.snapshot.snapshotId+'（快照可回滚）');await loadAll();
}catch(e){toast('保存失败：'+e.message)}}
function renderSnapshots(){const snaps=state.snapshots.filter(s=>s.comboName===state.comboName);
  document.getElementById('snapText').textContent='当前版本 v'+(state.combos.find(c=>c.name===state.comboName)?.version||'—');
  document.getElementById('snapshotList').innerHTML=snaps.length?`<table><thead><tr><th>快照</th><th>版本</th><th>顺序</th><th>操作</th></tr></thead><tbody>`+
    snaps.map(s=>`<tr><td>${esc(s.snapshotId)}</td><td>v${s.version}</td><td>${esc(s.targets.join(' → '))}</td><td><button class="btn sm admin-only lock-blocked" onclick="rollbackTo('${esc(s.snapshotId)}')">回滚</button></td></tr>`).join('')+`</tbody></table>`:'<p class="note">暂无快照</p>';
}
function rollbackLatest(){const snaps=state.snapshots.filter(s=>s.comboName===state.comboName);if(snaps.length>1)rollbackTo(snaps[1].snapshotId);else toast('暂无可回滚的上一快照')}
async function rollbackTo(id){try{await api(`/api/combos/${encodeURIComponent(state.comboName)}/rollback`,{method:'POST',body:JSON.stringify({snapshotId:id})});toast('已回滚至 '+id);await loadAll()}catch(e){toast('回滚失败：'+e.message)}}

async function loadTimeline(){try{const d=await api('/api/traces');state.events=d.switchEvents;state.traces=d.traces;renderTimeline()}catch(e){}}
function renderTimeline(){const f=document.getElementById('triggerFilter').value;
  const items=state.events.filter(e=>f==='all'||e.trigger.includes(f));
  document.getElementById('tlList').innerHTML=items.length?items.map((e,i)=>`<div class="tl-item ${e.firstByteBefore?'':'bad'}">
    <div class="row"><b>${esc(e.trigger)}</b><span class="badge b-gray">${esc(e.requestId)}</span>
      <span class="badge ${e.firstByteBefore?'b-green':'b-red'}">${e.firstByteBefore?'首字节前':'首字节后'}</span>
      <button class="btn sm" style="margin-left:auto" onclick="this.nextElementSibling.classList.toggle('open')">展开依据</button></div>
    <div class="note">${esc(e.fromModel)} → ${esc(e.toModel)} · ${e.latencyMs||0}ms</div>
    <div class="detail"><div class="kv"><span>触发原因</span><span>${esc(e.reason)}</span>
      <span>评分依据</span><span><code>${esc(JSON.stringify(e.scoreFactors||{}))}</code></span>
      <span>交接摘要</span><span>${e.handoffChars||0} 字符 / 截断 ${e.truncatedMessages||0} 条</span>
      <span>归因口径</span><span>X-OmniRoute-Model · 仅计 1 次请求</span></div></div></div>`).join(''):'<p class="note">暂无切换事件，可到「诊断体检」触发 ① 429 主动切换。</p>';
}

async function loadUsage(){try{const d=await api('/api/usage');state.usage=d;document.getElementById('usageSource').textContent=d.attributionSource;document.getElementById('usageNote').textContent=d.note;
  document.getElementById('attributionTable').innerHTML=d.rows.length?`<table><thead><tr><th>实际应答模型</th><th>Provider</th><th>请求数</th><th>成功</th><th>Tokens In/Out</th><th>平均延迟</th></tr></thead><tbody>`+
    d.rows.map(r=>`<tr><td>${esc(r.model)}</td><td>${esc(r.provider)}</td><td>${r.requests}</td><td>${r.success}</td><td>${r.tokensIn}/${r.tokensOut}</td><td>${r.avgLatencyMs}ms</td></tr>`).join('')+`</tbody></table>`:'<p class="note">暂无请求轨迹</p>';
  document.getElementById('poolTable').innerHTML=d.pools.length?`<table><thead><tr><th>池</th><th>窗口</th><th>去重余量</th><th>共享模型</th></tr></thead><tbody>`+
    d.pools.map(p=>`<tr><td>${esc(p.name)}</td><td>${esc(p.window)}</td><td>${(p.remainingTokens/1e6).toFixed(2)}M / ${(p.totalTokens/1e6).toFixed(2)}M</td><td>${esc(p.sharedBy.join(', '))}</td></tr>`).join('')+`</tbody></table>`:'<p class="note">暂无额度池</p>';
}catch(e){}}

document.getElementById('clientChips').addEventListener('click',e=>{const c=e.target.closest('.chip');if(!c)return;state.client=c.dataset.client;document.querySelectorAll('#clientChips .chip').forEach(x=>x.classList.toggle('active',x===c));renderClient()});
async function renderClient(){const c=CLIENTS[state.client];document.getElementById('clientConstraints').innerHTML=c.constraints.map(x=>'<div style="margin-bottom:6px">• '+x+'</div>').join('');
  document.getElementById('wbInputs').style.display=state.client==='workbuddy'?'block':'none';
  try{const d=await api('/api/snippets/generate',{method:'POST',body:JSON.stringify({client:state.client,comboName:state.comboName})});document.getElementById('snippet').textContent=d.snippet;if(d.selfCheck)showSelfCheck(d.selfCheck)}catch(e){document.getElementById('snippet').textContent='请先选择可用 combo：'+e.message}
}
async function generateSnippet(){const gw='http://127.0.0.1:20128/v1';const mainOK=document.getElementById('mainPointed').checked,auxOK=document.getElementById('auxPointed').checked,auxUsage=document.getElementById('auxUsage').checked;
  try{const d=await api('/api/snippets/generate',{method:'POST',body:JSON.stringify({client:state.client,comboName:state.comboName,
    mainBaseUrl:mainOK?gw:'https://official.example/v1',mainModelId:mainOK?state.comboName:'official',
    auxiliaryBaseUrl:auxOK?gw:'https://official.example/v1',auxiliaryModelId:auxOK?state.comboName:'official',auxiliaryUsageSeen:auxUsage})});
    document.getElementById('snippet').textContent=d.snippet;if(d.selfCheck)showSelfCheck(d.selfCheck);toast('已生成配置片段（Key 已脱敏）');
  }catch(e){toast('生成失败：'+e.message)}
}
function showSelfCheck(c){const box=document.getElementById('selfCheck');box.className=c.status==='已接入'?'ok-box':'err-box';
  box.innerHTML='<b>自检结果：'+esc(c.status)+'</b><br>'+c.items.map(i=>`${i.result==='pass'?'✅':'⚠️'} ${esc(i.item)}${i.hint&&i.result!=='pass'?' — '+esc(i.hint):''}`).join('<br>');
}

async function loadGovernance(){try{const d=await api('/api/isolations');state.isolations=d.isolations;state.alerts=d.alerts;
  const audits=await api('/api/audit');
  document.getElementById('isolatedList').innerHTML=d.isolations.filter(x=>x.active).length?d.isolations.filter(x=>x.active).map(x=>`<div class="warn-box"><b>${esc(x.endpointId)}</b> <span class="badge b-red">已隔离</span>
    <div class="note">${esc(x.reason)}</div><button class="btn sm admin-only" style="margin-top:6px" onclick="restoreEndpoint('${esc(x.id)}','${esc(x.endpointId)}')">一键恢复（重过余额对账）</button></div>`).join(''):'<div class="ok-box">当前无隔离模型 · 零误计费</div>';
  document.getElementById('auditList').innerHTML=`<h2>告警</h2>`+(d.alerts.length?d.alerts.slice(-8).map(a=>`<div class="note">• ${esc(a.target)}: ${esc(a.message)}</div>`).join(''):'<div class="note">无告警</div>')+
    `<h2 style="margin-top:14px">审计日志</h2>`+(audits.length?`<table><thead><tr><th>执行者</th><th>动作</th><th>对象</th></tr></thead><tbody>`+audits.slice(-10).reverse().map(a=>`<tr><td>${esc(a.actor)}</td><td>${esc(a.action)}</td><td>${esc(a.target)}</td></tr>`).join('')+`</tbody></table>`:'<div class="note">暂无写操作</div>');
}catch(e){}}
async function restoreEndpoint(id,ep){try{await api(`/api/isolations/${encodeURIComponent(id)}/restore`,{method:'POST',body:JSON.stringify({endpointId:ep})});toast('已恢复 '+ep+'（余额对账通过）');await loadAll()}catch(e){toast('恢复失败：'+e.message)}}

async function runDoctor(){try{const d=await api('/api/doctor/run',{method:'POST',body:JSON.stringify({comboName:state.comboName})});state.report=d.report;
  const counts={green:0,yellow:0,red:0};d.report.checks.forEach(c=>counts[c.status]++);
  document.getElementById('docStatus').textContent=`完成 · ${counts.green} 绿 / ${counts.yellow} 黄 / ${counts.red} 红 / 扣费 ${d.report.billingDelta.toFixed(4)}`;
  document.getElementById('doctorResult').innerHTML=`<table><thead><tr><th>检查项</th><th>结果</th><th>说明 / 修复命令</th></tr></thead><tbody>`+
    d.report.checks.map(c=>`<tr><td>${esc(c.name)}</td><td>${badge(c.status)}</td><td>${esc(c.message)}${c.fixCommand?'<br><code>'+esc(c.fixCommand)+'</code>':''}</td></tr>`).join('')+`</tbody></table>`;
  toast('体检完成：'+d.report.status);await loadAll();
}catch(e){toast('体检失败：'+e.message)}}

async function triggerScenario(scenario,label){try{
  const res=await fetch('/v1/chat/completions',{method:'POST',headers:{'Content-Type':'application/json','X-Sandbox-Scenario':scenario,'X-FreeRoute-Client':'workbuddy'},
    body:JSON.stringify({model:state.comboName,stream:true,messages:[{role:'user',content:'请继续上一轮任务并保持 JSON 格式'}]})});
  const body=await res.text();
  document.getElementById('scenarioResult').textContent=`${label} | HTTP ${res.status}\nX-OmniRoute-Model: ${res.headers.get('X-OmniRoute-Model')||'—'}\nX-FreeRoute-Switches: ${res.headers.get('X-FreeRoute-Switches')||'—'}\n\n${body}`;
  await loadAll();
}catch(e){document.getElementById('scenarioResult').textContent='执行失败：'+e.message}}
async function loadBaseline(){try{const d=await api('/api/baseline');state.baseline=d;
  document.getElementById('baselineTable').innerHTML=`<table><thead><tr><th>模型</th><th>样本</th><th>成功率</th><th>平均延迟</th><th>工具</th><th>ToS 结论</th><th>备注</th></tr></thead><tbody>`+
    d.entries.map(e=>`<tr><td>${esc(e.provider)}/${esc(e.modelId)}</td><td>${e.samples}</td><td>${e.samples?((e.successRate*100).toFixed(1)+'%'):'—'}</td><td>${e.samples?e.avgTtftMs+'ms':'—'}</td><td>${e.supportsTools?'✅':'❌'}</td><td>${esc(e.tosStatus)}</td><td>${esc(e.note||'')}</td></tr>`).join('')+`</tbody></table><p class="note">${esc(d.note)}</p>`;
}catch(e){}}

function refreshPage(p){
  if(p==='overview'){loadOverview();loadAggregate();loadTaskSnapshots()}
  else if(p==='combos'){loadComboDraft();renderSnapshots();loadComboTemplates()}
  else if(p==='timeline'){loadTimeline();loadSessionSticky();loadSwitchCards()}
  else if(p==='usage'){loadUsage();loadForecast();loadModelHealth()}
  else if(p==='connect'){renderClient();loadDistributions()}
  else if(p==='governance'){loadGovernance();loadWebhooks();loadOllama();loadPolicy();loadShareLinks()}
  else if(p==='doctor'){loadBaseline();renderClient()}
}

// ===== Wave1: High-value UI =====

async function loadForecast(){
  try{const d=await api('/api/forecast');state.forecast=d;
    const box=document.getElementById('forecastBox');
    if(!d||!d.pools||!d.pools.length){box.innerHTML='<p class="note">暂无额度池数据</p>';return}
    box.innerHTML=d.pools.map(p=>{
      const hrs=p.hoursToExhaust||((p.estimatedTopAt&&p.ratePerHour>0)?0:null);
      const urgent=hrs&&hrs<6?'b-red':hrs&&hrs<24?'b-amber':'b-green';
      return `<div class="note" style="margin-bottom:6px">• <b>${esc(p.poolName||p.name)}</b>：剩余 <b>${(p.remainingTokens/1e6).toFixed(1)}M</b> tokens · 预计 <span class="badge ${urgent}">${hrs? hrs.toFixed(1)+'h 后触顶':(p.warning?'充足':'—')}</span>${p.warning?' <span class="note">('+esc(p.warning)+')</span>':''}</div>`;
    }).join('');
  }catch(e){document.getElementById('forecastBox').innerHTML='<p class="note">触顶预测不可用</p>'}
}

async function loadModelHealth(){
  try{const d=await api('/api/model-health');state.modelHealth=d.models||d||[];
    const box=document.getElementById('modelHealthBox');
    const list=Array.isArray(d)?d:(d.models||[]);
    if(!list.length){box.innerHTML='<p class="note">暂无健康分数据</p>';return}
    box.innerHTML='<div class="row wrap">'+list.filter(m=>(m.samples||0)>0).map(m=>{
      const score=m.healthScore??m.score??0;
      const cls=score>=70?'b-green':score>=50?'b-amber':'b-red';
      const deg=m.status==='degraded'?' <span class="badge b-amber">已降权</span>':'';
      return `<div style="min-width:180px;margin-bottom:8px"><b>${esc(m.modelId)}</b>${deg}<br><span class="badge ${cls}">${score.toFixed(0)} 分</span> <span class="note">成功率 ${((m.successRate||0)*100).toFixed(0)}% · ${m.samples||0} 样本</span></div>`;
    }).join('')||'<p class="note">暂无已采样模型</p>'+'</div>';
  }catch(e){document.getElementById('modelHealthBox').innerHTML='<p class="note">健康分不可用</p>'}
}

async function loadSessionSticky(){
  try{const key=state.events[0]?.sessionKey||'default';
    const d=await api('/api/sessions/'+encodeURIComponent(key));state.sessionSticky=d;
    const bar=document.getElementById('sessionStickyBar');
    if(!d||!d.pinnedModel){bar.style.display='none';return}
    bar.style.display='block';
    document.getElementById('sessionStickyContent').innerHTML=`
      <div class="row wrap">
        <span class="note">Session: <code>${esc(d.sessionKey||key)}</code></span>
        <span class="badge b-green">锁定模型: ${esc(d.pinnedModel)}</span>
        <span class="note">剩余粘性: ${d.ttlSeconds? d.ttlSeconds+'s':'—'}</span>
        <button class="btn sm admin-only" onclick="fixedRerun()">一键固定重跑</button>
      </div>`;
  }catch(e){document.getElementById('sessionStickyBar').style.display='none'}
}

async function fixedRerun(){
  try{await api('/api/sessions/fixed-rerun',{method:'POST',body:JSON.stringify({sessionKey:state.sessionSticky?.sessionKey||'default',comboName:state.comboName})});toast('已固定重跑：下一轮强制走锁定模型');await loadSessionSticky()}catch(e){toast('固定重跑失败：'+e.message)}
}

async function loadSwitchCards(){
  try{const d=await api('/api/switch-cards');state.switchCards=d.cards||d||[];
    const list=state.switchCards;
    if(!list.length)return;
    // Enhance timeline items with card data
    const existing=document.querySelectorAll('#tlList .tl-item');
    existing.forEach((el,i)=>{
      const card=list[i];
      if(card){el.querySelector('.detail').innerHTML=`<div class="kv">
        <span>评分因子</span><span><code>${esc(JSON.stringify(card.scoreFactors||{}))}</code></span>
        <span>交接字符</span><span>${card.handoffChars||0} 字符 / 截断 ${card.truncatedMessages||0} 条</span>
        <span>归因口径</span><span>X-OmniRoute-Model · 仅计 1 次请求</span></div>`;
      }
    });
  }catch(e){}
}

async function loadComboTemplates(){
  try{const d=await api('/api/combo-templates');state.comboTemplates=d.templates||d||[];
    const list=state.comboTemplates;
    document.getElementById('templateList').innerHTML=list.map(t=>
      `<div class="card" style="flex:1;min-width:200px;padding:10px"><b>${esc(t.name)}</b><div class="note">${esc(t.description||'')}</div><button class="btn sm admin-only lock-blocked" style="margin-top:6px" onclick="applyComboTemplate('${esc(t.name)}')">应用此模板</button></div>`
    ).join('')||'<p class="note">暂无模板</p>';
  }catch(e){document.getElementById('templateList').innerHTML='<p class="note">模板库不可用</p>'}
}

async function applyComboTemplate(name){
  try{const d=await api('/api/combo-templates/apply',{method:'POST',body:JSON.stringify({templateName:name,comboName:state.comboName})});toast('已应用模板：'+name);await loadAll()}catch(e){toast('应用失败：'+e.message)}
}

// ===== Wave2: Governance closure UI =====

async function loadWebhooks(){
  try{const d=await api('/api/webhooks');state.webhooks=d.webhooks||d||[];
    document.getElementById('webhookList').innerHTML=state.webhooks.length?
      state.webhooks.map(w=>`<div class="note">• <code>${esc(w.url)}</code> <span class="badge ${w.active?'b-green':'b-gray'}">${w.active?'启用':'停用'}</span></div>`).join(''):'<p class="note">暂无 Webhook 注册</p>';
  }catch(e){document.getElementById('webhookList').innerHTML='<p class="note">Webhook 列表不可用</p>'}
}

async function addWebhook(){
  const url=document.getElementById('whUrl').value.trim();
  if(!url){toast('请输入 Webhook URL');return}
  try{await api('/api/webhooks',{method:'POST',body:JSON.stringify({url,events:['connectionauth_failed','quota_exhausted','billing_isolated']})});toast('Webhook 已注册');document.getElementById('whUrl').value='';await loadWebhooks()}catch(e){toast('注册失败：'+e.message)}
}

async function loadOllama(){
  try{const d=await api('/api/ollama/status');state.ollama=d;
    const box=document.getElementById('ollamaBox');
    const cls=d.ready?'b-green':d.running?'b-amber':'b-red';
    box.innerHTML=`<div class="note"><span class="badge ${cls}">${d.ready?'已就绪':d.running?'运行中/未就绪':'未运行'}</span> ${esc(d.message||'')}${d.modelLoaded?'<br>模型: <code>'+esc(d.modelLoaded)+'</code>':''}</div>`;
  }catch(e){document.getElementById('ollamaBox').innerHTML='<p class="note">Ollama 状态不可用</p>'}
}

async function loadPolicy(){
  try{const d=await api('/api/policy/report');state.policy=d;
    const box=document.getElementById('policyBox');
    if(!d||!d.changes){box.innerHTML='<p class="note">无数据</p>';return}
    const riskCls=d.upgradeRisk==='ok'?'b-green':d.upgradeRisk==='needs_adjustment'?'b-amber':'b-red';
    box.innerHTML=`<div class="note">风险评级: <span class="badge ${riskCls}">${esc(d.upgradeRisk)}</span></div>`+
      d.changes.slice(0,5).map(c=>`<div class="note">• <b>${esc(c.type)}</b> ${esc(c.modelID||'')} — ${esc(c.detail)}</div>`).join('');
  }catch(e){document.getElementById('policyBox').innerHTML='<p class="note">政策周报不可用</p>'}
}

async function createShareLink(){
  const scope=document.getElementById('shareScope').value;
  const ttl=parseInt(document.getElementById('shareTTL').value);
  try{const d=await api('/api/share-links',{method:'POST',body:JSON.stringify({scope,ttlHours:ttl})});toast('分享链接已生成：'+d.token);await loadShareLinks()}catch(e){toast('生成失败：'+e.message)}
}

async function loadShareLinks(){
  try{const d=await api('/api/share-links');state.shareLinks=d||[];
    document.getElementById('shareList').innerHTML=state.shareLinks.length?
      state.shareLinks.map(s=>`<div class="note">• <code>${esc(s.token)}</code> scope=${esc(s.scope)} 过期=${esc(new Date(s.expiresAt).toLocaleString())}</div>`).join(''):'<p class="note">暂无分享链接</p>';
  }catch(e){document.getElementById('shareList').innerHTML='<p class="note">分享链接不可用</p>'}
}

async function doPlatformPair(){
  const platform=document.getElementById('pairPlatform').value;
  try{const d=await api('/api/platform-pair',{method:'POST',body:JSON.stringify({platform,comboName:state.comboName,targets:state.draft})});
    document.getElementById('pairResult').innerHTML=`<div class="ok-box">配对成功：虚拟 Key <code>${esc(d.virtualKey)}</code> · Budget Rule ${esc(d.budgetRuleId)} · ${esc(d.launchTag)}</div>`;
    toast('已生成 '+platform+' 配对');
  }catch(e){document.getElementById('pairResult').innerHTML=`<div class="err-box">配对失败：${esc(e.message)}</div>`}
}

// ===== Wave3: Management-view UI =====

async function loadAggregate(){
  try{const d=await api('/api/instances/aggregate');
    const box=document.getElementById('aggregateBox');
    if(!d||!d.length){box.innerHTML='<p class="note">暂无实例数据</p>';return}
    box.innerHTML=`<table><thead><tr><th>实例</th><th>模式</th><th>在线</th><th>Combo</th><th>端点</th><th>隔离</th></tr></thead><tbody>`+
      d.map(a=>`<tr><td>${esc(a.instanceId)}</td><td>${esc(a.mode)}</td><td>${a.online?'<span class="badge b-green">在线</span>':'<span class="badge b-red">离线</span>'}</td><td>${a.comboCount}</td><td>${a.endpointCount}</td><td>${a.isolatedCount}</td></tr>`).join('')+`</tbody></table>`;
  }catch(e){document.getElementById('aggregateBox').innerHTML='<p class="note">聚合视图不可用</p>'}
}

async function loadTaskSnapshots(){
  try{const d=await api('/api/snapshots');
    const box=document.getElementById('taskSnapshotBox');
    if(!d||!d.length){box.innerHTML='<p class="note">暂无任务快照</p><p class="note">在「切换解释」页可触发会话快照保存</p>';return}
    box.innerHTML=`<table><thead><tr><th>快照</th><th>Session</th><th>Combo</th><th>锁定模型</th><th>状态</th><th>操作</th></tr></thead><tbody>`+
      d.map(s=>`<tr><td><code>${esc(s.id)}</code></td><td>${esc(s.sessionKey)}</td><td>${esc(s.comboName)}</td><td>${esc(s.pinnedModel||'—')}</td><td><span class="badge ${s.status==='active'?'b-green':s.status==='recovered'?'b-amber':'b-gray'}">${esc(s.status)}</span></td><td>${s.status!=='recovered'?`<button class="btn sm admin-only" onclick="restoreSnapshot('${esc(s.id)}')">恢复</button>`:'—'}</td></tr>`).join('')+`</tbody></table>`;
  }catch(e){document.getElementById('taskSnapshotBox').innerHTML='<p class="note">快照列表不可用</p>'}
}

async function restoreSnapshot(id){
  try{await api(`/api/snapshots/${encodeURIComponent(id)}/restore`,{method:'POST'});toast('已恢复快照：'+id);await loadTaskSnapshots()}catch(e){toast('恢复失败：'+e.message)}
}

async function configDistribution(){
  const platform=document.getElementById('distPlatform').value;
  try{const d=await api('/api/platform-distributions',{method:'POST',body:JSON.stringify({platform,comboName:state.comboName})});
    toast('已配置 '+platform+' 独立分发：'+d.virtualKey);await loadDistributions();
  }catch(e){toast('配置失败：'+e.message)}
}

async function loadDistributions(){
  try{const d=await api('/api/platform-distributions');
    document.getElementById('distList').innerHTML=(d&&d.length)?
      d.map(x=>`<div class="note">• <b>${esc(x.platform)}</b> → combo=<code>${esc(x.comboName)}</code> · Key=<code>${esc(x.virtualKey)}</code> · Budget=${esc(x.budgetRuleId)} ${x.independent?'<span class="badge b-green">独立</span>':''}</div>`).join(''):'<p class="note">暂无独立分发配置</p>';
  }catch(e){document.getElementById('distList').innerHTML='<p class="note">分发列表不可用</p>'}
}
async function loadOverview(){try{const ov=await api('/api/overview');state.instances=ov.instances;state.usage=ov.usage;state.pools=ov.usage.pools;
  const sel=document.getElementById('instanceSel');const old=sel.value;sel.innerHTML=state.instances.map(i=>`<option value="${esc(i.id)}">${esc(i.name)}</option>`).join('');if(old)sel.value=old;
  if(state.instances[0])showInstance(sel.value||state.instances[0].id);renderOverview();
}catch(e){}}

loadAll();
