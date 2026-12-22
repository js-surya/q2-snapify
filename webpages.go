package main

import (
	"html/template"
	"net/http"

	"github.com/js-surya/q2-snapify/internal/spotweb"
)

// The phone pages: the Spotify sign-in (websetup.go) and the Encore form (onboarding.go). The Q2
// serves them on the home network; they load nothing from anywhere else. relay/callback.html, the
// return page on the web, repeats the look.

const pageHead = `{{define "head"}}<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="color-scheme" content="dark"><title>{{.}}</title>
<style>*{box-sizing:border-box}body{font:17px/1.45 -apple-system,system-ui,sans-serif;max-width:27rem;min-height:100vh;min-height:100dvh;margin:0 auto;padding:1.4rem 1.3rem 1.6rem;background:#000;color:#fff;display:flex;flex-direction:column}
header{display:flex;align-items:center;gap:.6rem;font-size:1.06rem;font-weight:700}
.steps{display:flex;gap:.5rem;list-style:none;margin:1.2rem 0 0;padding:0}.steps li{flex:1;border-top:3px solid #3c3c3c;padding-top:.45rem;font-size:.8rem;color:#a3a3a3}.steps .done{border-color:#fff}.steps [aria-current]{border-color:#fff;color:#fff;font-weight:600}
h1{font-size:1.65rem;line-height:1.15;letter-spacing:-.02em;margin:1.6rem 0 .5rem;text-wrap:balance}h2{font-size:.94rem;margin:1.6rem 0 .5rem}p{margin:0;color:#b9b9b9}a{color:inherit}
.go{display:flex;justify-content:space-between;align-items:center;width:100%;margin-top:1.2rem;padding:.95rem 1.1rem;border:0;border-radius:12px;background:#fff;color:#000;font:inherit;font-weight:600;text-decoration:none;text-align:left}.go::after{content:"";width:.55rem;height:.55rem;border:solid;border-width:2.5px 2.5px 0 0;transform:rotate(45deg)}.second{background:#2b2b2b;color:#fff}
a:focus-visible,button:focus-visible,summary:focus-visible,input:focus-visible{outline:3px solid #8ab4ff;outline-offset:3px}
.list{background:#1a1a1a;border-radius:12px}.list>div{display:flex;align-items:center;gap:.75rem;padding:.75rem .9rem}.list>div+div{border-top:1px solid #303030}.list span{flex:1;min-width:0;overflow-wrap:anywhere}.list small{display:block;font-size:.8rem;color:#a3a3a3}
.copy{border:0;border-radius:9px;min-width:5.2rem;min-height:2.75rem;padding:0 .8rem;background:#fff;color:#000;font:inherit;font-size:.9rem;font-weight:600}.copied{background:#1f3a29;color:#9be3b0}
.can>div::before{content:"";flex:none;width:.4rem;height:.75rem;margin:0 .3rem .15rem;border:solid #9be3b0;border-width:0 2.5px 2.5px 0;transform:rotate(45deg)}.can .no{color:#a3a3a3}.can .no::before{width:.75rem;height:0;margin:0 .1rem;border:solid #7a7a7a;border-width:0 0 2.5px;transform:none}
label{display:block;margin:1.2rem 0 .4rem;font-size:.88rem;color:#b9b9b9}input{width:100%;padding:.9rem;border:1.5px solid #6a6a6a;border-radius:12px;background:#111;color:#fff;font:inherit}input::placeholder{color:#8a8a8a}.good{border-color:#5fb87c}.hint{min-height:1.4em;margin-top:.4rem;font-size:.88rem;color:#9be3b0}
.bad{margin-top:1.2rem;padding:.8rem .95rem;border-radius:12px;background:#3d1b18;color:#ffd9d3;font-size:.95rem}
details{margin-top:1.4rem}summary{padding:.3rem 0;font-size:.94rem;color:#d6d6d6}details p,.note{font-size:.88rem;margin-top:.8rem}
.end{margin:auto 0;padding:2rem 0}.tick{display:grid;place-items:center;width:4.6rem;height:4.6rem;border-radius:50%;background:#fff}.tick::before{content:"";width:1rem;height:1.9rem;margin-top:-.4rem;border:solid #000;border-width:0 4.5px 4.5px 0;transform:rotate(45deg)}
.private{margin-top:auto;padding-top:1.8rem;font-size:.82rem;color:#a3a3a3}</style>
<header><svg viewBox="0 0 52 52" width="36" height="36" aria-hidden="true"><circle cx="26" cy="26" r="26" fill="#3c3c3c"/><path d="M13.5 17.6Q13.5 15.6 15.3 16.6L26.2 24.3Q27.6 25.3 26.2 26.3L15.3 34Q13.5 35 13.5 33Z" fill="#fff"/><path d="M31.2 20.8A7.4 7.4 0 0 1 31.2 31.2M35.6 16.4A13.6 13.6 0 0 1 35.6 35.6" fill="none" stroke="#fff" stroke-width="3.1" stroke-linecap="round"/></svg>Snapify</header>{{end}}
{{define "private"}}<p class="private">Private: this page comes from your Q2, and your sign-in stays there. Nothing personal is sent to Snapify's makers.</p>{{end}}`

func phonePage(name, body string) *template.Template {
	return template.Must(template.Must(template.New(name).Parse(pageHead)).Parse(body))
}

// writePage sends one of the pages under a policy that lets only its own script run.
func writePage(w http.ResponseWriter, code int, t *template.Template, nonce string, data any) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	script := ""
	if nonce != "" {
		script = "script-src 'nonce-" + nonce + "'; "
	}
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; "+script+"form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.WriteHeader(code)
	t.Execute(w, data)
}

func newNonce() string { return spotweb.NewVerifier() }

