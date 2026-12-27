import { api, closeModal, confirmDialog, copyText, promptDialog, render, showModal, toast } from "./app.js?v=pkg225";
import { openWin } from "./desktop.js?v=pkg225";
import { loadCloudFiles, loadFiles, loadFilesMeta } from "./files.js?v=pkg225";
import { persistPrefs } from "./settings.js?v=pkg225";
import { esc, state } from "./state.js?v=pkg225";
import { openInstallModal } from "./store.js?v=pkg225";
import { icon } from "/icons.js?v=pkg225";

function openAddCloudModal(initialType = 'openlist') {
  const OAUTH_PROVIDERS = new Set(['drive', 'onedrive', 'dropbox', 'yandex', 'pcloud']);
  const DEFAULT_NAMES = {
    openlist: 'openlist',
    webdav: '',
    drive: 'gdrive',
    onedrive: 'onedrive',
    dropbox: 'dropbox',
    yandex: 'yandex',
    pcloud: 'pcloud',
    s3: '',
    smb: '',
    sftp: '',
    mega: '',
  };
  const PROVIDERS = [
    { id: 'openlist', label: 'OpenList / AList (Tek Seferde Tüm Bulutlar)', icon: 'cloud' },
    { id: 'webdav', label: 'WebDAV (Nextcloud / Yandex / Koofr / pCloud)', icon: 'cloud' },
    { id: 'drive', label: 'Google Drive', icon: 'cloud' },
    { id: 'onedrive', label: 'OneDrive', icon: 'cloud' },
    { id: 'dropbox', label: 'Dropbox', icon: 'cloud' },
    { id: 'yandex', label: 'Yandex Disk', icon: 'cloud' },
    { id: 'pcloud', label: 'pCloud', icon: 'cloud' },
    { id: 's3', label: 'S3 / Cloudflare R2 / MinIO', icon: 'database' },
    { id: 'smb', label: 'SMB / NAS', icon: 'harddrive' },
    { id: 'sftp', label: 'SFTP / SSH', icon: 'terminal' },
    { id: 'mega', label: 'MEGA', icon: 'lock' },
  ];
  const providerLabel = (id) => (PROVIDERS.find((p) => p.id === id)?.label || id);

  let selType = PROVIDERS.some((p) => p.id === initialType) ? initialType : 'openlist';
  let oauthAuthURL = '';
  let oauthRedirectVal = '';
  let oauthClientID = '';
  let oauthClientSecret = '';
  let installingRclone = false;
  let savedName = DEFAULT_NAMES[selType] || '';

  const cancelActiveOAuth = async () => {
    const sid = state.cloudOAuthSessionId;
    if (!sid) return;
    state.cloudOAuthSessionId = null;
    oauthAuthURL = '';
    try { await api(`/api/cloud/oauth/${encodeURIComponent(sid)}`, { method: 'DELETE' }); } catch {}
  };

  const normalizeOpenListURL = (raw) => {
    const trimmed = (raw || '').trim().replace(/\/+$/, '');
    if (!trimmed) return '';
    if (/\/dav$/i.test(trimmed)) return trimmed;
    return `${trimmed}/dav`;
  };

  const fieldsFor = (type) => {
    const defName = savedName || DEFAULT_NAMES[type] || '';
    const nameField = `<div class="field"><label for="cl-name">Bağlantı Adı</label><input class="input mono" id="cl-name" value="${esc(defName)}" placeholder="nextcloud, yedek-s3, nas..." autocomplete="off" /><div class="cell-sub" style="font-size:11px;margin-top:3px">2–32 karakter: harf, rakam, tire (-) veya alt çizgi (_)</div></div>`;
    if (type === 'openlist') {
      return `
        <div class="cloud-openlist-note">
          OpenList’teki Google Drive, OneDrive, MEGA, Yandex Disk, <strong>MediaFire, GitHub</strong> ve diğer tüm bulutlar OpenList üzerinden tek tıkla Dosyalar’a bağlanır.
          <div class="cloud-openlist-actions">
            <button type="button" class="btn btn-sm" id="btn-install-openlist-app">${icon('store', 13)} OpenList Kurulu Değilse Mağazadan Kur</button>
          </div>
        </div>
        ${nameField}
        <div class="field">
          <label for="cl-url">OpenList Adresi</label>
          <input class="input mono" id="cl-url" placeholder="http://127.0.0.1:5244" />
          <div class="cell-sub" style="font-size:11px;margin-top:3px">Sonunda <code>/dav</code> yoksa otomatik eklenir. Alcove sunucudan bağlandığı için aynı sunucudaki OpenList adresi <code>http://127.0.0.1:5244</code> olmalı; dış alan adı Authelia girişine yönlendiği için WebDAV bağlantısı boş döner.</div>
        </div>
        <div class="form-grid-2">
          <div class="field"><label for="cl-user">Kullanıcı Adı</label><input class="input" id="cl-user" value="admin" autocomplete="off" /></div>
          <div class="field"><label for="cl-pass">Parola</label><input class="input" id="cl-pass" type="password" autocomplete="new-password" /></div>
        </div>`;
    }
    if (type === 'webdav') {
      return `${nameField}
        <div class="field">
          <label for="cl-url">WebDAV URL</label>
          <input class="input mono" id="cl-url" placeholder="https://cloud.ornek.com/remote.php/dav/files/kullanici/" />
          <div class="cell-sub" style="font-size:11px;margin-top:3px">Yandex Disk WebDAV örneği: <code>https://webdav.yandex.com</code> (uygulama şifresiyle)</div>
        </div>
        <div class="field"><label for="cl-vendor">Sağlayıcı</label>
          <select class="select" id="cl-vendor">
            <option value="nextcloud">Nextcloud</option>
            <option value="owncloud">ownCloud</option>
            <option value="other">Diğer (Yandex Disk / Koofr / pCloud / OpenList)</option>
          </select>
        </div>
        <div class="form-grid-2">
          <div class="field"><label for="cl-user">Kullanıcı Adı</label><input class="input" id="cl-user" autocomplete="off" /></div>
          <div class="field"><label for="cl-pass">Parola / Uygulama Şifresi</label><input class="input" id="cl-pass" type="password" autocomplete="new-password" /></div>
        </div>`;
    }
    if (type === 's3') {
      return `${nameField}
        <div class="form-grid-2">
          <div class="field"><label for="cl-endpoint">Endpoint URL</label><input class="input mono" id="cl-endpoint" placeholder="https://...r2.cloudflarestorage.com" /></div>
          <div class="field"><label for="cl-region">Bölge (Region)</label><input class="input mono" id="cl-region" value="auto" placeholder="auto / us-east-1" /></div>
        </div>
        <div class="form-grid-2">
          <div class="field"><label for="cl-access">Access Key</label><input class="input mono" id="cl-access" autocomplete="off" /></div>
          <div class="field"><label for="cl-secret">Secret Key</label><input class="input mono" id="cl-secret" type="password" autocomplete="new-password" /></div>
        </div>`;
    }
    if (type === 'smb' || type === 'sftp') {
      const defPort = type === 'smb' ? '445' : '22';
      return `${nameField}
        <div class="form-grid-2">
          <div class="field"><label for="cl-host">Sunucu IP / Host</label><input class="input mono" id="cl-host" placeholder="192.168.1.50" /></div>
          <div class="field"><label for="cl-port">Port</label><input class="input mono" id="cl-port" value="${defPort}" /></div>
        </div>
        <div class="form-grid-2">
          <div class="field"><label for="cl-user">Kullanıcı Adı</label><input class="input" id="cl-user" autocomplete="off" /></div>
          <div class="field"><label for="cl-pass">Parola</label><input class="input" id="cl-pass" type="password" autocomplete="new-password" /></div>
        </div>`;
    }
    if (OAUTH_PROVIDERS.has(type)) {
      const authCmd = `rclone authorize "${type}"`;
      const pName = providerLabel(type);
      const safeURL = oauthAuthURL && (oauthAuthURL.startsWith('https://') || oauthAuthURL.startsWith('http://')) ? oauthAuthURL : '';
      return `
        <div class="cloud-oauth-steps">
          <div class="cloud-oauth-step is-active">
            <div class="cloud-oauth-step-head">Adım 1 — Bağlantı Adı &amp; Giriş Linki</div>
            ${nameField}
            <button type="button" class="btn btn-primary btn-sm" id="btn-oauth-start" ${!state.cloudStatus?.available ? 'disabled' : ''}>
              ${icon('link', 14)} Tarayıcıda Giriş Linki Oluştur
            </button>
          </div>
          ${safeURL ? `
            <div class="cloud-oauth-step is-active">
              <div class="cloud-oauth-step-head">Adım 2 — ${esc(pName)} Hesabıyla Giriş Yap</div>
              <a class="btn btn-primary cloud-oauth-link" href="${esc(safeURL)}" target="_blank" rel="noopener noreferrer">
                ${esc(pName)} ile Giriş Yap ↗
              </a>
              <p class="cloud-oauth-step-desc">
                Giriş yaptıktan sonra tarayıcı <code>127.0.0.1:53682</code> hatası gösterecektir — <strong>bu normaldir.</strong>
                Adres çubuğundaki tam bağlantıyı kopyalayıp aşağıya yapıştırın.
              </p>
            </div>
            <div class="cloud-oauth-step is-active">
              <div class="cloud-oauth-step-head">Adım 3 — Yönlendirme Bağlantısını Yapıştır</div>
              <div class="field" style="margin-bottom:8px">
                <input class="input mono" id="cloud-oauth-redirect" value="${esc(oauthRedirectVal)}" placeholder="http://127.0.0.1:53682/?state=...&amp;code=..." autocomplete="off" />
              </div>
              <button type="button" class="btn btn-primary btn-sm" id="btn-oauth-complete">
                ${icon('check', 14)} Bağlantıyı Tamamla
              </button>
            </div>
          ` : ''}
        </div>
        ${type === 'drive' ? `
        <details class="cloud-oauth-manual">
          <summary>Google "rate_limit_exceeded" hatası alırsan kendi OAuth Client ID'ni kullan</summary>
          <div class="field" style="margin-bottom:8px">
            <a class="btn btn-sm" href="/google-drive-kurulum.html" target="_blank" rel="noopener noreferrer">${icon('external', 13)} Client ID nasıl alınır? Adım adım rehber ↗</a>
          </div>
          <div class="field">
            <label for="cl-google-client-id">Google OAuth Client ID</label>
            <input class="input mono" id="cl-google-client-id" value="${esc(oauthClientID)}" placeholder="xxxx.apps.googleusercontent.com" autocomplete="off" />
          </div>
          <div class="field">
            <label for="cl-google-client-secret">Client Secret</label>
            <input class="input mono" id="cl-google-client-secret" type="password" value="${esc(oauthClientSecret)}" autocomplete="new-password" />
            <div class="cell-sub" style="font-size:11px;margin-top:3px">Google Cloud Console → Credentials → OAuth client ID (Desktop app). Redirect URL: <code>http://127.0.0.1:53682/</code>. Boş bırakırsan rclone'ın ortak istemcisi kullanılır.</div>
          </div>
        </details>` : ''}
        <details class="cloud-oauth-manual">
          <summary>veya hazır rclone JSON token yapıştır</summary>
          <div class="field">
            <label>Yetkilendirme Komutu (kendi bilgisayarınızda)</label>
            <div class="cloud-auth-cmd">
              <code class="mono" id="cl-auth-cmd">${esc(authCmd)}</code>
              <button type="button" class="btn btn-sm" id="btn-cl-copy-cmd">${icon('copy', 13)} Kopyala</button>
            </div>
          </div>
          <div class="field">
            <label for="cl-token">JSON Token</label>
            <textarea class="textarea mono" id="cl-token" rows="4" placeholder='{"access_token":"...","token_type":"Bearer","refresh_token":"..."}'></textarea>
          </div>
          <button type="button" class="btn btn-sm" id="btn-oauth-manual-save" ${!state.cloudStatus?.available ? 'disabled' : ''}>
            ${icon('check', 13)} Token ile Kaydet
          </button>
        </details>`;
    }
    if (type === 'mega') {
      return `${nameField}
        <div class="form-grid-2">
          <div class="field"><label for="cl-user">E-posta / Kullanıcı</label><input class="input" id="cl-user" autocomplete="off" /></div>
          <div class="field"><label for="cl-pass">Parola</label><input class="input" id="cl-pass" type="password" autocomplete="new-password" /></div>
        </div>`;
    }
    return nameField;
  };

  const renderFooter = () => {
    if (OAUTH_PROVIDERS.has(selType)) {
      return `<button type="button" class="btn" id="cl-cancel">Kapat</button>`;
    }
    return `<button type="button" class="btn" id="cl-cancel">İptal</button><button type="button" class="btn btn-primary" id="cl-save" ${!state.cloudStatus?.available ? 'disabled' : ''}>${icon('check', 14)} Kaydet &amp; Bağla</button>`;
  };

  const submitManualRemote = async (btnEl) => {
    const val = (id) => (document.getElementById(id)?.value || '').trim();
    const rawVal = (id) => (document.getElementById(id)?.value || '');
    const isOpenList = selType === 'openlist';
    const payload = {
      name: val('cl-name'),
      type: isOpenList ? 'webdav' : selType,
      url: isOpenList ? normalizeOpenListURL(val('cl-url')) : val('cl-url'),
      vendor: isOpenList ? 'other' : val('cl-vendor'),
      host: val('cl-host'),
      port: val('cl-port'),
      user: val('cl-user'),
      pass: rawVal('cl-pass'),
      access_key: val('cl-access'),
      secret_key: rawVal('cl-secret'),
      endpoint: val('cl-endpoint'),
      region: val('cl-region'),
      token: val('cl-token'),
    };
    if (!payload.name) { toast('Bağlantı adı zorunlu', 'err'); return; }
    if (isOpenList && !payload.url) { toast('OpenList adresi zorunlu', 'err'); return; }
    if (btnEl) btnEl.disabled = true;
    try {
      const created = await api('/api/cloud/remotes', { method: 'POST', body: payload });
      state.cloudOAuthSessionId = null;
      closeModal();
      await loadFilesMeta();
      toast(`${created?.name || payload.name} bağlandı`);
      await loadCloudFiles(created?.name || payload.name, '', created?.type || payload.type);
    } catch (err) {
      toast(err.message, 'err');
      if (btnEl) btnEl.disabled = false;
    }
  };

  const bindFields = () => {
    const nameInp = document.getElementById('cl-name');
    nameInp?.addEventListener('input', () => { savedName = nameInp.value; });

    document.getElementById('btn-install-openlist-app')?.addEventListener('click', () => {
      const ol = state.catalog.find((a) => a.id === 'openlist');
      if (ol) {
        openInstallModal(ol);
      } else {
        closeModal();
        openWin('store');
        toast('Mağazada OpenList uygulamasını arayın', 'info');
      }
    });

    document.getElementById('btn-cl-copy-cmd')?.addEventListener('click', () => {
      const cmd = document.getElementById('cl-auth-cmd')?.textContent || '';
      copyText(cmd, 'Komut kopyalandı');
    });

    document.getElementById('btn-oauth-manual-save')?.addEventListener('click', (e) => {
      submitManualRemote(e.currentTarget);
    });

    document.getElementById('btn-oauth-start')?.addEventListener('click', async (e) => {
      const btn = e.currentTarget;
      savedName = (document.getElementById('cl-name')?.value || '').trim() || DEFAULT_NAMES[selType] || '';
      btn.disabled = true;
      btn.innerHTML = `<span class="cloud-btn-spinner"></span> Link oluşturuluyor…`;
      await cancelActiveOAuth();
      try {
        const res = await api('/api/cloud/oauth/start', {
          method: 'POST',
          body: { provider: selType, client_id: oauthClientID, client_secret: oauthClientSecret },
        });
        state.cloudOAuthSessionId = res.session_id || null;
        oauthAuthURL = res.auth_url || '';
        oauthRedirectVal = '';
        renderModal();
        toast('Giriş bağlantısı hazır — 2. adımdaki düğmeye tıklayın');
      } catch (err) {
        toast(err.message, 'err');
        renderModal();
      }
    });

    document.getElementById('cloud-oauth-redirect')?.addEventListener('input', (e) => {
      oauthRedirectVal = e.currentTarget.value;
    });
    document.getElementById('cl-google-client-id')?.addEventListener('input', (e) => {
      oauthClientID = e.currentTarget.value.trim();
    });
    document.getElementById('cl-google-client-secret')?.addEventListener('input', (e) => {
      oauthClientSecret = e.currentTarget.value.trim();
    });

    document.getElementById('btn-oauth-complete')?.addEventListener('click', async (e) => {
      const btn = e.currentTarget;
      const name = (document.getElementById('cl-name')?.value || '').trim();
      const redirectUrl = (document.getElementById('cloud-oauth-redirect')?.value || '').trim();
      if (!name) { toast('Bağlantı adı zorunlu', 'err'); return; }
      if (!redirectUrl) { toast('Yönlendirme bağlantısını yapıştırın', 'err'); return; }
      const sid = state.cloudOAuthSessionId;
      if (!sid) { toast('Aktif OAuth oturumu yok — yeniden link oluşturun', 'err'); return; }
      btn.disabled = true;
      btn.innerHTML = `<span class="cloud-btn-spinner"></span> Bağlanıyor…`;
      try {
        const res = await api('/api/cloud/oauth/complete', {
          method: 'POST',
          body: { session_id: sid, redirect_url: redirectUrl, name },
        });
        state.cloudOAuthSessionId = null;
        oauthAuthURL = '';
        closeModal();
        await loadFilesMeta();
        toast(`${res?.remote?.name || name} bağlandı`);
        await loadCloudFiles(res?.remote?.name || name, '', res?.remote?.type || selType);
      } catch (err) {
        state.cloudOAuthSessionId = null;
        oauthAuthURL = '';
        toast(err.message, 'err');
        renderModal();
      }
    });
  };

  const renderModal = () => {
    const missingRclone = !state.cloudStatus?.available;
    const supportedArch = state.cloudStatus?.supported_arch !== false;
    const prevSession = state.cloudOAuthSessionId;
    const prevURL = oauthAuthURL;
    // Temporarily detach session so showModal()'s internal closeModal() doesn't DELETE it.
    state.cloudOAuthSessionId = null;
    showModal(
      `${icon('cloud', 17)} Bulut Sürücüsü Bağla`,
      `
        ${missingRclone ? `
          <div class="cloud-install-banner">
            <div class="cloud-install-banner-text">
              <strong>Bulut motoru (<code>rclone</code>) kurulu değil</strong>
              ${supportedArch
                ? 'Root gerekmeden Alcove veri dizinine tek tıkla resmi statik ikiliyi kurabilirsiniz.'
                : 'Bu platformda otomatik kurulum desteklenmiyor. Terminal’de <code>sudo apt install rclone</code> veya <code>sudo dnf install rclone</code> ile kurun.'}
            </div>
            ${supportedArch ? `
              <button type="button" class="btn btn-primary btn-sm" id="btn-install-rclone" ${installingRclone ? 'disabled' : ''}>
                ${installingRclone
                  ? `<span class="cloud-btn-spinner"></span> İndiriliyor…`
                  : `${icon('download', 14)} rclone’u Tek Tıkla İndir &amp; Kur`}
              </button>
            ` : ''}
          </div>
        ` : ''}
        <div class="field">
          <label>Sağlayıcı Seç</label>
          <div class="cloud-provider-grid">
            ${PROVIDERS.map((p) => `
              <button type="button" class="cloud-provider-pill${selType === p.id ? ' active' : ''}" data-cl-type="${p.id}">
                ${icon(p.icon, 14)}
                <span>${esc(p.label)}</span>
              </button>
            `).join('')}
          </div>
        </div>
        <div id="cl-fields">${fieldsFor(selType)}</div>
      `,
      renderFooter(),
      true
    );
    // Preserve active OAuth session across internal re-renders of the modal.
    state.cloudOAuthSessionId = prevSession;
    oauthAuthURL = prevURL;

    bindFields();

    document.getElementById('btn-install-rclone')?.addEventListener('click', async () => {
      installingRclone = true;
      renderModal();
      try {
        const res = await api('/api/cloud/install-rclone', { method: 'POST', body: {} });
        if (res?.status) state.cloudStatus = res.status;
        await loadFilesMeta();
        installingRclone = false;
        toast(`rclone kuruldu${res?.status?.version ? ` (${res.status.version})` : ''}`);
        renderModal();
      } catch (err) {
        installingRclone = false;
        toast(err.message, 'err');
        renderModal();
      }
    });

    document.querySelectorAll('[data-cl-type]').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const nextType = btn.dataset.clType;
        if (nextType === selType) return;
        const curName = (document.getElementById('cl-name')?.value || '').trim();
        const wasDefault = !curName || Object.values(DEFAULT_NAMES).includes(curName);
        savedName = wasDefault ? (DEFAULT_NAMES[nextType] || '') : curName;
        if (state.cloudOAuthSessionId) {
          await cancelActiveOAuth();
        } else {
          oauthAuthURL = '';
        }
        oauthRedirectVal = '';
        selType = nextType;
        renderModal();
      });
    });

    document.getElementById('cl-cancel')?.addEventListener('click', closeModal);
    document.getElementById('cl-save')?.addEventListener('click', (e) => {
      submitManualRemote(e.currentTarget);
    });
  };
  renderModal();
}

