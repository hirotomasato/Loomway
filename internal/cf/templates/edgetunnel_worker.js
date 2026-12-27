// Loomway: Cloudflare Pages _worker.js template (VLESS over WebSocket relay).
// Supports VLESS over WebSocket (cloudflare:sockets), PROXYIP borrow exit, native SOCKS5 / HTTP full-traffic outbound,
// live Workers KV hot-update (no Pages redeploy), multi-format /sub subscriptions and the /admin panel.
import { connect } from 'cloudflare:sockets';

const DEFAULT_UUID = '__LOOMWAY_UUID__';
const DEFAULT_PROXYIP = '__LOOMWAY_PROXYIP__';
const DEFAULT_OUTBOUND_PROXY = '__LOOMWAY_OUTBOUND_PROXY__';
const DEFAULT_WS_PATH = '__LOOMWAY_WS_PATH__';
const DEFAULT_ADMIN_PASSWORD = '__LOOMWAY_ADMIN_PASSWORD__';
const DEFAULT_NODE_PREFIX = '__LOOMWAY_NODE_PREFIX__';
const DEFAULT_FINGERPRINT = '__LOOMWAY_FINGERPRINT__';

const DEFAULT_ENDPOINTS = [
  { host: 'visa.cn', port: 443, label: 'Preferred 01' },
  { host: 'www.visa.com.sg', port: 443, label: 'Preferred 02' },
  { host: 'www.visa.com.hk', port: 443, label: 'Preferred 03' },
  { host: 'www.visa.com.tw', port: 443, label: 'Preferred 04' },
  { host: 'www.visakorea.com', port: 443, label: 'Preferred 05' },
  { host: 'www.visa.co.jp', port: 443, label: 'Preferred 06' },
  { host: 'usa.visa.com', port: 443, label: 'Preferred 07' },
  { host: 'myanmar.visa.com', port: 443, label: 'Preferred 08' },
  { host: 'www.visa.com', port: 443, label: 'Preferred 09' },
  { host: 'africa.visa.com', port: 443, label: 'Preferred 10' },
  { host: 'icook.hk', port: 443, label: 'Preferred 11' },
  { host: 'icook.tw', port: 443, label: 'Preferred 12' },
  { host: 'shopify.com', port: 443, label: 'Preferred 13' },
  { host: 'time.is', port: 443, label: 'Preferred 14' },
  { host: 'www.gov.ua', port: 443, label: 'Preferred 15' },
  { host: 'www.csgo.com', port: 443, label: 'Preferred 16' },
  { host: 'japan.com', port: 443, label: 'Preferred 17' },
  { host: 'singapore.com', port: 443, label: 'Preferred 18' },
  { host: 'skk.moe', port: 443, label: 'Preferred 19' },
  { host: 'www.shopify.com', port: 443, label: 'Preferred 20' },
  { host: 'www.udemy.com', port: 443, label: 'Preferred 21' },
  { host: 'www.wto.org', port: 443, label: 'Preferred 22' },
  { host: 'www.who.int', port: 443, label: 'Preferred 23' },
  { host: 'www.ipget.net', port: 443, label: 'Preferred 24' },
  { host: 'www.digitalocean.com', port: 443, label: 'Preferred 25' },
  { host: 'www.cloudflare.com', port: 443, label: 'Preferred 26' },
  { host: 'cloudflare.182682.xyz', port: 443, label: 'Preferred 27' },
  { host: 'cdn.xn--b6gac.eu.org', port: 443, label: 'Preferred 28' },
  { host: 'edgetunnel.anycast.eu.org', port: 443, label: 'Preferred 29' },
  { host: 'bestcf.top', port: 443, label: 'Preferred 30' },
];

const WS_READY_STATE_OPEN = 1;
const WS_READY_STATE_CLOSING = 2;

