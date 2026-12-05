package handlers

// webUploadHTML is the self-contained dropzone page. No external assets so it
// works on an air-gapped LAN.
const webUploadHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<meta name="color-scheme" content="dark">
<title>{{if .PinLocked}}Unlock · {{end}}LocalGo Drop</title>
<style>
  :root {
    --bg0:#04100a; --bg1:#071a10; --card:rgba(12,28,20,.72); --border:rgba(134,239,172,.12);
    --border-strong:rgba(74,222,128,.32); --text:#eafdf3; --muted:#9fc2ae; --faint:#6b8f7a;
    --accent:#4ade80; --accent-2:#2dd4bf; --btn:#22c55e; --btn-text:#052012; --danger:#fb7185;
    --radius:18px; --radius-sm:12px;
    --font:'JetBrains Mono','Fira Code',ui-monospace,'Cascadia Code',Consolas,monospace;
  }
  *{box-sizing:border-box}
  body{
    margin:0;min-height:100vh;display:flex;justify-content:center;align-items:center;padding:1.25rem;
    font-family:var(--font);color:var(--text);line-height:1.5;
    background:radial-gradient(1200px 600px at 10% -10%,rgba(74,222,128,.16),transparent 55%),
      radial-gradient(900px 500px at 100% 0%,rgba(45,212,191,.14),transparent 50%),
      linear-gradient(180deg,var(--bg0),var(--bg1) 55%,#051209);
  }
  .shell{width:100%;max-width:560px}
  .card{background:var(--card);backdrop-filter:blur(18px);border:1px solid var(--border);
    border-radius:var(--radius);box-shadow:0 25px 50px -12px rgba(0,0,0,.6);overflow:hidden}
  .head{padding:1.4rem 1.5rem 1.2rem;border-bottom:1px solid var(--border);
    background:linear-gradient(180deg,rgba(74,222,128,.08),transparent 80%)}
  h1{margin:0;font-size:1.05rem}
  .sub{margin:.3rem 0 0;color:var(--muted);font-size:.82rem}
  .sub strong{color:var(--text)}
  .chips{display:flex;flex-wrap:wrap;gap:.5rem;margin-top:.9rem}
  .chip{padding:.3rem .65rem;border-radius:999px;font-size:.72rem;font-weight:600;color:var(--muted);
    background:rgba(7,20,13,.55);border:1px solid var(--border)}
  .body{padding:1.2rem 1.25rem 1.4rem}
  .drop{border:2px dashed var(--border-strong);border-radius:var(--radius-sm);padding:2rem 1rem;
    text-align:center;cursor:pointer;transition:background .15s,border-color .15s}
  .drop:hover,.drop.over{background:rgba(74,222,128,.08);border-color:var(--accent)}
  .drop h2{margin:0 0 .35rem;font-size:1rem}
  .drop p{margin:0;color:var(--muted);font-size:.82rem}
  .list{list-style:none;margin:1rem 0 0;padding:0;display:flex;flex-direction:column;gap:.55rem}
  .item{padding:.7rem .85rem;border:1px solid var(--border);border-radius:var(--radius-sm);
    background:rgba(7,20,13,.45);font-size:.8rem}
  .item .row{display:flex;justify-content:space-between;gap:.5rem}
  .bar{height:5px;border-radius:99px;background:rgba(255,255,255,.08);margin-top:.5rem;overflow:hidden}
  .bar>span{display:block;height:100%;width:0;background:linear-gradient(90deg,var(--accent),var(--accent-2));transition:width .1s}
  .ok{color:var(--accent)} .err{color:var(--danger)}
  .btn{display:inline-flex;align-items:center;justify-content:center;gap:.4rem;width:100%;
    background:linear-gradient(180deg,#4ade80,var(--btn));color:var(--btn-text);border:none;cursor:pointer;
    padding:.7rem .9rem;border-radius:10px;font-weight:700;font-size:.82rem;font-family:inherit;margin-top:.8rem}
  .btn:hover{filter:brightness(1.06)}
  textarea,input[type=password]{width:100%;margin-top:.6rem;padding:.75rem .9rem;border-radius:12px;
    border:1px solid var(--border);background:rgba(7,20,13,.75);color:var(--text);
    font-family:inherit;font-size:.85rem;resize:vertical}
  .pin-wrap{text-align:center;padding:.5rem .35rem}
  .pin-wrap h2{margin:0 0 .4rem;font-size:1.1rem}
  .pin-wrap p{margin:0 auto 1rem;max-width:30ch;color:var(--muted);font-size:.85rem}
  .alert{margin:.75rem 0;padding:.55rem .75rem;border-radius:10px;font-size:.8rem;
    background:rgba(251,113,133,.1);border:1px solid rgba(251,113,133,.28);color:#fecdd3}
  .foot{padding:.85rem 1.25rem 1.1rem;border-top:1px solid var(--border);color:var(--faint);font-size:.7rem;
    display:flex;justify-content:space-between}
  .hidden{display:none}
</style>
</head>
<body>
<div class="shell"><div class="card">
  <div class="head">
    <h1>LocalGo Drop</h1>
    <p class="sub">Send files to <strong>{{.Alias}}</strong> &mdash; same network, no cloud.</p>
    {{if not .PinLocked}}
    <div class="chips">
      {{if .MaxFileSize}}<span class="chip">max file {{.MaxFileSize}}</span>{{end}}
      {{if .MaxTotalSize}}<span class="chip">max total {{.MaxTotalSize}}</span>{{end}}
    </div>
    {{end}}
  </div>
  <div class="body">
    {{if .PinLocked}}
    <div class="pin-wrap">
      <h2>PIN protected</h2>
      <p>Enter the PIN shown on the receiving device to send files.</p>
      {{if .TooManyAttempts}}<div class="alert">Too many attempts. Try again in {{.RetryAfter}}.</div>
      {{else if .PinError}}<div class="alert">Incorrect PIN. Please try again.</div>{{end}}
      <form method="GET" action="/drop">
        <input type="password" name="pin" inputmode="numeric" placeholder="Enter PIN" required autofocus aria-label="PIN">
        <button class="btn" type="submit">Unlock</button>
      </form>
    </div>
    {{else}}
    <div class="drop" id="drop" role="button" tabindex="0" aria-label="Choose files">
      <h2>Drop files here</h2>
      <p>or click to choose files</p>
      <input type="file" id="picker" multiple class="hidden">
    </div>
    <ul class="list" id="list"></ul>

    <details style="margin-top:1rem">
      <summary style="cursor:pointer;color:var(--muted);font-size:.82rem">Send text / clipboard</summary>
      <textarea id="text" rows="4" placeholder="Paste text to send..."></textarea>
      <button class="btn" id="sendText" type="button">Send Text</button>
    </details>
    {{end}}
  </div>
  <div class="foot"><span>Local network transfer</span><span>Powered by LocalGo</span></div>
</div></div>

<script>
(function(){
  var PIN = {{.PIN}};
  var drop = document.getElementById('drop');
  if (!drop) return;
  var picker = document.getElementById('picker');
  var list = document.getElementById('list');
  var pinQuery = PIN ? ('?pin=' + encodeURIComponent(PIN)) : '';

  function human(n){var u=['B','KB','MB','GB'];var i=0;while(n>=1024&&i<u.length-1){n/=1024;i++}return n.toFixed(i?1:0)+u[i]}

  function send(file){
    var li = document.createElement('li');
    li.className = 'item';
    li.innerHTML = '<div class="row"><span></span><span class="pct">0%</span></div><div class="bar"><span></span></div>';
    li.querySelector('.row span').textContent = file.name + ' · ' + human(file.size);
    list.appendChild(li);

    var fd = new FormData();
    fd.append('file', file, file.name);
    var xhr = new XMLHttpRequest();
    xhr.open('POST', '/api/localgo/web-upload' + pinQuery);
    xhr.upload.onprogress = function(e){
      if (!e.lengthComputable) return;
      var p = Math.round(e.loaded / e.total * 100);
      li.querySelector('.bar>span').style.width = p + '%';
      li.querySelector('.pct').textContent = p + '%';
    };
    xhr.onload = function(){
      var ok = xhr.status >= 200 && xhr.status < 300;
      li.querySelector('.pct').textContent = ok ? 'done' : ('error ' + xhr.status);
      li.querySelector('.pct').className = 'pct ' + (ok ? 'ok' : 'err');
    };
    xhr.onerror = function(){ li.querySelector('.pct').textContent = 'network error'; };
    xhr.send(fd);
  }

  function handle(files){ for (var i=0;i<files.length;i++) send(files[i]); }

  drop.addEventListener('click', function(){ picker.click(); });
  drop.addEventListener('keydown', function(e){ if (e.key==='Enter'||e.key===' ') picker.click(); });
  picker.addEventListener('change', function(){ handle(picker.files); picker.value=''; });
  ['dragover','dragenter'].forEach(function(ev){ drop.addEventListener(ev, function(e){e.preventDefault();drop.classList.add('over')}); });
  ['dragleave','drop'].forEach(function(ev){ drop.addEventListener(ev, function(e){e.preventDefault();drop.classList.remove('over')}); });
  drop.addEventListener('drop', function(e){ if (e.dataTransfer && e.dataTransfer.files) handle(e.dataTransfer.files); });

  var sendText = document.getElementById('sendText');
  if (sendText) sendText.addEventListener('click', function(){
    var text = document.getElementById('text').value;
    if (!text) return;
    fetch('/api/localgo/web-text' + pinQuery, {method:'POST', body:text})
      .then(function(r){ sendText.textContent = r.ok ? 'Sent' : ('Error ' + r.status); })
      .catch(function(){ sendText.textContent = 'Network error'; });
  });
})();
</script>
</body>
</html>`
