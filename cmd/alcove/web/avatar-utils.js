// Shared avatar upload preparation for the profile modal and Users → Hesabım.
export function profileAvatarBytes(dataUrl) {
  const idx = String(dataUrl || '').indexOf(',');
  if (idx < 0) return 0;
  const b64 = dataUrl.slice(idx + 1);
  return Math.floor(b64.length * 3 / 4) - (b64.endsWith('==') ? 2 : (b64.endsWith('=') ? 1 : 0));
}

export function readAvatarFile(file) {
  return new Promise((resolve, reject) => {
    if (!file || !['image/png', 'image/jpeg'].includes(file.type)) {
      reject(new Error('Yalnız PNG veya JPEG yükleyebilirsin.'));
      return;
    }
    if (file.size > 12 * 1024 * 1024) {
      reject(new Error('Resim en fazla 12 MB olabilir.'));
      return;
    }
    const url = URL.createObjectURL(file);
    const img = new Image();
    img.onload = () => {
      try {
        const side = Math.min(img.naturalWidth, img.naturalHeight);
        if (!side) throw new Error('Resim okunamadı.');
        const sx = Math.floor((img.naturalWidth - side) / 2);
        const sy = Math.floor((img.naturalHeight - side) / 2);
        const renderCanvas = (fill) => {
          const canvas = document.createElement('canvas');
          canvas.width = 256;
          canvas.height = 256;
          const ctx = canvas.getContext('2d');
          if (fill) { ctx.fillStyle = fill; ctx.fillRect(0, 0, 256, 256); }
          ctx.imageSmoothingEnabled = true;
          ctx.imageSmoothingQuality = 'high';
          ctx.drawImage(img, sx, sy, side, side, 0, 0, 256, 256);
          return canvas;
        };
        const limit = 250 * 1024;
        let out = renderCanvas(null).toDataURL('image/png');
        if (profileAvatarBytes(out) > limit) out = renderCanvas('#161a23').toDataURL('image/jpeg', 0.88);
        if (profileAvatarBytes(out) > limit) out = renderCanvas('#161a23').toDataURL('image/jpeg', 0.76);
        if (profileAvatarBytes(out) > limit) throw new Error('Resim sıkıştırılamadı; daha sade bir fotoğraf dene.');
        resolve(out);
      } catch (err) {
        reject(err);
      } finally {
        URL.revokeObjectURL(url);
      }
    };
    img.onerror = () => { URL.revokeObjectURL(url); reject(new Error('Resim açılamadı.')); };
    img.src = url;
  });
}