export default {
  async fetch(request, env, ctx) {
    try {
      const url = new URL(request.url);
      const cfg = await loadConfig(env, url.hostname);
      const upgradeHeader = request.headers.get('Upgrade');

      if (upgradeHeader && upgradeHeader.toLowerCase() === 'websocket') {
        return await handleVlessOverWS(request, cfg);
      }

      if (url.pathname === '/sub' || url.pathname === `/sub/${cfg.uuid}`) {
        const token = url.searchParams.get('token') || (url.pathname.startsWith('/sub/') ? url.pathname.slice(5) : '');
        if (!token || token.toLowerCase() !== cfg.uuid.toLowerCase()) {
          return new Response('Unauthorized', { status: 403 });
        }
        return buildSubscriptionResponse(request, url, cfg);
      }

      if (url.pathname === '/admin') {
        return new Response(renderAdminHtml(url.hostname), {
          headers: { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' },
        });
      }

      if (url.pathname === '/admin/api') {
        return await handleAdminApi(request, env, cfg);
      }

      if (url.pathname === '/health') {
        return Response.json({
          ok: true,
          service: 'loomway',
          host: url.hostname,
          outbound_mode: cfg.outboundProxy ? 'chained-proxy' : (cfg.proxyIP ? 'proxyip' : 'direct'),
        });
      }

      return new Response(renderDecoyHtml(url.hostname), {
        headers: { 'content-type': 'text/html; charset=utf-8' },
      });
    } catch (err) {
      return new Response(`Edge error: ${err && err.message ? err.message : String(err)}`, { status: 500 });
    }
  },
};

async function loadConfig(env, hostname) {
  let kvMeta = {};
  if (env && env.KV) {
    try {
      const raw = await env.KV.get('meta');
      if (raw) kvMeta = JSON.parse(raw);
    } catch (_) {
      kvMeta = {};
    }
  }
  const uuid = (kvMeta.uuid || (env && env.UUID) || DEFAULT_UUID).trim();
  const proxyIP = (kvMeta.proxy_ip !== undefined ? kvMeta.proxy_ip : ((env && env.PROXYIP) || DEFAULT_PROXYIP)).trim();
  const outboundProxy = (
    kvMeta.outbound_proxy !== undefined
      ? kvMeta.outbound_proxy
      : ((env && env.OUTBOUND_PROXY) || DEFAULT_OUTBOUND_PROXY)
  ).trim();
  const wsPath = normalizePath(kvMeta.ws_path || (env && env.WS_PATH) || DEFAULT_WS_PATH || '/');
  const adminPassword = (kvMeta.admin_password || (env && env.ADMIN_PASSWORD) || DEFAULT_ADMIN_PASSWORD).trim();
  const nodePrefix = (kvMeta.node_prefix || DEFAULT_NODE_PREFIX || 'Loomway').trim();
  const fingerprint = (kvMeta.fingerprint || (env && env.FINGERPRINT) || DEFAULT_FINGERPRINT || 'chrome').trim();
  const customHost = (kvMeta.custom_domain || '').trim();
  const endpoints = Array.isArray(kvMeta.endpoints) && kvMeta.endpoints.length > 0 ? kvMeta.endpoints : DEFAULT_ENDPOINTS;

  return {
    uuid,
    proxyIP,
    outboundProxy,
    wsPath,
    adminPassword,
    nodePrefix,
    fingerprint,
    host: customHost || hostname,
    endpoints,
  };
}

function normalizePath(p) {
  if (!p) return '/';
  const s = String(p).trim();
  if (!s) return '/';
  return s.startsWith('/') ? s : `/${s}`;
}

function verifyAdminAuth(request, cfg) {
  const auth = request.headers.get('Authorization') || '';
  const token = auth.startsWith('Bearer ') ? auth.slice(7).trim() : '';
  return Boolean(cfg.adminPassword && token && token === cfg.adminPassword);
}

async function handleAdminApi(request, env, cfg) {
  if (request.method === 'POST') {
    let body = {};
    try {
      body = await request.json();
    } catch (_) {
      return Response.json({ ok: false, error: 'Invalid JSON body' }, { status: 400 });
    }
    if (body.action === 'login') {
      if (body.password && body.password === cfg.adminPassword) {
        return Response.json({
          ok: true,
          config: {
            host: cfg.host,
            uuid: cfg.uuid,
            ws_path: cfg.wsPath,
            proxy_ip: cfg.proxyIP,
            outbound_proxy: cfg.outboundProxy,
            node_prefix: cfg.nodePrefix,
            endpoints: cfg.endpoints,
            kv_bound: Boolean(env && env.KV),
          },
        });
      }
      return Response.json({ ok: false, error: 'Wrong admin password' }, { status: 401 });
    }
    if (!verifyAdminAuth(request, cfg)) {
      return Response.json({ ok: false, error: 'Unauthorized. Sign in first.' }, { status: 401 });
    }
    if (body.action === 'save') {
      if (!env || !env.KV) {
        return Response.json({ ok: false, error: 'This project has no KV binding, so config cannot be saved online' }, { status: 400 });
      }
      let existing = {};
      try {
        const raw = await env.KV.get('meta');
        if (raw) existing = JSON.parse(raw);
      } catch (_) {}

      const nextEndpoints = parseEndpointsText(body.endpoints_text);
      const updated = {
        ...existing,
        uuid: cfg.uuid,
        admin_password: body.new_password ? String(body.new_password).trim() : cfg.adminPassword,
        proxy_ip: typeof body.proxy_ip === 'string' ? body.proxy_ip.trim() : cfg.proxyIP,
        outbound_proxy: typeof body.outbound_proxy === 'string' ? body.outbound_proxy.trim() : cfg.outboundProxy,
        ws_path: typeof body.ws_path === 'string' ? normalizePath(body.ws_path) : cfg.wsPath,
        node_prefix: typeof body.node_prefix === 'string' && body.node_prefix.trim() ? body.node_prefix.trim() : cfg.nodePrefix,
        endpoints: nextEndpoints.length > 0 ? nextEndpoints : cfg.endpoints,
        updated_at: new Date().toISOString(),
      };
      await env.KV.put('meta', JSON.stringify(updated));
      return Response.json({ ok: true, message: 'Config hot-written to Workers KV and live now, no redeploy needed', config: updated });
    }
  }
  return Response.json({ ok: false, error: 'Unsupported action' }, { status: 405 });
}

function parseEndpointsText(text) {
  if (typeof text !== 'string' || !text.trim()) return [];
  const out = [];
  for (const rawLine of text.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line || line.startsWith('#')) continue;
    const [addrPart, labelPart] = line.split('#');
    const addr = (addrPart || '').trim();
    if (!addr) continue;
    let host = addr;
    let port = 443;
    const idx = addr.lastIndexOf(':');
    if (idx > 0 && !addr.endsWith(']')) {
      const p = Number(addr.slice(idx + 1));
      if (Number.isInteger(p) && p > 0 && p <= 65535) {
        host = addr.slice(0, idx);
        port = p;
      }
    }
    out.push({
      host,
      port,
      label: (labelPart || '').trim() || `Fast-${String(out.length + 1).padStart(2, '0')}`,
    });
  }
  return out;
}

