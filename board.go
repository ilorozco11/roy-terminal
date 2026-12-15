package main

import "net/http"

// These assets contain no dynamic data. The page keeps its token in a closure,
// never in a URL, browser storage, cookies, or an HTML template.
func boardAsset(w http.ResponseWriter, path string) {
	mime, body := "text/html", boardHTML
	switch path {
	case "/board.css":
		mime, body = "text/css", boardCSS
	case "/board.js":
		mime, body = "text/javascript", boardJS
	}
	w.Header().Set("Content-Type", mime+"; charset=utf-8")
	_, _ = w.Write([]byte(body))
}

const boardHTML = `<!doctype html>
<html lang="vi"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Roy Terminal · Theo dõi</title><link rel="stylesheet" href="/board.css">
<script defer src="/board.js"></script></head>
<body><header><strong><b>&gt;_</b> ROY TERMINAL</strong><small>LOCAL / CHỈ ĐỌC</small></header>
<main><div class="bar"><h1>Phiên làm việc</h1><button id="lock" hidden>Khóa</button></div>
<p id="state" role="status">Nhập mã truy cập trong cửa sổ chạy <code>roy serve</code>.</p>
<form id="login" autocomplete="off"><label for="token">Mã truy cập</label>
<div class="bar"><input id="token" type="password" maxlength="256" autocomplete="off" required spellcheck="false">
<button type="submit">Mở bảng</button></div></form>
<section id="panes" aria-label="Danh sách phiên"></section>
<footer>Chỉ hiển thị các ô terminal do Roy quản lý. Dấu ● là ô đang chọn.
Không thu nội dung lệnh hay đường dẫn dự án.</footer></main></body></html>`

const boardCSS = `
:root{color-scheme:dark;--line:#353738;--ink:#f2f4f3;--muted:#a9adaf;--mint:#adf4d2}
*{box-sizing:border-box}body{margin:0;background:#141617;color:var(--ink);font:16px/1.5 system-ui,sans-serif}
header,main{width:min(880px,90%);margin:auto}header,.bar,article{display:flex;align-items:center;justify-content:space-between;gap:.8rem}
header{padding:1.4rem 0;border-bottom:1px solid var(--line);font:14px ui-monospace,monospace;letter-spacing:.05em}
header b{color:var(--mint);margin-right:.35em}main{padding-top:clamp(2rem,8vw,5rem)}
h1{margin:0;font-size:clamp(1.85rem,6vw,3rem);letter-spacing:-.05em;line-height:1.2}
p,footer,small,label{color:var(--muted)}p{margin:.65rem 0 2rem}label{display:block;margin-bottom:.45rem}
form{max-width:31rem}input,button{border-radius:6px;border:1px solid var(--line);font:inherit;padding:.65rem 1rem}
input{min-width:0;flex:1;background:#202324}button{background:var(--mint);color:#12211a;font-weight:600;cursor:pointer}
button:hover{background:#d9ffed}:focus-visible{outline:2px solid var(--mint);outline-offset:3px}
article{border-top:1px solid var(--line);padding:1.15rem 0;display:grid;grid-template-columns:1fr 1.5fr auto}
article code{color:var(--muted)}article.active code{color:var(--mint)}
footer{padding-top:1rem;border-top:1px solid var(--line);margin-top:3rem;font-size:.85rem}
@media(max-width:560px){header{font-size:12px}article{grid-template-columns:auto 1fr;gap:.2rem .8rem}article small{grid-column:2}}
`

const boardJS = `(() => {
  const get = id => document.getElementById(id);
  const login=get('login'), input=get('token'), lock=get('lock'), state=get('state'), panes=get('panes');
  const providers={claude:'Claude Code',codex:'Codex',ssh:'SSH',shell:'Shell'};
  const statuses={running:'Đang chạy',output:'Vừa có đầu ra',exited:'Đã thoát'};
  let token='', generation=0, timer;
  function reset(message) {
    generation++; clearTimeout(timer); token=''; input.value=''; panes.replaceChildren();
    login.hidden=false; lock.hidden=true; state.textContent=message; input.focus();
  }
  function draw(data) {
    const rows = document.createDocumentFragment();
    for (const p of data.sessions) {
      const row=document.createElement('article');
      if(p.active) row.className='active';
      for(const [tag,value] of [['code', (p.active?'● ':'')+p.id],
          ['strong',providers[p.provider]],['small',p.workspace+' / '+p.tab+' · '+statuses[p.status]]]) {
        const elem=document.createElement(tag); elem.textContent=value; row.append(elem);
      }
      rows.append(row);
    }
    panes.replaceChildren(rows);
    state.textContent=(data.total ? data.total+' ô terminal' : 'Chưa có ô terminal')+' · '+new Date(data.generatedAt).toLocaleTimeString('vi-VN');
  }
  async function refresh(gen) {
    if (!token || gen !== generation) return;
    if (!document.hidden) {
      try {
        const res=await fetch('/api/v1/sessions',{headers:{Authorization:'Bearer '+token},
          cache:'no-store',redirect:'error',credentials:'omit',signal:AbortSignal.timeout(6000)});
        if(gen!==generation) return;
        if(res.status===401) return reset('Mã không đúng hoặc máy chủ đã khởi động lại.');
        if(!res.ok) throw Error();
        const data=await res.json();
        if(gen!==generation) return;
        draw(data);
      } catch {
        if(gen!==generation) return;
        panes.replaceChildren(); state.textContent='Chưa kết nối. Mở roy tui ở cửa sổ khác. Bảng sẽ tự thử lại.';
      }
    }
    timer=setTimeout(()=>refresh(gen),document.hidden ? 5000 : 2500);
  }
  login.addEventListener('submit',event=>{
    event.preventDefault(); token=input.value; input.value=''; login.hidden=true; lock.hidden=false;
    state.textContent='Đang kết nối…'; refresh(++generation);
  });
  lock.addEventListener('click',()=>reset('Bảng đã khóa.'));
  window.addEventListener('pagehide',()=>reset('Nhập mã để mở lại.'));
})();`
