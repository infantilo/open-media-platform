// Kommentatorplatz (Kap. 136, K1): startet Testquelle, Monitor-Gateway und Intercom, legt additiv einen Ton-Gast an, bedient die
// Seite /commentary im headless Chromium und gibt die Ausgangswerte der Latenz aus. Räumt alles wieder ab.
//   OMP_PASSWORD=… node e2e.mjs [orchestrator-url] [cdp-port]
// Werte sind nur vorher/nachher im selben Aufbau vergleichbar (kein echtes Mikrofon, kein Netz, kein Bildschirm).
import fs from 'node:fs';
import { spawn } from 'node:child_process';
import { openTab, sleep } from '../intercom-e2e/cdp.mjs';

const GW = process.argv[2] || 'http://127.0.0.1:8000';
const CDP = Number(process.argv[3] || 9345);
const REG = process.env.OMP_REGISTRY_URL || 'http://127.0.0.1:8010';
const inject = fs.readFileSync(new URL('../intercom-e2e/inject.js', import.meta.url), 'utf8');
let failed = 0;
const check = (ok, m) => { console.log((ok ? 'OK   ' : 'FEHLER ') + m); if (!ok) failed++; };

const login = await (await fetch(GW + '/api/v1/auth/login', { method: 'POST', headers: { 'content-type': 'application/json' },
  body: JSON.stringify({ username: process.env.OMP_USER || 'admin', password: process.env.OMP_PASSWORD }) })).json();
const H = { authorization: 'Bearer ' + login.token, 'content-type': 'application/json' };
const api = async (method, path, body) => fetch(GW + '/api/v1' + path, { method, headers: H, body: body === undefined ? undefined : JSON.stringify(body) });
const json = async (url, o) => (await fetch(url, o)).json();

const made = [], tabs = [];
let guest = null, chrome = null;
async function instance(type, label) {
  const r = await api('POST', '/instances', { type, label });
  if (!r.ok) throw new Error(`${type}: ${r.status} ${await r.text()}`);
  const i = await r.json(); made.push(i.id);
  for (let n = 0; n < 60; n++) {
    const node = (await json(REG + '/x-nmos/query/v1.3/nodes')).find(x => x.label === label);
    if (node) {
      const dev = (await json(REG + '/x-nmos/query/v1.3/devices')).filter(d => d.node_id === node.id).map(d => d.id);
      const receivers = (await json(REG + '/x-nmos/query/v1.3/receivers')).filter(x => dev.includes(x.device_id));
      const senders = (await json(REG + '/x-nmos/query/v1.3/senders')).filter(x => dev.includes(x.device_id));
      if (receivers.length || senders.length) {
        // Erst jetzt lesen: direkt nach dem Start trägt der Prozess die Umgebung des Nodes noch nicht sicher.
        const env = Object.fromEntries(fs.readFileSync(`/proc/${i.pid}/environ`, 'utf8').split('\0').map(s => [s.slice(0, s.indexOf('=')), s.slice(s.indexOf('=') + 1)]));
        return { base: node.href.replace(/\/$/, ''), receivers, senders, nt: env.OMP_NODE_API_TOKEN ? { 'x-omp-node-token': env.OMP_NODE_API_TOKEN } : {}, pid: i.pid, id: i.id, nodeLabel: label };
      }
    }
    await sleep(500);
  }
  throw new Error(label + ' meldet sich nicht an');
}
async function patch(node, receiver, sender) {
  const r = await fetch(`${node.base}/x-nmos/connection/v1.2/single/receivers/${receiver.id}/staged`, { method: 'PATCH', headers: { 'content-type': 'application/json', ...node.nt },
    body: JSON.stringify(sender ? { sender_id: sender.id, master_enable: true, activation: { mode: 'activate_immediate' } } : { master_enable: false, activation: { mode: 'activate_immediate' } }) });
  if (!r.ok) throw new Error(`IS-05 ${r.status} ${await r.text()}`);
}
const median = a => [...a].sort((x, y) => x - y)[Math.floor(a.length / 2)];
const p95 = a => [...a].sort((x, y) => x - y)[Math.min(a.length - 1, Math.floor(a.length * 0.95))];
const summary = a => a.length ? `Median ${median(a).toFixed(0)} ms, p95 ${p95(a).toFixed(0)} ms (n=${a.length})` : 'keine Werte';