function buildVlessLinks(cfg) {
  const pathParam = encodeURIComponent(cfg.wsPath === '/' ? '/?ed=2048' : `${cfg.wsPath}?ed=2048`);
  const list = [{ host: cfg.host, port: 443, label: `${cfg.nodePrefix}-direct` }, ...cfg.endpoints];
  const fp = cfg.fingerprint || 'chrome';
  return list.map((ep, idx) => {
    const name = ep.label || `${cfg.nodePrefix}-${idx + 1}`;
    const hostFormatted = ep.host.includes(':') && !ep.host.startsWith('[') ? `[${ep.host}]` : ep.host;
    return `vless://${cfg.uuid}@${hostFormatted}:${ep.port || 443}?encryption=none&security=tls&sni=${encodeURIComponent(cfg.host)}&fp=${encodeURIComponent(fp)}&type=ws&host=${encodeURIComponent(cfg.host)}&path=${pathParam}#${encodeURIComponent(name)}`;
  });
}


function buildClashYaml(cfg) {
  const wsPath = cfg.wsPath === '/' ? '/?ed=2048' : `${cfg.wsPath}?ed=2048`;
  const list = [{ host: cfg.host, port: 443, label: `${cfg.nodePrefix}-direct` }, ...cfg.endpoints];
  const proxies = [];
  const names = [];
  for (let i = 0; i < list.length; i++) {
    const ep = list[i];
    const name = (ep.label || `${cfg.nodePrefix}-${i + 1}`).replace(/["\r\n]/g, '');
    names.push(name);
    proxies.push([
      `  - name: "${name}"`,
      `    type: vless`,
      `    server: ${ep.host}`,
      `    port: ${ep.port || 443}`,
      `    uuid: ${cfg.uuid}`,
      `    udp: true`,
      `    tls: true`,
      `    servername: ${cfg.host}`,
      `    client-fingerprint: chrome`,
      `    network: ws`,
      `    ws-opts:`,
      `      path: "${wsPath}"`,
      `      headers:`,
      `        Host: ${cfg.host}`,
    ].join('\n'));
  }
  const nameYaml = names.map((n) => `      - "${n}"`).join('\n');
  return [
    'port: 7890',
    'socks-port: 7891',
    'allow-lan: false',
    'mode: rule',
    'log-level: info',
    'dns:',
    '  enable: true',
    '  enhanced-mode: fake-ip',
    '  nameserver:',
    '    - 223.5.5.5',
    '    - 119.29.29.29',
    'proxies:',
    proxies.join('\n'),
    'proxy-groups:',
    '  - name: "Node select"',
    '    type: select',
    '    proxies:',
    '      - "Auto preferred"',
    nameYaml,
    '  - name: "Auto preferred"',
    '    type: url-test',
    '    url: "https://www.gstatic.com/generate_204"',
    '    interval: 300',
    '    tolerance: 50',
    '    proxies:',
    nameYaml,
    'rules:',
    '  - GEOIP,CN,DIRECT',
    '  - MATCH,Node select',
    '',
  ].join('\n');
}

function buildSingboxJson(cfg) {
  const wsPath = cfg.wsPath === '/' ? '/?ed=2048' : `${cfg.wsPath}?ed=2048`;
  const list = [{ host: cfg.host, port: 443, label: `${cfg.nodePrefix}-direct` }, ...cfg.endpoints];
  const tags = [];
  const outbounds = [];
  for (let i = 0; i < list.length; i++) {
    const ep = list[i];
    const tag = ep.label || `${cfg.nodePrefix}-${i + 1}`;
    tags.push(tag);
    outbounds.push({
      type: 'vless',
      tag,
      server: ep.host,
      server_port: ep.port || 443,
      uuid: cfg.uuid,
      tls: {
        enabled: true,
        server_name: cfg.host,
        utls: { enabled: true, fingerprint: 'chrome' },
      },
      transport: {
        type: 'ws',
        path: wsPath,
        headers: { Host: cfg.host },
      },
    });
  }
  return JSON.stringify({
    log: { level: 'info' },
    outbounds: [
      { type: 'selector', tag: 'Node select', outbounds: ['Auto preferred', ...tags], default: 'Auto preferred' },
      { type: 'urltest', tag: 'Auto preferred', outbounds: tags, url: 'https://www.gstatic.com/generate_204', interval: '5m' },
      ...outbounds,
      { type: 'direct', tag: 'direct' },
    ],
  }, null, 2);
}

function buildSubscriptionResponse(request, url, cfg) {
  const ua = (request.headers.get('User-Agent') || '').toLowerCase();
  let target = (url.searchParams.get('target') || '').toLowerCase();
  if (!target) {
    if (ua.includes('clash') || ua.includes('mihomo') || ua.includes('meta') || ua.includes('flclash')) {
      target = 'clash';
    } else if (ua.includes('sing-box') || ua.includes('singbox') || ua.includes('sfa') || ua.includes('sfi')) {
      target = 'singbox';
    } else {
      target = 'base64';
    }
  }
  if (target === 'clash') {
    return new Response(buildClashYaml(cfg), {
      headers: {
        'content-type': 'text/yaml; charset=utf-8',
        'content-disposition': 'attachment; filename="loomway-clash.yaml"',
        'profile-update-interval': '12',
      },
    });
  }
  if (target === 'singbox' || target === 'sing-box') {
    return new Response(buildSingboxJson(cfg), {
      headers: {
        'content-type': 'application/json; charset=utf-8',
        'content-disposition': 'attachment; filename="loomway-singbox.json"',
        'profile-update-interval': '12',
      },
    });
  }
  const links = buildVlessLinks(cfg).join('\n');
  const encoded = btoa(unescape(encodeURIComponent(links)));
  return new Response(encoded, {
    headers: {
      'content-type': 'text/plain; charset=utf-8',
      'profile-update-interval': '12',
    },
  });
}

// ---------------- Outbound Chaining: SOCKS5 & HTTP CONNECT ----------------

function parseOutboundProxy(raw) {
  if (!raw || !raw.trim()) return null;
  let str = raw.trim();
  if (!/^[a-z0-9]+:\/\//i.test(str)) {
    str = 'socks5://' + str;
  }
  let u;
  try {
    u = new URL(str);
  } catch (_) {
    return null;
  }
  const scheme = u.protocol.replace(':', '').toLowerCase();
  if (!['socks5', 'socks5h', 'http', 'https'].includes(scheme)) return null;
  const host = u.hostname;
  const port = Number(u.port) || (scheme.startsWith('socks') ? 1080 : (scheme === 'https' ? 443 : 80));
  if (!host) return null;
  return {
    type: scheme.startsWith('socks') ? 'socks5' : 'http',
    tls: scheme === 'https',
    host,
    port,
    username: decodeURIComponent(u.username || ''),
    password: decodeURIComponent(u.password || ''),
  };
}

async function readExact(reader, count, carryRef) {
  while (carryRef.buf.length < count) {
    const { value, done } = await reader.read();
    if (done || !value) throw new Error('proxy closed during handshake');
    const chunk = new Uint8Array(value);
    const merged = new Uint8Array(carryRef.buf.length + chunk.length);
    merged.set(carryRef.buf, 0);
    merged.set(chunk, carryRef.buf.length);
    carryRef.buf = merged;
  }
  const out = carryRef.buf.slice(0, count);
  carryRef.buf = carryRef.buf.slice(count);
  return out;
}

async function connectViaSocks5(proxyCfg, addressType, targetHost, targetPort) {
  const sock = connect({ hostname: proxyCfg.host, port: proxyCfg.port });
  const writer = sock.writable.getWriter();
  const reader = sock.readable.getReader();
  const carry = { buf: new Uint8Array(0) };

  try {
    const hasAuth = Boolean(proxyCfg.username || proxyCfg.password);
    await writer.write(hasAuth ? new Uint8Array([5, 2, 0, 2]) : new Uint8Array([5, 1, 0]));
    const greet = await readExact(reader, 2, carry);
    if (greet[0] !== 5 || greet[1] === 0xff) throw new Error('socks5 greeting rejected');

    if (greet[1] === 2) {
      const enc = new TextEncoder();
      const uBytes = enc.encode(proxyCfg.username);
      const pBytes = enc.encode(proxyCfg.password);
      const authReq = new Uint8Array(3 + uBytes.length + pBytes.length);
      authReq[0] = 1;
      authReq[1] = uBytes.length;
      authReq.set(uBytes, 2);
      authReq[2 + uBytes.length] = pBytes.length;
      authReq.set(pBytes, 3 + uBytes.length);
      await writer.write(authReq);
      const authResp = await readExact(reader, 2, carry);
      if (authResp[1] !== 0) throw new Error('socks5 auth failed');
    }

    let addrBytes;
    let atyp = 3;
    if (addressType === 1) {
      atyp = 1;
      addrBytes = new Uint8Array(targetHost.split('.').map(Number));
    } else {
      atyp = 3;
      const hostBytes = new TextEncoder().encode(targetHost);
      addrBytes = new Uint8Array(1 + hostBytes.length);
      addrBytes[0] = hostBytes.length;
      addrBytes.set(hostBytes, 1);
    }

    const req = new Uint8Array(4 + addrBytes.length + 2);
    req[0] = 5;
    req[1] = 1; // CONNECT
    req[2] = 0;
    req[3] = atyp;
    req.set(addrBytes, 4);
    req[4 + addrBytes.length] = (targetPort >> 8) & 0xff;
    req[5 + addrBytes.length] = targetPort & 0xff;
    await writer.write(req);

    const head = await readExact(reader, 4, carry);
    if (head[0] !== 5 || head[1] !== 0) throw new Error(`socks5 connect failed (${head[1]})`);
    if (head[3] === 1) await readExact(reader, 6, carry);
    else if (head[3] === 4) await readExact(reader, 18, carry);
    else if (head[3] === 3) {
      const lenB = await readExact(reader, 1, carry);
      await readExact(reader, lenB[0] + 2, carry);
    }
  } finally {
    writer.releaseLock();
    reader.releaseLock();
  }
  return { socket: sock, leftover: carry.buf };
}

async function connectViaHttpProxy(proxyCfg, targetHost, targetPort) {
  const opts = { hostname: proxyCfg.host, port: proxyCfg.port };
  if (proxyCfg.tls) opts.secureTransport = 'on';
  const sock = connect(opts);
  const writer = sock.writable.getWriter();
  const reader = sock.readable.getReader();
  const carry = { buf: new Uint8Array(0) };

  try {
    const dest = targetHost.includes(':') ? `[${targetHost}]:${targetPort}` : `${targetHost}:${targetPort}`;
    const lines = [`CONNECT ${dest} HTTP/1.1`, `Host: ${dest}`];
    if (proxyCfg.username || proxyCfg.password) {
      const creds = btoa(`${proxyCfg.username}:${proxyCfg.password}`);
      lines.push(`Proxy-Authorization: Basic ${creds}`);
    }
    lines.push('Proxy-Connection: Keep-Alive', '', '');
    await writer.write(new TextEncoder().encode(lines.join('\r\n')));

    // Read until \r\n\r\n
    let sepIdx = -1;
    while (sepIdx === -1) {
      const { value, done } = await reader.read();
      if (done || !value) throw new Error('http proxy closed');
      const chunk = new Uint8Array(value);
      const merged = new Uint8Array(carry.buf.length + chunk.length);
      merged.set(carry.buf, 0);
      merged.set(chunk, carry.buf.length);
      carry.buf = merged;
      if (carry.buf.length > 8192) throw new Error('http proxy header too large');
      for (let i = 0; i <= carry.buf.length - 4; i++) {
        if (carry.buf[i] === 13 && carry.buf[i + 1] === 10 && carry.buf[i + 2] === 13 && carry.buf[i + 3] === 10) {
          sepIdx = i;
          break;
        }
      }
    }
    const statusLine = new TextDecoder().decode(carry.buf.slice(0, sepIdx)).split('\r\n')[0] || '';
    if (!/\s200\b/.test(statusLine)) throw new Error(`http proxy rejected: ${statusLine}`);
    carry.buf = carry.buf.slice(sepIdx + 4);
  } finally {
    writer.releaseLock();
    reader.releaseLock();
  }
  return { socket: sock, leftover: carry.buf };
}

// ---------------- VLESS over WebSocket Core ----------------

async function handleVlessOverWS(request, cfg) {
  const wsPair = new WebSocketPair();
  const [client, webSocket] = Object.values(wsPair);
  webSocket.accept();

  let remoteSocketWrapper = { value: null };
  let isDns = false;
  let udpStreamWrite = null;
  const earlyDataHeader = request.headers.get('sec-websocket-protocol') || '';

  const readableStream = makeReadableWebSocketStream(webSocket, earlyDataHeader);

  readableStream.pipeTo(new WritableStream({
    async write(chunk) {
      if (isDns && udpStreamWrite) {
        return udpStreamWrite(chunk);
      }
      if (remoteSocketWrapper.value) {
        const writer = remoteSocketWrapper.value.writable.getWriter();
        await writer.write(chunk);
        writer.releaseLock();
        return;
      }
      const parsed = parseVlessHeader(chunk, cfg.uuid);
      if (parsed.hasError) {
        throw new Error(parsed.message);
      }
      const vlessResponseHeader = new Uint8Array([parsed.vlessVersion[0], 0]);
      const rawClientData = chunk.slice(parsed.rawDataIndex);

      if (parsed.isUDP) {
        if (parsed.portRemote === 53) {
          isDns = true;
          const { write } = await handleUDPOutBound(webSocket, vlessResponseHeader);
          udpStreamWrite = write;
          udpStreamWrite(rawClientData);
          return;
        }
        throw new Error('UDP proxy is only enabled for DNS port 53');
      }

      // Do not await the outbound pipeline: remoteSocketToWS resolves only when the
      // remote socket closes, and awaiting it here would block the readable stream
      // (WritableStream backpressure) so later WebSocket frames would never reach
      // the remote socket. Start it and let the readable stream continue immediately.
      handleTCPOutBound(
        remoteSocketWrapper,
        parsed.addressType,
        parsed.addressRemote,
        parsed.portRemote,
        rawClientData,
        webSocket,
        vlessResponseHeader,
        cfg,
      ).catch(() => safeCloseWebSocket(webSocket));
    },
    close() {},
    abort() {},
  })).catch(() => {
    safeCloseWebSocket(webSocket);
  });

  return new Response(null, { status: 101, webSocket: client });
}

function makeReadableWebSocketStream(webSocketServer, earlyDataHeader) {
  let cancelled = false;
  return new ReadableStream({
    start(controller) {
      webSocketServer.addEventListener('message', (event) => {
        if (cancelled) return;
        controller.enqueue(event.data);
      });
      webSocketServer.addEventListener('close', () => {
        safeCloseWebSocket(webSocketServer);
        if (!cancelled) controller.close();
      });
      webSocketServer.addEventListener('error', (err) => {
        controller.error(err);
      });
      const { earlyData, error } = base64ToArrayBuffer(earlyDataHeader);
      if (error) {
        controller.error(error);
      } else if (earlyData) {
        controller.enqueue(earlyData);
      }
    },
    cancel() {
      cancelled = true;
      safeCloseWebSocket(webSocketServer);
    },
  });
}

function parseVlessHeader(vlessBuffer, userUUID) {
  if (vlessBuffer.byteLength < 24) {
    return { hasError: true, message: 'invalid data' };
  }
  const version = new Uint8Array(vlessBuffer.slice(0, 1));
  const rawUuid = stringifyUUID(new Uint8Array(vlessBuffer.slice(1, 17)));
  if (rawUuid.toLowerCase() !== userUUID.toLowerCase()) {
    return { hasError: true, message: 'invalid user' };
  }
  const optLength = new Uint8Array(vlessBuffer.slice(17, 18))[0];
  const command = new Uint8Array(vlessBuffer.slice(18 + optLength, 19 + optLength))[0];
  let isUDP = false;
  if (command === 1) {
    isUDP = false;
  } else if (command === 2) {
    isUDP = true;
  } else {
    return { hasError: true, message: `unsupported command ${command}` };
  }

  const portIndex = 19 + optLength;
  const portRemote = new DataView(vlessBuffer.slice(portIndex, portIndex + 2)).getUint16(0);

  let addressIndex = portIndex + 2;
  const addressType = new Uint8Array(vlessBuffer.slice(addressIndex, addressIndex + 1))[0];
  let addressLength = 0;
  let addressValueIndex = addressIndex + 1;
  let addressValue = '';

  switch (addressType) {
    case 1:
      addressLength = 4;
      addressValue = new Uint8Array(vlessBuffer.slice(addressValueIndex, addressValueIndex + addressLength)).join('.');
      break;
    case 2:
      addressLength = new Uint8Array(vlessBuffer.slice(addressValueIndex, addressValueIndex + 1))[0];
      addressValueIndex += 1;
      addressValue = new TextDecoder().decode(vlessBuffer.slice(addressValueIndex, addressValueIndex + addressLength));
      break;
    case 3: {
      addressLength = 16;
      const view = new DataView(vlessBuffer.slice(addressValueIndex, addressValueIndex + addressLength));
      const parts = [];
      for (let i = 0; i < 8; i++) parts.push(view.getUint16(i * 2).toString(16));
      addressValue = parts.join(':');
      break;
    }
    default:
      return { hasError: true, message: `invalid addressType ${addressType}` };
  }

  if (!addressValue) {
    return { hasError: true, message: 'empty remote address' };
  }
  return {
    hasError: false,
    addressType,
    addressRemote: addressValue,
    portRemote,
    rawDataIndex: addressValueIndex + addressLength,
    vlessVersion: version,
    isUDP,
  };
}

function pickProxyIpTarget(proxyIPStr, fallbackPort) {
  const candidates = String(proxyIPStr || '')
    .split(/[,\n]/)
    .map((s) => s.trim())
    .filter(Boolean);
  if (!candidates.length) return null;
  const picked = candidates[Math.floor(Math.random() * candidates.length)];
  const idx = picked.lastIndexOf(':');
  if (idx > 0 && !picked.endsWith(']')) {
    const p = Number(picked.slice(idx + 1));
    if (Number.isInteger(p) && p > 0 && p <= 65535) {
      return { host: picked.slice(0, idx), port: p };
    }
  }
  return { host: picked, port: fallbackPort || 443 };
}

async function handleTCPOutBound(remoteSocket, addressType, addressRemote, portRemote, rawClientData, webSocket, vlessResponseHeader, cfg) {
  // 1. If a full-traffic SOCKS5/HTTP outbound proxy is configured, chain ALL TCP traffic through it
  const outboundCfg = parseOutboundProxy(cfg.outboundProxy);
  if (outboundCfg) {
    const conn = outboundCfg.type === 'socks5'
      ? await connectViaSocks5(outboundCfg, addressType, addressRemote, portRemote)
      : await connectViaHttpProxy(outboundCfg, addressRemote, portRemote);
    remoteSocket.value = conn.socket;
    const writer = conn.socket.writable.getWriter();
    await writer.write(rawClientData);
    writer.releaseLock();
    let header = vlessResponseHeader;
    if (conn.leftover && conn.leftover.length > 0 && webSocket.readyState === WS_READY_STATE_OPEN) {
      const merged = new Uint8Array(header.length + conn.leftover.length);
      merged.set(header, 0);
      merged.set(conn.leftover, header.length);
      webSocket.send(merged.buffer);
      header = null;
    }
    await remoteSocketToWS(conn.socket, webSocket, header, null);
    return;
  }

  // 2. Otherwise: direct connect, falling back to PROXYIP (for CF-fronted sites / borrowed exit)
  async function connectAndWrite(address, port) {
    const tcpSocket = connect({ hostname: address, port });
    remoteSocket.value = tcpSocket;
    const writer = tcpSocket.writable.getWriter();
    await writer.write(rawClientData);
    writer.releaseLock();
    return tcpSocket;
  }

  async function retryWithProxyIP() {
    const target = pickProxyIpTarget(cfg.proxyIP, portRemote);
    if (!target) {
      safeCloseWebSocket(webSocket);
      return;
    }
    const tcpSocket = await connectAndWrite(target.host, target.port);
    tcpSocket.closed.catch(() => {}).finally(() => safeCloseWebSocket(webSocket));
    await remoteSocketToWS(tcpSocket, webSocket, vlessResponseHeader, null);
  }

  try {
    const tcpSocket = await connectAndWrite(addressRemote, portRemote);
    await remoteSocketToWS(tcpSocket, webSocket, vlessResponseHeader, retryWithProxyIP);
  } catch (_) {
    await retryWithProxyIP();
  }
}

async function remoteSocketToWS(remoteSocket, webSocket, vlessResponseHeader, retry) {
  let header = vlessResponseHeader;
  let hasIncomingData = false;
  await remoteSocket.readable.pipeTo(new WritableStream({
    async write(chunk) {
      hasIncomingData = true;
      if (webSocket.readyState !== WS_READY_STATE_OPEN) {
        throw new Error('WebSocket closed');
      }
      if (header) {
        const merged = new Uint8Array(header.length + chunk.byteLength);
        merged.set(header, 0);
        merged.set(new Uint8Array(chunk), header.length);
        webSocket.send(merged.buffer);
        header = null;
      } else {
        webSocket.send(chunk);
      }
    },
    close() {},
    abort() {},
  })).catch(() => {
    safeCloseWebSocket(webSocket);
  });

  if (!hasIncomingData && retry) {
    await retry();
  }
}

async function handleUDPOutBound(webSocket, vlessResponseHeader) {
  let headerSent = false;
  const transformStream = new TransformStream({
    transform(chunk, controller) {
      for (let index = 0; index < chunk.byteLength;) {
        const lengthBuffer = chunk.slice(index, index + 2);
        const udpPacketLength = new DataView(lengthBuffer).getUint16(0);
        const udpData = new Uint8Array(chunk.slice(index + 2, index + 2 + udpPacketLength));
        index += 2 + udpPacketLength;
        controller.enqueue(udpData);
      }
    },
  });

  transformStream.readable.pipeTo(new WritableStream({
    async write(chunk) {
      const resp = await fetch('https://1.1.1.1/dns-query', {
        method: 'POST',
        headers: { 'content-type': 'application/dns-message' },
        body: chunk,
      });
      const dnsResult = new Uint8Array(await resp.arrayBuffer());
      const lenBuf = new Uint8Array([(dnsResult.byteLength >> 8) & 0xff, dnsResult.byteLength & 0xff]);
      if (webSocket.readyState === WS_READY_STATE_OPEN) {
        if (!headerSent) {
          const packet = new Uint8Array(vlessResponseHeader.length + lenBuf.length + dnsResult.length);
          packet.set(vlessResponseHeader, 0);
          packet.set(lenBuf, vlessResponseHeader.length);
          packet.set(dnsResult, vlessResponseHeader.length + lenBuf.length);
          webSocket.send(packet.buffer);
          headerSent = true;
        } else {
          const packet = new Uint8Array(lenBuf.length + dnsResult.length);
          packet.set(lenBuf, 0);
          packet.set(dnsResult, lenBuf.length);
          webSocket.send(packet.buffer);
        }
      }
    },
  })).catch(() => {});

  const writer = transformStream.writable.getWriter();
  return {
    write(chunk) {
      writer.write(chunk);
    },
  };
}

function base64ToArrayBuffer(base64Str) {
  if (!base64Str) return { earlyData: null, error: null };
  try {
    const normalized = base64Str.replace(/-/g, '+').replace(/_/g, '/');
    const binary = atob(normalized);
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
    return { earlyData: bytes.buffer, error: null };
  } catch (error) {
    return { earlyData: null, error };
  }
}

const BYTE_TO_HEX = Array.from({ length: 256 }, (_, i) => (i + 0x100).toString(16).slice(1));
function stringifyUUID(arr) {
  return (
    BYTE_TO_HEX[arr[0]] + BYTE_TO_HEX[arr[1]] + BYTE_TO_HEX[arr[2]] + BYTE_TO_HEX[arr[3]] + '-' +
    BYTE_TO_HEX[arr[4]] + BYTE_TO_HEX[arr[5]] + '-' +
    BYTE_TO_HEX[arr[6]] + BYTE_TO_HEX[arr[7]] + '-' +
    BYTE_TO_HEX[arr[8]] + BYTE_TO_HEX[arr[9]] + '-' +
    BYTE_TO_HEX[arr[10]] + BYTE_TO_HEX[arr[11]] + BYTE_TO_HEX[arr[12]] + BYTE_TO_HEX[arr[13]] +
    BYTE_TO_HEX[arr[14]] + BYTE_TO_HEX[arr[15]]
  ).toLowerCase();
}

function safeCloseWebSocket(socket) {
  try {
    if (socket.readyState === WS_READY_STATE_OPEN || socket.readyState === WS_READY_STATE_CLOSING) {
      socket.close();
    }
  } catch (_) {}
}

function renderDecoyHtml(host) {
  return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Edge Service Online</title><style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#0b101b;color:#cbd5e1;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}.card{padding:28px 36px;border-radius:14px;background:#111827;border:1px solid #1f2937;text-align:center}.dot{display:inline-block;width:10px;height:10px;border-radius:50%;background:#10b981;margin-right:8px}h1{margin:0 0 8px;font-size:18px;color:#f8fafc}p{margin:0;font-size:13px;color:#94a3b8}</style></head><body><div class="card"><h1><span class="dot"></span>Edge Runtime Active</h1><p>${host} · HTTP/3 &amp; TLS 1.3 Ready</p></div></body></html>`;
}

function renderAdminHtml(host) {
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>Node admin</title>
<style>
  body { margin:0; background:#070a12; color:#e2e8f0; font-family:-apple-system,BlinkMacSystemFont,"PingFang SC","Segoe UI",sans-serif; padding:24px; }
  .wrap { max-width:720px; margin:24px auto; background:#0f1624; border:1px solid #1e293b; border-radius:16px; padding:28px; }
  h1 { margin:0 0 6px; font-size:20px; color:#fff; }
  p.sub { margin:0 0 20px; color:#94a3b8; font-size:13px; }
  label { display:block; font-size:13px; color:#cbd5e1; margin:14px 0 6px; }
  input, textarea { width:100%; box-sizing:border-box; padding:10px 12px; border-radius:10px; border:1px solid #334155; background:#090e18; color:#f8fafc; font-size:14px; }
  textarea { min-height:140px; font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:12px; }
  button { margin-top:16px; background:#f97316; color:#fff; border:none; border-radius:10px; padding:10px 18px; font-size:14px; font-weight:600; cursor:pointer; }
  button:hover { background:#ea580c; }
  .msg { margin-top:12px; font-size:13px; color:#34d399; }
  .err { color:#f87171; }
  .box { margin-top:16px; padding:12px; border-radius:10px; background:#090e18; border:1px solid #1e293b; font-size:13px; word-break:break-all; }
  .hidden { display:none; }
</style>
</head>
<body>
  <div class="wrap">
    <h1>Loomway · Node admin</h1>
    <p class="sub">Host: ${host} · Changes are hot-written to Workers KV without redeploying Pages</p>
    <div id="loginBox">
      <label>Admin password</label>
      <input id="pwd" type="password" placeholder="Enter the admin password from deploy" />
      <button onclick="doLogin()">Sign in</button>
      <div id="loginMsg" class="msg err"></div>
    </div>
    <div id="panelBox" class="hidden">
      <div class="box">
        <div><strong>Universal subscription URL:</strong> <span id="subUrl"></span></div>
      </div>
      <label>Full-traffic outbound (SOCKS5 / HTTP; residential proxy or a VPS; empty disables)</label>
      <input id="outboundProxy" type="text" placeholder="e.g. socks5://user:pass@ip:1080 or http://user:pass@host:8080" />
      <label>WebSocket path</label>
      <input id="wsPath" type="text" />
      <label>Node name prefix</label>
      <input id="nodePrefix" type="text" />
      <label>Preferred entries (one per line: domain-or-IP:port#note)</label>
      <textarea id="endpointsText"></textarea>
      <label>Change admin password (optional; empty keeps the current one)</label>
      <input id="newPwd" type="password" placeholder="Leave empty to keep the current password" />
      <button onclick="doSave()">Save to KV (live now)</button>
      <div id="saveMsg" class="msg"></div>
    </div>
  </div>
<script>
let token = '';
async function doLogin() {
  const pwd = document.getElementById('pwd').value.trim();
  const r = await fetch('/admin/api', { method:'POST', headers:{'content-type':'application/json'}, body: JSON.stringify({ action:'login', password: pwd }) });
  const d = await r.json();
  if (!d.ok) { document.getElementById('loginMsg').textContent = d.error || 'Sign-in failed'; return; }
  token = pwd;
  document.getElementById('loginBox').classList.add('hidden');
  document.getElementById('panelBox').classList.remove('hidden');
  const c = d.config;
  document.getElementById('subUrl').textContent = location.origin + '/sub?token=' + encodeURIComponent(c.uuid);
  document.getElementById('outboundProxy').value = c.outbound_proxy || '';
  document.getElementById('wsPath').value = c.ws_path || '/';
  document.getElementById('nodePrefix').value = c.node_prefix || 'Loomway';
  document.getElementById('endpointsText').value = (c.endpoints || []).map(e => e.host + ':' + (e.port || 443) + '#' + (e.label || '')).join('\\n');
}
async function doSave() {
  const msg = document.getElementById('saveMsg');
  msg.className = 'msg';
  msg.textContent = 'Writing to KV...';
  const r = await fetch('/admin/api', {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'Authorization': 'Bearer ' + token },
    body: JSON.stringify({
      action: 'save',
      outbound_proxy: document.getElementById('outboundProxy').value,
      ws_path: document.getElementById('wsPath').value,
      node_prefix: document.getElementById('nodePrefix').value,
      endpoints_text: document.getElementById('endpointsText').value,
      new_password: document.getElementById('newPwd').value,
    }),
  });
  const d = await r.json();
  if (!d.ok) { msg.className = 'msg err'; msg.textContent = d.error || 'Save failed'; return; }
  if (document.getElementById('newPwd').value.trim()) token = document.getElementById('newPwd').value.trim();
  msg.textContent = d.message || 'Saved';
}
</script>
</body>
</html>`;
}
