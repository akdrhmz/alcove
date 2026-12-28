// Crisp 20px stroke SVG icon library (zero external icon fonts)
const PATHS = {
  logo: '<path d="M4 20V10.5C4 7 7 4.7 12 2c5 2.7 8 5 8 8.5V20"/><path d="M8 20v-6"/><path d="M12 20V9.5"/><path d="M16 20v-4"/>',
  menu: '<path d="M4 6h16M4 12h16M4 18h16"/>',
  grid: '<rect x="3" y="3" width="7" height="7" rx="1.8"/><rect x="14" y="3" width="7" height="7" rx="1.8"/><rect x="3" y="14" width="7" height="7" rx="1.8"/><rect x="14" y="14" width="7" height="7" rx="1.8"/>',
  box: '<path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z"/><path d="m3.3 7 8.7 5 8.7-5"/><path d="M12 22V12"/>',
  layers: '<path d="m12.83 2.18a2 2 0 0 0-1.66 0L2.6 6.08a1 1 0 0 0 0 1.83l8.58 3.91a2 2 0 0 0 1.66 0l8.58-3.9a1 1 0 0 0 0-1.83Z"/><path d="m22 12.65-9.17 4.16a2 2 0 0 1-1.66 0L2 12.65"/><path d="m22 17.65-9.17 4.16a2 2 0 0 1-1.66 0L2 17.65"/>',
  store: '<path d="m2 7 4.41-4.41A2 2 0 0 1 7.83 2h8.34a2 2 0 0 1 1.42.59L22 7"/><path d="M4 12v8a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-8"/><path d="M15 22v-4a2 2 0 0 0-2-2h-2a2 2 0 0 0-2 2v4"/><path d="M2 7h20"/><path d="M22 7v3a2 2 0 0 1-2 2 2.7 2.7 0 0 1-1.59-.63.7.7 0 0 0-.82 0A2.7 2.7 0 0 1 16 12a2.7 2.7 0 0 1-1.59-.63.7.7 0 0 0-.82 0A2.7 2.7 0 0 1 12 12a2.7 2.7 0 0 1-1.59-.63.7.7 0 0 0-.82 0A2.7 2.7 0 0 1 8 12a2.7 2.7 0 0 1-1.59-.63.7.7 0 0 0-.82 0A2.7 2.7 0 0 1 4 12a2 2 0 0 1-2-2V7"/>',
  database: '<ellipse cx="12" cy="5" rx="9" ry="3"/><path d="M3 5v14a9 3 0 0 0 18 0V5"/><path d="M3 12a9 3 0 0 0 18 0"/>',
  cpu: '<rect x="4" y="4" width="16" height="16" rx="2"/><rect x="9" y="9" width="6" height="6"/><path d="M9 1v3M15 1v3M9 20v3M15 20v3M20 9h3M20 14h3M1 9h3M1 14h3"/>',
  settings: '<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>',
  shield: '<path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/>',
  play: '<polygon points="6 3 20 12 6 21 6 3"/>',
  stop: '<rect x="5" y="5" width="14" height="14" rx="2"/>',
  refresh: '<path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/><path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/><path d="M8 16H3v5"/>',
  activity: '<path d="M22 12h-2.48a2 2 0 0 0-1.93 1.46l-2.35 8.36a.25.25 0 0 1-.48 0L9.24 2.18a.25.25 0 0 0-.48 0l-2.35 8.36A2 2 0 0 1 4.49 12H2"/>',
  lock: '<rect width="18" height="11" x="3" y="11" rx="2" ry="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>',
  file: '<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/>',
  folder: '<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>',
  folderPlus: '<path d="M12 10v6"/><path d="M9 13h6"/><path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>',
  home: '<path d="m3 9 9-7 9 7v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><polyline points="9 22 9 12 15 12 15 22"/>',
  globe: '<circle cx="12" cy="12" r="10"/><path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"/><path d="M2 12h20"/>',
  terminal: '<polyline points="4 17 10 11 4 5"/><line x1="12" x2="20" y1="19" y2="19"/>',
  download: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" x2="12" y1="15" y2="3"/>',
  upload: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="17 8 12 3 7 8"/><line x1="12" x2="12" y1="3" y2="15"/>',
  cloud: '<path d="M17.5 19H9a7 7 0 1 1 6.71-9h1.79a4.5 4.5 0 1 1 0 9Z"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
  external: '<path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/>',
  mail: '<rect width="20" height="16" x="2" y="4" rx="2"/><path d="m22 7-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7"/>',
  search: '<circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/>',
  plus: '<path d="M5 12h14"/><path d="M12 5v14"/>',
  trash: '<path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/>',
  info: '<circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>',
  close: '<path d="M18 6 6 18"/><path d="m6 6 12 12"/>',
  ellipsis: '<g fill="currentColor" stroke="none"><circle cx="5" cy="12" r="1.65"/><circle cx="12" cy="12" r="1.65"/><circle cx="19" cy="12" r="1.65"/></g>',
  keyboard: '<rect x="2" y="5" width="20" height="14" rx="2"/><path d="M6 9h.01M10 9h.01M14 9h.01M18 9h.01M6 13h.01M10 13h.01M14 13h.01M18 13h.01M8 16h8"/>',
  logout: '<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" x2="9" y1="12" y2="12"/>',
  copy: '<rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>',
  edit: '<path d="M17 3a2.85 2.83 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z"/>',
  eye: '<path d="M2 12s3-7 10-7 10 7 10 7-3 7-10 7-10-7-10-7Z"/><circle cx="12" cy="12" r="3"/>',
  harddrive: '<line x1="22" x2="2" y1="12" y2="12"/><path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"/><line x1="6" x2="6.01" y1="16" y2="16"/><line x1="10" x2="10.01" y1="16" y2="16"/>',
  bookmark: '<path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>',
  star: '<polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/>',
  check: '<polyline points="20 6 9 17 4 12"/>',
  image: '<rect width="18" height="18" x="3" y="3" rx="2" ry="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21"/>',
  link: '<path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/>',
  maximize: '<path d="M8 3H5a2 2 0 0 0-2 2v3"/><path d="M21 8V5a2 2 0 0 0-2-2h-3"/><path d="M3 16v3a2 2 0 0 0 2 2h3"/><path d="M16 21h3a2 2 0 0 0 2-2v-3"/>',
  minimize: '<path d="M8 3v3a2 2 0 0 1-2 2H3"/><path d="M21 8h-3a2 2 0 0 1-2-2V3"/><path d="M3 16h3a2 2 0 0 1 2 2v3"/><path d="M16 21v-3a2 2 0 0 1 2-2h3"/>',
  minus: '<line x1="5" x2="19" y1="12" y2="12"/>',
  arrowUp: '<path d="m18 15-6-6-6 6"/>',
  chevronLeft: '<path d="m15 18-6-6 6-6"/>',
  chevronRight: '<path d="m9 18 6-6-6-6"/>',
  calendar: '<rect width="18" height="18" x="3" y="4" rx="2" ry="2"/><line x1="16" x2="16" y1="2" y2="6"/><line x1="8" x2="8" y1="2" y2="6"/><line x1="3" x2="21" y1="10" y2="10"/>',
  list: '<line x1="8" x2="21" y1="6" y2="6"/><line x1="8" x2="21" y1="12" y2="12"/><line x1="8" x2="21" y1="18" y2="18"/><line x1="3" x2="3.01" y1="6" y2="6"/><line x1="3" x2="3.01" y1="12" y2="12"/><line x1="3" x2="3.01" y1="18" y2="18"/>',
  palette: '<circle cx="13.5" cy="6.5" r=".5" fill="currentColor"/><circle cx="17.5" cy="10.5" r=".5" fill="currentColor"/><circle cx="8.5" cy="7.5" r=".5" fill="currentColor"/><circle cx="6.5" cy="12.5" r=".5" fill="currentColor"/><path d="M12 2C6.5 2 2 6.5 2 12s4.5 10 10 10c.926 0 1.648-.746 1.648-1.688 0-.437-.18-.835-.437-1.125-.29-.289-.438-.652-.438-1.125a1.64 1.64 0 0 1 1.668-1.668h1.996c3.051 0 5.555-2.503 5.555-5.554C21.965 6.012 17.461 2 12 2z"/>',
  video: '<path d="m16 13 5.223 3.482a.5.5 0 0 0 .777-.416V7.87a.5.5 0 0 0-.752-.432L16 10.5"/><rect x="2" y="6" width="14" height="12" rx="2"/>',
  music: '<path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/>',
  archive: '<rect width="20" height="5" x="2" y="3" rx="1"/><path d="M4 8v11a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8"/><path d="M10 12h4"/>',
  monitor: '<rect width="20" height="14" x="2" y="3" rx="2"/><line x1="8" x2="16" y1="21" y2="21"/><line x1="12" x2="12" y1="17" y2="21"/>',
  bell: '<path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9"/><path d="M10.3 21a1.94 1.94 0 0 0 3.4 0"/>',
  sliders: '<line x1="4" x2="20" y1="21" y2="21"/><line x1="4" x2="20" y1="14" y2="14"/><line x1="4" x2="20" y1="7" y2="7"/><circle cx="9" cy="7" r="2"/><circle cx="15" cy="14" r="2"/><circle cx="11" cy="21" r="2"/>',
  chevronDown: '<path d="m6 9 6 6 6-6"/>',
  columns: '<rect width="18" height="18" x="3" y="3" rx="2"/><line x1="12" x2="12" y1="3" y2="21"/>',
  qr: '<rect width="5" height="5" x="3" y="3" rx="1"/><rect width="5" height="5" x="16" y="3" rx="1"/><rect width="5" height="5" x="3" y="16" rx="1"/><path d="M21 16h-3a2 2 0 0 0-2 2v3"/><path d="M21 21v.01"/><path d="M12 7v3a2 2 0 0 1-2 2H7"/><path d="M3 12h.01"/><path d="M12 3h.01"/><path d="M12 16v.01"/><path d="M16 12h1"/><path d="M21 12v.01"/><path d="M12 21v-1"/>',
  scissors: '<circle cx="6" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><line x1="20" x2="8.12" y1="4" y2="15.88"/><line x1="14.47" x2="20" y1="14.48" y2="20"/><line x1="8.12" x2="12" y1="8.12" y2="12"/>',
  clipboard: '<rect width="8" height="4" x="8" y="2" rx="1" ry="1"/><path d="M16 4h2a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h2"/>',
  pin: '<line x1="12" x2="12" y1="17" y2="22"/><path d="M5 17h14v-1.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V6h1a2 2 0 0 0 0-4H8a2 2 0 0 0 0 4h1v4.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24Z"/>',
  user: '<path d="M19 21v-2a4 4 0 0 0-4-4H9a4 4 0 0 0-4 4v2"/><circle cx="12" cy="7" r="4"/>',
  users: '<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/>',
  userPlus: '<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><line x1="19" x2="19" y1="8" y2="14"/><line x1="22" x2="16" y1="11" y2="11"/>',
  key: '<path d="m15.5 7.5 2.3 2.3a1 1 0 0 0 1.4 0l2.1-2.1a1 1 0 0 0 0-1.4L19 4"/><path d="m21 2-9.6 9.6"/><circle cx="7.5" cy="15.5" r="5.5"/>',
  ban: '<circle cx="12" cy="12" r="10"/><path d="m4.9 4.9 14.2 14.2"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/>',
  moon: '<path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/>',
  power: '<path d="M12 2v10"/><path d="M18.4 6.6a9 9 0 1 1-12.77.04"/>',
};

