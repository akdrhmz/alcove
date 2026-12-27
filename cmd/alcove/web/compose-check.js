// Compose port ön kontrolü: kısa "host:kapsayıcı[/tcp|udp]" yayımlarını çıkarır.
// Sunucudaki internal/docker/install.go publishedPort kuralıyla aynı dar biçimi okur.
const PUBLISHED_PORT = /^-\s+["']?(?:(?:\d{1,3}\.){3}\d{1,3}:)?(\d+):(\d+)(?:\/(tcp|udp))?["']?(?:\s+#.*)?$/;

export function parsePublishedPorts(compose) {
  const ports = [];
  const issues = [];
  let inPorts = false;
  const lines = String(compose || '').replace(/\r\n?/g, '\n').split('\n');
  for (let i = 0; i < lines.length; i++) {
    const text = lines[i].trim();
    if (!text || text.startsWith('#')) continue;
    if (!text.startsWith('-')) inPorts = text === 'ports:';
    if (!inPorts) continue;
    const m = text.match(PUBLISHED_PORT);
    if (!m) continue;
    const pub = Number(m[1]);
    const priv = Number(m[2]);
    const proto = (m[3] || 'tcp').toLowerCase();
    if (!(pub >= 1 && pub <= 65535) || !(priv >= 1 && priv <= 65535)) {
      issues.push({ kind: 'invalid', port: pub, proto, message: `Geçersiz port: ${m[1]}:${m[2]}` });
      continue;
    }
    ports.push({ public: pub, private: priv, proto });
  }
  return { ports, issues };
}

export function inspectComposePorts(compose, containers = []) {
  const { ports, issues } = parsePublishedPorts(compose);
  const owners = new Map();
  for (const c of containers || []) {
    for (const b of c.ports || []) {
      const pub = Number(b.public_port);
      if (!(pub > 0)) continue;
      const proto = String(b.type || 'tcp').toLowerCase() === 'udp' ? 'udp' : 'tcp';
      const key = `${pub}/${proto}`;
      if (!owners.has(key)) owners.set(key, c.name || 'başka bir konteyner');
    }
  }
  const seen = new Set();
  for (const p of ports) {
    const key = `${p.public}/${p.proto}`;
    if (seen.has(key)) {
      issues.push({ kind: 'duplicate', port: p.public, proto: p.proto, message: `${key} portu Compose içinde birden fazla kez tanımlanmış.` });
      continue;
    }
    seen.add(key);
    const owner = owners.get(key);
    if (owner) {
      issues.push({ kind: 'container', port: p.public, proto: p.proto, owner, message: `${key} portu ${owner} tarafından kullanılıyor.` });
    }
  }
  return { ports, issues };
}

export function parseComposeDevices(compose) {
  const devices = [];
  let inDevices = false;
  for (const line of String(compose || '').replace(/\r\n?/g, '\n').split('\n')) {
    const text = line.trim();
    if (!text || text.startsWith('#')) continue;
    if (!text.startsWith('-')) {
      inDevices = text === 'devices:';
      continue;
    }
    if (!inDevices) continue;
    const spec = text.slice(1).trim().replace(/^["']|["']$/g, '');
    const host = spec.split(':')[0].trim();
    if (host.startsWith('/')) devices.push(host);
  }
  return [...new Set(devices)];
}

export function inspectComposeDevices(compose, hostDevices = null) {
  const devices = parseComposeDevices(compose);
  const available = new Set(hostDevices || []);
  const missing = hostDevices ? devices.filter((d) => !available.has(d)) : [];
  const unknown = hostDevices ? [] : devices;
  return { devices, missing, unknown };
}

export function formatPortList(ports, max = 8) {
  if (!ports?.length) return '—';
  const labels = ports.map((p) => `${p.public}/${p.proto}`);
  return labels.length > max ? `${labels.slice(0, max).join(', ')} +${labels.length - max}` : labels.join(', ');
}
