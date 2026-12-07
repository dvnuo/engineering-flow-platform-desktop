// The pages of the stand-in's apps: one from the Portal, and one being made,
// tried with Spark's real helper in it.

import devHelper from '../../../internal/apps/sdk/dev.js?raw';

// The preview's app: a page of its own that speaks to the page as the SDK does.
export const samplePage = `<!doctype html><html><head><meta charset="utf-8"><style>
body{font:14px 'Segoe UI',system-ui,sans-serif;margin:24px;color:#212121;background:#fff}
:root[data-theme=dark] body{color:#f5f5f5;background:#191919}
button{font:inherit;padding:4px 12px;margin-right:6px}pre{background:rgba(127,127,127,.12);padding:8px;border-radius:6px}
</style></head><body><h2>Hello Spark (preview)</h2>
<button id="a">Save a note</button><button id="b">Pick a folder</button><button id="c">Run jira</button><button id="d">Open a link</button>
<pre id="out">…</pre><script>
var n=1,w={};addEventListener('message',function(e){if(e.source!==parent)return;var m=e.data;
if(m.method==='spark.context'){document.documentElement.dataset.theme=m.params.theme;return}
if(w[m.id]){w[m.id](m.error?{error:m.error}:m.result);delete w[m.id]}});
function call(method,params){return new Promise(function(r){var id=n++;w[id]=r;parent.postMessage({jsonrpc:'2.0',id:id,method:method,params:params||{}},'*')})}
function show(x){document.getElementById('out').textContent=JSON.stringify(x,null,2)}
call('spark.initialize').then(function(i){document.documentElement.dataset.theme=i.context.theme;show(i)});
document.getElementById('a').onclick=function(){call('spark.storage.set',{key:'note',value:new Date().toISOString()}).then(function(){return call('spark.storage.get',{key:'note'})}).then(show)};
document.getElementById('b').onclick=function(){call('spark.files.pickFolder').then(show)};
document.getElementById('c').onclick=function(){call('spark.connector.run',{connector:'jira',args:['issue','view','DEMO-1','--json']}).then(show)};
document.getElementById('d').onclick=function(){call('spark.ui.openLink',{url:'https://jira.demo.example/browse/DEMO-1'}).then(show)};
<\/script></body></html>`;

/** The page of the app being made: Spark's helper first, as the app server puts it, and a bug to find. */
export const trialPage = () => `<!doctype html><html><head><meta charset="utf-8"><script>${devHelper}<\/script><style>
body{font:14px 'Segoe UI',system-ui,sans-serif;margin:20px;color:#212121;background:#fff}
:root[data-theme=dark] body{color:#f5f5f5;background:#191919}
h2{margin:0 0 12px}label{display:block;margin:10px 0}input{font:inherit;padding:4px 8px;margin-left:6px}
button{font:inherit;padding:5px 12px;margin:0 6px 6px 0}.note{color:#777;font-size:12px}
</style></head><body><h2>Release notes</h2>
<p class="note">Drafts the notes of a release from its Jira issues.</p>
<label>Version <input id="version" placeholder="2.4.0"></label>
<button id="draft">Draft the notes</button><button id="jira">Fetch issues</button>
<ul id="notes"></ul><script>
var n=1,w={};addEventListener('message',function(e){if(e.source!==parent)return;var m=e.data;
if(m&&m.method==='spark.context'){document.documentElement.dataset.theme=m.params.theme;return}
if(m&&w[m.id]){w[m.id](m.error?{error:m.error}:m.result);delete w[m.id]}});
function call(method,params){return new Promise(function(r){var id=n++;w[id]=r;parent.postMessage({jsonrpc:'2.0',id:id,method:method,params:params||{}},'*')})}
call('spark.initialize').then(function(i){document.documentElement.dataset.theme=i.context.theme;console.log('release notes ready for', i.app.name)});
document.getElementById('draft').onclick=function(){var v=document.getElementById('version').value;
var li=document.createElement('li');li.textContent='Release '+v.trim()+': '+v.lenght.toFixed(0)+' changes';document.getElementById('notes').appendChild(li)};
document.getElementById('jira').onclick=function(){call('spark.connector.run',{connector:'jira',args:['issue','list']}).then(function(r){
var li=document.createElement('li');li.textContent=r&&r.error?'Jira: '+r.error.message:'Jira answered';document.getElementById('notes').appendChild(li)})};
<\/script></body></html>`;