export function icon(name, size = 18) {
  const p = PATHS[name] || PATHS.box;
  return `<svg class="ic" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${p}</svg>`;
}

export function guessContainerMeta(name, image) {
  const n = String(name || '').toLowerCase();
  const s = `${name} ${image}`.toLowerCase();
  if (n.includes('statusd')) return { icon: 'list', tone: 'amber', logo: '' };
  if (n === 'npm' || n.includes('nginx-proxy') || s.includes('jc21/nginx-proxy-manager')) return { icon: 'globe', tone: 'emerald', logo: 'nginx-proxy-manager' };
  if (s.includes('adguard') || s.includes('pihole') || s.includes('unbound')) return { icon: 'shield', tone: 'emerald', logo: 'adguard-home' };
  if (s.includes('jellyfin') || s.includes('plex') || s.includes('emby')) return { icon: 'play', tone: 'violet', logo: 'jellyfin' };
  if (s.includes('uptime') || s.includes('kuma') || s.includes('grafana') || s.includes('prometheus')) return { icon: 'activity', tone: 'emerald', logo: 'uptime-kuma' };
  if (s.includes('vault') || s.includes('bitwarden')) return { icon: 'lock', tone: 'sky', logo: 'vaultwarden' };
  if (s.includes('paperless')) return { icon: 'file', tone: 'rose', logo: 'paperless-ngx' };
  if (s.includes('stirling') || s.includes('s-pdf')) return { icon: 'file', tone: 'rose', logo: 'stirling-pdf' };
  if (s.includes('freshrss') || s.includes('fresh-rss')) return { icon: 'globe', tone: 'amber', logo: 'freshrss' };
  if (s.includes('filebrowser')) return { icon: 'folder', tone: 'amber', logo: 'file-browser' };
  if (s.includes('guacamole')) return { icon: 'monitor', tone: 'rose', logo: 'apache-guacamole' };
  if (s.includes('murmur') || s.includes('mumble')) return { icon: 'activity', tone: 'violet', logo: 'mumble' };
  if (s.includes('openlist') || s.includes('alist')) return { icon: 'cloud', tone: 'sky', logo: 'openlist' };
  if (s.includes('arcane')) return { icon: 'box', tone: 'violet', logo: 'arcane' };
  if (s.includes('authelia')) return { icon: 'shield', tone: 'amber', logo: 'authelia' };
  if (s.includes('beszel')) return { icon: 'activity', tone: 'sky', logo: 'beszel' };
  if (s.includes('nextcloud')) return { icon: 'cloud', tone: 'sky', logo: 'nextcloud' };
  if (s.includes('syncthing')) return { icon: 'refresh', tone: 'sky', logo: 'syncthing' };
  if (s.includes('homeassistant') || s.includes('hass')) return { icon: 'home', tone: 'sky', logo: 'home-assistant' };
  if (s.includes('homepage')) return { icon: 'grid', tone: 'violet', logo: 'homepage' };
  if (s.includes('dozzle')) return { icon: 'terminal', tone: 'amber', logo: 'dozzle' };
  if (s.includes('torrent')) return { icon: 'download', tone: 'sky', logo: 'qbittorrent' };
  if (s.includes('portainer')) return { icon: 'box', tone: 'sky', logo: 'portainer' };
  if (s.includes('immich')) return { icon: 'image', tone: 'violet', logo: 'immich' };
  if (s.includes('newsapp') || s.includes('rss')) return { icon: 'globe', tone: 'amber', logo: 'rsshub' };
  if (s.includes('postgres') || s.includes('mysql') || s.includes('redis')) return { icon: 'database', tone: 'amber', logo: '' };
  return { icon: 'box', tone: 'sky', logo: '' };
}