function openEditCloudModal(name, type) {
  api(`/api/cloud/remotes/${encodeURIComponent(name)}`).then((d) => {
    const t = String(d.type || type || '').toLowerCase();
    const val = (v) => esc(v || '');
    let fields = '';
    if (t === 'webdav') {
      const vendor = (d.vendor || 'other').toLowerCase();
      fields = `
        <div class="field"><label for="cle-url">WebDAV Adresi</label><input class="input mono" id="cle-url" value="${val(d.url)}" /><div class="cell-sub" style="font-size:11px;margin-top:3px">OpenList için <code>http://127.0.0.1:5244</code> (sonuna <code>/dav</code> eklenir).</div></div>
        <div class="field"><label for="cle-vendor">Sağlayıcı</label><select class="select" id="cle-vendor">
          ${['nextcloud', 'owncloud', 'other'].map((v) => `<option value="${v}"${vendor === v ? ' selected' : ''}>${v === 'nextcloud' ? 'Nextcloud' : v === 'owncloud' ? 'ownCloud' : 'Diğer'}</option>`).join('')}
        </select></div>
        <div class="form-grid-2">
          <div class="field"><label for="cle-user">Kullanıcı Adı</label><input class="input" id="cle-user" value="${val(d.user)}" autocomplete="off" /></div>
          <div class="field"><label for="cle-pass">Parola</label><input class="input" id="cle-pass" type="password" placeholder="Boş = mevcut parola" autocomplete="new-password" /></div>
        </div>`;
    } else if (t === 's3') {
      fields = `
        <div class="form-grid-2">
          <div class="field"><label for="cle-endpoint">Endpoint URL</label><input class="input mono" id="cle-endpoint" value="${val(d.endpoint)}" /></div>
          <div class="field"><label for="cle-region">Bölge</label><input class="input mono" id="cle-region" value="${val(d.region)}" /></div>
        </div>
        <div class="field"><label for="cle-vendor">Sağlayıcı</label><input class="input" id="cle-vendor" value="${val(d.vendor || 'Other')}" /></div>
        <div class="form-grid-2">
          <div class="field"><label for="cle-access">Access Key</label><input class="input mono" id="cle-access" value="${val(d.access_key)}" autocomplete="off" /></div>
          <div class="field"><label for="cle-secret">Secret Key</label><input class="input mono" id="cle-secret" type="password" placeholder="Boş = mevcut anahtar" autocomplete="new-password" /></div>
        </div>`;
    } else if (t === 'sftp' || t === 'smb') {
      fields = `
        <div class="form-grid-2">
          <div class="field"><label for="cle-host">Sunucu</label><input class="input mono" id="cle-host" value="${val(d.host)}" /></div>
          <div class="field"><label for="cle-port">Port</label><input class="input mono" id="cle-port" value="${val(d.port || (t === 'smb' ? '445' : '22'))}" /></div>
        </div>
        <div class="form-grid-2">
          <div class="field"><label for="cle-user">Kullanıcı Adı</label><input class="input" id="cle-user" value="${val(d.user)}" autocomplete="off" /></div>
          <div class="field"><label for="cle-pass">Parola</label><input class="input" id="cle-pass" type="password" placeholder="Boş = mevcut parola" autocomplete="new-password" /></div>
        </div>`;
    } else if (t === 'mega') {
      fields = `<div class="form-grid-2">
        <div class="field"><label for="cle-user">MEGA E-posta</label><input class="input" id="cle-user" value="${val(d.user)}" autocomplete="off" /></div>
        <div class="field"><label for="cle-pass">Parola</label><input class="input" id="cle-pass" type="password" placeholder="Boş = mevcut parola" autocomplete="new-password" /></div>
      </div>`;
    } else {
      fields = '<div class="cloud-openlist-note">OAuth tabanlı bulut bağlantıları burada düzenlenemez; kaldırıp yeniden bağlayın.</div>';
    }
    const editableType = t === 'webdav' || t === 's3' || t === 'sftp' || t === 'smb' || t === 'mega';
    showModal(
      `${icon('edit', 17)} ${esc(name)} Düzenle`,
      `<div class="field"><label for="cle-name">Bağlantı Adı</label><input class="input mono" id="cle-name" value="${esc(name)}" autocomplete="off" /><div class="cell-sub" style="font-size:11px;margin-top:3px">Yan menüde görünen ad; rclone bağlantı adı da buna göre değişir.</div></div>${fields}`,
      `<button type="button" class="btn" id="cl-edit-cancel">İptal</button><button type="button" class="btn btn-primary" id="cl-edit-save" ${editableType ? '' : 'disabled'}>${icon('check', 14)} Kaydet</button>`,
      false
    );
    const g = (id) => (document.getElementById(id)?.value || '').trim();
    const raw = (id) => (document.getElementById(id)?.value || '');
    document.getElementById('cl-edit-cancel')?.addEventListener('click', closeModal);
    document.getElementById('cl-edit-save')?.addEventListener('click', async (e) => {
      const btn = e.currentTarget;
      const payload = { type: t };
      if (t === 'webdav') {
        let u = g('cle-url').replace(/\/+$/, '');
        if (u && !/\/dav$/i.test(u)) u += '/dav';
        Object.assign(payload, { url: u, vendor: g('cle-vendor') || 'other', user: g('cle-user'), pass: raw('cle-pass') });
      } else if (t === 's3') {
        Object.assign(payload, { endpoint: g('cle-endpoint'), region: g('cle-region'), vendor: g('cle-vendor'), access_key: g('cle-access'), secret_key: raw('cle-secret') });
      } else if (t === 'sftp' || t === 'smb') {
        Object.assign(payload, { host: g('cle-host'), port: g('cle-port'), user: g('cle-user'), pass: raw('cle-pass') });
      } else if (t === 'mega') {
        Object.assign(payload, { user: g('cle-user'), pass: raw('cle-pass') });
      }
      const newName = g('cle-name');
      if (!newName) { toast('Bağlantı adı boş olamaz', 'err'); return; }
      if (newName !== name) payload.rename_to = newName;
      btn.disabled = true;
      try {
        await api(`/api/cloud/remotes/${encodeURIComponent(name)}`, { method: 'PUT', body: payload });
        closeModal();
        await loadFilesMeta();
        toast(`${newName} güncellendi`);
        if (state.filesSource?.type === 'cloud' && (state.filesSource.remote === name || state.filesSource.remote === newName)) await loadCloudFiles(newName, '', t);
        else render();
      } catch (err) {
        toast(err.message, 'err');
        btn.disabled = false;
      }
    });
  }).catch((err) => toast(err.message, 'err'));
}

