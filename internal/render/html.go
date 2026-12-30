// Package render writes the review record in the formats a reviewer and their tools read.
// The HTML page is self-contained: no network, a strict CSP, every string escaped by
// html/template. Reviewer state (ticks, dissent, notes) lives in the browser's localStorage
// under the head SHA and is exported as a decisions file for `reviewtour publish`.
package render

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"strings"

	"github.com/kunalarneja/reviewtour/internal/model"
)

// HTML renders the interactive page.
func HTML(t *model.Tour) ([]byte, error) {
	funcs := template.FuncMap{
		"json": func(v any) (template.JS, error) {
			b, err := json.Marshal(v)
			if err != nil {
				return "", err
			}
			// Keep the record safe inside a <script> block: no "</script" and no HTML comment opener.
			s := strings.ReplaceAll(string(b), "</", "<\\/")
			s = strings.ReplaceAll(s, "<!--", "<\\!--")
			return template.JS(s), nil
		},
		"lines": func(s string) []string { return strings.Split(strings.TrimRight(s, "\n"), "\n") },
		"cls": func(line string) string {
			switch {
			case strings.HasPrefix(line, "+"):
				return "add"
			case strings.HasPrefix(line, "-"):
				return "del"
			case strings.HasPrefix(line, "@@"):
				return "hunk"
			}
			return ""
		},
		"inc": func(i int) int { return i + 1 },
	}
	tpl, err := template.New("page").Funcs(funcs).Parse(page)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, t); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// A tour with no claims is still a page; a tour with no layers is a bug upstream.
func init() {
	if !strings.Contains(page, "Content-Security-Policy") {
		panic("render: page template lost its CSP")
	}
}

var _ = fmt.Sprintf