let _visUid = 0;

function folderGlyph(name) {
  const n = String(name || '').toLocaleLowerCase('tr-TR').trim();
  // Authentic Fluent Glass Twilight bottom-right solid white badge glyphs (viewBox 64x64, nestled at x:40..56, y:33..51)
  if (/^(belgeler|belgelerim|documents|evraklar|evraklarım|evrak)$/.test(n)) {
    return '<path d="M44 33c-.55 0-1 .45-1 1v15c0 .55.45 1 1 1h11c.55 0 1-.45 1-1v-10l-6-6h-6Z" fill="#ffffff" opacity="0.78"/><path d="M50 33v5c0 .55.45 1 1 1h5l-6-6Z" fill="#ffffff"/>';
  }
  if (/^(indirilenler|downloads|indirilen)$/.test(n)) {
    return '<path d="M48.4 34a8.5 8.5 0 1 0 0 17 8.5 8.5 0 0 0 0-17Zm-.5 3h1v10.08l3.74-3.74.71.71-4.95 4.95-4.95-4.95.71-.71 3.74 3.74V37Z" fill="#ffffff" opacity="0.82"/>';
  }
  if (/^(resimler|pictures|photos|fotoğraflar|fotograflar|görseller|gorseller)$/.test(n)) {
    return '<rect x="40" y="35.5" width="16" height="13.5" rx="2.4" fill="#ffffff" opacity="0.28"/><rect x="40" y="35.5" width="16" height="13.5" rx="2.4" stroke="#ffffff" stroke-opacity="0.88" stroke-width="1.6"/><circle cx="44.6" cy="39.8" r="1.5" fill="#ffffff" opacity="0.92"/><path d="m41.5 47.4 4-4.2 3 2.9 2.3-2.1 3.5 3.4H41.5Z" fill="#ffffff" opacity="0.85"/>';
  }
  if (/^(videolar|videos|filmler|movies)$/.test(n)) {
    return '<rect x="40" y="36" width="16" height="13" rx="2.6" fill="#ffffff" opacity="0.25" stroke="#ffffff" stroke-opacity="0.88" stroke-width="1.6"/><path d="M46.2 39.4v6.2l5-3.1-5-3.1Z" fill="#ffffff" opacity="0.92"/>';
  }
  if (/^(müzik|muzik|music|sesler|audio)$/.test(n)) {
    return '<path d="M45.5 46.5v-8.8l7.5-2.1v8.4" stroke="#ffffff" stroke-opacity="0.9" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/><circle cx="43.5" cy="46.5" r="2.2" fill="#ffffff" opacity="0.92"/><circle cx="51" cy="44.3" r="2.2" fill="#ffffff" opacity="0.92"/>';
  }
  if (/^(masaüstü|masaustu|desktop)$/.test(n)) {
    return '<rect x="40" y="35.5" width="16" height="11" rx="2.2" fill="#ffffff" opacity="0.24" stroke="#ffffff" stroke-opacity="0.88" stroke-width="1.6"/><path d="M44.5 49.5h7M48 46.5v3" stroke="#ffffff" stroke-opacity="0.9" stroke-width="1.7" stroke-linecap="round"/>';
  }
  if (/^(projeler|projects|kod|code|dev|alcove)$/.test(n)) {
    return '<path d="m43.8 39-3.8 3.5 3.8 3.5M52.2 39l3.8 3.5-3.8 3.5M49.3 37.5l-2.6 10" stroke="#ffffff" stroke-opacity="0.9" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/>';
  }
  return '';
}