const OL_CHILD_LABELS = {
  gdrive: 'Google Drive', onedrive: 'OneDrive', mega: 'MEGA', yandex: 'Yandex Disk',
  mediafire: 'MediaFire', github: 'GitHub',
};
function olChildLabel(name) {
  const k = String(name || '').toLowerCase();
  return OL_CHILD_LABELS[k] || (name ? String(name).charAt(0).toLocaleUpperCase('tr-TR') + String(name).slice(1) : '');
}

function openOpenlistVisibilityModal(remoteName = 'openlist') {
  const children = state.cloudOpenlistLists.get(remoteName)?.children || [];
  if (!children.length) { toast('OpenList bulutları bulunamadı', 'err'); return; }
  const hidden = new Set(Array.isArray(state.prefs.openlist_hidden) ? state.prefs.openlist_hidden : []);
  const rows = children.map((c) => `
    <label class="ol-vis-row">
      <input type="checkbox" data-ol-child="${esc(c.name)}" ${hidden.has(c.name) ? '' : 'checked'} />
      <span class="ol-vis-name">${esc(olChildLabel(c.name))}</span>
      <span class="ol-vis-code mono">${esc(c.name)}</span>
    </label>`).join('');
  showModal(
    `${icon('sliders', 17)} OpenList yan menü görünürlüğü`,
    `<div class="cell-sub" style="font-size:12px;margin-bottom:8px">Yan menüdeki <strong>Bulut Depolama</strong> bölümünde görünecek OpenList bulutlarını seç.</div><div class="ol-vis-list">${rows}</div>`,
    `<button type="button" class="btn" id="ol-vis-cancel">İptal</button><button type="button" class="btn btn-primary" id="ol-vis-save">${icon('check', 14)} Kaydet</button>`,
    false
  );
  document.getElementById('ol-vis-cancel')?.addEventListener('click', closeModal);
  document.getElementById('ol-vis-save')?.addEventListener('click', async () => {
    const hiddenNames = [...document.querySelectorAll('[data-ol-child]')].filter((el) => !el.checked).map((el) => el.dataset.olChild);
    closeModal();
    await persistPrefs({ openlist_hidden: hiddenNames });
  });
}

