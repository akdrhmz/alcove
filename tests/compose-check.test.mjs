import test from 'node:test';
import assert from 'node:assert/strict';
import { formatPortList, inspectComposeDevices, inspectComposePorts, parsePublishedPorts } from "../cmd/alcove/web/compose-check.js";

test('tüm yayımlı servis portlarını tcp/udp ve varsayılan tcp ile çıkarır', () => {
  const compose = `services:
  dns:
    image: adguard/adguardhome
    ports:
      - "53:53/tcp"
      - "53:53/udp"
      - "8083:80"
  app:
    ports:
      - 9000:9000
      - "127.0.0.1:9100:9100"
    volumes:
      - 1234:5678
`;
  const { ports, issues } = parsePublishedPorts(compose);
  assert.deepEqual(ports, [
    { public: 53, private: 53, proto: 'tcp' },
    { public: 53, private: 53, proto: 'udp' },
    { public: 8083, private: 80, proto: 'tcp' },
    { public: 9000, private: 9000, proto: 'tcp' },
    { public: 9100, private: 9100, proto: 'tcp' },
  ]);
  assert.deepEqual(issues, []);
  assert.equal(formatPortList(ports), '53/tcp, 53/udp, 8083/tcp, 9000/tcp, 9100/tcp');
});

test('aynı port tcp+udp serbest, aynı protokol iki kez ve geçersiz port hata verir', () => {
  const compose = `services:
  a:
    ports:
      - "53:53/tcp"
      - "53:53/tcp"
      - "70000:80"
      - "5353:53/udp"
      - "5353:53/udp"
`;
  const { issues } = inspectComposePorts(compose, []);
  assert.ok(issues.some((x) => x.kind === 'duplicate' && x.message.includes('53/tcp')));
  assert.ok(issues.some((x) => x.kind === 'invalid' && x.message.includes('70000')));
  assert.ok(issues.some((x) => x.kind === 'duplicate' && x.message.includes('5353/udp')));
});

test('web portu dışındaki servis portlarını konteynerlerle karşılaştırır', () => {
  const compose = `services:
  stream:
    ports:
      - "8096:8096"
      - "6881:6881/tcp"
      - "6881:6881/udp"
`;
  const containers = [
    { name: 'qbittorrent', ports: [{ public_port: 6881, type: 'tcp' }, { public_port: 6881, type: 'udp' }] },
    { name: 'other', ports: [{ public_port: 8096, type: 'tcp' }] },
  ];
  const { issues } = inspectComposePorts(compose, containers);
  assert.equal(issues.length, 3);
  assert.ok(issues.every((x) => x.kind === 'container'));
  assert.ok(issues.some((x) => x.message === '8096/tcp portu other tarafından kullanılıyor.'));
  assert.ok(issues.some((x) => x.message === '6881/tcp portu qbittorrent tarafından kullanılıyor.'));
  assert.ok(issues.some((x) => x.message === '6881/udp portu qbittorrent tarafından kullanılıyor.'));
  assert.equal(formatPortList([{ public: 1, proto: 'tcp' }, { public: 2, proto: 'tcp' }], 1), '1/tcp +1');
});

test('gerekli aygıtları listeler ve sunucu listesine göre eksikleri ayırır', () => {
  const compose = `services:
  media:
    image: jelllyfin
    devices:
      - /dev/dri:/dev/dri
      - "/dev/dri/renderD128"
      - /dev/kfd
    volumes:
      - /dev/null:/tmp/x
`;
  const all = inspectComposeDevices(compose, ['/dev/dri', '/dev/dri/renderD128']);
  assert.deepEqual(all.devices, ['/dev/dri', '/dev/dri/renderD128', '/dev/kfd']);
  assert.deepEqual(all.missing, ['/dev/kfd']);
  const unknown = inspectComposeDevices(compose, null);
  assert.deepEqual(unknown.unknown, all.devices);
  assert.deepEqual(inspectComposeDevices(compose, []).missing, all.devices);
});
