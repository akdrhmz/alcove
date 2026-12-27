# Kullanıcıya disk bölümü atama

Alcove kullanıcıya yalnız `ALCOVE_FILES_ROOT` (ör. `/home/<kullanıcı>`) altındaki
klasörleri açar; sembolik bağlantı kaçışı da kapalıdır. Bu yüzden bir disk
bölümü üyeye verilecekse bölüm bu kökün altına bağlanır ve klasör olarak atanır.

## Arayüzden

Ayarlar → Kullanıcılar → (üye) → **Klasörler**:

- **Klasör Oluştur:** `aile/uye1` gibi bir yol yazılır; klasör dosya kökünde
  açılır ve kullanıcıya seçili olarak eklenir. **İzinleri Kaydet** gerekir.
- **Disk Bölümü Bağla:** `lsblk` listesindeki bölümler görünür. Boş ve desteklenen
  dosya sistemli bölüm seçilir, hedef klasör (`aile/uye1`) yazılır; Alcove
  bölümü oraya bağlar (`noatime,nosuid,nodev`) ve klasörü seçili hale getirir.

Bölüm oluşturma ve biçimlendirme arayüzde yoktur (veri kaybı riski; elle yapılır).

## Kurulum

`install.sh` root modunda (sudo ile ya da root olarak) şunları kendisi kurar:
yardımcı `/usr/local/sbin/alcove-disk-helper`, ayar dosyası
`/etc/default/alcove-disk` (`ALCOVE_DISK_BASE` = dosya kökü,
`ALCOVE_DISK_OWNER` = kurulumdaki `SUDO_USER`) ve dar sudo kuralı
`/etc/sudoers.d/alcove-disk` (`<kullanıcı> ALL=(root) NOPASSWD: ...`;
`visudo -cf` ile doğrulanır). `--user` modunda (root yok) disk bağlama
kapalı kalır.

Elle kurmak isteyenler için (repo içinden, root olarak):

```sh
install -o root -g root -m 755 scripts/alcove-disk-helper /usr/local/sbin/alcove-disk-helper
printf 'ALCOVE_DISK_BASE=%s\nALCOVE_DISK_OWNER=%s\n' "$(getent passwd "${SUDO_USER:-$USER}" | cut -d: -f6)" "${SUDO_USER:-$USER}" \
  | sudo tee /etc/default/alcove-disk >/dev/null
sudo chmod 0644 /etc/default/alcove-disk
printf '%s\n' "${SUDO_USER:-$USER} ALL=(root) NOPASSWD: /usr/local/sbin/alcove-disk-helper" \
  | sudo tee /etc/sudoers.d/alcove-disk >/dev/null
sudo chmod 440 /etc/sudoers.d/alcove-disk
sudo visudo -cf /etc/sudoers.d/alcove-disk
```

Yardımcı yalnız: `/dev/...` altındaki gerçek blok aygıtını, dosya kökü
(`/home/<kullanıcı>`) altındaki kullanıcı sahipli boş bir klasöre bağlar; desteklenen dosya sistemleri
`ext2/3/4, btrfs, xfs, vfat, exfat, ntfs/ntfs3` (takas alanı reddedilir).
Sudo kuralı olmasa bile geçersiz hedef/aygıt reddedilir.

## 4 × 20 GB örnek (elle, bir kez)

```sh
sudo sfdisk /dev/sdX <<'EOF'
label: gpt
size=20G, name="uye1"
size=20G, name="uye2"
size=20G, name="uye3"
size=20G, name="uye4"
EOF
sudo mkfs.ext4 -L uye1 /dev/sdX1   # ... X2, X3, X4
```

Sonra her bölüm için arayüzde **Disk Bölümü Bağla** → hedef `aile/<ad>` →
kaydettikten sonra üyenin Klasörler sekmesinde seçip **İzinleri Kaydet**.

Kota/ayrı bölüm istemiyorsan bölüm gerekmez: tek diskte `aile/<ad>` klasörleri
(ayrı kota yok).