const CLOUD_MANAGER_EDITABLE = new Set(['webdav', 's3', 'sftp', 'smb', 'mega']);

async function renameCloudRemote(name) {
  const next = await promptDialog('Bağlantı adını değiştir', name, { icon: 'edit', confirmText: 'Adını Değiştir' });
  if (next === null) return null;
  const val = String(next).trim();
  if (!val || val === name) return null;
  try {
    const res = await api(`/api/cloud/remotes/${encodeURIComponent(name)}`, { method: 'PUT', body: { rename_to: val } });
    const finalName = res?.name || val;
    const active = state.filesSource?.type === 'cloud' && state.filesSource.remote === name;
    const activePath = state.filesPath || '';
    const activeType = state.filesSource?.remoteType || '';
    await loadFilesMeta();
    if (active) await loadCloudFiles(finalName, activePath, activeType);
    else render();
    toast(`${name} → ${finalName} olarak yeniden adlandırıldı`);
    return finalName;
  } catch (err) {
    toast(err.message, 'err');
    return null;
  }
}

async function deleteCloudRemote(name, source = 'alcove') {
  const sys = source === 'system';
  const ok = await confirmDialog(
    sys
      ? `"${name}" sistem rclone yapılandırmasından kalıcı olarak silinsin mi? Buluttaki dosyaların silinmez.`
      : `"${name}" Alcove bağlantılarından kalıcı olarak silinsin mi? Buluttaki dosyaların silinmez.`,
    { title: 'Bulut bağlantısını sil', confirmText: 'Sil', icon: 'trash' }
  );
  if (!ok) return false;
  const active = state.filesSource?.type === 'cloud' && state.filesSource.remote === name;
  try {
    await api(`/api/cloud/remotes/${encodeURIComponent(name)}`, { method: 'DELETE' });
    await loadFilesMeta();
    if (active) await loadFiles('');
    else render();
    toast(`${name} bağlantısı silindi`);
    return true;
  } catch (err) {
    toast(err.message, 'err');
    return false;
  }
}