var webPINPage = phonePage("pin", `{{template "head" "Snapify sign-in"}}
{{if .}}<p class="bad" role="alert">{{.}}</p>{{end}}<h1>Enter the PIN</h1><p>The six digits on your Q2.</p>
<form><label for="pin">PIN</label><input id="pin" name="pin" inputmode="numeric" autocomplete="off" maxlength="8" required autofocus><button class="go">Next</button></form>{{template "private"}}</html>`)

var webSetupPage = phonePage("spotify", `{{template "head" "Snapify sign-in"}}
{{if eq .Step 4}}<div class="end"><div class="tick"></div><h1>You're signed in</h1><p>On your Q2, press Back, then open Snapify.</p></div>
<p class="note">Signed in until {{.Until}}. Your Q2 tells you two weeks before. You can close this page.</p>
{{else}}<ol class="steps"><li{{if eq .Step 1}} aria-current="step"{{else}} class="done"{{end}}>Make the app</li><li{{if eq .Step 2}} aria-current="step"{{else if eq .Step 3}} class="done"{{end}}>Client ID</li><li{{if eq .Step 3}} aria-current="step"{{end}}>Sign in</li></ol>
{{if .Error}}<p class="bad" role="alert">{{.Error}}</p>{{end}}
{{if eq .Step 1}}<h1>Make your own Spotify app</h1><p>Spotify gives each person a free one for browsing. You need Premium, and you only do this once.</p>
<a class="go" href="https://developer.spotify.com/dashboard/create" target="_blank" rel="noopener noreferrer">Open Spotify's site</a>
<h2>Fill in there</h2><div class="list"><div><span><small>App name and description</small>My Q2 browser</span><button class="copy" type="button" data-copy="My Q2 browser" aria-label="Copy the app name">Copy</button></div>
<div><span><small>Redirect URI</small>{{.Redirect}}</span><button class="copy" type="button" data-copy="{{.Redirect}}" aria-label="Copy the redirect URI">Copy</button></div>
<div><span><small>Which API</small>Tick Web API</span></div>
<div><span><small>Website</small>Leave it empty</span></div></div>
<p class="note">Agree to Spotify's terms if you're happy with them, tap Save, then come back to this page.</p><a class="go second" href="?step=2">I've made it</a>
{{else if eq .Step 2}}<h1>Paste its Client ID</h1><p>It's on your app's page on Spotify's site.</p>
<form method="post" autocomplete="off"><label for="client">Client ID</label><input id="client" name="client" required maxlength="64" spellcheck="false" autocapitalize="off" autocorrect="off"><p class="hint" id="hint" role="status"></p><button class="go">Next</button></form>
<p class="note">Snapify never needs the client secret, so leave it where it is.</p><p class="note"><a href="?step=1">See the steps again</a></p>
{{else}}<h1>Sign in to Spotify</h1><p>Use the account your Encore server plays from. Spotify asks you to agree, then you come straight back here.</p><a class="go" href="{{.SignIn}}">Sign in</a>
<h2>What you agree to</h2><div class="list can"><div>See your library and playlists</div><div>Start music on your Encore speaker</div><div class="no">Can't change your library</div><div class="no">Can't see your password</div></div>
<details{{if .Error}} open{{end}}><summary>Didn't come back here?</summary><p>Paste the code, or the whole address of the page you landed on, even if it shows an error.</p>
<form method="post" autocomplete="off"><label for="pasted">Code or address</label><input id="pasted" name="pasted" required maxlength="4096" spellcheck="false" autocapitalize="off" autocorrect="off"><button class="go second">Finish</button></form>
<p>"Invalid redirect URI" means the address in your Spotify app isn't exactly right. <a href="?change=1">See the steps</a></p></details>
<p class="note"><a href="?change=1">Use another Spotify app</a></p>{{end}}{{end}}
{{template "private"}}
<script nonce="{{.Nonce}}">for(const b of document.querySelectorAll("[data-copy]"))b.onclick=()=>{const i=document.createElement("input");i.value=b.dataset.copy;i.readOnly=true;i.style.cssText="position:fixed;top:0;opacity:0";document.body.append(i);i.focus();i.setSelectionRange(0,i.value.length);const ok=document.execCommand("copy");i.remove();b.focus();b.textContent=ok?"Copied":"Hold to copy";b.classList.toggle("copied",ok)}
const c=document.getElementById("client");if(c)c.oninput=()=>{const ok=/^\s*[0-9a-f]{32}\s*$/i.test(c.value);c.classList.toggle("good",ok);document.getElementById("hint").textContent=ok?"Looks right":""}</script></html>`)

var encorePage = phonePage("encore", `{{template "head" "Snapify setup"}}
{{if eq . "saved"}}<div class="end"><div class="tick"></div><h1>Saved</h1><p>Open Snapify on your Q2 and play a song. You can close this page.</p></div>
{{else}}{{if .}}<p class="bad" role="alert">{{.}}</p>{{end}}<h1>Connect your Q2 to Encore</h1><p>Use your own Encore server and its control token. This page works for five minutes.</p>
<form method="post" autocomplete="off"><label for="encore">Encore address</label><input id="encore" name="encore" placeholder="wss://encore.example/" required maxlength="2048" spellcheck="false" autocapitalize="off" autocorrect="off">
<label for="token">Encore control token</label><input id="token" name="token" type="password" autocomplete="new-password" required maxlength="2048">
<label for="snapcast">Snapcast audio address (optional)</label><input id="snapcast" name="snapcast" placeholder="Blank: audio through Encore" maxlength="255" spellcheck="false" autocapitalize="off" autocorrect="off">
<button class="go">Save to Q2</button></form>{{end}}
<p class="private">Private: this page comes from your Q2, and what you enter is saved there. Nothing personal is sent to Snapify's makers.</p></html>`)