// Authentic Fluent (Fluent-orange inherited by Fluent Glass Twilight) rounded folded-corner sheet SVG
function fluentDocSVG(bgColor, contentSVG, size, lightSheet = false) {
  const foldFill = lightSheet ? '#c8ccd4' : '#ffffff';
  const foldOpacity = lightSheet ? '0.9' : '0.36';
  const bodyFill = lightSheet ? '#f4f5f7' : bgColor;
  const stroke = lightSheet ? ' stroke="rgba(15,23,42,0.08)" stroke-width="1"' : '';
  return `<svg class="file-vis-ic hc-ico-file" width="${size}" height="${size}" viewBox="0 0 64 64" fill="none" aria-hidden="true">
    <path d="M13 4c-2.77 0-5 2.23-5 5v46c0 2.77 2.23 5 5 5h38c2.77 0 5-2.23 5-5V16L44 4H13Z" fill="${bodyFill}"${stroke}/>
    <path d="M44 11v.6c0 3 2.23 5.4 5 5.4h7v-1h-7a5 5 0 0 1-5-5Z" fill="#000000" opacity="0.1"/>
    <path d="M56 16 44 4v7c0 2.77 2.23 5 5 5h7Z" fill="${foldFill}" opacity="${foldOpacity}"/>
    ${contentSVG}
  </svg>`;
}