async function openCloudManagerModal() {
  if (!Array.isArray(state.cloudRemotes)) {
    try { await loadFilesMeta(); } catch (err) { toast(err.message, 'err'); return; }
  }
  const remotes = Array.isArray(state.cloudRemotes) ? state.cloudRemotes : [];
  const rows = remotes.length ? remotes.map((r) => {
    const type = String(r.type || 'bulut').toLowerCase();
    const editable = CLOUD_MANAGER_EDITABLE.has(type);
    const sourceLabel = r.source === 'system' ? 'sistem rclone' : 'Alcove';
    return `<div class="cloud-mgr-row" data-mgr-row="${esc(r.name)}">
      <div class="cloud-mgr-top">
        <span class="cloud-mgr-ic">${icon('cloud', 18)}</span>
        <div class="cloud-mgr-info">
          <div class="cloud-mgr-name">${esc(r.name)}</div>
          <div class="cloud-mgr-meta">${esc(type)} · ${esc(sourceLabel)}</div>
        </div>
      </div>
      <div class="cloud-mgr-acts">
        <button type="button" class="btn btn-sm" data-mgr-rename="${esc(r.name)}">${icon('edit', 14)} Adı Değiştir</button>
        ${editable ? `<button type="button" class="btn btn-sm" data-mgr-edit="${esc(r.name)}">${icon('sliders', 14)} Düzenle</button>` : ''}
        <button type="button" class="btn btn-sm btn-danger" data-mgr-delete="${esc(r.name)}" data-mgr-source="${esc(r.source || 'alcove')}">${icon('trash', 14)} Sil</button>
      </div>
    </div>`;
  }).join('') : '<div class="cloud-mgr-empty">Kayıtlı bulut bağlantısı yok.</div>';
  showModal(
    `${icon('cloud', 17)} Bulut Bağlantıları`,
    `<div class="cell-sub" style="font-size:12px;margin-bottom:10px">Bağlantıları yeniden adlandır, düzenle veya sil. Silme işlemi yalnız bağlantıyı kaldırır; bulut hizmetindeki dosyalar silinmez.</div>
     <div class="cloud-mgr-list">${rows}</div>`,
    `<button type="button" class="btn" id="cloud-mgr-add">${icon('plus', 14)} Yeni Bağla</button><button type="button" class="btn btn-primary" id="cloud-mgr-close">Kapat</button>`,
    true
  );
  const reopen = async () => { closeModal(); await openCloudManagerModal(); };
  document.getElementById('cloud-mgr-close')?.addEventListener('click', closeModal);
  document.getElementById('cloud-mgr-add')?.addEventListener('click', () => { closeModal(); openAddCloudModal(); });
  document.querySelectorAll('[data-mgr-rename]').forEach((btn) => btn.addEventListener('click', async () => {
    const newName = await renameCloudRemote(btn.dataset.mgrRename);
    if (newName) await reopen();
  }));
  document.querySelectorAll('[data-mgr-edit]').forEach((btn) => btn.addEventListener('click', () => {
    closeModal();
    openEditCloudModal(btn.dataset.mgrEdit);
  }));
  document.querySelectorAll('[data-mgr-delete]').forEach((btn) => btn.addEventListener('click', async () => {
    if (await deleteCloudRemote(btn.dataset.mgrDelete, btn.dataset.mgrSource || 'alcove')) await reopen();
  }));
}

export { deleteCloudRemote, openAddCloudModal, openCloudManagerModal, openEditCloudModal, openOpenlistVisibilityModal, renameCloudRemote };