try {
  const src = await instance('omp-source', 'E2E Kommentar Quelle');
  const mon = await instance('omp-webrtc-gateway-monitor', 'E2E Kommentar Bild');
  const ic = await instance('omp-intercom', 'E2E Kommentar Intercom');
  await sleep(3000);
  const video = src.senders.find(s => /video/i.test(s.label)) || src.senders[0];
  const audio = src.senders.find(s => s !== video);
  const flows = await json(REG + '/x-nmos/query/v1.3/flows');
  const isVideo = s => String(flows.find(f => f.id === s.flow_id)?.format).includes('video');
  const vSender = src.senders.find(isVideo), aSender = src.senders.find(s => !isVideo(s));
  const vRecv = mon.receivers.find(r => r.format.includes('video'));
  const nodes = await (await api('GET', '/nodes')).json();
  const srcNode = nodes.find(n => n.label === 'E2E Kommentar Quelle');
  const set = await api('PATCH', `/nodes/${srcNode.id}/params/testSignalTimestamp`, { value: true });
  check(set.ok, 'Zeitstempel im Testbild eingeschaltet (' + set.status + ')');

  const inv = await json(mon.base + '/invites', { method: 'POST', headers: mon.nt, body: JSON.stringify({ label: 'E2E' }) });
  // Der Orchestrator findet den Dienst erst nach seinem nächsten Abgleich.
  let res;
  for (let n = 0; n < 60; n++) {
    res = await api('POST', '/ext/intercom/guests', { name: 'E2E-Kommentar', ttl_minutes: 20, kind: process.env.OMP_SEAT_KIND || 'commentary', audio: true });
    if (res.status !== 503) break;
    await sleep(1000);
  }
  guest = await res.json();
  check(res.status === 201 && guest.audio, 'Ton-Gast angelegt: ' + res.status + ' ' + JSON.stringify(guest));
  const u = new URL(guest.url);
  const token = u.searchParams.get('token') || new URLSearchParams(u.hash.slice(1)).get('t');

  chrome = spawn('/usr/bin/chromium', ['--headless=new', `--remote-debugging-port=${CDP}`, `--user-data-dir=/tmp/omp-commentary-e2e-${CDP}`,
    '--use-fake-ui-for-media-stream', '--autoplay-policy=no-user-gesture-required', 'about:blank'], { stdio: 'ignore' });
  for (let n = 0; n < 40; n++) { try { await fetch(`http://127.0.0.1:${CDP}/json/version`); break; } catch { await sleep(250); } }
  const open = async url => {
    const tab = await openTab(CDP, 'about:blank'); tabs.push(tab);
    await tab.send('Page.enable');
    await tab.send('Page.addScriptToEvaluateOnNewDocument', { source: inject });
    await tab.send('Page.navigate', { url });
    await sleep(800);
    await tab.evaluate("document.getElementById('go').click()");
    return tab;
  };
  const link = `${ic.base}/commentary#t=${token}&pic=${encodeURIComponent(mon.base)}&pt=${inv.token}`;
  const tab = await open(link);
  const until = async (expr, ms = 15000) => { for (let t = 0; t < ms; t += 250) { if (await tab.evaluate(expr)) return true; await sleep(250); } return false; };
  check(await until("window.__kom.pc?.connectionState === 'connected'"), 'Ton verbunden');
  check(await until("window.__kom.picPc?.connectionState === 'connected'"), 'Bild verbunden');
  // Absichtlich erst jetzt: ein Zuschauer, der vor der Quelle da ist, muss trotzdem ein Bild bekommen.
  await sleep(2000);
  await patch(mon, vRecv, vSender);
  check(await until('window.__kom.stats.frames > 25'), 'Bildzähler steigt');
  check(await until("document.getElementById('v').videoWidth > 0"), 'Bild wird angezeigt, obwohl die Quelle erst nach dem Verbinden kam');
  check(await until('window.__kom.state?.channels.some(c => c.talk)'), 'Sprechweg nach „Platz einnehmen“ offen');
  const c = await tab.evaluate('window.__kom.constraints.audio');
  check(c.echoCancellation === false && c.noiseSuppression === false && c.autoGainControl === false, 'Aufnahmefilter aus: ' + JSON.stringify(c));

  const hear = async (ms = 900) => { await tab.evaluate('window.__arm()'); await tab.evaluate('window.__tone(true)'); await sleep(ms); await tab.evaluate('window.__tone(false)'); await sleep(300); return tab.evaluate('window.__heard()'); };
  let h = await hear();
  check(h.maxRms < 0.005, 'eigene Stimme kommt ohne Schleife nicht zurück (Pegel ' + h.maxRms.toFixed(4) + ')');

  // Schleife: Mikrofon-Ausgang → eigener Programmeingang.
  const status = await json(ic.base + '/status', { headers: ic.nt });
  const micFlow = status.mxl.outputs[guest.audio.mic_out - 1].flow;
  const micSender = (await json(REG + '/x-nmos/query/v1.3/senders')).find(s => s.flow_id === micFlow);
  const list = await json(ic.base + '/x-nmos/connection/v1.2/single/receivers/', { headers: ic.nt });
  const ret = { id: list[guest.audio.ret_in - 1].replace(/\/$/, '') };
  await patch(ic, ret, micSender);
  await sleep(2000);
  h = await hear(1500);
  check(h.heardAt !== null && h.maxRms > 0.05, 'Mikrofon erreicht den MXL-Ausgang und den Rückweg (Pegel ' + h.maxRms.toFixed(3) + ')');

  await tab.evaluate("document.getElementById('cough').dispatchEvent(new KeyboardEvent('keydown',{code:'Space',bubbles:true}))");
  await sleep(500);
  h = await hear();
  check(h.maxRms < 0.005, 'Räuspern: Mikrofon stumm (Pegel ' + h.maxRms.toFixed(4) + ')');
  await tab.evaluate("window.dispatchEvent(new KeyboardEvent('keyup',{code:'Space'}))");
  await sleep(500);
  h = await hear();
  check(h.maxRms > 0.05, 'nach Loslassen wieder offen (Pegel ' + h.maxRms.toFixed(3) + ')');

  // Ausgangswert Ton: Tonschleife über den Node, Browser-Anteil als Referenz abgezogen.
  const loop = [];
  await tab.evaluate('window.__tone(false)'); await sleep(1000);
  for (let n = 0; n < 20; n++) {
    await tab.evaluate('window.__arm()');
    const t0 = await tab.evaluate('window.__tone(true)'); await sleep(700);
    const x = await tab.evaluate('window.__heard()');
    await tab.evaluate('window.__tone(false)'); await sleep(600);
    if (x.heardAt) loop.push(x.heardAt - t0);
  }
  const ref = await tab.evaluate('window.__loopbackRef(20)');
  console.log('MESS Tonschleife gesamt:   ' + summary(loop));
  console.log('MESS Browser ohne Node:    ' + summary(ref));
  if (loop.length && ref.length) console.log(`MESS Anteil Node + Netz:   ${(median(loop) - median(ref)).toFixed(0)} ms (Median-Differenz, hin und zurück)`);

  const st = await json(ic.base + '/status', { headers: ic.nt });
  console.log('MESS Mischtakt: ' + JSON.stringify({ late_ticks: st.stats?.late_ticks ?? st.late_ticks, max_tick_us: st.stats?.max_tick_us ?? st.max_tick_us }));
  console.log('MESS CPU Intercom seit Start: ' + (fs.readFileSync(`/proc/${ic.pid}/stat`, 'utf8').split(') ')[1].split(' ').slice(11, 13).reduce((a, b) => a + Number(b), 0) / 100).toFixed(1) + ' s');

  // Programmton und Bildlaufzeit.
  await patch(ic, ret, aSender);
  await sleep(2000);
  await tab.evaluate('window.__arm()'); await sleep(1500);
  h = await tab.evaluate('window.__heard()');
  check(h.maxRms > 0.01, 'Programmton kommt beim Kommentator an (Pegel ' + h.maxRms.toFixed(3) + ')');
  const pic = await tab.evaluate(`new Promise(done => {
    const v = document.getElementById('v'), cv = document.createElement('canvas'); cv.width = 49 * 8; cv.height = 8;
    const g = cv.getContext('2d', { willReadFrequently: true }), out = [];
    const read = () => {
      g.drawImage(v, 0, 0, v.videoWidth, Math.max(1, v.videoHeight / 40), 0, 0, cv.width, cv.height);
      const row = g.getImageData(0, 4, cv.width, 1).data, bits = [];
      for (let i = 0; i < 49; i++) bits.push(row[(i * 8 + 4) * 4] > 127 ? 1 : 0);
      let ts = 0; for (let i = 1; i <= 44; i++) ts = ts * 2 + bits[i];
      let sum = 0; for (let k = 0; k < 11; k++) sum += Math.floor(ts / 16 ** k) % 16;
      if (bits[0] && sum % 16 === ((bits[45] << 3) | (bits[46] << 2) | (bits[47] << 1) | bits[48])) out.push(Date.now() - ts);
      if (out.length >= 50) done(out); else v.requestVideoFrameCallback(read);
    };
    v.requestVideoFrameCallback(read); setTimeout(() => done(out), 8000);
  })`);
  check(pic.length > 10, 'Zeitstempel im Bild lesbar (' + pic.length + ' Bilder)');
  console.log('MESS Bild Quelle → Browser: ' + summary(pic));
  const jb = { a: [], v: [] };
  for (let n = 0; n < 16; n++) { await sleep(1000); const s = await tab.evaluate('({...window.__kom.stats})'); if (s.audioJitterMs != null) jb.a.push(s.audioJitterMs); if (s.videoJitterMs != null) jb.v.push(s.videoJitterMs); }
  console.log('MESS Jitterpuffer Ton:     ' + summary(jb.a));
  console.log('MESS Jitterpuffer Bild:    ' + summary(jb.v));

  if (process.env.OMP_SHOT) { // Bildschirmfoto der Seite (Handyformat) fürs Handbuch
    await tab.send('Emulation.setDeviceMetricsOverride', { width: 420, height: 800, deviceScaleFactor: 1, mobile: false });
    await sleep(1500);
    fs.writeFileSync(process.env.OMP_SHOT, Buffer.from((await tab.send('Page.captureScreenshot', {})).data, 'base64'));
  }

  // Einmessen: Ton über die Schleife im Node, Bild über den Zeitstempel; das Ergebnis kommt bei der Verwaltung an.
  await tab.evaluate("document.getElementById('calib').click()");
  await until("window.__kom.calibration !== undefined", 30000);
  const cal = await tab.evaluate('window.__kom.calibration');
  console.log('MESS Einmessen: ' + JSON.stringify(cal));
  check(cal?.sound > 0 && cal?.picture > 0, 'Einmessen liefert Ton- und Bildwert');
  await sleep(500);
  const listed = (await (await api('GET', '/ext/intercom/guests')).json()).find(g => g.id === guest.id);
  check(listed?.measured?.picture_ms > 0, 'Messwert steht in der Gästeliste: ' + JSON.stringify(listed?.measured));

  // Mehrere Zuschauer teilen sich den Encoder: CPU des Gateways mit einem und mit drei Zuschauern.
  const cpu = async () => { const read = () => fs.readFileSync(`/proc/${mon.pid}/stat`, 'utf8').split(') ')[1].split(' ').slice(11, 13).reduce((a, b) => a + Number(b), 0) / 100; const a = read(); await sleep(8000); return (read() - a) / 8 * 100; };
  const one = await cpu();
  const viewer = `new Promise(async done => {
    const p = new RTCPeerConnection(); p.addTransceiver('video', { direction: 'recvonly' });
    await p.setLocalDescription(await p.createOffer());
    await new Promise(r => { if (p.iceGatheringState === 'complete') return r(); p.onicegatheringstatechange = () => p.iceGatheringState === 'complete' && r(); setTimeout(r, 3000); });
    const h = { authorization: 'Bearer ${inv.token}', 'content-type': 'application/sdp' };
    const t0 = performance.now();
    const res = await fetch('${mon.base}/whep', { method: 'POST', headers: h, body: p.localDescription.sdp });
    if (res.status !== 201) return done({ status: res.status });
    await p.setRemoteDescription({ type: 'answer', sdp: await res.text() });
    (window.__views ||= []).push({ p, url: new URL(res.headers.get('location'), '${mon.base}').href });
    const when = {};
    const wait = async () => { let n = 0; const ms = Math.round(performance.now() - t0); if (p.connectionState === 'connected') when.connected ??= ms; (await p.getStats()).forEach(s => { if (s.type === 'inbound-rtp') { n = s.framesDecoded || 0; if (s.packetsReceived) when.packet ??= ms; if (s.keyFramesDecoded) when.key ??= ms; when.pli = s.pliCount; } }); if (n > 0 || ms > 15000) return done({ status: 201, ms, n, ...when }); setTimeout(wait, 50); };
    wait();
  })`;
  const v2 = await tab.evaluate(viewer), v3 = await tab.evaluate(viewer);
  console.log('MESS Zuschauer 2/3: ' + JSON.stringify([v2, v3]));
  check(v2.n > 0 && v3.n > 0 && v2.ms < 3000 && v3.ms < 3000, `zwei weitere Zuschauer sehen ein Bild (nach ${v2.ms} und ${v3.ms} ms)`);
  const three = await cpu();
  console.log(`MESS Gateway-CPU: 1 Zuschauer ${one.toFixed(0)} %, 3 Zuschauer ${three.toFixed(0)} % eines Kerns`);
  const other = await json(mon.base + '/invites', { method: 'POST', headers: mon.nt, body: JSON.stringify({ label: 'fremd', ttlMinutes: 1 }) });
  const sid = await tab.evaluate('window.__views[0].url');
  check((await fetch(sid, { method: 'DELETE', headers: { authorization: 'Bearer ' + other.token } })).status === 404, 'fremde Einladung kann eine Sitzung nicht beenden');
  const before = await tab.evaluate('window.__kom.stats.frames');
  await tab.evaluate(`Promise.all(window.__views.map(v => fetch(v.url, { method: 'DELETE', headers: { authorization: 'Bearer ${inv.token}' } }).then(() => v.p.close())))`);
  await sleep(2000);
  check(await tab.evaluate('window.__kom.stats.frames') > before, 'Abmelden der anderen stört das Bild nicht');

  // Gehen ALLE Zuschauer, muss der nächste trotzdem wieder ein Bild bekommen (früher hielt der Abbau die Videoquelle an).
  await fetch(`${mon.base}/invites?token=${inv.token}&disconnect=true`, { method: 'DELETE', headers: mon.nt });
  await sleep(2000);
  for (let n = 1; n <= 2; n++) {
    const v = await tab.evaluate(viewer.replace(inv.token, other.token));
    check(v.n > 0, `nach dem Abmelden aller Zuschauer bekommt ein neuer ein Bild (${n}. Mal, ${JSON.stringify(v)})`);
    await tab.evaluate(`Promise.all(window.__views.splice(0).filter(x => x.p.connectionState !== 'closed').map(x => fetch(x.url, { method: 'DELETE', headers: { authorization: 'Bearer ${other.token}' } }).then(() => x.p.close())))`);
    await sleep(1500);
  }

  // Bildausfall trennt den Ton nicht.
  await api('DELETE', '/instances/' + mon.id); made.splice(made.indexOf(mon.id), 1);
  await sleep(8000);
  check(await tab.evaluate("window.__kom.pc.connectionState === 'connected'"), 'Bild weg, Ton läuft weiter');

  const bad = await open(`${ic.base}/commentary#t=falsch`);
  await sleep(2500);
  const msg = await bad.evaluate("document.getElementById('err').textContent");
  check(/ungültig|invalid/i.test(msg), 'falsches Token: verständliche Meldung („' + msg.trim() + '“)');
} catch (e) {
  check(false, String(e.stack || e));
} finally {
  for (const t of tabs) await t.close().catch(() => {});
  if (guest?.id) check((await api('DELETE', '/ext/intercom/guests/' + guest.id)).ok, 'Gast widerrufen');
  for (const id of made) await api('DELETE', '/instances/' + id);
  chrome?.kill();
}
console.log(failed ? failed + ' FEHLER' : 'ALLES OK'); process.exit(failed ? 1 : 0);