export function fileVisualIcon(entry, size = 60) {
  const name = typeof entry === 'string' ? entry : (entry?.name || entry?.path || '');
  const isDir = !!(entry && typeof entry === 'object' && (entry.is_dir || entry.kind === 'dir'));
  const kind = (entry && typeof entry === 'object' && entry.kind) ? String(entry.kind) : '';
  const rawExt = (entry && typeof entry === 'object' && entry.ext)
    ? String(entry.ext).toLowerCase()
    : (name.includes('.') && !name.startsWith('.') || (name.startsWith('.') && name.indexOf('.', 1) > 0)
      ? name.slice(name.lastIndexOf('.')).toLowerCase()
      : '');
  const ext = rawExt.startsWith('.') ? rawExt : (rawExt ? `.${rawExt}` : '');
  const extLabel = ext.slice(1).replace(/[^a-zA-Z0-9]/g, '').toUpperCase().slice(0, 4);

  // Exact Fluent Glass Twilight folder paths (from scalable/places/folder.svg, viewBox 64x64)
  const FLUENT_BACK  = 'M27 8.98H13c-1.11 0-1.49 1.02-2 2H8a2 2 0 0 0-2 2v7.01H4a2 2 0 0 0-2 2V54a2 2 0 0 0 2 2h56a2 2 0 0 0 2-2V18a2 2 0 0 0-2-2.01h-2v-3a2 2 0 0 0-2-2H29c-.59-.94-.89-2-2-2Z';
  const FLUENT_SHEET = 'M11 14a2 2 0 0 0-2 2v4h19.83l1.17-2c.56-.96.89-2 2-2h23a2 2 0 0 0-2-2H11Z';
  const FLUENT_FRONT = 'M32 16c-1.11 0-1.44 1.04-2 2l-1.17 2H4a2 2 0 0 0-2 2v32a2 2 0 0 0 2 2h56a2 2 0 0 0 2-2V18a2 2 0 0 0-2-2H32Z';

  if (entry && typeof entry === 'object' && entry.up) {
    const id = ++_visUid;
    return `<svg class="file-vis-ic hc-ico-folder hc-ico-folder-up" width="${size}" height="${size}" viewBox="0 0 64 64" fill="none" aria-hidden="true">
      <defs>
        <linearGradient id="hc-fg-${id}" x1="32" y1="16" x2="32" y2="56" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#ffffff" stop-opacity="0.22"/><stop offset="45%" stop-color="#ffffff" stop-opacity="0.04"/><stop offset="100%" stop-color="#0f172a" stop-opacity="0.1"/>
        </linearGradient>
      </defs>
      <path class="hc-folder-back" d="${FLUENT_BACK}"/>
      <path class="hc-folder-sheet" d="${FLUENT_SHEET}"/>
      <path class="hc-folder-front" d="${FLUENT_FRONT}"/>
      <path d="${FLUENT_FRONT}" fill="url(#hc-fg-${id})"/>
      <rect class="hc-folder-notch" x="14" y="10" width="12" height="2" rx="1"/>
      <path d="M32 45.5V31m0 0-5.5 5.5M32 31l5.5 5.5" stroke="#ffffff" stroke-opacity="0.9" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/>
    </svg>`;
  }

  if (isDir) {
    const id = ++_visUid;
    const glyph = folderGlyph(name);
    return `<svg class="file-vis-ic hc-ico-folder" width="${size}" height="${size}" viewBox="0 0 64 64" fill="none" aria-hidden="true">
      <defs>
        <linearGradient id="hc-fg-${id}" x1="32" y1="16" x2="32" y2="56" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#ffffff" stop-opacity="0.22"/><stop offset="45%" stop-color="#ffffff" stop-opacity="0.03"/><stop offset="100%" stop-color="#0f172a" stop-opacity="0.1"/>
        </linearGradient>
      </defs>
      <path class="hc-folder-back" d="${FLUENT_BACK}"/>
      <path class="hc-folder-sheet" d="${FLUENT_SHEET}"/>
      <path class="hc-folder-front" d="${FLUENT_FRONT}"/>
      <path d="${FLUENT_FRONT}" fill="url(#hc-fg-${id})"/>
      <rect class="hc-folder-notch" x="14" y="10" width="12" height="2" rx="1"/>
      ${glyph ? `<g class="hc-folder-glyph">${glyph}</g>` : ''}
    </svg>`;
  }

  // Fluent-orange coral-red PDF sheet
  if (ext === '.pdf' || kind === 'pdf') {
    const content = `
      <path d="M23 26.5h18M23 32.5h18M23 38.5h11" stroke="#ffffff" stroke-opacity="0.45" stroke-width="2.4" stroke-linecap="round"/>
      <rect x="18" y="42.5" width="28" height="11" rx="4" fill="#ffffff" opacity="0.22"/>
      <text x="32" y="50.7" text-anchor="middle" fill="#ffffff" font-family="Inter,system-ui,-apple-system,sans-serif" font-size="8.6" font-weight="700" letter-spacing="0.8">PDF</text>`;
    return fluentDocSVG('#e84f43', content, size);
  }
  // Fluent soft-blue Word / Document sheet (matches Fluent Glass Twilight blue document!)
  if (ext === '.docx' || ext === '.doc' || ext === '.odt' || ext === '.rtf' || kind === 'doc') {
    const lbl = ext === '.odt' ? 'ODT' : (ext === '.rtf' ? 'RTF' : 'DOC');
    const content = `
      <rect x="18" y="23" width="28" height="3" rx="1.5" fill="#ffffff" opacity="0.92"/>
      <rect x="18" y="29.5" width="28" height="3" rx="1.5" fill="#ffffff" opacity="0.88"/>
      <rect x="18" y="36" width="20" height="3" rx="1.5" fill="#ffffff" opacity="0.82"/>
      <rect x="18" y="44" width="28" height="10" rx="3.8" fill="#ffffff" opacity="0.22"/>
      <text x="32" y="51.6" text-anchor="middle" fill="#ffffff" font-family="Inter,system-ui,-apple-system,sans-serif" font-size="8.2" font-weight="700" letter-spacing="0.7">${lbl}</text>`;
    return fluentDocSVG('#429bf4', content, size);
  }
  // Fluent emerald Excel / Spreadsheet sheet
  if (ext === '.xlsx' || ext === '.xls' || ext === '.ods' || ext === '.csv' || kind === 'sheet') {
    const lbl = ext === '.csv' ? 'CSV' : (ext === '.ods' ? 'ODS' : 'XLS');
    const content = `
      <rect x="18" y="22.5" width="28" height="17" rx="2.5" stroke="#ffffff" stroke-opacity="0.88" stroke-width="2"/>
      <path d="M18 28.5h28M18 34h28M27.5 22.5v17M36.5 22.5v17" stroke="#ffffff" stroke-opacity="0.78" stroke-width="1.7"/>
      <rect x="18" y="44" width="28" height="10" rx="3.8" fill="#ffffff" opacity="0.22"/>
      <text x="32" y="51.6" text-anchor="middle" fill="#ffffff" font-family="Inter,system-ui,-apple-system,sans-serif" font-size="8.2" font-weight="700" letter-spacing="0.7">${lbl}</text>`;
    return fluentDocSVG('#0f9d58', content, size);
  }
  // Fluent kraft-amber Archive / ZIP sheet
  if (['.zip', '.tar', '.gz', '.bz2', '.xz', '.7z', '.rar', '.zst'].includes(ext) || kind === 'archive') {
    const zipLabel = (extLabel && extLabel.length <= 3) ? extLabel : 'ZIP';
    const content = `
      <rect x="29.5" y="4" width="5" height="36" fill="#ffffff" opacity="0.26"/>
      <rect x="32" y="4" width="2.5" height="36" fill="#ffffff" opacity="0.22"/>
      <rect x="27.5" y="13" width="4.5" height="2.4" rx="1" fill="#ffffff" opacity="0.85"/>
      <rect x="32" y="18" width="4.5" height="2.4" rx="1" fill="#ffffff" opacity="0.85"/>
      <rect x="27.5" y="23" width="4.5" height="2.4" rx="1" fill="#ffffff" opacity="0.85"/>
      <rect x="32" y="28" width="4.5" height="2.4" rx="1" fill="#ffffff" opacity="0.85"/>
      <rect x="18" y="43.5" width="28" height="10.5" rx="4" fill="rgba(120,53,15,0.42)"/>
      <text x="32" y="51.5" text-anchor="middle" fill="#ffffff" font-family="Inter,system-ui,-apple-system,sans-serif" font-size="8.4" font-weight="700" letter-spacing="0.7">${zipLabel}</text>`;
    return fluentDocSVG('#e59d60', content, size);
  }
  // Fluent violet Video sheet
  if (['.mp4', '.mkv', '.webm', '.avi', '.mov', '.m4v', '.ogv'].includes(ext) || kind === 'video') {
    const content = `
      <circle cx="32" cy="35" r="12" fill="#ffffff" opacity="0.22"/>
      <path d="M29 29.5c0-1 1.1-1.7 2-1.1l8.5 5.5c.8.55.8 1.75 0 2.3L31 41.7c-.9.6-2-.1-2-1.1V29.5Z" fill="#ffffff"/>`;
    return fluentDocSVG('#8b5cf6', content, size);
  }
  // Fluent rose Audio sheet
  if (['.mp3', '.flac', '.wav', '.ogg', '.m4a', '.aac', '.opus'].includes(ext) || kind === 'audio') {
    const content = `
      <path d="M26.5 42V26.5l14-3.5v15" stroke="#ffffff" stroke-width="2.8" stroke-linecap="round" stroke-linejoin="round"/>
      <circle cx="23.5" cy="42" r="3.8" fill="#ffffff"/>
      <circle cx="37.5" cy="38" r="3.8" fill="#ffffff"/>`;
    return fluentDocSVG('#ec4899', content, size);
  }
  // Fluent teal Image sheet
  if (['.png', '.jpg', '.jpeg', '.gif', '.webp', '.svg', '.bmp', '.avif'].includes(ext) || kind === 'image') {
    const content = `
      <circle cx="23" cy="25" r="4" fill="#fef08a" opacity="0.95"/>
      <path d="M15 47 26.5 34.5l7.5 8 5.2-5.6L49 47a3 3 0 0 1-2.5 2H17.5A3 3 0 0 1 15 47Z" fill="#ffffff" opacity="0.88"/>`;
    return fluentDocSVG('#14b8a6', content, size);
  }
  // Fluent sky/indigo Config & Code sheets
  if (['.json', '.yml', '.yaml', '.toml', '.ini', '.conf', '.cfg', '.env', '.xml', '.sql'].includes(ext)) {
    const content = `
      <path d="M24 27h16M24 33h12M24 39h16" stroke="#ffffff" stroke-opacity="0.82" stroke-width="2.4" stroke-linecap="round"/>
      <rect x="18" y="44" width="28" height="10" rx="3.8" fill="#ffffff" opacity="0.22"/>
      <text x="32" y="51.6" text-anchor="middle" fill="#ffffff" font-family="Inter,system-ui,-apple-system,sans-serif" font-size="8" font-weight="700" letter-spacing="0.6">${extLabel || 'CFG'}</text>`;
    return fluentDocSVG('#0ea5e9', content, size);
  }
  if (['.go', '.js', '.mjs', '.ts', '.py', '.sh', '.html', '.css'].includes(ext)) {
    const content = `
      <path d="m24.5 27.5-5.5 5 5.5 5M39.5 27.5l5.5 5-5.5 5M34 25.5l-4 14" stroke="#ffffff" stroke-opacity="0.92" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"/>
      <rect x="18" y="44" width="28" height="10" rx="3.8" fill="#ffffff" opacity="0.22"/>
      <text x="32" y="51.6" text-anchor="middle" fill="#ffffff" font-family="Inter,system-ui,-apple-system,sans-serif" font-size="8" font-weight="700" letter-spacing="0.6">${extLabel || 'CODE'}</text>`;
    return fluentDocSVG('#6366f1', content, size);
  }
  // Authentic Fluent light paper sheet for TXT, LOG, MD, and generic files
  const lightLines = `
    <rect x="18" y="21" width="28" height="2.4" rx="1.2" fill="#94a3b8" opacity="0.65"/>
    <rect x="18" y="27" width="28" height="2.4" rx="1.2" fill="#94a3b8" opacity="0.65"/>
    <rect x="18" y="33" width="28" height="2.4" rx="1.2" fill="#94a3b8" opacity="0.65"/>
    <rect x="18" y="39" width="18" height="2.4" rx="1.2" fill="#94a3b8" opacity="0.65"/>
    ${extLabel ? `<rect x="18" y="45" width="28" height="9.5" rx="3.5" fill="#64748b" opacity="0.82"/><text x="32" y="52.2" text-anchor="middle" fill="#ffffff" font-family="Inter,system-ui,-apple-system,sans-serif" font-size="7.8" font-weight="700" letter-spacing="0.6">${extLabel}</text>` : ''}`;
  return fluentDocSVG('#f4f5f7', lightLines, size, true);
}