const page = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src data:; form-action 'none'; base-uri 'none'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>reviewtour: {{.Repo}}#{{.Number}}</title>
<style>
:root{--bg:#fbfaf7;--fg:#1d1b17;--mut:#6b655c;--line:#e4dfd5;--card:#ffffff;--acc:#2a5db0;--ok:#1f7a3f;--warn:#9a6a00;--bad:#b3261e;--add:#e6f4ea;--del:#fbe9e7;--mono:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace}
@media (prefers-color-scheme:dark){:root{--bg:#15140f;--fg:#ece7dd;--mut:#a39c8f;--line:#2b2922;--card:#1d1b16;--acc:#8ab4ff;--ok:#6fd08c;--warn:#e3b341;--bad:#ff7b72;--add:#12301d;--del:#3a1612}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:14px/1.5 system-ui,-apple-system,Segoe UI,Roboto,sans-serif}
a{color:var(--acc)}header{padding:16px 24px;border-bottom:1px solid var(--line);display:flex;gap:16px;align-items:baseline;flex-wrap:wrap}
header h1{font-size:18px;margin:0}header .meta{color:var(--mut)}main{display:grid;grid-template-columns:260px 1fr;min-height:calc(100vh - 60px)}
nav{border-right:1px solid var(--line);padding:16px;position:sticky;top:0;height:100vh;overflow:auto}
nav ol{list-style:none;padding:0;margin:0}nav li{padding:6px 8px;border-radius:6px;cursor:pointer;display:flex;gap:8px;align-items:center}
nav li.active{background:var(--card);outline:1px solid var(--line)}nav .tier{font-size:11px;padding:1px 6px;border-radius:10px;border:1px solid var(--line);color:var(--mut)}
.tier.protected{color:var(--bad);border-color:var(--bad)}.tier.cosmetic{color:var(--mut)}
section.content{padding:16px 24px;max-width:1280px}
.card{background:var(--card);border:1px solid var(--line);border-radius:8px;padding:12px 16px;margin:0 0 16px;overflow:auto}
td:last-child{min-width:230px}
.card h2{font-size:15px;margin:0 0 8px}.card h3{font-size:14px;margin:12px 0 6px}
.badge{display:inline-block;font-size:11px;padding:1px 7px;border-radius:10px;border:1px solid var(--line);margin-left:6px}
.badge.proven{color:var(--ok);border-color:var(--ok)}.badge.asserted{color:var(--warn);border-color:var(--warn)}.badge.unverifiable{color:var(--mut)}
.hidden-banner{background:var(--del);border:1px solid var(--bad);color:var(--fg);padding:10px 14px;border-radius:8px;margin-bottom:16px}
table{border-collapse:collapse;width:100%}td,th{text-align:left;vertical-align:top;padding:6px 8px;border-top:1px solid var(--line)}th{color:var(--mut);font-weight:600;font-size:12px}
pre.diff{font:12px/1.45 var(--mono);background:var(--bg);border:1px solid var(--line);border-radius:6px;padding:8px 0;overflow:auto;margin:6px 0 12px}
pre.diff div{padding:0 12px;white-space:pre}pre.diff .add{background:var(--add)}pre.diff .del{background:var(--del)}pre.diff .hunk{color:var(--mut)}
.file{margin:10px 0}.file summary{cursor:pointer;font-family:var(--mono);font-size:13px}
.decide{display:flex;gap:6px;align-items:center;flex-wrap:wrap;margin-top:6px}
.decide button{font:inherit;font-size:12px;padding:3px 9px;border-radius:6px;border:1px solid var(--line);background:var(--card);color:var(--fg);cursor:pointer}
.decide button.on.agree{border-color:var(--ok);color:var(--ok)}.decide button.on.dissent{border-color:var(--bad);color:var(--bad)}.decide button.on.unsure{border-color:var(--warn);color:var(--warn)}
.decide input{font:inherit;font-size:12px;flex:1;min-width:160px;padding:3px 6px;border:1px solid var(--line);border-radius:6px;background:var(--bg);color:var(--fg)}
.prompt{border-left:3px solid var(--acc);padding:4px 10px;margin:8px 0;background:var(--bg)}
.toolbar{display:flex;gap:8px;align-items:center;margin-left:auto}.toolbar button{font:inherit;font-size:12px;padding:4px 10px;border-radius:6px;border:1px solid var(--line);background:var(--card);color:var(--fg);cursor:pointer}
.mut{color:var(--mut)}.notchecked li{margin:4px 0}textarea{display:none}
@media (max-width:800px){main{grid-template-columns:1fr}nav{position:static;height:auto;border-right:0;border-bottom:1px solid var(--line)}}
</style>
</head>
<body>
<header>
  <h1>{{.Repo}}#{{.Number}}: {{.Title}}</h1>
  <span class="meta">head <code>{{slice .HeadSHA 0 9}}</code> → {{.BaseRef}} · {{.Stats.Files}} files, +{{.Stats.Additions}} −{{.Stats.Deletions}} · by {{.Author}}</span>
  <div class="toolbar">
    <span class="mut" id="progress"></span>
    <button id="export">Export decisions</button>
    <button id="reset">Reset</button>
  </div>
</header>
<main>
<nav>
  <ol id="rail">
    <li data-target="overview" class="active">Overview</li>
    {{range .Layers}}<li data-target="{{.ID}}"><span>{{.ID}}</span> <span>{{.Title}}</span> <span class="tier {{.Risk}}">{{.Risk}}</span></li>{{end}}
    <li data-target="notchecked">Not checked</li>
  </ol>
</nav>
<section class="content">
{{if .Hidden}}<div class="hidden-banner"><strong>Hidden content found.</strong> Read the raw text before trusting the description or the diff.
<ul>{{range .Hidden}}<li><code>{{.Where}}</code>: {{.Kind}} — {{.Detail}}</li>{{end}}</ul></div>{{end}}

<div class="card" id="overview">
  <h2>Intent</h2>
  <p>Reading order: <strong>{{.Manifest}}</strong>{{if .Tickets}} · tickets: {{range .Tickets}}<code>{{.}}</code> {{end}}{{end}} · <a href="{{.URL}}">open the PR</a></p>
  <details><summary>PR description (raw, escaped)</summary><pre style="white-space:pre-wrap">{{.Body}}</pre></details>
  <h3>Claims the description makes</h3>
  <table><tr><th>#</th><th>Claim</th><th>Status</th><th>Evidence / reason</th><th>Your call</th></tr>
  {{range .Claims}}<tr id="row-{{.ID}}"><td>{{.ID}}</td><td>{{.Text}}</td><td><span class="badge {{.Status}}">{{.Status}}</span></td>
    <td>{{range .Evidence}}<div><code>{{.Kind}}</code> {{if .URL}}<a href="{{.URL}}">{{.Ref}}</a>{{else}}{{.Ref}}{{end}} <span class="mut">{{.Result}}</span></div>{{end}}<div class="mut">{{.Reason}}</div></td>
    <td><div class="decide" data-target="claim:{{.ID}}"><button class="agree">agree</button><button class="dissent">dissent</button><button class="unsure">unsure</button><input placeholder="note"></div></td></tr>{{end}}
  {{if not .Claims}}<tr><td colspan="5" class="mut">No checkable claim in the description.</td></tr>{{end}}
  </table>
  <h3>Checks on the head commit</h3>
  {{if .Checks}}<ul>{{range .Checks}}<li>{{if .URL}}<a href="{{.URL}}">{{.Name}}</a>{{else}}{{.Name}}{{end}} — {{.Status}}{{if .Conclusion}} / {{.Conclusion}}{{end}}</li>{{end}}</ul>{{else}}<p class="mut">None found.</p>{{end}}
</div>

{{range .Layers}}
<div class="card layer" id="{{.ID}}">
  <h2>{{.ID}} · {{.Title}} <span class="badge {{.Risk}}">{{.Risk}}</span></h2>
  <p class="mut">{{.Why}}</p>
  {{if .RiskWhy}}<p class="mut">Tier because: {{range $i, $r := .RiskWhy}}{{if $i}}; {{end}}{{$r}}{{end}}</p>{{end}}
  <div class="prompt">{{.Prompt}}</div>
  {{range .Files}}<details class="file" open><summary>{{.Path}} <span class="mut">{{.Status}} +{{.Additions}} −{{.Deletions}}</span></summary>
    {{if .Patch}}<pre class="diff">{{range lines .Patch}}<div class="{{cls .}}">{{.}}</div>{{end}}</pre>{{else}}<p class="mut">No readable patch.</p>{{end}}
  </details>{{end}}
  <div class="decide" data-target="layer:{{.ID}}"><span class="mut">This layer:</span><button class="agree">read, agree</button><button class="dissent">dissent</button><button class="unsure">unsure</button><input placeholder="note for the review"></div>
</div>
{{end}}

<div class="card" id="notchecked">
  <h2>Not checked</h2>
  <p class="mut">What this page does not establish. Anything here is yours to read.</p>
  <ul class="notchecked">{{range .NotChecked}}<li>{{.}}</li>{{end}}</ul>
</div>
<p class="mut">Generated {{.GeneratedAt.Format "2006-01-02 15:04 MST"}} by reviewtour. Decisions stay in this browser until exported; <code>reviewtour publish</code> turns the export into a pending GitHub review under your own token.</p>
</section>
</main>
<script>
(function(){
  var T = {{json .}};
  var KEY = 'reviewtour:' + T.repo + '#' + T.number + '@' + T.head_sha;
  var state; try { state = JSON.parse(localStorage.getItem(KEY) || '{}'); } catch (e) { state = {}; }
  function save(){ try { localStorage.setItem(KEY, JSON.stringify(state)); } catch (e) {} progress(); }
  function progress(){
    var total = document.querySelectorAll('.decide').length, done = 0;
    for (var k in state) if (state[k] && state[k].verdict) done++;
    document.getElementById('progress').textContent = done + ' / ' + total + ' decided';
  }
  document.querySelectorAll('.decide').forEach(function(box){
    var target = box.getAttribute('data-target');
    var cur = state[target] || {};
    var input = box.querySelector('input'); input.value = cur.note || '';
    box.querySelectorAll('button').forEach(function(b){
      if (cur.verdict === b.className) b.classList.add('on');
      b.addEventListener('click', function(){
        var v = b.classList.contains('agree') ? 'agree' : b.classList.contains('dissent') ? 'dissent' : 'unsure';
        state[target] = state[target] || {}; state[target].verdict = v;
        box.querySelectorAll('button').forEach(function(x){ x.classList.remove('on'); }); b.classList.add('on'); save();
      });
    });
    input.addEventListener('input', function(){ state[target] = state[target] || {}; state[target].note = input.value; save(); });
  });
  document.querySelectorAll('#rail li').forEach(function(li){
    li.addEventListener('click', function(){
      document.querySelectorAll('#rail li').forEach(function(x){ x.classList.remove('active'); }); li.classList.add('active');
      var el = document.getElementById(li.getAttribute('data-target')); if (el) el.scrollIntoView({behavior:'smooth', block:'start'});
    });
  });
  document.getElementById('export').addEventListener('click', function(){
    var items = [];
    for (var k in state) if (state[k] && state[k].verdict) items.push({target:k, verdict:state[k].verdict, note:state[k].note || ''});
    var out = {repo:T.repo, number:T.number, head_sha:T.head_sha, items:items};
    var blob = new Blob([JSON.stringify(out, null, 2)], {type:'application/json'});
    var a = document.createElement('a'); a.href = URL.createObjectURL(blob); a.download = 'reviewtour-decisions-' + T.number + '.json'; a.click();
  });
  document.getElementById('reset').addEventListener('click', function(){ if (!confirm('Clear your decisions for this head commit?')) return; state = {}; save(); location.reload(); });
  progress();
})();
</script>
</body>
</html>`
