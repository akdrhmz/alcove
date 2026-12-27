// node --test tests/kesif.test.mjs (Node 22.7+)
import test from 'node:test';
import assert from 'node:assert/strict';
import { collectionMeta, collectionsFor, storeMatcher, storeCandidates, groupApps, newestIndex } from '../cmd/alcove/web/discovery.js';

test('tek kart, kaynak kimlikleri, farklı sürüm kanalları', () => {
  const rows = [{id:'jellyfin'}, {id:'Jellyfin', source:'casaos'}, {id:'jellyfin', source:'umbrel'},
    {id:'Jellyfin_Nvidia', source:'casaos'}, {id:'jellyfin-vue', source:'runtipi'},
    {id:'npm'}, {id:'nginx-proxy-manager', source:'umbrel'}];
  const groups = groupApps(rows);
  assert.deepEqual(groups.map(g => g.length), [3, 1, 1, 2]);
  assert.deepEqual(groups.flat(), rows);
  assert.equal(newestIndex(['latest', '1.9.9', 'v1.10.0', '2.0.0-rc.1']), 2);
  assert.equal(newestIndex(['12.2.0', '12.4', 'version-12.2ubu2604']), 1);
  assert.equal(newestIndex(['stable', '', '2', '3.5-beta', 'latest']), -1);
  assert.equal(newestIndex(['1.0', '1.0.0']), 0);
});

const categoryApps = [
  {id:'immich', category:'photos'}, {id:'nextcloud', category:'photos'},
  {id:'jellyfin', category:'media'}, {id:'vaultwarden', category:'security'},
];
const find = query => categoryApps.filter(app => storeMatcher(query)(app)).map(app => app.id);
test('ihtiyaç, Türkçe karakter, ürün ve imaj araması', () => {
  for (const q of ['Fotoğraflarımı saklamak istiyorum', 'FOTOGRAF', 'FOTOĞRAFLAR']) {
    const ids = find(q);
    assert.ok(ids.includes('immich') && ids.includes('nextcloud'));
  }
  const curatedPhotos = [
    {id:'immich', category:'media', tagline_tr:'Kişisel fotoğraf ve video arşivi'},
    {id:'nextcloud', category:'storage', desc_en:'Full-featured personal cloud drive, photos, contacts and calendar server.'},
    {id:'navidrome', category:'media', tagline_tr:'Modern kişisel müzik akış sunucusu'},
  ];
  assert.deepEqual(
    curatedPhotos.filter(storeMatcher('Fotoğraflarımı saklamak istiyorum')).map(a => a.id),
    ['immich', 'nextcloud'],
  );
  assert.ok(find('Film izlemek istiyorum').includes('jellyfin'));
  assert.ok(find('ŞİFRE').includes('vaultwarden'));
  assert.ok(storeMatcher('nginx:alpine')({id:'custom', image:'nginx:alpine'}));
  assert.ok(storeMatcher('jellyfin')({id:'Jellyfin'}));
  assert.deepEqual(find('xyz-olmayan-uygulama'), []);
  assert.deepEqual(find('   '), categoryApps.map(app => app.id));
  for (const [id, icon, title, desc] of collectionMeta) {
    assert.ok(icon && title && desc, id);
    if (id !== 'tools') assert.ok(storeMatcher(title)({id: 'probe', category: id}), title);
  }
  const collectionApps = collectionMeta.map(([category]) => ({id: `app-${category}`, category}));
  assert.deepEqual(collectionsFor(collectionApps).map(c => c.id), collectionMeta.filter(([id]) => id !== 'tools').map(([id]) => id));
  assert.ok(collectionsFor(collectionApps).every(c => c.count === 1));
});

test('haricî proje adayı yalnız güvenli ad veya imaj eşleşmesiyle çıkar', () => {
  const group = [
    {id:'jellyfin', name:'Jellyfin', source:'curated', image:'jellyfin/jellyfin:latest'},
    {id:'npm', name:'Nginx Proxy Manager', source:'curated', image:'jc21/nginx-proxy-manager:latest'},
    {id:'adguardhome', name:'AdGuard Home', source:'curated', image:'adguard/adguardhome:latest'},
    {id:'paperless-ngx', name:'Paperless-ngx', source:'curated', image:'ghcr.io/paperless-ngx/paperless-ngx:latest'},
  ];
  const stacks = [
    {name:'video', selection:'sel-video', managed:false},
    {name:'npm', selection:'sel-npm', managed:false},
    {name:'guard', selection:'sel-guard', managed:false},
    {name:'notes', selection:'sel-notes', managed:false},
    {name:'docs', selection:'sel-docs', managed:false},
    {name:'etiket', selection:'sel-etiket', managed:false},
    {name:'video-old', selection:'sel-old', managed:false, install:{}},
  ];
  const containers = [
    {compose_project:'video', compose_service:'web', image:'jellyfin/jellyfin:10.10.7'},
    {compose_project:'npm', compose_service:'app', image:'jc21/nginx-proxy-manager:2.12'},
    {compose_project:'guard', compose_service:'app', image:'adguard/adguardhome:v0.107'},
    {compose_project:'notes', compose_service:'db', image:'postgres:16'},
    {compose_project:'video-old', image:'jellyfin/jellyfin:latest'},
    {compose_project:'docs', compose_service:'app', image:'example/custom', labels:{'com.docker.compose.project.working_dir':'/srv/paperless-ngx'}},
    {compose_project:'etiket', compose_service:'app', image:'example/custom', labels:{'alcove.app':'paperless-ngx'}},
  ];
  const got = storeCandidates(group, stacks, containers);
  assert.deepEqual(got.map(c => [c.stack.name, c.app.id]), [
    ['video', 'jellyfin'], ['npm', 'npm'], ['guard', 'adguardhome'], ['docs', 'paperless-ngx'], ['etiket', 'paperless-ngx'],
  ]);
  assert.equal(got.find(c => c.stack.name === 'etiket').basis, 'name');
  assert.ok(got.every(c => c.stack.selection && !c.stack.install && !c.stack.managed));
  assert.equal(storeCandidates(group, stacks.filter(s => s.managed || s.install), containers).length, 0);
  const out = storeCandidates(group, stacks, containers);
  assert.deepEqual(out.map(x => [x.stack.name, x.app.id, x.basis]), [
    ['video', 'jellyfin', 'image'],
    ['npm', 'npm', 'name'],
    ['guard', 'adguardhome', 'image'],
    ['docs', 'paperless-ngx', 'name'],
    ['etiket', 'paperless-ngx', 'name'],
  ]);
  assert.deepEqual(storeCandidates(group, [], containers), []);
  assert.deepEqual(storeCandidates(group, [{name:'notes', selection:'x', managed:false}], containers), []);
});
